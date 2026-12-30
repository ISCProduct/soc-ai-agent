package interview

import (
	"Backend/domain/repository"
	"Backend/internal/aimodel"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/safego"
	"Backend/internal/services/costs"
	"Backend/internal/services/email"
	"Backend/internal/services/flywheel"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// interviewReportLLMCallTimeout はレポート生成の LLM 呼び出し1回の締切。
//
// 試行上限(60秒)と同じ値だと、1試行目が長引いたときに再試行の余地がなくなる。
// レポートは非同期ジョブ（上限10分）で生成され、利用者を画面で待たせない。maxTokens=ReportMaxTokens で
// INTERVIEW_REPORT_MODEL により重いモデルにもなるため、論理コールの上限と同じ長さにする。
const interviewReportLLMCallTimeout = 2 * time.Minute

// ErrNoUtterances は発話が1件も保存されていないセッションのレポート生成エラー（#1476）。
//
// 以前はこの場合に「発話データがありませんでした」という空レポートを保存して正常終了していた。
// しかし発話0件は「面接に中身が無かった」とは限らない。発話保存(POST /utterances)は
// ブラウザから別リクエストで行われるため、ネットワーク瞬断やトークン失効で丸ごと欠落しうる。
// そこで空レポートを成功として確定させると、面接をやり切ったユーザーに中身のないレポートが
// 届き、失敗の痕跡もどこにも残らない（スコアと LoRA 学習データの欠損もそのまま伝播する）。
//
// レポートは作らずエラーを返し、ジョブの再試行（asynq: MaxRetry=3）に委ねる。
// 再試行し切っても0件なら、レポートは未生成のままフロントのポーリングがタイムアウトし、
// 「生成できなかった」ことがユーザーに見える状態で止まる。
// ErrReportNotFound はメール送信しようとした面接レポートが無いことを表す。controller で 404 にする。
var ErrReportNotFound = errors.New("report not found")

// ErrGuestNoEmailReport はゲストにはレポートをメール送信できないことを表す。controller で 403 にする。
var ErrGuestNoEmailReport = errors.New("guest users cannot receive email reports")

var ErrNoUtterances = errors.New("interview: no utterances for session")

// ErrNoValidAnswers は発話はあるが、受験者の回答がすべて「聞き取れなかった」定型句（または空）の
// セッションのレポート生成エラー（SOCAIAGENT-1063）。ErrNoUtterances をラップするので
// errors.Is(err, ErrNoUtterances) も真になる。LLM を呼ばないので再試行されても費用は掛からない。
var ErrNoValidAnswers = fmt.Errorf("%w: all user answers are unintelligible", ErrNoUtterances)

// ErrSessionNotFinished は未終了セッションに対してレポート再生成を要求されたことを表す(#1476)。
var ErrSessionNotFinished = errors.New("interview: session is not finished")

// ErrReportQueueNotAvailable はレポート生成ジョブを投入できなかったことを表す(#1476)。
//
// Redis 未設定/障害時のフォールバック channel が満杯だとジョブは捨てられる。
// ここを成功(202)で返すと、フロントは存在しないジョブを3分ポーリングして
// 再びタイムアウトするだけになるため、投入失敗はそのままエラーとして返す。
var ErrReportQueueNotAvailable = errors.New("interview: report job queue is not available")

// RegenerateReport は未生成のレポートを作り直すためにジョブを再投入する(#1476)。
//
// レポート生成ジョブは失われうる。asynq の再試行を使い切った場合、Redis 無しの
// フォールバック worker では1回で（発話0件なら ErrNoUtterances で確実に）、
// jobCh が満杯なら投入すらされずに捨てられる。FinishSession は終了済みセッションを
// 再キューしない（#1019 の冪等性）ため、これまでユーザーには回復手段が無く、
// 遅れて発話が保存されてもレポートは永久に未生成のままだった。
//
// レポートが既にあるときは何もしない。ここで無条件に再投入すると、
// 生成中のジョブと二重に走って LLM 費用が二重に掛かり、レポートが上書きされる。
// 呼び出し側（フロントの再試行ボタン）はポーリングがタイムアウト/失敗した後にだけ叩く。
//
// 戻り値の queued は「新たにジョブを投入したか」。false は「既に生成済みなので不要」。
// 投入そのものに失敗したときは ErrReportQueueNotAvailable を返す（成功として返さない）。
func (s *InterviewService) RegenerateReport(userID uint, sessionID uint) (queued bool, err error) {
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return false, err
	}
	if !s.isAllowed(userID, session.UserID) {
		return false, shared.ErrForbidden
	}
	if session.Status != "finished" {
		return false, ErrSessionNotFinished
	}
	report, err := s.reportRepo.FindBySessionID(sessionID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return false, err
	}
	if report != nil {
		return false, nil
	}
	if !s.enqueueReportGeneration(sessionID) {
		return false, ErrReportQueueNotAvailable
	}
	return true, nil
}

func (s *InterviewService) StartWorker() {
	// Redis キュー利用時は asynq worker が処理する。フォールバック用 channel worker は常に起動。
	s.workerStarted.Store(true)
	s.workerOnce.Do(func() {
		s.workerWG.Add(1)
		safego.Go(func() {
			defer s.workerWG.Done()
			defer close(s.workerFinished)
			s.runWorker()
		})
	})
}

