package interview

import (
	"Backend/internal/aifailover"
	"Backend/internal/models"
	"Backend/internal/services/piimask"
	"Backend/internal/services/shared"
	"context"
	"log"
	"strings"
	"time"
)

// interviewFallbackReplyText はChat失敗時に返す面接官としての言い換え応答。
// 生のAPIエラーをユーザーに見せず、面接を自然に継続させるためのフォールバック(#910)。
// UnintelligibleAnswerText は音声が聞き取れなかったときに回答として保存する定型句。
// 履歴には表示するが、採点からは外す（SOCAIAGENT-1063、IsUnintelligibleAnswer）。
const UnintelligibleAnswerText = "（聞き取れませんでした）"

const interviewFallbackReplyText = "すみません、うまく聞き取れませんでした。もう一度お答えいただけますか？"

// 面接官の文脈に渡す履歴の上限（#1636）。
// 30分の面接でも往復は20前後なので、直近40件で文脈は足りる。
// 1件の長さは SaveUtterance の上限と揃える。
const (
	maxHistoryMessages = 40
	maxHistoryRunes    = maxUtteranceRunes
)

// historyFromUtterances は保存済みの発話を ChatInterview の履歴形式に変換する。
// 直近 maxHistoryMessages 件に絞り、1件は maxHistoryRunes で切り詰める。
func historyFromUtterances(utterances []models.InterviewUtterance) []map[string]string {
	if len(utterances) > maxHistoryMessages {
		utterances = utterances[len(utterances)-maxHistoryMessages:]
	}
	history := make([]map[string]string, 0, len(utterances)+1)
	for _, u := range utterances {
		role := "user"
		if u.Role == "ai" {
			role = "assistant"
		}
		text := []rune(u.Text)
		if len(text) > maxHistoryRunes {
			text = text[:maxHistoryRunes]
		}
		history = append(history, map[string]string{"role": role, "content": string(text)})
	}
	return history
}

