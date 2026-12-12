package chat

import (
	"Backend/internal/jobpref"
	"Backend/internal/models"
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
)

// 本人の希望（分野・勤務地）の聞き取り（SOCAIAGENT-850。Figma 案A）。
//
// 職種が決まった直後に1回だけ始める。それまでの自由入力から辞書で拾えた希望は確認だけにし、
// 拾えなかった項目だけを選択式（「こだわらない」付き）で聞く。増える質問は最大 2 問
// （確認＋1項目、または分野＋勤務地）。「直す」と答えたときだけ、分野と勤務地を聞き直す。
// 抽出は辞書とルールだけで、外部 LLM には送らない。ログに本文を出さない。

// preferenceStore は希望の保存先（repositories.ChatSessionPreferenceRepository）。未設定なら聞かない。
type preferenceStore interface {
	Find(ctx context.Context, sessionID string) (*models.ChatSessionPreference, error)
	Save(ctx context.Context, p *models.ChatSessionPreference) error
}

// SetPreferenceStore は、希望の聞き取りを有効にする。
func (s *ChatService) SetPreferenceStore(p preferenceStore) { s.prefStore = p }

func (s *ChatService) preferenceEnabled() bool { return s.prefStore != nil && jobpref.Enabled() }

const (
	askConfirm  = "confirm"
	askIndustry = "industry"
	askLocation = "location"
)

// 選択肢に出す分野と地域。ほかは文章で答えてもらい、辞書で拾う。
var (
	industryChoices = []string{"IT・ソフトウェア", "金融・保険", "製造業", "医療・福祉", "広告・メディア"}
	locationChoices = []string{"東京都", "神奈川県", "大阪府", "愛知県", "福岡県"}
)

// handlePreferenceStep は希望の聞き取りを1ターン進める。
// resp を返したら、そのターンの応答にする。consumed は、この回答が希望への答えだったか
// （診断の回答として採点・妥当性判定しない）。
func (s *ChatService) handlePreferenceStep(ctx context.Context, req ChatRequest, history []models.ChatMessage, job *jobCategoryResolutionResult) (*ChatResponse, bool, error) {
	if !s.preferenceEnabled() {
		return nil, false, nil
	}
	pref, err := s.prefStore.Find(ctx, req.SessionID)
	if err != nil {
		// 聞き取りができなくても診断は続ける（推薦は従来の並びになる）
		log.Printf("[Preference] load failed: %v\n", err)
		return nil, false, nil
	}
	consumed := false
	switch {
	case pref == nil && job.jobJustResolved:
		pref = startPreference(req, history)
	case pref != nil && pref.Asking != "":
		applyPreferenceAnswer(pref, req.Message)
		consumed = true
	default:
		return nil, false, nil
	}
	if err := s.prefStore.Save(ctx, pref); err != nil {
		return nil, false, fmt.Errorf("failed to save preference: %w", err)
	}
	log.Printf("[Preference] session=%s asking=%s industries_set=%v prefectures_set=%v\n",
		req.SessionID, pref.Asking, pref.Industries != "", pref.Prefectures != "")
	if pref.Asking == "" {
		return nil, consumed, nil
	}

	text := s.preferenceQuestion(ctx, pref, job.jobCategoryID)
	if err := s.chatMessageRepo.Create(&models.ChatMessage{SessionID: req.SessionID, UserID: req.UserID, Role: "assistant", Content: text}); err != nil {
		return nil, false, fmt.Errorf("failed to save preference question: %w", err)
	}
	return &ChatResponse{
		Response:          text,
		TotalQuestions:    defaultTargetQuestions,
		AnsweredQuestions: countUserAnswers(history),
		JobCategoryID:     job.jobCategoryID,
	}, consumed, nil
}

// startPreference は、それまでの自由入力から希望を拾って始める。拾えたものがあれば確認から。
func startPreference(req ChatRequest, history []models.ChatMessage) *models.ChatSessionPreference {
	var said []string
	for _, m := range history {
		if m.Role == "user" {
			said = append(said, m.Content)
		}
	}
	text := strings.Join(said, "\n")
	pref := &models.ChatSessionPreference{SessionID: req.SessionID, UserID: req.UserID}
	if v := jobpref.ExtractIndustries(text); len(v) > 0 {
		pref.Industries = jobpref.JoinStored(v)
	}
	if v := jobpref.ExtractPrefectures(text); len(v) > 0 {
		pref.Prefectures = jobpref.JoinStored(v)
	}
	if pref.Industries != "" || pref.Prefectures != "" {
		pref.Asking = askConfirm
	} else {
		pref.Asking = nextPreferenceQuestion(pref)
	}
	return pref
}