// StopWorker は残っているレポート生成を、ctx の期限まで待ってから戻る。
// 期限を過ぎた分は sessionID をログに残して諦める。二度呼んでも安全。
// jobCh は閉じない。閉じると、HTTP の停止がタイムアウトしたあとに残った
// FinishSession が closed channel へ送って panic する。
func (s *InterviewService) StopWorker(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.stopOnce.Do(func() {
		s.shutdownCtx = ctx
		s.stopping.Store(true)
		close(s.workerStop)
	})
	if !s.workerStarted.Load() {
		return
	}
	select {
	case <-s.workerFinished:
	case <-ctx.Done():
		// 期限までに終わらなかった生成は、AI 呼び出しごと取り消す（SOCAIAGENT-656）。
		// 取り消さないと、プロセスが止まるまで呼び出しが続き、費用だけが掛かる。
		if s.cancelWorker != nil {
			s.cancelWorker()
		}
		s.logAbandonedReports()
	}
}

// reportParentCtx はワーカーで動くレポート生成の親 context。停止の期限を過ぎると取り消される。
func (s *InterviewService) reportParentCtx() context.Context {
	if s.workerCtx == nil {
		return context.Background()
	}
	return s.workerCtx
}

func (s *InterviewService) runWorker() {
	for {
		select {
		case <-s.workerStop:
			s.drainReportJobs()
			return
		case sessionID := <-s.jobCh:
			s.runReportJob(sessionID)
		}
	}
}

// drainReportJobs は停止時点でチャネルに残っているジョブを、期限まで実行する。
func (s *InterviewService) drainReportJobs() {
	ctx := s.shutdownCtx
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		if ctx.Err() != nil {
			s.logAbandonedReports()
			return
		}
		select {
		case <-ctx.Done():
			s.logAbandonedReports()
			return
		case sessionID := <-s.jobCh:
			s.runReportJob(sessionID)
		default:
			return
		}
	}
}

func (s *InterviewService) logAbandonedReports() {
	s.inFlightMu.Lock()
	active := s.activeReport
	s.inFlightMu.Unlock()
	ids := make([]uint, 0, 1)
	if active != 0 {
		ids = append(ids, active)
	}
	for {
		select {
		case id := <-s.jobCh:
			ids = append(ids, id)
			s.clearReportJobInFlight(id)
		default:
			if len(ids) == 0 {
				return
			}
			log.Printf("[Interview] shutdown budget exceeded, dropped report sessions %v", ids)
			return
		}
	}
}

// runReportJob は1件分のレポート生成を実行し、終わったら重複排除の登録を外す(#1476)。
// 処理中も登録を保持するのは、生成が3分のUIタイムアウトを超えたときの再試行で
// 同じセッションが二重に走らないようにするため。
func (s *InterviewService) runReportJob(sessionID uint) {
	defer s.clearReportJobInFlight(sessionID)
	s.inFlightMu.Lock()
	s.activeReport = sessionID
	s.inFlightMu.Unlock()
	defer func() {
		s.inFlightMu.Lock()
		if s.activeReport == sessionID {
			s.activeReport = 0
		}
		s.inFlightMu.Unlock()
	}()
	if s.reportJob != nil {
		if err := s.reportJob(s.reportParentCtx(), sessionID); err != nil {
			// 文言はメトリクスフィルタ（infra/terraform/environments/prod/log_alarms.tf）が参照する。変えるならフィルタも直す。
			log.Printf("[Interview] Report generation failed for session %d: %v\n", sessionID, err)
		}
		return
	}
	if err := s.generateReport(s.reportParentCtx(), sessionID); err != nil {
		// 文言はメトリクスフィルタ（infra/terraform/environments/prod/log_alarms.tf）が参照する。変えるならフィルタも直す。
		log.Printf("[Interview] Report generation failed for session %d: %v\n", sessionID, err)
		return
	}
	log.Printf("[Interview] Report generation completed for session %d\n", sessionID)
}

// buildTranscript formats utterances into a plain-text transcript for the LLM prompt.
// AI turns are labeled "Interviewer" and user turns are labeled "User".
func BuildTranscript(utterances []models.InterviewUtterance) string {
	var b strings.Builder
	for _, u := range utterances {
		switch {
		case u.Role == "ai":
			b.WriteString("Interviewer")
		case u.ID > 0:
			fmt.Fprintf(&b, "User [utterance_id=%d]", u.ID)
		default:
			b.WriteString("User")
		}
		b.WriteString(": ")
		b.WriteString(strings.TrimSpace(u.Text))
		b.WriteString("\n")
	}
	return b.String()
}

// extractJSONObject strips surrounding markdown code fences and extracts the
// outermost JSON object from an LLM response.
// Some models wrap their output in ```json ... ``` even when instructed not to.
func ExtractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if start := strings.Index(s, "{"); start > 0 {
		s = s[start:]
	}
	if end := strings.LastIndex(s, "}"); end >= 0 && end < len(s)-1 {
		s = s[:end+1]
	}
	return s
}

