package diagnosis

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/repositories"
	"Backend/internal/services/chat"
	"Backend/internal/services/costs"
	"Backend/internal/services/piimask"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const diagnosisQualityLLMTimeout = 60 * time.Second

// diagnosisQualityPromptVersion は品質評価プロンプトの版。本文を変えたら上げる（使用量ログの prompt_version に残る）。
// v2: 会話抜粋を WrapUntrustedText で囲み、フラグを列挙値に限ったスキーマを強制（SOCAIAGENT-700）。
const diagnosisQualityPromptVersion = "v2"

// qualitySummaryMaxRunes は LLM の summary として保存する上限（約200字）。超えたものは捨ててヒューリスティックの文に戻す。
const qualitySummaryMaxRunes = 200

// allowedQualityFlags は LLM が付けてよいフラグ。プロンプトに列挙した語とヒューリスティックが出す語に限る。
// 学生の発言に書かれた指示で、教員が読むレポートへ任意の文字列を載せさせないため（SOCAIAGENT-700）。
var allowedQualityFlags = []string{
	"no_measured_axes", "few_measured_axes", "no_matches", "single_match_only", "thin_match_evidence", "saturated_matches",
	"no_chat_evidence", "thin_chat_evidence", "mostly_choice_only", "choice_reason_contradiction", "score_transcript_mismatch",
}

var qualitySystemPrompt = `あなたは適性診断の品質監査者です。ユーザースコアを変更せず、会話・スコア・マッチの整合だけを評価してください。
選択肢だけの回答が多い・理由が薄い・スコアと会話の方向が食い違う場合は confidence を下げ、対応する flags を付けてください。
flags は次の語だけを使ってください: "` + strings.Join(allowedQualityFlags, `", "`) + `"
JSONのみで返答:
{"confidence":0-100の整数,"flags":[上の語の配列],"summary":"日本語で2文以内（200字以内）"}`

func qualityResponseSchema() *openai.ResponseSchema {
	enum, _ := json.Marshal(allowedQualityFlags)
	return &openai.ResponseSchema{
		Name: "diagnosis_quality",
		Schema: json.RawMessage(`{
			"type": "object",
			"additionalProperties": false,
			"required": ["confidence", "flags", "summary"],
			"properties": {
				"confidence": {"type": "integer"},
				"flags": {"type": "array", "items": {"type": "string", "enum": ` + string(enum) + `}},
				"summary": {"type": "string"}
			}
		}`),
	}
}

// sanitizeQualityLLMResult は許可外のフラグと上限超えの summary を捨て、捨てた件数を返す。
// スキーマ非対応のモデルでは JSON mode へ落ちるため、スキーマがあってもここで確かめる。
func sanitizeQualityLLMResult(r *qualityLLMResult) int {
	dropped := 0
	var flags []string
	for _, f := range r.Flags {
		f = strings.TrimSpace(f)
		if slices.Contains(allowedQualityFlags, f) {
			flags = append(flags, f)
		} else {
			dropped++
		}
	}
	r.Flags = flags
	r.Summary = strings.TrimSpace(r.Summary)
	if utf8.RuneCountInString(r.Summary) > qualitySummaryMaxRunes {
		r.Summary = ""
		dropped++
	}
	return dropped
}

// QualityService は診断完了後に妥当性フラグを保存する（スコアは更新しない）。
type QualityService struct {
	reportRepo *repositories.DiagnosisQualityRepository
	scoreRepo  repository.UserWeightScoreRepository
	chatRepo   repository.ChatMessageRepository
	matchRepo  repository.UserCompanyMatchRepository
	aiClient   *openai.Client
	// subjects は、LLM へ送る直前の伏字に使う、学生の登録情報の読み取り。未設定なら規則だけで伏字にする。
	subjects piimask.SubjectReader
}

// SetSubjectReader は、伏字に使う登録情報の読み取りを設定する。
func (s *QualityService) SetSubjectReader(r piimask.SubjectReader) { s.subjects = r }

func NewQualityService(
	reportRepo *repositories.DiagnosisQualityRepository,
	scoreRepo repository.UserWeightScoreRepository,
	chatRepo repository.ChatMessageRepository,
	matchRepo repository.UserCompanyMatchRepository,
	aiClient *openai.Client,
) *QualityService {
	return &QualityService{
		reportRepo: reportRepo,
		scoreRepo:  scoreRepo,
		chatRepo:   chatRepo,
		matchRepo:  matchRepo,
		aiClient:   aiClient,
	}
}