// Turn はユーザー音声（またはテキスト回答）を受け取り、STT→Chat→TTSを実行してTurnResultを返します。
// answerText が空でなければ STT をスキップし、その文を回答として使う（#1831 全音声失敗時のテキスト継続）。
func (s *InterviewService) Turn(
	ctx context.Context,
	userID uint,
	sessionID uint,
	audioData []byte,
	answerText string,
	companyName, companyReading string,
	companyReadingResolved bool,
	position, companyInfo, companyType string,
	companyID uint,
	turnCount int,
	remainingSeconds int,
	questionIndex int,
	totalQuestions int,
	questionElapsedSeconds int,
	questionDurationSeconds int,
) (*TurnResult, error) {
	ctx, cancelBudget := s.withTurnBudget(ctx)
	defer cancelBudget()
	ctx = s.withPIIGuard(ctx, userID) // 学生の発話を外部 AI へ送る前に伏字にする
	session, err := s.loadTurnSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	// 上限は AI（STT/LLM/TTS）を呼ぶ前に判定する。このターンはユーザーと面接官の2件を保存する
	if limited, err := s.checkTurnStart(ctx, session, 2); limited != nil || err != nil {
		return limited, err
	}

	companyContextCh := s.prefetchCompanyContext(ctx, companyID, companyName, companyReading, companyReadingResolved, position, companyInfo)

	usedAnswerText := strings.TrimSpace(answerText) != ""
	userText, sttOutcome := s.resolveTurnAnswer(ctx, sessionID, turnCount, audioData, answerText, companyID, companyName, companyInfo)
	// テキスト回答経路では STT を呼ばない。音声経路で空・失敗のときだけ「聞き取れなかった」扱い。
	// 同じ文言を文字で送った本登録済みの回答は sttFailed にしない。
	sttFailed := !usedAnswerText && userText == UnintelligibleAnswerText

	// WEB検索・手入力で company_id=0 でも、企業名が DB 登録と一致すれば解決する (#567)
	companyContext := <-companyContextCh
	companyID = companyContext.id

	// 読み仮名: 共有DB優先。無い場合のみモデル知識（Searchではない）
	if companyName != "" && companyReading == "" {
		companyReading = companyContext.reading
	}

	// 企業情報: 共有キャッシュ優先（general/sier 問わず）。無ければクライアント文面をフォールバック
	companyInfo = companyContext.info
	companyReadingResolved = companyContext.readingResolved

	plan := s.planTurnQuestion(ctx, session, userID, companyID, position, companyName, userText, false, totalQuestions)
	history, turnKey := s.turnHistory(sessionID, userText)

	// Chat: 面接官として返答生成
	systemPrompt := s.interviewerSystemPrompt(ctx, session, plan.directive, userID, buildInterviewSystemPrompt(
		companyName,
		companyReading,
		position,
		companyInfoForDirective(companyInfo, plan.directive),
		companyType,
		plan.customQuestions,
		plan.skillScores,
		turnCount,
		remainingSeconds,
		questionIndex,
		plan.totalQuestions,
		questionElapsedSeconds,
		questionDurationSeconds,
		plan.directive,
	))
	// Chat失敗時も面接官としての言い換え応答にフォールバックし、ターンを中断させない（#910）
	aiText, llmOutcome, err := s.chatInterview(ctx, systemPrompt, history)
	questionSaved := true
	if err != nil {
		log.Printf("[Interview] chat error: %v", err)
		aiText = interviewFallbackReplyText
	} else {
		// 質問を求めるターンだけ、就職差別につながる質問が生成されたら1回だけ再生成し、
		// それでも含まれるなら定型質問にする（#2274）
		var regenOutcome aifailover.Outcome
		aiText, questionSaved = s.guardAIText(plan.directive, plan.queueDone, userText, aiText, func() (string, error) {
			text, outcome, regenErr := s.chatInterview(ctx, systemPrompt, history)
			regenOutcome = outcome
			return text, regenErr
		})
		// 再生成だけがローカルへ縮退したときも ai_fallback に返す
		llmOutcome.Local = llmOutcome.Local || regenOutcome.Local
	}
	aiText = piimask.StripTokens(aiText)
	followUpSaveFailed := err == nil && !s.saveFollowUpQuestionText(sessionID, plan.directive, aiText)

	// TTS: AI返答を音声化（企業名は読み仮名に置換して誤読を防ぐ。表示用のaiTextはそのまま保持）。
	audio, ttsOutcome := s.speakReply(ctx, session, aiText, companyName, companyReading)

	// 書き起こしはサーバーが保存する（#1969）。ユーザー → 面接官の順に並べる。
	// 応答を返す直前に保存し、クライアントが切断・タイムアウトした（context が終わった）ターンは
	// 保存しない。届かなかった質問を書き起こしと次の履歴に残すと、会話とレポートが利用者の
	// 体験とずれる。以前のクライアント保存（応答を受け取ったターンだけ保存）と同じ扱いにする。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	utteranceSaveFailed := false
	if err := s.saveTurnUtterances(sessionID, turnKey,
		turnUtterance{role: "user", text: userText},
		turnUtterance{role: "ai", text: aiText},
	); err != nil {
		log.Printf("[Interview] save turn utterances session=%d: %v", sessionID, err)
		utteranceSaveFailed = true
	}

	result := &TurnResult{
		UserText:               userText,
		AIText:                 aiText,
		Audio:                  audio,
		CompanyReading:         companyReading,
		CompanyReadingResolved: companyReadingResolved,
		ResolvedCompanyID:      companyID,
		CustomQuestionsEnabled: companyID > 0 && s.questionStateRepo != nil,
		AIFallback:             fallbackStages(sttOutcome, llmOutcome, ttsOutcome),
		STTFailed:              sttFailed,
		UtteranceSaveFailed:    utteranceSaveFailed || followUpSaveFailed || !questionSaved,
	}
	applyDirectiveToResult(result, plan.directive)
	return result, nil
}

// loadTurnSession はセッションを取得し、本人（または閲覧を許された利用者）か・終了済みでないかを確かめる。
func (s *InterviewService) loadTurnSession(userID, sessionID uint) (*models.InterviewSession, error) {
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return nil, err
	}
	if !s.isAllowed(userID, session.UserID) {
		return nil, shared.ErrForbidden
	}
	if session.Status == "finished" {
		return nil, shared.ErrSessionFinished
	}
	return session, nil
}