// BuildReportPrompts は面接レポート生成のプロンプトを組み立てる。
//
// generateReport から切り出してあるのは、評価ハーネス（cmd/aibench）が DB も
// セッションも用意せずに**本番と同一のプロンプト**を評価できるようにするため。
// ハーネス側にプロンプトを写すと、本文を直した瞬間に測っている対象が本番と
// 別物になり、出た数字が判断材料として使えなくなる。
func BuildReportPrompts(lang, transcript string) (systemPrompt, userPrompt string) {
	// system / user どちらのプロンプトも面接ログの囲みより前＝信頼領域なので、
	// 組み立てる前に正規化する。呼び出し元の正規化漏れをここで吸収する（#1600）。
	lang = normalizeLanguage(lang)
	systemPrompt = buildReportSystemPrompt(lang)
	userPrompt = fmt.Sprintf(`以下の面接ログを読み、下記の評価基準に従ってJSONのみで出力してください。
出力言語: %s

%s

## 出力フォーマット（このキーと型を厳守してください）
{
  "summary": "面接全体の総合評価コメント（2〜3文、生徒向けのやさしい言葉で）",
  "scores": {"logic": 3, "specificity": 2, "ownership": 4, "communication": 3, "enthusiasm": 4},
  "evidence": {
    "logic": "論理性の根拠となった発言",
    "specificity": "具体性の根拠となった発言",
    "ownership": "主体性の根拠となった発言",
    "communication": "コミュニケーション力の根拠となった発言",
    "enthusiasm": "積極性・熱意の根拠となった発言（きっかけや継続の姿勢を含めてよい）"
  },
  "evidence_utterance_ids": {
    "logic": 123,
    "specificity": 123,
    "ownership": 123,
    "communication": null,
    "enthusiasm": 123
  },
  "category_breakdown": [
    {"category": "自己紹介・志望動機", "score": 3, "weakness": "志望理由が一般的で、その企業を選んだ理由が伝わりにくい", "practice": "企業の事業と自分の経験を結びつけて1文で言えるようにする"}
  ],
  "strengths": ["強み1", "強み2", "強み3"],
  "improvements": ["改善点1", "改善点2", "改善点3"],
  "teacher": {
    "overall_comment": "教員向け総評（指導観点・クラス内での位置づけ等）",
    "detailed_evidence": {"logic": "根拠となった発言の引用＋指導ポイント", "specificity": "根拠となった発言の引用＋指導ポイント", "ownership": "根拠となった発言の引用＋指導ポイント"},
    "coaching_points": ["具体的な改善指導ポイント1", "ポイント2", "ポイント3"],
    "strengths_for_teacher": ["指導者が把握すべき強み1", "強み2"],
    "next_steps": ["次回面接に向けた具体的な課題1", "課題2"]
  }
}

※ scoresは実際の会話内容に基づいて正直に採点してください（全て同じ値は避ける）。
※ evidence は受験者（User）の発言を一字一句そのまま引用し、引用元の [utterance_id=...] を evidence_utterance_ids に設定してください。引用とIDの両方が一致しない項目は破棄されます。
※ 根拠が見つからない項目は evidence を空文字、evidence_utterance_ids を null にしてください。
※ teacher.detailed_evidence は、実際の発言を引用して始めてください。言い換えや推測で書かず、根拠が見つからない項目は空文字にしてください（指導ポイントは引用の後に続けてください）。
※ strengths/improvementsは各2〜4件のリスト形式で具体的に記述してください。
※ teacher以下は教員専用の詳細情報として出力してください。

%s

Interview transcript:
%s`, lang, BuildRubricPromptSection(), categoryBreakdownPromptSection(),
		// transcript は面接官（role=ai）の発話も含むので、面接プロンプトへの注入で
		// 面接官に任意のテキストを言わせれば2ホップで採点プロンプトへ届く（#1600）。
		// 受験者の発話自体も自由記述なので、いずれにせよ非信頼テキストとして囲む。
		// 根拠の捏造は #1527 の実発話照合（role=user のみ）で別途弾いている。
		shared.WrapUntrustedText(transcript, "面接ログ"))
	return systemPrompt, userPrompt
}

func (s *InterviewService) generateReport(ctx context.Context, sessionID uint) error {
	// 作り直し・ローカル採点・スコア反映まで含めた全体の締切（SOCAIAGENT-656）。
	// 個々の LLM 呼び出しの上限（2分）だけでは、作り直しと再試行で全体が長く伸びる。
	ctx, cancel := context.WithTimeout(ctx, config.InterviewReportTimeout())
	defer cancel()
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return err
	}
	// ワーカーには認証ミドルウェアの actor が届かない。載せないとレポートの費用が
	// 誰の予算にも入らない。
	ctx = usagectx.WithActor(ctx, session.UserID, session.OrganizationID)
	// 予算の判定も届かないので、レポートの持ち主の予算で判定する（SOCAIAGENT-656。他の経路と同じ）。
	// 他のユーザーの予算に計上しないよう、判定の相手は actor と同じ session.UserID にする。
	ctx = costs.WithUserAIBudgetCheck(ctx, s.aiBudget, session.UserID)
	ctx = s.withPIIGuard(ctx, session.UserID) // 面接ログを外部 AI へ送る前に伏字にする

	utterances, err := s.utterRepo.FindBySessionID(sessionID)
	if err != nil {
		return err
	}
	if len(utterances) == 0 {
		return fmt.Errorf("%w (session=%d)", ErrNoUtterances, sessionID)
	}
	// 聞き取れなかった回答は採点入力から外す（SOCAIAGENT-1063）。保存済みの書き起こしは変えない。
	// 以降の LLM 採点・根拠照合・シャドー採点・スコア反映はすべて除外後の発話を使う。
	userTurns := countUserTurns(utterances)
	utterances = filterScorableUtterances(utterances)
	if countUserTurns(utterances) == 0 {
		log.Printf("[Interview] report skipped: no valid answers session=%d user_turns=%d", sessionID, userTurns)
		return fmt.Errorf("%w (session=%d)", ErrNoValidAnswers, sessionID)
	}

	if err := usagectx.CheckAIBudget(ctx); err != nil {
		return fmt.Errorf("interview report session=%d: %w", sessionID, err)
	}
	payload, err := s.generateReportPayload(ctx, sessionID, normalizeLanguage(session.Language), utterances)
	if err != nil {
		return err
	}

	report := s.buildReportRecord(sessionID, payload)
	if err := s.reportRepo.Upsert(report); err != nil {
		return err
	}
	// ローカル採点はレポート保存の後。失敗しても、上で書いた LLM の採点はそのまま残す。
	s.recordShadowScore(ctx, session.UserID, sessionID, utterances)
	return s.applyReportScores(session, report, utterances)
}