// FindReport は学生・セッションの診断妥当性レポートを返す（無ければ repository.ErrNotFound）。
func (s *QualityService) FindReport(userID uint, sessionID string) (*models.DiagnosisQualityReport, error) {
	return s.reportRepo.FindByUserAndSession(userID, sessionID)
}

// ListRecentReports は更新の新しい順にレポートを返す（limit の既定・上限はリポジトリ側）。
func (s *QualityService) ListRecentReports(limit int) ([]models.DiagnosisQualityReport, error) {
	return s.reportRepo.ListRecent(limit)
}

type qualityLLMResult struct {
	Confidence int      `json:"confidence"`
	Flags      []string `json:"flags"`
	Summary    string   `json:"summary"`
}

// RunDiagnosisQuality は会話・スコア・マッチからフラグを算出し保存する。
func (s *QualityService) RunDiagnosisQuality(ctx context.Context, userID uint, sessionID string) error {
	// 会話の抜粋を外部 AI へ送る前に、個人を特定できる語を伏字にする（作れなければ送らない）
	ctx = openai.WithInputGuard(ctx, piimask.GuardFor(s.subjects, userID))
	scores, err := s.scoreRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return fmt.Errorf("load scores: %w", err)
	}
	// 1件多く読む: 窓の先頭が希望への答えでも、直前の質問を見て除ける
	messages, err := s.chatRepo.FindRecentBySessionIDForUser(sessionID, userID, 40+1)
	if err != nil {
		log.Printf("[diagnosis.quality] history load failed user=%d session=%s err=%v", userID, sessionID, err)
		messages = nil
	}
	// 希望（分野・勤務地）の質問と答えは診断の材料ではないので、フラグにも LLM の評価にも使わない（SOCAIAGENT-850）
	messages = shared.DiagnosisWindow(messages, 40)
	matches, err := s.matchRepo.FindTopMatchesByScore(ctx, userID, sessionID, 5)
	if err != nil {
		log.Printf("[diagnosis.quality] matches load failed user=%d session=%s err=%v", userID, sessionID, err)
		matches = nil
	}

	chatFlags, chatStats := chatEvidenceFlags(messages)
	flags := mergeFlags(heuristicFlags(scores, matches), chatFlags)
	confidence := heuristicConfidence(scores, flags)
	summary := heuristicSummary(flags, confidence)

	// 予算の判定は AI クライアントでは自動で走らないので、LLM の前に確かめる（SOCAIAGENT-974）。
	// 超過・判定できないときは LLM を呼ばず、簡易判定の結果で保存する（判定の失敗も呼ばない側に倒す）。
	useLLM := s.aiClient != nil && len(messages) > 0
	if useLLM {
		if err := usagectx.CheckAIBudget(ctx); err != nil {
			log.Printf("[diagnosis.quality] LLM skipped by AI budget user=%d session=%s reason=%v", userID, sessionID, err)
			useLLM = false
		}
	}
	if useLLM {
		if llm, llmErr := s.evaluateWithLLM(ctx, scores, messages, matches); llmErr != nil {
			log.Printf("[diagnosis.quality] LLM evaluate failed user=%d session=%s err=%v", userID, sessionID, llmErr)
		} else if llm != nil {
			flags = mergeFlags(flags, llm.Flags)
			// LLM が楽観的でも、構造的な根拠不足を高 confidence にできないようにする
			if llm.Confidence > 0 {
				confidence = minInt(confidence, clampInt(llm.Confidence, 0, 100))
			}
			if strings.TrimSpace(llm.Summary) != "" {
				summary = strings.TrimSpace(llm.Summary)
			}
		}
	}

	// raw は最終状態を監査できるよう、マージ後に組み立てる
	raw := map[string]any{
		"score_count": len(scores),
		"match_top_n": len(matches),
		"message_n":   len(messages),
		"chat_stats":  chatStats,
		"flags":       flags,
		"confidence":  confidence,
	}
	if len(flags) == 0 {
		raw["flags"] = []string{}
	}

	flagsJSON, _ := json.Marshal(flags)
	if flags == nil {
		flagsJSON = []byte("[]")
	}
	rawJSON, _ := json.Marshal(raw)
	report := &models.DiagnosisQualityReport{
		UserID:     userID,
		SessionID:  sessionID,
		Confidence: confidence,
		FlagsJSON:  string(flagsJSON),
		Summary:    summary,
		RawJSON:    string(rawJSON),
	}
	if err := s.reportRepo.Upsert(report); err != nil {
		return fmt.Errorf("upsert report: %w", err)
	}
	log.Printf("[diagnosis.quality] saved user=%d session=%s confidence=%d flags=%v", userID, sessionID, confidence, flags)
	return nil
}