// companyContextResult は企業コンテキストの先読み結果。
type companyContextResult struct {
	id              uint
	reading         string
	readingResolved bool
	info            string
}

// prefetchCompanyContext は企業 ID・読み・企業情報の解決を STT と並行して始め、結果を1件だけ送るチャネルを返す。
func (s *InterviewService) prefetchCompanyContext(
	ctx context.Context,
	companyID uint,
	companyName, companyReading string,
	companyReadingResolved bool,
	position, companyInfo string,
) <-chan companyContextResult {
	companyContextCh := make(chan companyContextResult, 1)
	go func() {
		result := companyContextResult{
			id:              companyID,
			reading:         companyReading,
			readingResolved: companyReadingResolved || strings.TrimSpace(companyReading) != "",
			info:            companyInfo,
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[Interview] company context panic: %v", recovered)
			}
			companyContextCh <- result
		}()
		result.id = s.resolveCompanyID(companyID, companyName)
		if companyName != "" && result.reading == "" && !result.readingResolved {
			result.reading = s.resolveCompanyReading(ctx, result.id, companyName)
			result.readingResolved = true
		}
		result.info = s.resolveCompanyInfoForPosition(result.id, companyName, position, companyInfo)
	}()
	return companyContextCh
}

// resolveTurnAnswer はテキスト回答があればそれを使い、無ければ STT する（#1831）。
func (s *InterviewService) resolveTurnAnswer(
	ctx context.Context,
	sessionID uint,
	turnCount int,
	audioData []byte,
	answerText string,
	companyID uint,
	companyName, companyInfo string,
) (string, aifailover.Outcome) {
	if trimmed := strings.TrimSpace(answerText); trimmed != "" {
		runes := []rune(trimmed)
		if len(runes) > maxUtteranceRunes {
			trimmed = string(runes[:maxUtteranceRunes])
		}
		return trimmed, aifailover.Outcome{}
	}
	return s.transcribeTurnAudio(ctx, sessionID, turnCount, audioData, companyID, companyName, companyInfo)
}