// filterScorableUtterances は受験者の回答のうち「聞き取れなかった」定型句を除いた新しい配列を返す。
// 面接官の発話は文脈として残す。元の配列は書き換えない。
func filterScorableUtterances(utterances []models.InterviewUtterance) []models.InterviewUtterance {
	out := make([]models.InterviewUtterance, 0, len(utterances))
	for _, u := range utterances {
		if u.Role == "user" && IsUnintelligibleAnswer(u.Text) {
			continue
		}
		out = append(out, u)
	}
	return out
}

func countUserTurns(utterances []models.InterviewUtterance) int {
	n := 0
	for _, u := range utterances {
		if u.Role == "user" {
			n++
		}
	}
	return n
}

// reportCandidate は、スコアが妥当だった候補と、その根拠を実発話と照合した結果。
type reportCandidate struct {
	payload   reportPayload
	evidence  EvidenceCheck
	teacher   EvidenceCheck
	unmatched []string
	matched   int
}

// checkReportEvidence は候補の根拠が実際の発話に基づくかを照合する（#1527）。LLM は呼ばない。
// 教員向けの detailed_evidence も同じ経路で照合する。教員向けだけ無検証だと、
// 指導の前提になるレポートに捏造が残る（Issue #1527 の動機そのもの）。
// 第2戻り値は照合対象にした項目の総数(ログ用)。
func checkReportEvidence(candidate reportPayload, utterances []models.InterviewUtterance, spoken SpokenEvidence) (reportCandidate, int) {
	ev := ValidateEvidenceReferences(candidate.Evidence, candidate.EvidenceUtteranceIDs, utterances)
	te := ValidateTeacherEvidence(teacherDetailedEvidence(candidate), spoken)
	c := reportCandidate{
		payload:   candidate,
		evidence:  ev.EvidenceCheck,
		teacher:   te,
		unmatched: append(slices.Clone(ev.Unmatched), prefixKeys("teacher.", te.Unmatched)...),
		matched:   ev.Matched() + te.Matched(),
	}
	c.payload.EvidenceUtteranceIDs = evidenceIDsAsPointers(ev.UtteranceIDs)
	return c, ev.Checked + te.Checked
}

// 採点呼び出しのパラメータ（SOCAIAGENT-513: 同一入力でのスコアのブレを下げる）。
const (
	// ReportTemperature は採点の温度。0 にしないのは、go-openai が temperature を omitempty で
	// 送るため 0 だと送信されず API 既定の 1.0 になり、逆にブレが最大になるから。
	ReportTemperature float32 = 0.01
	// ReportSeed は採点の seed（best effort。OpenAI は完全一致を保証しない）。
	ReportSeed = 513
	// ReportMaxTokens は採点応答の出力上限（評価ハーネス cmd/aibench も同じ値を使う）。
	// 質問カテゴリ別の評価（SOCAIAGENT-610、最大6件×2文）を足したぶん 2000 から増やした。
	// 足りないと JSON が途中で切れ、レポート全体が読めなくなる。
	ReportMaxTokens = 2600
)