func applyPreferenceAnswer(pref *models.ChatSessionPreference, answer string) {
	switch pref.Asking {
	case askConfirm:
		if isCorrection(answer) {
			pref.Industries, pref.Prefectures = "", ""
		}
	case askIndustry:
		pref.Industries = jobpref.JoinStored(parseChoiceAnswer(answer, industryChoices, jobpref.ExtractIndustries))
	case askLocation:
		pref.Prefectures = jobpref.JoinStored(parseChoiceAnswer(answer, locationChoices, jobpref.ExtractPrefectures))
	}
	pref.Asking = nextPreferenceQuestion(pref)
}

// nextPreferenceQuestion は、まだ聞いていない項目。聞き終わりなら空。
func nextPreferenceQuestion(pref *models.ChatSessionPreference) string {
	switch {
	case pref.Industries == "":
		return askIndustry
	case pref.Prefectures == "":
		return askLocation
	}
	return ""
}

// isCorrection は、確認に「直す」と答えたか。
func isCorrection(answer string) bool {
	a := strings.TrimSpace(answer)
	return choiceNumber(a) == 2 || strings.Contains(a, "直") || strings.Contains(a, "違")
}

// parseChoiceAnswer は選択肢の番号か文章を希望にする。「こだわらない」（最後の番号）や読めない答えは nil（こだわらない）。
func parseChoiceAnswer(answer string, choices []string, extract func(string) []string) []string {
	a := strings.TrimSpace(answer)
	if n := choiceNumber(a); n >= 1 && n <= len(choices) {
		return []string{choices[n-1]}
	} else if n == len(choices)+1 {
		return nil
	}
	if jobpref.IsNoPreference(a) {
		return nil
	}
	return extract(a)
}

// choiceNumber は「2」「2: 理由」の番号。番号でなければ 0。
func choiceNumber(a string) int {
	head, _, _ := strings.Cut(a, ":")
	n, err := strconv.Atoi(strings.TrimSpace(head))
	if err != nil {
		return 0
	}
	return n
}

func (s *ChatService) preferenceQuestion(ctx context.Context, pref *models.ChatSessionPreference, jobCategoryID uint) string {
	switch pref.Asking {
	case askConfirm:
		var lines []string
		if jobCategoryID != 0 {
			lines = append(lines, "職種: "+s.getJobCategoryName(ctx, jobCategoryID))
		}
		if v := jobpref.SplitStored(pref.Industries); len(v) > 0 {
			lines = append(lines, "分野: "+strings.Join(v, "、"))
		}
		if v := jobpref.SplitStored(pref.Prefectures); len(v) > 0 {
			lines = append(lines, "勤務地: "+strings.Join(v, "、"))
		}
		return "最初の内容から、希望をこう受け取りました。合っていますか？\n\n" + strings.Join(lines, "\n") + "\n\n1. 合っている\n2. 直す"
	case askIndustry:
		return "事業の分野で希望はありますか？近いものを選んでください。\n\n" + numbered(industryChoices) +
			"\n\n選んだ分野に合う企業を先に並べます。合わない企業も、下に分けて表示します。ほかの分野や複数の分野は、文章で答えても構いません。"
	default:
		return "働きたい地域の希望はありますか？\n\n" + numbered(locationChoices) +
			"\n\n選んだ地域の企業を先に並べます。合わない企業も、下に分けて表示します。ほかの都道府県や複数の地域は、文章で答えても構いません。"
	}
}

// numbered は選択肢を「1. ○○」の行にし、最後に「こだわらない」を付ける（画面がボタンにする形式）。
func numbered(choices []string) string {
	lines := make([]string, 0, len(choices)+1)
	for i, c := range choices {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, c))
	}
	lines = append(lines, fmt.Sprintf("%d. こだわらない", len(choices)+1))
	return strings.Join(lines, "\n")
}

// jobCategoryIDByCode は職種マスタのコードから ID を引く。無ければ 0。
func (s *ChatService) jobCategoryIDByCode(ctx context.Context, code string) uint {
	if code == "" || s.jobCategoryRepo == nil {
		return 0
	}
	all, err := s.jobCategoryRepo.FindAll(ctx)
	if err != nil {
		log.Printf("[Preference] job categories unavailable: %v\n", err)
		return 0
	}
	for _, c := range all {
		if c.Code == code {
			return c.ID
		}
	}
	return 0
}