// transcribeTurnAudio はユーザー音声をテキスト化する。失敗・空なら「聞き取れなかった」扱いの文を返す。
func (s *InterviewService) transcribeTurnAudio(
	ctx context.Context,
	sessionID uint,
	turnCount int,
	audioData []byte,
	companyID uint,
	companyName, companyInfo string,
) (string, aifailover.Outcome) {
	// STT: Whisper でユーザー音声をテキスト化。
	// 破損音声・無音・タイムアウト等でTranscribe自体が失敗しても、ターンを
	// 中断させず「聞き取れなかった」扱いで継続する（既存の空文字フォールバックに合流、#910）。
	//
	// モデルごとの品質・費用を後から突き合わせられるよう、
	// 音声サイズ・応答時間・成否を記録する（音声R&D Task 1）。
	// 発話本文・認識本文は記録しない。
	// 面接コンテキストの語を補助語として渡す（音声R&D Task 4）。
	// 実測では固有名詞が改善し、無関係な語での幻覚は起きなかった。
	// 特に「御社」は mini が補助語なしだと8回中0回しか正しく取れない。
	// 形式はバイト列から判定する。以前は "audio.webm" 固定だったが、
	// MediaRecorder が出せる形式はブラウザによって違う（Safari は MP4）。
	// API は拡張子で形式を判断するため、食い違うと復号に失敗するか
	// 誤って解釈され、認識精度が落ちる。
	audioFormat := DetectAudioFormat(audioData)
	// 補助語に使う企業名・読みは DB 解決済みの値だけ。クライアント直値は使わない
	// （BuildSTTHints のコメント参照、#1600）。
	hintName, hintReading := s.sttHintCompany(companyID, companyName)
	sttHints := BuildSTTHints(hintName, hintReading, companyInfo)
	sttStart := time.Now()
	userText, sttOutcome, err := s.transcribe(ctx, audioData, audioFormat.AudioFilename(), sttHints)
	obs := ObserveTranscribe(sessionID, turnCount, len(audioData), audioFormat.MIME, sttStart, userText, err)
	// 利用量は OpenAI のモデルで記録し、観測ログはローカルの結果を OpenAI のモデルの値として残さない（#1833）
	usageObs := obs
	if sttOutcome.Local {
		obs.Model = localSTTModel
	}

	// 問題が疑われる結果だけ高精度モデルへ再送する（音声R&D Task 5）。
	// 通常の発話は再送しない。再送率がそのまま追加費用になる。
	// ローカルへ縮退した（OpenAI が障害中の）ターンは、OpenAI の高精度モデルへの再送をしない。
	// 同じ障害で失敗するまで待つことになり、面接のターンが止まるため（#1833）。
	if reason := NeedsSTTFallback(userText, err != nil, obs.AudioSeconds); reason != FallbackNone && !FallbackIsRedundant() && !sttOutcome.Local {
		// 費用は「再送したか」で決まるので、採用可否ではなくここで記録する
		obs.FellBack = true
		// 再送は「取れれば良い」もの。既定の60秒を待つと、そのターンの応答が
		// STTだけで最悪120秒かかる。面接の体感を優先して短く打ち切る。
		retryCtx, cancelRetry := context.WithTimeout(ctx, sttFallbackTimeout)
		retried, retryErr := s.openaiClient.TranscribeWithModel( // ai-usage: feature set by recordSTTUsage（STT は記録層で記録しない。interview_stt で別に記録する）
			retryCtx, audioData, audioFormat.AudioFilename(), sttHints, FallbackModel,
		)
		cancelRetry()
		// 再送に失敗しても面接は止めない。元の結果のまま続ける
		applied := ShouldUseFallbackResult(retried, retryErr)
		if applied {
			userText, err = retried, nil
			obs.ResultChars = len([]rune(strings.TrimSpace(retried)))
			obs.Succeeded = true
		}
		log.Printf("[Interview] stt fallback session=%d turn=%d reason=%s applied=%t",
			sessionID, turnCount, reason, applied)
	}
	LogSTTObservation(obs)
	// 利用量として記録する（#1294）。STT のレスポンスにはトークンが入らないため、
	// 既に計測している音声秒数とレイテンシをそのまま渡す。
	// 再送が発生した場合は2回課金されるので、その分も記録する。
	// OpenAI を試したら、失敗していても課金されている可能性があるので記録する。
	// Breaker で OpenAI を飛ばしたターンだけ記録しない（#1833）。
	if sttOutcome.PrimaryTried {
		usageObs.FellBack = obs.FellBack
		recordSTTUsage(ctx, s.openaiClient, usageObs)
	}

	if err != nil {
		log.Printf("[Interview] transcribe error: %v", err)
		userText = ""
	}
	if strings.TrimSpace(userText) == "" {
		userText = UnintelligibleAnswerText
	}
	return userText, sttOutcome
}

// turnQuestionPlan は今回のターンで使う企業別カスタム質問・スキルスコア・質問キューの指示。
type turnQuestionPlan struct {
	customQuestions []models.InterviewCompanyQuestion
	skillScores     []models.SkillScore
	directive       *questionDirective
	// queueDone は質問キューを使い切った（このターンは終了挨拶）と分かっているか。
	// キューの読み出しに失敗した・キューが無いときは false（差別質問の検査を掛ける）
	queueDone bool
	// totalQuestions は質問キューの総数があればその値、無ければ呼び出し元の値
	totalQuestions int
}

