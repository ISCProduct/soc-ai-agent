package chat

import (
	"Backend/internal/jobpref"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
)

// 本人の希望（分野・勤務地）の聞き取り（SOCAIAGENT-850。Figma 案A）。
//
// 職種が決まった直後に1回だけ始める。相談の自由入力（職種を聞く前に書いたもの）から辞書で拾えた希望は
// 確認だけにし、拾えなかった項目だけを選択式（「こだわらない」付き）で聞く。増える質問は最大 2 問
// （確認＋1項目、または分野＋勤務地）。次のときだけ確認や聞き直しが増える。
//   - 自由入力から拾った職種は必ず確認に含め、「直す」なら職種から聞き直す
//   - 選択肢の質問に文章で答えたら、受け取った内容を確認する
//   - 読み取れなかったら1回だけ聞き直す。確認に「合っている」「直す」以外で答えたら確認し直し、2回続いたら「直す」にする
// 抽出は辞書とルールだけで、外部 LLM には送らない。ログに本文を出さない。
// 希望への答えは診断の回答ではないので、採点・妥当性判定・回答数に入れない。

// preferenceStore は希望の保存先（repositories.ChatSessionPreferenceRepository）。未設定なら聞かない。
type preferenceStore interface {
	Find(ctx context.Context, userID uint, sessionID string) (*models.ChatSessionPreference, error)
	Save(ctx context.Context, p *models.ChatSessionPreference) error
}

// SetPreferenceStore は、希望の聞き取りを有効にする。
func (s *ChatService) SetPreferenceStore(p preferenceStore) { s.prefStore = p }

func (s *ChatService) preferenceEnabled() bool { return s.prefStore != nil && jobpref.Enabled() }

// いま聞いている質問（chat_session_preferences.asking）。
const (
	askConfirm         = "confirm"          // 自由入力から拾った分野・勤務地の確認
	askConfirmJob      = "confirm_job"      // 自由入力から拾った職種（と分野・勤務地）の確認。「直す」で職種から聞き直す
	askConfirmIndustry = "confirm_industry" // 文章で答えた分野の確認
	askConfirmLocation = "confirm_location" // 文章で答えた勤務地の確認
	askIndustry        = "industry"
	askIndustryRetry   = "industry_retry"
	askLocation        = "location"
	askLocationRetry   = "location_retry"
	askJob             = "job" // 職種の聞き直しの答え待ち
)

// 選択肢に出す分野と地域。ほかは文章で答えてもらい、辞書で拾う。
var (
	industryChoices = []string{"IT・ソフトウェア", "金融・保険", "製造業", "医療・福祉", "広告・メディア"}
	locationChoices = []string{"東京都", "神奈川県", "大阪府", "愛知県", "福岡県"}
)

// 希望の質問の書き出し。これで始まる質問への答えは、診断の回答として数えない（shared.DiagnosisMessages・再計算）。
const (
	leadConfirm       = shared.PreferenceLeadConfirm
	leadConfirmAnswer = shared.PreferenceLeadConfirmAnswer
	leadConfirmAgain  = shared.PreferenceLeadConfirmAgain
	leadIndustry      = shared.PreferenceLeadIndustry
	leadLocation      = shared.PreferenceLeadLocation
	leadRetry         = shared.PreferenceLeadRetry
	leadJobAgain      = "わかりました。職種から聞き直します。"
)