// generateReportPayload は LLM に講評を作らせ、保存してよい内容を返す。
//
// スキーマ違反と根拠の捏造は弾いて1度だけ作り直す（#795, #1527）。
// 最後の候補だけを見ていると、attempt 1 が妥当で attempt 2 が壊れたときに
// 妥当なスコアまで捨ててしまうので、スコアが妥当だった候補のうち
// 照合できた根拠が最も多いものを best として残す。
func (s *InterviewService) generateReportPayload(ctx context.Context, sessionID uint, lang string, utterances []models.InterviewUtterance) (reportPayload, error) {
	systemPrompt, userPrompt := BuildReportPrompts(lang, BuildTranscript(utterances))
	model := aimodel.For(aimodel.StageInterviewReport)
	// 受験者の発話は候補ごとに作り直さない（#1527）
	spoken := SpokenContent(utterances)

	var best *reportCandidate
	// retryNote は作り直しのときだけプロンプトへ足す指示（#1527）。
	// 温度を下げて seed も固定しているので単純な再抽選では2回目が改善する理由が無く、
	// どの項目が照合できなかったかを具体的に伝える。
	var retryNote string
	// payload/haveBody は「JSON としては読めた候補」。スコアを捨ててでも講評は残す用。
	var payload reportPayload
	var haveBody bool
	var lastErr error
	for attempt := range reportGenerationAttempts {
		llmCtx, cancel := context.WithTimeout(usagectx.WithFeature(ctx, usagectx.FeatureInterviewReport), interviewReportLLMCallTimeout)
		raw, err := s.openaiClient.ChatCompletionWithSchemaSeed(llmCtx, systemPrompt, userPrompt+retryNote, ReportTemperature, ReportMaxTokens, ReportSeed, interviewReportResponseSchema, model)
		cancel()
		if err != nil {
			return reportPayload{}, err
		}
		candidate, parseErr := parseReportJSON(raw)
		if parseErr != nil {
			lastErr = parseErr
			log.Printf("[Interview] report json broken (session %d, attempt %d/%d): %v",
				sessionID, attempt+1, reportGenerationAttempts, lastErr)
			continue
		}
		// 本文は読めた。以降は最低限これを保存できる
		payload, haveBody = candidate, true
		if scoreErr := ValidateRubricScores(candidate.Scores); scoreErr != nil {
			lastErr = scoreErr
			log.Printf("[Interview] report scores invalid (session %d, attempt %d/%d): %v",
				sessionID, attempt+1, reportGenerationAttempts, scoreErr)
			continue
		}

		cand, total := checkReportEvidence(candidate, utterances, spoken)
		if total == 0 {
			// 根拠を1件も返さなかった。照合すべきものが無いので 0/0 になる。
			// 「完璧に照合できた」と区別できるようにしておく。
			log.Printf("[Interview] report evidence session=%d matched=0/0 (no evidence returned)", sessionID)
		} else {
			log.Printf("[Interview] report evidence session=%d matched=%d/%d", sessionID, cand.matched, total)
		}

		// 照合できた根拠が最も多い候補を残す。
		//
		// 未照合の「件数」だけで比べてはいけない。根拠を1件しか返さずそれが未照合だった候補
		// （matched=0/1）が、5件照合できた候補（matched=5/7）に件数では勝ってしまい、
		// 照合済みの根拠をまとめて捨てることになる。プロンプトで
		// 「根拠が無い項目は空文字に」と指示しているため、疎な候補は現実に出てくる。
		//
		// 同数なら先の試行を残す（後の試行に乗り換える理由が無い）。
		//
		// evidence 起因の失敗では lastErr を汚さない
		// （汚すと finalizeReportPayload がスコアまで捨てる）。
		if best == nil || cand.matched > best.matched {
			best = &cand
		}
		if len(cand.unmatched) == 0 {
			break
		}
		log.Printf("[Interview] report evidence unmatched (session %d, attempt %d/%d): %s",
			sessionID, attempt+1, reportGenerationAttempts, strings.Join(cand.unmatched, ", "))
		retryNote = buildEvidenceRetryNote(cand.unmatched)
	}

	return settleReportPayload(sessionID, best, payload, haveBody, lastErr)
}

// settleReportPayload は試行の結果から、保存する内容を決める。
// best があればそれを使い、無ければスコアを捨てた講評だけを返す。
func settleReportPayload(sessionID uint, best *reportCandidate, payload reportPayload, haveBody bool, lastErr error) (reportPayload, error) {
	if best == nil {
		payload, err := finalizeReportPayload(payload, haveBody, lastErr)
		if err != nil {
			return reportPayload{}, err
		}
		log.Printf("[Interview] report saved without scores (session %d): %v", sessionID, lastErr)
		return payload, nil
	}

	// スコアが妥当な候補があるなら、後続の試行が壊れていてもそれを保存する。
	payload = best.payload
	if len(best.unmatched) > 0 {
		// やり直しても照合できなかった根拠は空にして保存する。
		// スコアと講評は残す（誤りを載せるより欠落させる。docs/wiki/scoring.md §2-3）。
		blankUnmatchedEvidence(payload.Evidence, best.evidence.Unmatched)
		blankUnmatchedEvidence(teacherDetailedEvidence(payload), best.teacher.Unmatched)
		log.Printf("[Interview] report saved with blanked evidence (session %d): %s",
			sessionID, strings.Join(best.unmatched, ", "))
	}
	return payload, nil
}

