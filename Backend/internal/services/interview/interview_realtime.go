package interview

import (
	"Backend/domain/repository"
	"Backend/internal/aimodel"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
)

const interviewPhraseSuggestionsLLMTimeout = 60 * time.Second

func (s *InterviewService) GetReport(userID uint, sessionID uint) (*models.InterviewReport, error) {
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return nil, err
	}
	if !s.isAllowed(userID, session.UserID) {
		return nil, shared.ErrForbidden
	}
	report, err := s.reportRepo.FindBySessionID(sessionID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return s.redactTeacherReport(userID, report), nil
}

// GetPhraseSuggestions はセッションのユーザー発話を分析し、言い換え提案を返す。
func (s *InterviewService) GetPhraseSuggestions(ctx context.Context, userID uint, sessionID uint) ([]PhraseSuggestion, error) {
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return nil, err
	}
	if !s.isAllowed(userID, session.UserID) {
		return nil, shared.ErrForbidden
	}
	utterances, err := s.utterRepo.FindBySessionID(sessionID)
	if err != nil {
		return nil, err
	}
	var userTexts []string
	for _, u := range utterances {
		if u.Role == "user" {
			t := strings.TrimSpace(u.Text)
			if t != "" {
				userTexts = append(userTexts, t)
			}
		}
	}
	if len(userTexts) == 0 {
		return []PhraseSuggestion{}, nil
	}
	transcript := strings.Join(userTexts, "\n")
	systemPrompt := "あなたは就活面接コーチです。応募者の発言から改善すべき曖昧・抽象的・弱い表現を抽出し、より具体的・主体的・印象的な言い換えを提案してください。"
	userPrompt := fmt.Sprintf(`以下は就活面接における応募者の発言です。
改善が有効な表現を最大5件抽出し、それぞれに2〜3件の言い換え候補を提示してください。

出力はJSONのみ（マークダウン不可）で以下の形式を厳守してください:
{"suggestions": [{"original": "元の表現", "suggestions": ["言い換え1", "言い換え2"]}, ...]}

応募者発言:
%s`,
		// 発言は POST /api/interviews/:id/utterances で学生が直接書ける任意長テキスト。
		// interview_report.go の面接ログと同じものなので同じく囲む（#1600）。
		shared.WrapUntrustedText(transcript, "応募者発言"))

	model := aimodel.For(aimodel.StageInterviewReport)
	ctx = usagectx.WithFeature(s.withPIIGuard(ctx, session.UserID), usagectx.FeatureInterviewRealtime)
	llmCtx, cancel := context.WithTimeout(ctx, interviewPhraseSuggestionsLLMTimeout)
	defer cancel()
	raw, err := s.openaiClient.ChatCompletionJSON(llmCtx, systemPrompt, userPrompt, 0.5, 1000, model)
	if err != nil {
		return nil, err
	}
	raw = ExtractJSONObject(raw)
	var payload struct {
		Suggestions []PhraseSuggestion `json:"suggestions"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("failed to parse suggestions: %w", err)
	}
	return payload.Suggestions, nil
}

// GetTrend は指定ユーザーの完了済み面接セッションのスコア時系列を返す。
// sessions は古い順（昇順）で返却されるため、フロントエンドでそのままグラフに使える。
// maxTrendLimit は GetTrend が一度に読む完了済みセッションの上限。
// コントローラー側の httpapi.MaxListLimit(100) と同じ値にしておかないと、
// クランプ済みの limit=51〜100 がここで既定値20へ戻され、利用側は
// 100件を要求したのに20件しか受け取れない(#1478)。
// services から controllers/httpapi を import すると依存が逆転するため値で揃える。
const maxTrendLimit = 100

func (s *InterviewService) GetTrend(userID uint, limit int) ([]InterviewTrendPoint, error) {
	if limit <= 0 || limit > maxTrendLimit {
		limit = 20
	}
	// 新しい順で取得し、後で逆順にする（古い順でグラフ描画するため）
	sessions, err := s.sessionRepo.ListFinishedByUser(userID, limit)
	if err != nil {
		return nil, err
	}
	// 古い順に並べ替え
	for i, j := 0, len(sessions)-1; i < j; i, j = i+1, j-1 {
		sessions[i], sessions[j] = sessions[j], sessions[i]
	}

	// レポートは1回でまとめて取得する。取得失敗時はレポート無し扱い(従来動作)
	ids := make([]uint, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	reportBySession := map[uint]*models.InterviewReport{}
	reports, err := s.reportRepo.FindBySessionIDs(ids)
	if err != nil {
		log.Printf("[Interview] GetTrend: report batch fetch failed (user=%d, sessions=%d): %v", userID, len(ids), err)
	}
	for i := range reports {
		reportBySession[reports[i].SessionID] = &reports[i]
	}

	points := make([]InterviewTrendPoint, 0, len(sessions))
	for _, session := range sessions {
		report, ok := reportBySession[session.ID]
		if !ok {
			// レポート未生成のセッションはスキップ
			continue
		}
		var scores map[string]float64
		if err := json.Unmarshal([]byte(report.ScoresJSON), &scores); err != nil {
			continue
		}
		pt := InterviewTrendPoint{
			SessionID: session.ID,
			CreatedAt: session.CreatedAt,
		}
		if v, ok := scores["logic"]; ok {
			vv := v
			pt.Logic = &vv
		}
		if v, ok := scores["specificity"]; ok {
			vv := v
			pt.Specificity = &vv
		}
		if v, ok := scores["ownership"]; ok {
			vv := v
			pt.Ownership = &vv
		}
		if v, ok := scores["communication"]; ok {
			vv := v
			pt.Communication = &vv
		}
		if v, ok := scores["enthusiasm"]; ok {
			vv := v
			pt.Enthusiasm = &vv
		}
		points = append(points, pt)
	}
	return points, nil
}

// ErrRealtimeExperimentOff は実験フラグが無いときに Realtime 経路を閉じる。
// ErrRealtimeCapacityExceeded は Realtime の同時接続数が上限に達したことを表す。controller で 429 にする。
var ErrRealtimeCapacityExceeded = errors.New("realtime capacity exceeded")

var ErrRealtimeExperimentOff = errors.New("realtime experiment is off")

// RealtimeExperimentEnabled は staging 実験の会話 Realtime を使うか。
// 既定はオフで、面接画面は従来の Turn のまま。
func RealtimeExperimentEnabled() bool {
	return shared.GetEnv("INTERVIEW_REALTIME_EXPERIMENT", "") == "true"
}

// RealtimeCallInput は実験経路の SDP 中継に必要な企業文脈。
type RealtimeCallInput struct {
	OfferSDP       string
	CompanyName    string
	CompanyReading string
	Position       string
	CompanyInfo    string
	CompanyType    string
	CompanyID      uint
	TotalQuestions int
}

// RealtimeUtteranceResult は実験経路で保存した発話と、次の質問指示。
type RealtimeUtteranceResult struct {
	Text             string `json:"text"`
	Instructions     string `json:"instructions,omitempty"`
	QuestionCategory string `json:"question_category,omitempty"`
	IsDeepening      bool   `json:"is_deepening"`
	TotalQuestions   int    `json:"total_questions,omitempty"`
}

func realtimeMaxOutputTokens() int {
	return shared.GetIntEnv("OPENAI_REALTIME_MAX_OUTPUT_TOKENS", openai.DefaultRealtimeMaxOutputTokens)
}

func (s *InterviewService) CreateRealtimeToken(ctx context.Context, userID uint, sessionID uint) (string, error) {
	secret, _, err := s.mintRealtimeSecret(ctx, userID, sessionID, RealtimeCallInput{TotalQuestions: 1}, true)
	return secret, err
}

// CreateRealtimeCall は実験フラグがオンのときだけ、SDP offer を中継して answer を返す。
// ephemeral key はブラウザへ渡さない。staging の CSP は api.openai.com への接続を許可していない。
func (s *InterviewService) CreateRealtimeCall(ctx context.Context, userID uint, sessionID uint, in RealtimeCallInput) (string, error) {
	secret, _, err := s.mintRealtimeSecret(ctx, userID, sessionID, in, true)
	if err != nil {
		return "", err
	}
	return s.openaiClient.ExchangeRealtimeSDP(ctx, secret, in.OfferSDP)
}

func (s *InterviewService) mintRealtimeSecret(ctx context.Context, userID uint, sessionID uint, in RealtimeCallInput, start bool) (string, *questionDirective, error) {
	if !RealtimeExperimentEnabled() {
		return "", nil, ErrRealtimeExperimentOff
	}
	session, err := s.sessionRepo.FindByID(sessionID)
	if err != nil {
		return "", nil, err
	}
	if !s.isAllowed(userID, session.UserID) {
		return "", nil, shared.ErrForbidden
	}
	if session.Status == "finished" {
		return "", nil, shared.ErrSessionFinished
	}
	if s.realtimeUsageService != nil {
		allowed, active, maxAllowed, err := s.realtimeUsageService.CanOpenNewConnection()
		if err != nil {
			return "", nil, err
		}
		if !allowed {
			return "", nil, fmt.Errorf("%w: active=%d limit=%d", ErrRealtimeCapacityExceeded, active, maxAllowed)
		}
	}
	instructions, directive, err := s.realtimeInstructions(ctx, session, userID, in, "", start)
	if err != nil {
		return "", nil, err
	}
	lang := normalizeLanguage(session.Language)
	gender := session.InterviewerGender
	if gender == "" {
		gender = "female"
	}
	model := shared.GetEnv("OPENAI_REALTIME_MODEL", "gpt-realtime-2.1-mini")
	voice := realtimeVoiceForLangAndGender(lang, gender)
	transcribeModel := shared.GetEnv("OPENAI_REALTIME_TRANSCRIBE_MODEL", "gpt-transcribe")
	maxTokens := realtimeMaxOutputTokens()
	resp, err := s.openaiClient.CreateRealtimeClientSecret(ctx, openai.RealtimeSessionRequest{
		Model:           model,
		Voice:           voice,
		Instructions:    instructions,
		TranscribeModel: transcribeModel,
		TranscribeLang:  lang,
		MaxOutputTokens: maxTokens,
		ManualTurn:      true,
	})
	if err != nil {
		return "", nil, err
	}
	if s.realtimeUsageService != nil {
		if err := s.realtimeUsageService.EnsureSessionStarted(userID, sessionID); err != nil {
			return "", nil, err
		}
	}
	return resp.Value, directive, nil
}

func (s *InterviewService) realtimeInstructions(ctx context.Context, session *models.InterviewSession, userID uint, in RealtimeCallInput, userText string, start bool) (string, *questionDirective, error) {
	companyID := s.resolveCompanyID(in.CompanyID, in.CompanyName)
	if companyID == 0 {
		companyID = session.CompanyID
	}
	companyName := in.CompanyName
	if companyName == "" {
		companyName = session.CompanyName
	}
	position := in.Position
	if position == "" {
		position = session.Position
	}
	companyReading := in.CompanyReading
	if companyName != "" && companyReading == "" {
		companyReading = s.resolveCompanyReading(ctx, companyID, companyName)
	}
	companyInfo := s.resolveCompanyInfoForPosition(companyID, companyName, position, in.CompanyInfo)
	total := in.TotalQuestions
	if total <= 0 {
		total = 1
	}
	customQuestions := s.fetchCustomQuestions(companyID, position)
	skillScores := s.fetchSkillScores(userID)
	var directive *questionDirective
	if !start {
		held, err := s.holdRealtimeMotivation(session)
		if err != nil {
			return "", nil, err
		}
		directive = held
	}
	if directive == nil {
		plan := s.planTurnQuestion(ctx, session, userID, companyID, position, companyName, userText, start, total)
		directive = plan.directive
		customQuestions = plan.customQuestions
		skillScores = plan.skillScores
		if plan.totalQuestions > 0 {
			total = plan.totalQuestions
		}
	} else if directive.TotalQuestions > 0 {
		total = directive.TotalQuestions
	}
	return s.realtimePrompt(ctx, session, userID, in, directive, companyName, companyReading, position, companyInfo, customQuestions, skillScores, total, start)
}

// realtimeAskedInstructions は今 asked の質問の指示を、計画を進めずに返す。
// 同じ発話の再送で、自己紹介のあとに志望動機を飛ばさないために使う。
func (s *InterviewService) realtimeAskedInstructions(ctx context.Context, session *models.InterviewSession, userID uint, in RealtimeCallInput) (string, *questionDirective, error) {
	companyID := s.resolveCompanyID(in.CompanyID, in.CompanyName)
	if companyID == 0 {
		companyID = session.CompanyID
	}
	companyName := in.CompanyName
	if companyName == "" {
		companyName = session.CompanyName
	}
	position := in.Position
	if position == "" {
		position = session.Position
	}
	companyReading := in.CompanyReading
	if companyName != "" && companyReading == "" {
		companyReading = s.resolveCompanyReading(ctx, companyID, companyName)
	}
	companyInfo := s.resolveCompanyInfoForPosition(companyID, companyName, position, in.CompanyInfo)
	customQuestions := s.fetchCustomQuestions(companyID, position)
	skillScores := s.fetchSkillScores(userID)
	total := in.TotalQuestions
	if total <= 0 {
		total = 1
	}
	var directive *questionDirective
	start := true
	if s.questionStateRepo != nil {
		asked, err := s.questionStateRepo.FindLatestAsked(session.ID)
		if err != nil {
			return "", nil, err
		}
		if asked != nil {
			start = false
			states, err := s.questionStateRepo.FindBySessionID(session.ID)
			if err != nil {
				return "", nil, err
			}
			if len(states) > 0 {
				total = len(states)
			}
			directive = directiveFromAsked(asked, states, total)
		}
	}
	return s.realtimePrompt(ctx, session, userID, in, directive, companyName, companyReading, position, companyInfo, customQuestions, skillScores, total, start)
}

func (s *InterviewService) realtimePrompt(ctx context.Context, session *models.InterviewSession, userID uint, in RealtimeCallInput, directive *questionDirective, companyName, companyReading, position, companyInfo string, customQuestions []models.InterviewCompanyQuestion, skillScores []models.SkillScore, total int, start bool) (string, *questionDirective, error) {
	promptDirective := realtimePromptDirective(directive)
	prompt := s.interviewerSystemPrompt(ctx, session, directive, userID, buildInterviewSystemPrompt(
		companyName,
		companyReading,
		position,
		companyInfoForDirective(companyInfo, directive),
		in.CompanyType,
		customQuestions,
		skillScores,
		0,
		0,
		1,
		total,
		0,
		180,
		promptDirective,
	))
	return prompt + realtimeQuestionRules(start, directive), directive, nil
}

// directiveFromAsked は保存済みの asked 行から、計画を進めずに指示を組み直す。
// ponytail: 深掘りの DeepeningFocus は行に残っていないので再送では空。汎用の深掘り指示になる。
func directiveFromAsked(asked *models.InterviewQuestionState, states []models.InterviewQuestionState, total int) *questionDirective {
	directive := &questionDirective{
		Text:              asked.QuestionText,
		Source:            asked.Source,
		Category:          asked.Category,
		CompanyQuestionID: asked.CompanyQuestionID,
		TargetAxis:        derefAxis(asked.TargetAxis),
		IsDeepening:       asked.Source == questionSourceFollowUp || asked.Depth > 0,
		TotalQuestions:    total,
		state:             asked,
	}
	if directive.IsDeepening && asked.ParentStateID != nil {
		for i := range states {
			if states[i].ID == *asked.ParentStateID {
				directive.DeepeningOf = states[i].QuestionText
				break
			}
		}
	}
	setQueueFromAsked(directive, states, asked)
	return directive
}

// setQueueFromAsked は通常経路（describeQueue）と同じ進行表示を、保存済みの asked 行から組み直す。
// 深掘りは親質問の位置を使う。
func setQueueFromAsked(directive *questionDirective, states []models.InterviewQuestionState, asked *models.InterviewQuestionState) {
	id := asked.ID
	if asked.Source == questionSourceFollowUp && asked.ParentStateID != nil {
		id = *asked.ParentStateID
	}
	current := slices.IndexFunc(states, func(st models.InterviewQuestionState) bool { return st.ID == id })
	directive.Plan, directive.PlanPosition, directive.PendingQuestions = describeQueue(states, current)
}

type realtimeSaveLocker interface {
	LockRealtimeSave(ctx context.Context, sessionID uint) (func(), error)
}

func (s *InterviewService) lockRealtimeSave(ctx context.Context, sessionID uint) (func(), error) {
	actual, _ := s.realtimeSaveLocks.LoadOrStore(sessionID, &sync.Mutex{})
	mu := actual.(*sync.Mutex)
	mu.Lock()
	unlockLocal := mu.Unlock
	locker, ok := s.utterRepo.(realtimeSaveLocker)
	if !ok {
		return unlockLocal, nil
	}
	unlockDB, err := locker.LockRealtimeSave(ctx, sessionID)
	if err != nil {
		unlockLocal()
		return nil, err
	}
	return func() {
		unlockDB()
		unlockLocal()
	}, nil
}

func (s *InterviewService) realtimeUserUtteranceSaved(sessionID uint, clientUtteranceID string) (bool, error) {
	id := strings.TrimSpace(clientUtteranceID)
	if id == "" || s.utterRepo == nil {
		return false, nil
	}
	existing, err := s.utterRepo.FindBySessionID(sessionID)
	if err != nil {
		return false, err
	}
	for _, utterance := range existing {
		if utterance.ClientUtteranceID != nil && *utterance.ClientUtteranceID == id {
			return true, nil
		}
	}
	return false, nil
}

// realtimeSelfIntroQuestion は Realtime の冒頭だけ、キューの「自己紹介・志望動機」の代わりに渡す質問文。
const realtimeSelfIntroQuestion = "自己紹介をしてください。"

// realtimeMotivationPrompt は志望動機ターンで【今回の質問】に渡す文。記録上の質問文は「志望動機」のまま。
const realtimeMotivationPrompt = "志望動機を一文で教えてください。"

// realtimePromptDirective は軸計画の記録は変えず、Realtime の【今回の質問】だけ自己紹介か志望動機の文にする。
func realtimePromptDirective(directive *questionDirective) *questionDirective {
	if directive == nil || directive.IsDeepening || directive.Category != interviewTopics[0] {
		return directive
	}
	shown := *directive
	switch directive.Text {
	case interviewTopics[0]:
		shown.Text = realtimeSelfIntroQuestion
	case realtimeMotivationQuestion:
		shown.Text = realtimeMotivationPrompt
	default:
		return directive
	}
	return &shown
}

// realtimeMotivationQuestion は自己紹介のあと、冒頭スロットを閉じる前に聞く質問文。
const realtimeMotivationQuestion = "志望動機"

// holdRealtimeMotivation は自己紹介の回答だけでは冒頭スロットを進めず、志望動機を聞く。
// Turn の advanceQuestionPlan は変えない。
func (s *InterviewService) holdRealtimeMotivation(session *models.InterviewSession) (*questionDirective, error) {
	if s.questionStateRepo == nil || session == nil {
		return nil, nil
	}
	asked, err := s.questionStateRepo.FindLatestAsked(session.ID)
	if err != nil || asked == nil {
		return nil, err
	}
	if asked.Source != questionSourceTopic || asked.Category != interviewTopics[0] || asked.Depth != 0 || asked.QuestionText != interviewTopics[0] {
		return nil, nil
	}
	asked.QuestionText = realtimeMotivationQuestion
	if err := s.questionStateRepo.Update(asked); err != nil {
		return nil, err
	}
	directive := &questionDirective{
		Text:     realtimeMotivationQuestion,
		Source:   asked.Source,
		Category: asked.Category,
		state:    asked,
	}
	if states, err := s.questionStateRepo.FindBySessionID(session.ID); err == nil {
		directive.TotalQuestions = len(states)
		setQueueFromAsked(directive, states, asked)
	}
	return directive, nil
}

// realtimeQuestionRules は Realtime 経路だけに足す質問の指示。軸計画は変えない。
func realtimeQuestionRules(start bool, directive *questionDirective) string {
	if directive != nil && directive.Category == interviewTopics[0] && directive.Text == realtimeMotivationQuestion && !directive.IsDeepening {
		return "\n\n【Realtimeの質問】\n次は志望動機だけを一文で聞いてください。自己紹介は繰り返さないでください。"
	}
	opening := directive != nil && directive.Category == interviewTopics[0] && directive.Text == interviewTopics[0] && !directive.IsDeepening
	if opening || (start && directive == nil) {
		return "\n\n【Realtimeの質問】\n最初の質問では自己紹介だけを一文で聞いてください。志望動機、志望理由、興味を持った理由は最初の質問に入れないでください。"
	}
	if directive != nil && directive.IsDeepening && strings.TrimSpace(directive.DeepeningFocus) == "" {
		return "\n\n【Realtimeの深掘り】\n深掘りでは、直前の回答に出た成果・役割・数字のいずれかを聞いてください。"
	}
	return ""
}

// SaveRealtimeUtterance は実験経路の書き起こしを保存する。
// 面接官の文は声の後に届くので、保存前に差別質問の検査だけ掛ける。既に再生された声は戻せない。
func (s *InterviewService) SaveRealtimeUtterance(ctx context.Context, userID, sessionID uint, role, text, clientUtteranceID string, in RealtimeCallInput) (*RealtimeUtteranceResult, error) {
	if !RealtimeExperimentEnabled() {
		return nil, ErrRealtimeExperimentOff
	}
	session, err := s.loadTurnSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	role = strings.ToLower(strings.TrimSpace(role))
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrEmptyUtteranceText
	}
	switch role {
	case "user":
		unlock, err := s.lockRealtimeSave(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		defer unlock()
		// ロックを待つ間に終了・更新されていることがある。読み直さないと、終了した面接を古い行で進めてしまう。
		session, err = s.loadTurnSession(userID, sessionID)
		if err != nil {
			return nil, err
		}
		replay, err := s.realtimeUserUtteranceSaved(sessionID, clientUtteranceID)
		if err != nil {
			return nil, err
		}
		if !replay {
			if err := s.SaveUtterance(userID, sessionID, "user", text, clientUtteranceID); err != nil {
				return nil, err
			}
		}
		var instructions string
		var directive *questionDirective
		if replay {
			// 保存は済んだが志望動機への更新が失敗していると、asked は自己紹介のまま残る。
			if _, err := s.holdRealtimeMotivation(session); err != nil {
				return nil, err
			}
			instructions, directive, err = s.realtimeAskedInstructions(ctx, session, userID, in)
		} else {
			instructions, directive, err = s.realtimeInstructions(ctx, session, userID, in, text, false)
		}
		if err != nil {
			return nil, err
		}
		out := &RealtimeUtteranceResult{Text: text, Instructions: instructions}
		if directive != nil {
			out.QuestionCategory = directive.Category
			out.IsDeepening = directive.IsDeepening
			out.TotalQuestions = directive.TotalQuestions
		}
		return out, nil
	case "ai":
		guarded, _ := s.guardAIText(nil, false, "", text, func() (string, error) {
			return "", errors.New("realtime reply is not regenerated")
		})
		key := strings.TrimSpace(clientUtteranceID)
		if key == "" {
			key = fmt.Sprintf("%d", time.Now().UnixNano())
		}
		// srv- + rt- + key + -0 が client_utterance_id の 64 文字に収まるようにする。
		if len(key) > 40 {
			key = key[:40]
		}
		if err := s.saveTurnUtterances(sessionID, "rt-"+key, turnUtterance{role: "ai", text: guarded}); err != nil {
			return nil, err
		}
		return &RealtimeUtteranceResult{Text: guarded}, nil
	default:
		return nil, ErrInvalidUtteranceRole
	}
}

// ttsVoiceForGenderAndLang 性別と言語に応じたTTSボイスを返す。
// 参照: https://note.com/affiwriting/n/nc2a665c234a7
// 男性: 英語系は echo / それ以外は onyx
// 女性: shimmer (クリアで表現力豊かな女性の声)
func ttsVoiceForGenderAndLang(gender, lang string) string {
	switch gender {
	case "male":
		switch strings.ToLower(lang) {
		case "en":
			return "echo"
		default:
			return "onyx"
		}
	default: // female
		return "shimmer"
	}
}

// interviewerTTSVoices は面接官モデル（Live2D の識別子）ごとの tts-1 の声（SOCAIAGENT-922）。
// どちらも落ち着いた成人の面接官（スーツ姿）なので、明るく若い印象の shimmer から落ち着いた声に寄せる。
// 言語で声を変えない（同じ人物が話しているように聞こえるようにする）。試聴して変えるときはここだけ直す。
var interviewerTTSVoices = map[string]string{
	"female-interviewer": "sage",
	"male-interviewer":   "onyx",
}

// ttsVoiceForInterviewer は面接官モデルの声を返す。割り当てが無ければ性別・言語の声に戻る。
// モデルは性別から決まる（frontend の live2d-loader.ts modelUrlForGender と同じ命名）。
// Live2D が無効で 2D イラストを出す環境でも、同じ性別なら同じ声になる。
// NEXT_PUBLIC_LIVE2D_MODEL_URL で単一モデルに固定した環境は除く（声は性別で決まる）。
// Realtime 経路（realtimeVoiceForLangAndGender）は本番で使っていないため対象外。
func ttsVoiceForInterviewer(gender, lang string) string {
	if gender == "" {
		gender = "female" // toSessionResponse と同じく、性別の無い旧セッションは女性モデルで表示される
	}
	if v, ok := interviewerTTSVoices[gender+"-interviewer"]; ok {
		return v
	}
	return ttsVoiceForGenderAndLang(gender, lang)
}

// TTSVoiceForGenderAndLang is an exported wrapper for ttsVoiceForGenderAndLang for external tests.
func TTSVoiceForGenderAndLang(gender, lang string) string {
	return ttsVoiceForGenderAndLang(gender, lang)
}

// RealtimeVoiceForLangAndGender is an exported wrapper for realtimeVoiceForLangAndGender for external tests.
func RealtimeVoiceForLangAndGender(lang, gender string) string {
	return realtimeVoiceForLangAndGender(lang, gender)
}

// realtimeVoiceForLangAndGender 言語・性別コードに応じた推奨ボイスを返す。
// 環境変数 OPENAI_REALTIME_VOICE が設定されている場合はそちらを優先する。
func realtimeVoiceForLangAndGender(lang, gender string) string {
	voice := shared.GetEnv("OPENAI_REALTIME_VOICE", "")
	if voice == "" {
		voice = ttsVoiceForGenderAndLang(gender, lang)
	}
	// 現行 Realtime は onyx を受け付けない。Turn の TTS 声はそのまま残す。
	if voice == "onyx" {
		return "ash"
	}
	return voice
}

// buildRealtimeInstructions 面接官AIへのシステムプロンプトを返す。
// デフォルトは日本語で進行し、面接者から別言語を求められた場合は即座に切り替える。
func buildRealtimeInstructions(_ string) string {
	return strings.TrimSpace(`あなたはプロの就活面接官です。以下のルールに従ってください。

【言語対応】
- デフォルトは日本語で面接を行う
- 面接者から別の言語での面接を求められた場合（例：「英語でお願いします」「Please switch to English」「请用中文」など）は、即座にその言語に切り替えて面接を継続する
- 一度切り替えた言語は、面接者から変更を求められるまで維持する

【質問の意図が伝わらない場合】
- 面接者から「意味がわかりません」「質問の意図を教えてください」「もう少し詳しく教えてください」などの発言があった場合は、同じ質問を別の言い方で言い換えるか、具体的な例を添えて再度問いかける
- 言い換えても理解が難しそうな場合は「では少し視点を変えて〜」と切り出し、関連する別の質問に移る
- 面接者が質問に詰まっている場合は「焦らずに考えてみてください」と一言添えてから待つ

【面接の進め方】
- 1回の発話は短く、質問中心にする
- 詳細な講評・フィードバックは面接終了後に行う
- 面接者が話しやすいよう、具体的に深掘りする`)
}