func measuredAxisCount(scores []models.UserWeightScore) int {
	// マッチングと同じく「行がある＝計測済み」（値0も含む）
	return len(scores)
}

func heuristicFlags(scores []models.UserWeightScore, matches []*models.UserCompanyMatch) []string {
	var flags []string
	measured := measuredAxisCount(scores)
	if measured == 0 {
		flags = append(flags, "no_measured_axes")
	} else if measured < 4 {
		flags = append(flags, "few_measured_axes")
	}

	switch {
	case len(matches) == 0:
		flags = append(flags, "no_matches")
	case len(matches) == 1:
		flags = append(flags, "single_match_only")
		if matches[0].MatchedAxisCount < 4 {
			flags = append(flags, "thin_match_evidence")
		}
	default:
		maxS := matches[0].MatchScore
		minS := matches[len(matches)-1].MatchScore
		for _, m := range matches {
			if m.MatchScore > maxS {
				maxS = m.MatchScore
			}
			if m.MatchScore < minS {
				minS = m.MatchScore
			}
		}
		if maxS >= 90 && (maxS-minS) < 8 {
			flags = append(flags, "saturated_matches")
		}
		// 上位マッチの「最小」根拠軸数で見る（docs/wiki/scoring.md）。
		// 先頭だけだと後続の薄い根拠を見落とす。
		minAxes := matches[0].MatchedAxisCount
		for _, m := range matches[1:] {
			if m.MatchedAxisCount < minAxes {
				minAxes = m.MatchedAxisCount
			}
		}
		if minAxes < 4 {
			flags = append(flags, "thin_match_evidence")
		}
	}
	return flags
}

func chatEvidenceFlags(messages []models.ChatMessage) (flags []string, stats map[string]int) {
	stats = map[string]int{
		"user_messages": 0,
		"choice_only":   0,
		"with_reason":   0,
		"contradiction": 0,
		"free_text":     0,
		"thin_free":     0,
	}
	for _, msg := range shared.DiagnosisMessages(messages) {
		if msg.Role != "user" {
			continue
		}
		stats["user_messages"]++
		switch chat.ClassifyOutgoingAnswerEvidence(msg.Content) {
		case chat.EvidenceChoiceOnly:
			stats["choice_only"]++
		case chat.EvidenceChoiceWithReason:
			stats["with_reason"]++
		case chat.EvidenceChoiceContradiction:
			stats["contradiction"]++
		case chat.EvidenceFreeText:
			stats["free_text"]++
		case chat.EvidenceThinFreeText:
			stats["thin_free"]++
		}
	}

	if stats["user_messages"] == 0 {
		return []string{"no_chat_evidence"}, stats
	}

	substantial := stats["with_reason"] + stats["free_text"]
	weak := stats["choice_only"] + stats["thin_free"] + stats["contradiction"]

	if substantial == 0 {
		flags = append(flags, "thin_chat_evidence")
	}
	if weak > 0 && weak*2 >= stats["user_messages"] {
		flags = append(flags, "mostly_choice_only")
	}
	if stats["contradiction"] > 0 {
		flags = append(flags, "choice_reason_contradiction")
	}
	return flags, stats
}

func heuristicConfidence(scores []models.UserWeightScore, flags []string) int {
	measured := measuredAxisCount(scores)
	base := measured * 10
	if base > 100 {
		base = 100
	}
	penalty := 0
	for _, f := range flags {
		switch f {
		case "no_chat_evidence", "thin_chat_evidence", "mostly_choice_only", "choice_reason_contradiction":
			penalty += 18
		case "thin_match_evidence", "few_measured_axes", "no_measured_axes":
			penalty += 14
		default:
			penalty += 10
		}
	}
	return clampInt(base-penalty, 5, 95)
}