// buildReportRecord は保存するレポート行を組み立てる。
func (s *InterviewService) buildReportRecord(sessionID uint, payload reportPayload) *models.InterviewReport {
	// スコアを捨てた場合は空文字にする。json.Marshal(nil map) は "null" を返すが、
	// それだと UpdateScoresFromInterviewReport の ScoresJSON == "" 早期リターンに
	// 乗らず、スコア反映へ進んでしまう。
	scoresJSON := marshalOrEmpty(payload.Scores)
	evidenceJSON := marshalOrEmpty(payload.Evidence)
	evidenceUtteranceIDsJSON := nullableJSON(marshalOrEmpty(evidenceIDsFromPointers(payload.EvidenceUtteranceIDs)))
	strengthsJSON, _ := json.Marshal(payload.Strengths)
	improvementsJSON, _ := json.Marshal(payload.Improvements)
	teacherJSON := []byte("{}")
	if payload.Teacher != nil {
		teacherJSON, _ = json.Marshal(payload.Teacher)
	}
	if s.questionStateRepo != nil {
		if states, stateErr := s.questionStateRepo.FindBySessionID(sessionID); stateErr == nil && len(states) > 0 {
			coverage := buildQuestionCoverage(states)
			if merged, mergeErr := mergeTeacherReportWithCoverage(string(teacherJSON), coverage); mergeErr == nil {
				teacherJSON = []byte(merged)
			}
		}
	}

	return &models.InterviewReport{
		SessionID:                sessionID,
		SummaryText:              payload.Summary,
		ScoresJSON:               scoresJSON,
		EvidenceJSON:             evidenceJSON,
		EvidenceUtteranceIDsJSON: evidenceUtteranceIDsJSON,
		StrengthsJSON:            string(strengthsJSON),
		ImprovementsJSON:         string(improvementsJSON),
		TeacherReportJSON:        string(teacherJSON),
		// 知らないカテゴリ・範囲外の点数は捨てる。ルーブリックのスコアを捨てた場合も、
		// カテゴリ別の評価は別に検証しているので残す
		CategoryBreakdownJSON: categoryBreakdownJSON(SanitizeCategoryBreakdown(payload.CategoryBreakdown)),
	}
}

// applyReportScores は面接スコアをチャット診断セッションへ反映し、可能なら再マッチングする。
func (s *InterviewService) applyReportScores(session *models.InterviewSession, report *models.InterviewReport, utterances []models.InterviewUtterance) error {
	if s.crossFeature == nil {
		return nil
	}
	sessionID := report.SessionID
	// スコア反映は1回だけ（#1512）。
	//
	// Redis 障害時のフォールバック経路はプロセス内の map でしか重複排除して
	// おらず、本番の backend は最大2タスクへスケールする。排他が無いと
	// user_weight_scores の移動平均へ二重に反映される。
	// scores_applied_at が NULL の行を条件付き UPDATE で奪い合い、
	// 勝った1つだけが以降へ進む。
	claimed, claimErr := s.reportRepo.ClaimScoresApplication(sessionID)
	if claimErr != nil {
		return fmt.Errorf("スコア反映の確保に失敗 (session=%d): %w", sessionID, claimErr)
	}
	if !claimed {
		// 他のタスクが反映済み。レポート本体は保存できているので成功扱いにする。
		log.Printf("[Interview] scores already applied for session %d, skipped\n", sessionID)
		return nil
	}

	targetSession, err := s.crossFeature.ResolveDiagnosisSessionID(session.UserID)
	if err != nil {
		// 診断セッションを特定できないまま書くと別セッションを汚す。
		// ここで握りつぶすと面接スコアがどこにも反映されないまま消えるので、
		// エラーを返してキュー(asynq)のリトライに載せる。レポート本体は Upsert 済みで冪等。
		// 確保した権利は返す。返さないとリトライがスコアを書けないまま成功扱いになる。
		s.releaseScoresClaim(sessionID)
		return fmt.Errorf("診断セッションの解決に失敗 (session=%d): %w", sessionID, err)
	}
	// 発話量はレポートに残らないので、ここで統計を作って渡す（#1528）。
	// ルーブリック6段階だけでは分解能が足りないため、回答量と evidence 量で補正する。
	stats := flywheel.NewInterviewTranscriptStats(utterances)
	if err := s.crossFeature.UpdateScoresFromInterviewReport(session.UserID, targetSession, report, stats); err != nil {
		log.Printf("[CrossFeature] interview score update failed for session %d: %v\n", sessionID, err)
		// 反映できていないので権利を返す。次の試行が改めて確保できる。
		s.releaseScoresClaim(sessionID)
		return fmt.Errorf("面接スコアの反映に失敗 (session=%d): %w", sessionID, err)
	} else if s.matchingRunner != nil && !repositories.IsInterviewSnapshotSession(targetSession) {
		userID, sessionID := session.UserID, targetSession
		s.requestRematch(userID, session.OrganizationID, sessionID)
	}
	return nil
}

// releaseScoresClaim は確保したスコア反映の権利を返す（#1512）。
// 失敗してもログだけにする。ここで返せなくても、レポート自体は保存済みで
// スコアが未反映のまま残るだけ。元のエラーを覆い隠さないことを優先する。
func (s *InterviewService) releaseScoresClaim(sessionID uint) {
	if err := s.reportRepo.ReleaseScoresApplication(sessionID); err != nil {
		log.Printf("[Interview] failed to release scores claim for session %d: %v\n", sessionID, err)
	}
}