// handlePreferenceStep は希望の聞き取りを1ターン進める。
// resp を返したら、そのターンの応答にする。consumed は、この回答が希望への答えだったか
// （診断の回答として採点・妥当性判定しない。希望を読めないときも会話の直前の質問で決める）。
// 読み書きに失敗しても診断は続ける（推薦は従来の並びになる）。
func (s *ChatService) handlePreferenceStep(ctx context.Context, req ChatRequest, history []models.ChatMessage, job *jobCategoryResolutionResult) (*ChatResponse, bool, error) {
	// 希望の質問への答えかは会話で決める。希望を読めない・質問のあとに切り戻した場合も採点しない（診断へは進む）
	answeredPreference := shared.IsPreferenceQuestion(lastAssistantContent(history))
	if !s.preferenceEnabled() {
		return nil, answeredPreference, nil
	}
	pref, err := s.prefStore.Find(ctx, req.UserID, req.SessionID)
	if err != nil {
		log.Printf("[Preference] load failed: %v\n", err)
		return nil, answeredPreference, nil
	}
	consumed := false
	prefix := ""
	var undo func()
	switch {
	case pref == nil && job.jobJustResolved:
		pref = s.startPreference(ctx, req, history, job.jobFromFreeText)
	case pref != nil && pref.Asking == askJob:
		if !job.jobJustResolved {
			// 職種が決まらないまま診断の質問へ進む。聞き直しを終えないと、画面の職種を無視し続ける
			pref.Asking = ""
			break
		}
		pref.Asking = nextPreferenceQuestion(pref)
	case pref != nil && pref.Asking != "" && !answeredPreference:
		// 希望を読めなかったターンに診断へ進んでいた。この発言は診断の答えなので、残っていた質問を終える。
		// 確認前に拾っただけの値は確かめられないので消す（推薦の段に使わない）
		switch pref.Asking {
		case askConfirm, askConfirmJob:
			pref.Industries, pref.Prefectures = "", ""
		case askConfirmIndustry:
			pref.Industries = ""
		case askConfirmLocation:
			pref.Prefectures = ""
		}
		pref.Asking = ""
	case pref != nil && pref.Asking != "":
		before := *pref
		prefix = applyPreferenceAnswer(pref, req.Message, askedConfirmAgain(history))
		consumed = true
		if undo, err = s.storePreferenceAnswer(ctx, req, &before, pref); err != nil {
			// 状態は進んでいない。診断へ進むと答えが宙に浮くので、同じ質問をもう一度聞く
			log.Printf("[Preference] answer not stored: %v\n", err)
			pref, prefix, undo = &before, "", nil
		}
	default:
		return nil, false, nil
	}
	if !consumed {
		if err := s.prefStore.Save(ctx, pref); err != nil {
			log.Printf("[Preference] save failed: %v\n", err)
			return nil, false, nil
		}
	}
	log.Printf("[Preference] session=%s asking=%s industries_set=%v prefectures_set=%v\n",
		req.SessionID, pref.Asking, pref.Industries != "", pref.Prefectures != "")
	if pref.Asking == "" {
		return nil, consumed, nil
	}

	jobCategoryID := job.jobCategoryID
	var text string
	if pref.Asking == askJob {
		jobCategoryID = 0
		text = leadJobAgain + "\n\n" + s.jobSelectionQuestion(ctx)
	} else {
		text = prefix + s.preferenceQuestion(ctx, pref, jobCategoryID)
	}
	if err := s.chatMessageRepo.Create(&models.ChatMessage{SessionID: req.SessionID, UserID: req.UserID, Role: "assistant", Content: text}); err != nil {
		if undo != nil {
			// 次の質問を出せないのに状態だけ進めると、再送した答えを次の項目に当ててしまう
			undo()
		}
		return nil, false, fmt.Errorf("failed to save preference question: %w", err)
	}
	return &ChatResponse{
		Response:          text,
		TotalQuestions:    defaultTargetQuestions,
		AnsweredQuestions: countUserAnswers(history),
		JobCategoryID:     jobCategoryID,
	}, consumed, nil
}

// storePreferenceAnswer は、答えを反映した希望を保存する。自由入力の職種を「直す」なら、先に職種を消す
// （消せないまま職種の聞き直しに入ると、保存済みの古い職種で診断が進む）。保存に失敗したら職種を戻す。
// 返す undo は、保存したあとで次の質問を出せなかったときに、答える前の状態へ戻す。
func (s *ChatService) storePreferenceAnswer(ctx context.Context, req ChatRequest, before, pref *models.ChatSessionPreference) (func(), error) {
	clearJob := before.Asking == askConfirmJob && pref.Asking == askJob && s.conversationContextRepo != nil
	var oldJobID uint
	restoreJob := func() {
		if !clearJob {
			return
		}
		if err := s.conversationContextRepo.SetJobCategoryID(req.UserID, req.SessionID, oldJobID); err != nil {
			log.Printf("[Preference] failed to restore job category: %v\n", err)
		}
	}
	if clearJob {
		id, err := s.conversationContextRepo.GetJobCategoryID(req.SessionID)
		if err != nil {
			return nil, fmt.Errorf("load job category: %w", err)
		}
		oldJobID = id
		if err := s.conversationContextRepo.SetJobCategoryID(req.UserID, req.SessionID, 0); err != nil {
			return nil, fmt.Errorf("clear job category: %w", err)
		}
	}
	if err := s.prefStore.Save(ctx, pref); err != nil {
		restoreJob()
		return nil, fmt.Errorf("save preference: %w", err)
	}
	return func() {
		if err := s.prefStore.Save(ctx, before); err != nil {
			log.Printf("[Preference] failed to restore preference: %v\n", err)
		}
		restoreJob()
	}, nil
}