// planTurnQuestion は企業別カスタム質問とスキルスコアを取得し、質問キューを進める。
// 質問キューの失敗はログに残して面接を続ける。
func (s *InterviewService) planTurnQuestion(
	ctx context.Context,
	session *models.InterviewSession,
	userID, companyID uint,
	position, companyName, userText string,
	isStart bool,
	totalQuestions int,
) turnQuestionPlan {
	// 企業別カスタム質問とGitHubスキルスコアを取得
	plan := turnQuestionPlan{
		customQuestions: s.fetchCustomQuestions(companyID, position),
		skillScores:     s.fetchSkillScores(userID),
		totalQuestions:  totalQuestions,
	}
	directive, err := s.advanceQuestionPlan(ctx, session, companyID, position, companyName, userText, isStart)
	if err != nil {
		log.Printf("[Interview] advanceQuestionPlan error: %v", err)
	}
	// nil, nil はキュー未設定か使い切りのどちらか。使い切りと言えるのはキューがあって読めたときだけ
	plan.queueDone = err == nil && directive == nil && s.questionStateRepo != nil
	if directive != nil && directive.TotalQuestions > 0 {
		plan.totalQuestions = directive.TotalQuestions
	}
	plan.directive = directive
	return plan
}

// turnHistory は保存済みの発話から面接官に渡す履歴を組み、今回の発話を末尾に足す。
// あわせて、今回のターンの発話 ID の元になるキーを返す。
func (s *InterviewService) turnHistory(sessionID uint, userText string) ([]map[string]string, string) {
	// 履歴はクライアントから受け取らず、保存済みの発話から組み直す（#1636）。
	// クライアントの history は件数・長さ・role のどれも信頼できない。
	// 取得に失敗しても面接は止めず、今回の発話だけで続ける。
	var utterances []models.InterviewUtterance
	utterancesLoaded := false
	if s.utterRepo != nil {
		var err error
		if utterances, err = s.utterRepo.FindBySessionID(sessionID); err != nil {
			log.Printf("[Interview] load utterances for history error: %v", err)
			utterances = nil
		} else {
			utterancesLoaded = true
		}
	}
	// 同じターンが応答の前にもう一度走っても、発話の ID が同じになるようにする（二重保存の防止）
	turnKey := turnUtteranceKey("turn", len(utterances), utterancesLoaded)
	history := historyFromUtterances(utterances)
	history = append(history, map[string]string{"role": "user", "content": userText})
	return history, turnKey
}

// interviewerSystemPrompt はプロフィール由来の文脈・履歴書と氏名の扱いの指示を前に、面接の段階の方針を後ろに足す。
func (s *InterviewService) interviewerSystemPrompt(ctx context.Context, session *models.InterviewSession, directive *questionDirective, userID uint, systemPrompt string) string {
	// 面接の段階（SOCAIAGENT-853）。指定なしなら何も足さない
	systemPrompt += interviewStageSection(InterviewStageFromContext(ctx))
	// 経歴型の面接（#2274）: 軸スロットの質問（とその深掘り）のときだけ、本人の履歴書を材料として渡す。
	// 軸なしの面接・標準トピック・カスタム質問のターンには入れない。
	// 参照を選べるのは本人だけ。担当校の管理者などが本人のセッションを動かしたときは使わない
	if axisKeyOf(directive) != "" && session != nil && userID == session.UserID {
		if resumeCtx := s.buildResumeContext(ctx, session); resumeCtx != "" {
			systemPrompt = resumeCtx + "\n" + systemPrompt
		}
	}
	if s.crossFeature != nil {
		if profileCtx := s.crossFeature.BuildInterviewContextFromUser(userID); profileCtx != "" {
			systemPrompt = profileCtx + "\n" + systemPrompt
		}
	}
	return studentNameInstruction + systemPrompt
}

// saveFollowUpQuestionText は深掘りの状態行の質問文を、面接官が実際に投げかけた文で上書きする。
// 上書きできなかったときだけ false を返す（上書きする対象が無ければ true）。
func (s *InterviewService) saveFollowUpQuestionText(sessionID uint, directive *questionDirective, aiText string) bool {
	// 深掘りの質問文は定型文で保存してある。実際に投げかけた文で上書きし、レポートと次の深掘りをずらさない。
	// 失敗したら書き起こしの保存失敗と同じく呼び出し元へ知らせる
	if directive == nil || directive.followUpState == nil || s.questionStateRepo == nil {
		return true
	}
	directive.followUpState.QuestionText = aiText
	if err := s.questionStateRepo.Update(directive.followUpState); err != nil {
		log.Printf("[Interview] update follow-up question text session=%d: %v", sessionID, err)
		return false
	}
	return true
}