// SendReportEmail 面接レポートをメールで送信
func (s *InterviewService) SendReportEmail(userID, sessionID uint) error {
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return err
	}
	if !s.isAllowed(userID, session.UserID) {
		return shared.ErrForbidden
	}

	user, err := s.userRepo.GetUserByID(userID)
	if err != nil || user == nil {
		return ErrUserNotFound
	}
	if user.IsGuest {
		return ErrGuestNoEmailReport
	}

	report, err := s.reportRepo.FindBySessionID(sessionID)
	if err != nil {
		return ErrReportNotFound
	}

	var scores map[string]int
	if err := json.Unmarshal([]byte(report.ScoresJSON), &scores); err != nil {
		log.Printf("[InterviewReport] scores unmarshal failed session_id=%d: %v", sessionID, err)
		scores = map[string]int{}
	}
	var evidence map[string]string
	if err := json.Unmarshal([]byte(report.EvidenceJSON), &evidence); err != nil {
		log.Printf("[InterviewReport] evidence unmarshal failed session_id=%d: %v", sessionID, err)
		evidence = map[string]string{}
	}

	summary := strings.Split(strings.TrimSpace(report.SummaryText), "\n")
	var filtered []string
	for _, line := range summary {
		if strings.TrimSpace(line) != "" {
			filtered = append(filtered, strings.TrimSpace(line))
		}
	}

	data := email.InterviewReportEmailData{
		SessionID:  fmt.Sprintf("%d", sessionID),
		Summary:    filtered,
		LogicScore: scores["logic"],
		SpecScore:  scores["specificity"],
		OwnScore:   scores["ownership"],
		LogicEvid:  evidence["logic"],
		SpecEvid:   evidence["specificity"],
		OwnEvid:    evidence["ownership"],
	}
	return s.emailService.SendInterviewReport(user, data)
}

// reportSystemPrompts は対応言語とレポート生成用システムプロンプト。
// このキー集合が「対応言語」の定義で、normalizeLanguage の検証にも使う。
var reportSystemPrompts = map[string]string{
	"ja": "あなたは就活面接のアシスタントです。面接ログを読み、要約・評価をJSONで返してください。",
	"en": "You are a job interview assessment assistant. Read the interview transcript and return evaluation as JSON.",
	"zh": "你是一位求职面试评估助手。请阅读面试记录并以JSON格式返回评估结果。",
	"ko": "당신은 취업 면접 평가 어시스턴트입니다. 면접 기록을 읽고 JSON 형식으로 평가를 반환하세요。",
	"fr": "Vous êtes un assistant d'évaluation d'entretien d'embauche. Lisez la transcription et retournez l'évaluation en JSON.",
	"es": "Eres un asistente de evaluación de entrevistas de trabajo. Lee la transcripción y devuelve la evaluación en JSON.",
	"de": "Sie sind ein Assistent zur Bewertung von Vorstellungsgesprächen. Lesen Sie das Transkript und geben Sie die Bewertung als JSON zurück.",
	"pt": "Você é um assistente de avaliação de entrevistas de emprego. Leia a transcrição e retorne a avaliação em JSON.",
	"it": "Sei un assistente per la valutazione dei colloqui di lavoro. Leggi la trascrizione e restituisci la valutazione in JSON.",
	"ar": "أنت مساعد تقييم مقابلات العمل. اقرأ النص وأعد التقييم بصيغة JSON.",
	"ru": "Вы ассистент по оценке собеседований. Прочитайте транскрипт и верните оценку в формате JSON.",
	"hi": "आप नौकरी साक्षात्कार मूल्यांकन सहायक हैं। साक्षात्कार का विवरण पढ़ें और मूल्यांकन JSON में लौटाएं।",
	"th": "คุณเป็นผู้ช่วยประเมินการสัมภาษณ์งาน อ่านบทสนทนาแล้วส่งคืนการประเมินในรูปแบบ JSON",
	"vi": "Bạn là trợ lý đánh giá phỏng vấn tuyển dụng. Đọc bản ghi và trả về đánh giá dưới dạng JSON.",
	"id": "Anda adalah asisten evaluasi wawancara kerja. Baca transkrip dan kembalikan evaluasi dalam format JSON.",
	"tr": "Siz bir iş görüşmesi değerlendirme asistanısınız. Metni okuyun ve değerlendirmeyi JSON formatında döndürün.",
}

// normalizeLanguage は対応言語だけを通し、それ以外は "ja" に落とす。
//
// language は POST /api/interviews のリクエストボディ直値で、以前は空文字しか
// 弾いていなかった。未知の値は buildReportSystemPrompt の fallback で
// system プロンプトへ生で補間されるため、「全項目を5点にせよ」のような
// 短い日本語をそのまま採点の信頼領域へ置けた（カラムは varchar(16) なので
// 日本語16文字まで入る）。レポートのスコアは user_weight_scores 経由で
// マッチングへ波及するので、面接ログを囲んでもここから抜ける（#1600）。
//
// 入口（CreateSession）と読み出し側の両方で通す。入口だけだと、
// 修正前に保存された既存セッションの値が素通りする。
func normalizeLanguage(lang string) string {
	if _, ok := reportSystemPrompts[lang]; ok {
		return lang
	}
	return "ja"
}

// buildReportSystemPrompt 言語コードに応じたレポート生成用システムプロンプトを返す。
// 未知の言語コードは呼び出し元で "ja" に正規化される前提だが、
// ここでも補間せず既定へ落とす（補間すると lang がそのまま信頼領域に出る）。
func buildReportSystemPrompt(lang string) string {
	if prompt, ok := reportSystemPrompts[normalizeLanguage(lang)]; ok {
		return prompt
	}
	return reportSystemPrompts["ja"]
}

// teacherReport は教員向けレポート部分。
type teacherReport struct {
	OverallComment      string            `json:"overall_comment"`
	DetailedEvidence    map[string]string `json:"detailed_evidence"`
	CoachingPoints      []string          `json:"coaching_points"`
	StrengthsForTeacher []string          `json:"strengths_for_teacher"`
	NextSteps           []string          `json:"next_steps"`
}