// lastAssistantContent は、会話で最後の assistant の発言。
func lastAssistantContent(history []models.ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" {
			return history[i].Content
		}
	}
	return ""
}

// startPreference は、相談の自由入力（職種を聞く前に書いたもの）から希望を拾って始める。
// 職種の回答（「Webエンジニア」など）は分野の抽出に使わない。自由入力から職種を拾ったときは必ず確認する。
func (s *ChatService) startPreference(ctx context.Context, req ChatRequest, history []models.ChatMessage, jobFromFreeText bool) *models.ChatSessionPreference {
	text := ""
	if jobFromFreeText {
		text = req.Message
	} else if s.consultIntentIsFree(req.SessionID) {
		text = firstUserMessage(history)
	}
	pref := &models.ChatSessionPreference{SessionID: req.SessionID, UserID: req.UserID}
	if v := jobpref.ExtractIndustries(text); len(v) > 0 {
		pref.Industries = jobpref.JoinStored(v)
	}
	if v := jobpref.ExtractPrefectures(text); len(v) > 0 {
		pref.Prefectures = jobpref.JoinStored(v)
	}
	switch {
	case jobFromFreeText:
		pref.Asking = askConfirmJob
	case pref.Industries != "" || pref.Prefectures != "":
		pref.Asking = askConfirm
	default:
		pref.Asking = nextPreferenceQuestion(pref)
	}
	return pref
}

func (s *ChatService) consultIntentIsFree(sessionID string) bool {
	if s.conversationContextRepo == nil {
		return false
	}
	intent, err := s.conversationContextRepo.GetConsultIntent(sessionID)
	if err != nil {
		log.Printf("[Preference] consult intent unavailable: %v\n", err)
		return false
	}
	return intent == ConsultIntentFree
}