// speakReply は面接官の返答を読み上げ音声にする。
// 企業名は読み仮名に置換して誤読を防ぐ（表示用のaiTextはそのまま保持）。
// TTS失敗時もターンは中断させず、音声なし（テキストのみ）で返す（#910）。
// TTS_PROVIDER=polly なら Polly を先に使い、失敗したら下の OpenAI の経路で読み上げる（SOCAIAGENT-999）。
func (s *InterviewService) speakReply(
	ctx context.Context,
	session *models.InterviewSession,
	aiText, companyName, companyReading string,
) ([]byte, aifailover.Outcome) {
	ttsText := applyCompanyReadingForTTS(aiText, companyName, companyReading)
	if s.polly != nil {
		audio, used, err := s.speakPolly(ctx, ttsText, session.InterviewerGender, session.Language)
		if used && err == nil {
			return audio, aifailover.Outcome{}
		}
		if err != nil {
			log.Printf("[Interview] polly tts error（OpenAI で読み上げます）: %v", err)
		}
	}
	voice := ttsVoiceForInterviewer(session.InterviewerGender, session.Language)
	ttsStart := time.Now()
	audio, ttsOutcome, err := s.speak(ctx, ttsText, voice)
	// 失敗しても課金されている可能性があるため、成否に関わらず記録する（#1294）。
	// Breaker で OpenAI を飛ばしてローカルで読み上げたときだけ記録しない（#1833）。
	if ttsOutcome.PrimaryTried {
		recordTTSUsage(ctx, s.openaiClient, ttsText, time.Since(ttsStart))
	}
	if err != nil {
		log.Printf("[Interview] tts error: %v", err)
		audio = nil
	}
	return audio, ttsOutcome
}

// companyInfoForDirective は軸スロットの質問・深掘りのとき、LLM 推定の「重視傾向」行を企業情報から除く（#2274）。
// 人物像は相対評価の推定値で、企業の事実として面接官へ渡さない。
func companyInfoForDirective(companyInfo string, directive *questionDirective) string {
	if axisKeyOf(directive) == "" {
		return companyInfo
	}
	return stripInferredTendency(companyInfo)
}

// applyDirectiveToResult は質問キューの指示（出所・カテゴリ・深掘りか・総数）を結果へ写す。
func applyDirectiveToResult(result *TurnResult, directive *questionDirective) {
	if directive == nil {
		return
	}
	result.QuestionSource = directive.Source
	result.QuestionCategory = directive.Category
	result.IsDeepening = directive.IsDeepening
	result.TotalQuestions = directive.TotalQuestions
}