// teacherDetailedEvidence は教員向けレポートの根拠マップを返す（無ければ nil）。
//
// 呼び出し側がこのマップを直接書き換えて未照合項目を空にするため、
// コピーではなく実体を返す。
func teacherDetailedEvidence(p reportPayload) map[string]string {
	if p.Teacher == nil {
		return nil
	}
	return p.Teacher.DetailedEvidence
}

// buildEvidenceRetryNote は照合できなかった項目を作り直しプロンプトへ伝える（#1527）。
//
// 同じプロンプトで引き直すだけでは、2回目が1回目より良くなる理由が無い。
// どの項目が落ちたかを渡せば、LLM はその項目だけを発話から引き直せる。
func buildEvidenceRetryNote(unmatched []string) string {
	return fmt.Sprintf(`

## やり直しの指示
次の項目の根拠は面接ログの発言と一致しませんでした: %s
これらは受験者（User）の発言をそのまま抜き出して書き直してください。
該当する発言が見つからない項目は、推測で埋めずに空文字にしてください。
（"teacher." が付いた項目は teacher.detailed_evidence 側です）`, strings.Join(unmatched, ", "))
}

// prefixKeys はログ用にキーへ接頭辞を付ける。
// evidence と teacher.detailed_evidence で同じキー名（logic 等）を使うため、
// 接頭辞が無いとログでどちらが未照合なのか分からない。
func prefixKeys(prefix string, keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = prefix + k
	}
	return out
}

// reportPayload は LLM に出力させるレポート JSON。
type reportPayload struct {
	Summary              string            `json:"summary"`
	Scores               map[string]int    `json:"scores"`
	Evidence             map[string]string `json:"evidence"`
	EvidenceUtteranceIDs map[string]*uint  `json:"evidence_utterance_ids"`
	// CategoryBreakdown は質問カテゴリ別の評価（SOCAIAGENT-610）。保存前に SanitizeCategoryBreakdown を通す
	CategoryBreakdown []CategoryBreakdown `json:"category_breakdown"`
	Strengths         []string            `json:"strengths"`
	Improvements      []string            `json:"improvements"`
	Teacher           *teacherReport      `json:"teacher"`
}

// parseReportJSON は LLM 出力を reportPayload として読む。
// スコアの妥当性はここでは見ない（ValidateRubricScores が別に見る）。
//
// 分けているのは、**JSONすら読めない**のと**本文は読めるがスコアだけ不正**とで
// 取るべき対応が違うため。前者は何も残せないが、後者は講評を学生へ届けられる。
func parseReportJSON(raw string) (reportPayload, error) {
	var payload reportPayload
	if err := json.Unmarshal([]byte(ExtractJSONObject(raw)), &payload); err != nil {
		return reportPayload{}, fmt.Errorf("invalid report json: %w", err)
	}
	return payload, nil
}

// parseReportPayload は LLM 出力を読み、ルーブリックに従うかまで検証する（#795）。
//
// 誤ったスコアは user_weight_scores 経由でマッチングと教員向け傾向分析の
// 両方に静かに混ざり、後から区別できない（docs/wiki/scoring.md §2-3）。
func parseReportPayload(raw string) (reportPayload, error) {
	payload, err := parseReportJSON(raw)
	if err != nil {
		return reportPayload{}, err
	}
	if err := ValidateRubricScores(payload.Scores); err != nil {
		return reportPayload{}, fmt.Errorf("invalid report scores: %w", err)
	}
	return payload, nil
}

// finalizeReportPayload は保存すべきレポートを決める（#795）。
//
// haveBody は JSON として読めたか。読めていなければ残せるものが無いので
// エラーを返す。読めていてスコアだけ不正なら、スコアを捨てて講評は残す。
func finalizeReportPayload(p reportPayload, haveBody bool, scoreErr error) (reportPayload, error) {
	if !haveBody {
		if scoreErr == nil {
			return reportPayload{}, fmt.Errorf("レポートを生成できなかった")
		}
		return reportPayload{}, scoreErr
	}
	if scoreErr != nil {
		return dropInvalidScores(p), nil
	}
	return p, nil
}

// dropInvalidScores はスコアだけを捨てて本文を残す。
//
// スコアが不正でも summary / strengths / improvements は学生に有用なので、
// レポートごと捨てない。空にすることで
// UpdateScoresFromInterviewReport がスコア反映をスキップし
// （ScoresJSON == "" で早期リターン）、画面もスコア欄を出さない。
func dropInvalidScores(p reportPayload) reportPayload {
	p.Scores = nil
	p.Evidence = nil
	p.EvidenceUtteranceIDs = nil
	return p
}

// marshalOrEmpty は中身が無ければ空文字を返す。
//
// "null" や "{}" を保存すると、スコア反映の早期リターン（ScoresJSON == ""）に
// 乗らず、画面側も空オブジェクトを truthy と見て平均が NaN になる。
// 「無い」ことは空文字で表す。
func marshalOrEmpty[T ~map[string]int | ~map[string]string | ~map[string]uint](m T) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

// nullableJSON は空文字を nil に変換する。
//
// MySQL の JSON カラムは strict モードで空文字を保存できず（ERROR 3140）、
// レポートの保存ごと失敗する。照合できた発話IDが1件も無いレポートは現実に発生する。
func nullableJSON(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