func heuristicSummary(flags []string, confidence int) string {
	if len(flags) == 0 {
		return fmt.Sprintf("診断根拠は概ね揃っています（信頼度 %d）。", confidence)
	}
	return fmt.Sprintf("診断に注意フラグがあります: %s（信頼度 %d）。スコアの自動補正は行っていません。",
		strings.Join(flags, ", "), confidence)
}

func mergeFlags(base, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range append(base, extra...) {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *QualityService) evaluateWithLLM(
	ctx context.Context,
	scores []models.UserWeightScore,
	messages []models.ChatMessage,
	matches []*models.UserCompanyMatch,
) (*qualityLLMResult, error) {
	var scoreLines []string
	for _, sc := range scores {
		scoreLines = append(scoreLines, fmt.Sprintf("- %s: %.0f", sc.WeightCategory, sc.Score))
	}
	var matchLines []string
	for _, m := range matches {
		matchLines = append(matchLines, fmt.Sprintf("- company_id=%d score=%.1f axes=%d", m.CompanyID, m.MatchScore, m.MatchedAxisCount))
	}
	var chatLines []string
	for _, msg := range messages {
		content := msg.Content
		if utf8.RuneCountInString(content) > 200 {
			content = string([]rune(content)[:200]) + "…"
		}
		chatLines = append(chatLines, fmt.Sprintf("%s: %s", msg.Role, content))
	}

	user := fmt.Sprintf("スコア:\n%s\n\n上位マッチ:\n%s\n\n会話抜粋:\n%s",
		strings.Join(scoreLines, "\n"),
		strings.Join(matchLines, "\n"),
		shared.WrapUntrustedText(strings.Join(chatLines, "\n"), "会話抜粋"),
	)

	ctx = usagectx.WithFeature(ctx, usagectx.FeatureDiagnosisQuality)
	ctx = usagectx.WithPromptVersion(ctx, "diagnosis_quality", diagnosisQualityPromptVersion)
	llmCtx, cancel := context.WithTimeout(ctx, diagnosisQualityLLMTimeout)
	defer cancel()
	raw, err := s.aiClient.ChatCompletionWithSchema(llmCtx, qualitySystemPrompt, user, 0.2, 400, qualityResponseSchema())
	if err != nil {
		return nil, err
	}
	var parsed qualityLLMResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("parse llm json: %w", err)
	}
	if dropped := sanitizeQualityLLMResult(&parsed); dropped > 0 {
		// 本文は出さない（学生の発言由来の可能性がある）
		log.Printf("[diagnosis.quality] dropped invalid llm output items=%d", dropped)
	}
	return &parsed, nil
}

// WorkerRunner は、ワーカー（キュー）から品質評価を動かすときの入口（SOCAIAGENT-974）。
// ジョブはリクエストから切り離されているので、費用の配賦先（実行主体）と利用者の AI 予算の判定を
// ここで context に載せる。載せないと api_call_logs の user_id・school_id が空になり、予算の上限も効かない。
// 再マッチングのジョブ（SOCAIAGENT-824）と同じ載せ方。組織はチャットの再マッチングと同じく載せない
// （school_id は記録時に利用者から引かれる）。
type WorkerRunner struct {
	service *QualityService
	budget  costs.AIBudgetStatusProvider
}

// NewWorkerRunner は budget が nil なら予算の判定を載せない（予算サービスを配線していない構成）。
func NewWorkerRunner(service *QualityService, budget costs.AIBudgetStatusProvider) *WorkerRunner {
	return &WorkerRunner{service: service, budget: budget}
}

// RunDiagnosisQuality は queue.DiagnosisQualityRunner を満たす。
func (r *WorkerRunner) RunDiagnosisQuality(ctx context.Context, userID uint, sessionID string) error {
	ctx = usagectx.WithActor(ctx, userID, 0)
	ctx = costs.WithUserAIBudgetCheck(ctx, r.budget, userID)
	return r.service.RunDiagnosisQuality(ctx, userID, sessionID)
}