func firstUserMessage(history []models.ChatMessage) string {
	for _, m := range history {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

// askedConfirmAgain は、直前の質問が確認の聞き直し（1回目の答えが読み取れなかった）か。
func askedConfirmAgain(history []models.ChatMessage) bool {
	return strings.HasPrefix(lastAssistantContent(history), leadConfirmAgain)
}

// applyPreferenceAnswer は答えを反映し、次に聞くことを決める。返す文字列は次の質問の前に添える一言。
// 確認への答えが2回続けて読み取れなければ「直す」として聞き直す（確認を繰り返さない）。
func applyPreferenceAnswer(pref *models.ChatSessionPreference, answer string, askedAgain bool) string {
	switch pref.Asking {
	case askConfirm, askConfirmJob, askConfirmIndustry, askConfirmLocation:
		result := confirmAnswer(answer)
		if result == confirmUnclear && askedAgain {
			// 職種の確認は、読み取れないだけで確かめた職種を消さない（職種以外は聞き直しに倒す）。
			// ただし否定の語があれば（「職種が違うんです」）職種から聞き直す
			if pref.Asking == askConfirmJob && !containsAny(answer, confirmNegations) {
				result = confirmYes
			} else {
				result = confirmNo
			}
		}
		switch result {
		case confirmYes:
			pref.Asking = nextPreferenceQuestion(pref)
		case confirmNo:
			switch pref.Asking {
			case askConfirmIndustry:
				pref.Industries, pref.Asking = "", askIndustry
			case askConfirmLocation:
				pref.Prefectures, pref.Asking = "", askLocation
			case askConfirmJob:
				// 職種は storePreferenceAnswer で消す（消せなければ状態を進めない）
				pref.Industries, pref.Prefectures, pref.Asking = "", "", askJob
			default:
				pref.Industries, pref.Prefectures = "", ""
				pref.Asking = nextPreferenceQuestion(pref)
			}
		default:
			return leadConfirmAgain + "\n\n"
		}
	case askIndustry, askIndustryRetry:
		return applyItemAnswer(pref, answer, &pref.Industries, industryChoices, jobpref.ExtractIndustries, askIndustryRetry, askConfirmIndustry)
	case askLocation, askLocationRetry:
		return applyItemAnswer(pref, answer, &pref.Prefectures, locationChoices, jobpref.ExtractPrefectures, askLocationRetry, askConfirmLocation)
	}
	return ""
}

// applyItemAnswer は分野・勤務地の答えを反映する。
// 番号・「こだわらない」はそのまま決める。文章から拾えたら確認する。読み取れなければ1回だけ聞き直し、2回目は「こだわらない」。
func applyItemAnswer(pref *models.ChatSessionPreference, answer string, field *string, choices []string, extract func(string) []string, retry, confirm string) string {
	values, chosen := parseChoiceAnswer(answer, choices, extract)
	switch {
	case chosen:
		*field = jobpref.JoinStored(values)
		pref.Asking = nextPreferenceQuestion(pref)
	case len(values) > 0:
		*field = jobpref.JoinStored(values)
		pref.Asking = confirm
	case pref.Asking != retry:
		pref.Asking = retry
		return leadRetry + "一覧から選ぶか、「こだわらない」と答えてください。\n\n"
	default:
		*field = jobpref.Any
		pref.Asking = nextPreferenceQuestion(pref)
	}
	return ""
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

type confirmResult int

const (
	confirmUnclear confirmResult = iota
	confirmYes
	confirmNo
)

// confirmAnswer は確認への答え。番号（1/2）か、「合っている」「直す」などで始まる答えだけを受け取る。
// 否定の語を含む答え（「はい、違います」「大丈夫じゃない」）は「合っている」にしない。
func confirmAnswer(answer string) confirmResult {
	a := strings.TrimSpace(answer)
	switch choiceNumber(a) {
	case 1:
		return confirmYes
	case 2:
		return confirmNo
	}
	// 肯定の意味の言い回し（「違いはない」「間違いありません」）は、否定語の部分一致より先に見る。
	// 言い回しを除いた残りに否定・訂正の語があれば（「違いはないけど勤務地は違います」）確定しない
	rest, positive := a, false
	// 「問題な」だけで見ると「問題なのは勤務地です」に当たるので、否定形（〜ない・〜なく・〜なし・〜ありません）まで含めて照合する。
	// 長い言い回しを先に消す（「間違いない」を「違いない」で先に消すと「間」が残るが、否定語ではないので結果は同じ）
	for _, p := range []string{
		"違いはない", "違いはなく", "違いはありません",
		"間違いない", "間違いなく", "間違いなし", "間違いありません",
		"まちがいない", "まちがいなく", "まちがいありません",
		"違いない", "違いなく", "違いありません", "ちがいない", "ちがいありません",
		"問題ない", "問題なく", "問題なし", "問題ありません",
		"相違ない", "相違なく", "相違ありません",
	} {
		if strings.Contains(rest, p) {
			positive = true
			rest = strings.ReplaceAll(rest, p, "")
		}
	}
	if positive {
		if containsAny(rest, confirmNegations) {
			return confirmUnclear
		}
		return confirmYes
	}
	for _, p := range []string{"直す", "直し", "違う", "違います", "ちがう", "ちがいます", "いいえ"} {
		if strings.HasPrefix(a, p) {
			return confirmNo
		}
	}
	if containsAny(a, confirmNegations) {
		return confirmUnclear
	}
	lower := strings.ToLower(a)
	// 「合っていません」「合ってない」は前方一致しない（〜ます／〜る で区切る）
	for _, p := range []string{
		"合っている", "合ってる", "合っています", "合ってます", "合っております",
		"あっている", "あってる", "あっています", "あってます", "あっております",
		"はい", "ok", "ｏｋ", "大丈夫",
	} {
		if strings.HasPrefix(lower, p) {
			return confirmYes
		}
	}
	return confirmUnclear
}

// confirmNegations は、確認への答えに含まれると「合っている」にしない語。
var confirmNegations = []string{"違", "ちが", "直", "いいえ", "じゃな", "ではな", "くない", "あります"}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// parseChoiceAnswer は答えを希望にする。chosen は番号か「こだわらない」で決まったか（確認しない）。
// 文章は先に抽出し、何も拾えなかったときだけ「こだわらない」かを見る（「東京ならどこでも」→ 東京都）。
func parseChoiceAnswer(answer string, choices []string, extract func(string) []string) (values []string, chosen bool) {
	a := strings.TrimSpace(answer)
	if n := choiceNumber(a); n >= 1 && n <= len(choices) {
		return []string{choices[n-1]}, true
	} else if n == len(choices)+1 {
		return nil, true
	}
	if v := extract(a); len(v) > 0 {
		return v, false
	}
	if jobpref.IsNoPreference(a) {
		return nil, true
	}
	return nil, false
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

func confirmLines(lines ...string) string {
	return strings.Join(lines, "\n") + "\n\n1. 合っている\n2. 直す"
}

func (s *ChatService) preferenceQuestion(ctx context.Context, pref *models.ChatSessionPreference, jobCategoryID uint) string {
	industries := strings.Join(jobpref.SplitStored(pref.Industries), "、")
	prefectures := strings.Join(jobpref.SplitStored(pref.Prefectures), "、")
	switch pref.Asking {
	case askConfirm, askConfirmJob:
		var lines []string
		if pref.Asking == askConfirmJob && jobCategoryID != 0 {
			lines = append(lines, "職種: "+s.getJobCategoryName(ctx, jobCategoryID))
		}
		if industries != "" {
			lines = append(lines, "分野: "+industries)
		}
		if prefectures != "" {
			lines = append(lines, "勤務地: "+prefectures)
		}
		return leadConfirm + "合っていますか？\n\n" + confirmLines(lines...)
	case askConfirmIndustry:
		return leadConfirmAnswer + "合っていますか？\n\n" + confirmLines("分野: "+industries)
	case askConfirmLocation:
		return leadConfirmAnswer + "合っていますか？\n\n" + confirmLines("勤務地: "+prefectures)
	case askIndustry, askIndustryRetry:
		return leadIndustry + "近いものを選んでください。\n\n" + numbered(industryChoices) +
			"\n\n選んだ分野に合う企業を先に並べます。合わない企業も、下に分けて表示します。ほかの分野や複数の分野は、文章で答えても構いません。"
	default:
		return leadLocation + "\n\n" + numbered(locationChoices) +
			"\n\n選んだ地域に本社がある企業を先に並べます。合わない企業も、下に分けて表示します。ほかの都道府県や複数の地域は、文章で答えても構いません。"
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

// jobSelectionQuestion は職種の質問（聞き直し用）。作れなければ固定の文。
func (s *ChatService) jobSelectionQuestion(ctx context.Context) string {
	if s.jobValidator != nil {
		if q, err := s.jobValidator.GenerateJobSelectionQuestion(ctx); err == nil {
			return q
		}
	}
	return "どの職種に興味がありますか？職種名で答えても構いません。まだ決めていない場合は、そう答えてください。"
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

// awaitingJobAnswer は、自由入力の職種を「直す」と言われ、職種の聞き直しの答えを待っているか。
// このあいだは画面が覚えている古い職種（job_category_id）を使わない。
func (s *ChatService) awaitingJobAnswer(ctx context.Context, req ChatRequest) bool {
	if !s.preferenceEnabled() {
		return false
	}
	pref, err := s.prefStore.Find(ctx, req.UserID, req.SessionID)
	if err != nil {
		// 聞き直し中か分からない。画面の職種で上書きせず、セッションに保存済みの職種を使う
		log.Printf("[Preference] load failed: %v\n", err)
		return true
	}
	return pref != nil && pref.Asking == askJob
}