// StartTurn は面接開始の最初のAI発話を生成します
func (s *InterviewService) StartTurn(
	ctx context.Context,
	userID uint,
	sessionID uint,
	companyName,
	companyReading,
	position,
	companyInfo,
	companyType string,
	companyID uint,
	questionIndex int,
	totalQuestions int,
	questionElapsedSeconds int,
	questionDurationSeconds int,
) (*TurnResult, error) {
	ctx, cancelBudget := s.withTurnBudget(ctx)
	defer cancelBudget()
	ctx = s.withPIIGuard(ctx, userID) // 学生の発話を外部 AI へ送る前に伏字にする
	session, err := s.loadTurnSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	// 上限は AI を呼ぶ前に判定する。冒頭は面接官の1件を保存する
	if limited, err := s.checkTurnStart(ctx, session, 1); limited != nil || err != nil {
		return limited, err
	}

	// 冒頭の質問の発話 ID を決める。同じ /start-turn が応答の前にもう一度走っても二重に保存しない
	startSaved, startLoaded := 0, false
	if s.utterRepo != nil {
		if existing, err := s.utterRepo.FindBySessionID(sessionID); err != nil {
			log.Printf("[Interview] load utterances for start-turn error: %v", err)
		} else {
			startSaved, startLoaded = len(existing), true
		}
	}
	turnKey := turnUtteranceKey("start", startSaved, startLoaded)

	// WEB検索・手入力で company_id=0 でも、企業名が DB 登録と一致すれば解決する (#567)
	companyID = s.resolveCompanyID(companyID, companyName)

	// 読み仮名: 共有DB優先。無い場合のみモデル知識（Searchではない）
	companyReadingResolved := strings.TrimSpace(companyReading) != ""
	if companyName != "" && companyReading == "" {
		companyReading = s.resolveCompanyReading(ctx, companyID, companyName)
		companyReadingResolved = true
	}

	// 企業情報: 共有キャッシュ優先（general/sier 問わず）。無ければクライアント文面をフォールバック
	companyInfo = s.resolveCompanyInfoForPosition(companyID, companyName, position, companyInfo)

	plan := s.planTurnQuestion(ctx, session, userID, companyID, position, companyName, "", true, totalQuestions)

	systemPromptStart := s.interviewerSystemPrompt(ctx, session, plan.directive, userID, buildInterviewSystemPrompt(
		companyName,
		companyReading,
		position,
		companyInfoForDirective(companyInfo, plan.directive),
		companyType,
		plan.customQuestions,
		plan.skillScores,
		0,
		0,
		questionIndex,
		plan.totalQuestions,
		questionElapsedSeconds,
		questionDurationSeconds,
		plan.directive,
	))
	// Chat失敗時も面接開始を中断させず、定型の冒頭挨拶にフォールバックする（#910）
	startHistory := []map[string]string{
		{"role": "user", "content": "面接を開始してください。最初の自己紹介・志望動機の質問からお願いします。"},
	}
	aiText, llmOutcome, err := s.chatInterview(ctx, systemPromptStart, startHistory)
	questionSaved := true
	if err != nil {
		log.Printf("[Interview] chat error: %v", err)
		aiText = "本日はよろしくお願いします。早速ですが、簡単に自己紹介をお願いできますか？"
	} else {
		var regenOutcome aifailover.Outcome
		aiText, questionSaved = s.guardAIText(plan.directive, plan.queueDone, "", aiText, func() (string, error) {
			text, outcome, regenErr := s.chatInterview(ctx, systemPromptStart, startHistory)
			regenOutcome = outcome
			return text, regenErr
		})
		llmOutcome.Local = llmOutcome.Local || regenOutcome.Local
	}
	aiText = piimask.StripTokens(aiText)

	// TTS: 企業名は読み仮名に置換して誤読を防ぐ（表示用のaiTextはそのまま保持）。
	audio, ttsOutcome := s.speakReply(ctx, session, aiText, companyName, companyReading)

	// 冒頭の質問もサーバーが書き起こしへ保存する（#1969）。届かなかった質問は保存しない。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	utteranceSaveFailed := false
	if err := s.saveTurnUtterances(sessionID, turnKey, turnUtterance{role: "ai", text: aiText}); err != nil {
		log.Printf("[Interview] save start-turn utterance session=%d: %v", sessionID, err)
		utteranceSaveFailed = true
	}

	result := &TurnResult{
		AIText:                 aiText,
		Audio:                  audio,
		CompanyReading:         companyReading,
		CompanyReadingResolved: companyReadingResolved,
		ResolvedCompanyID:      companyID,
		CustomQuestionsEnabled: companyID > 0 && s.questionStateRepo != nil,
		AIFallback:             fallbackStages(aifailover.Outcome{}, llmOutcome, ttsOutcome),
		UtteranceSaveFailed:    utteranceSaveFailed || !questionSaved,
	}
	applyDirectiveToResult(result, plan.directive)
	return result, nil
}

// applyCompanyReadingForTTS はTTS読み上げ用に、AI発話中の企業名（漢字等の表記）を
// 読み仮名に置換する。Chatモデルが読み仮名を無視して漢字表記のまま出力しても、
// TTSには常に正しい読みが渡るようにするための対策（表示用テキストは変更しない）。
func applyCompanyReadingForTTS(text, companyName, companyReading string) string {
	companyName = strings.TrimSpace(companyName)
	companyReading = strings.TrimSpace(companyReading)
	if companyName == "" || companyReading == "" || companyName == companyReading {
		return text
	}
	return strings.ReplaceAll(text, companyName, companyReading)
}
