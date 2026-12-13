package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/jobpref"
	"Backend/internal/models"
	"Backend/internal/services/shared"
)

type memPrefStore struct {
	rows    map[string]*models.ChatSessionPreference
	findErr error
	saveErr error
}

func newMemPrefStore() *memPrefStore {
	return &memPrefStore{rows: map[string]*models.ChatSessionPreference{}}
}

func (m *memPrefStore) Find(_ context.Context, userID uint, sessionID string) (*models.ChatSessionPreference, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	if p, ok := m.rows[sessionID]; ok && p.UserID == userID {
		cp := *p
		return &cp, nil
	}
	return nil, nil
}

func (m *memPrefStore) Save(_ context.Context, p *models.ChatSessionPreference) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	cp := *p
	m.rows[p.SessionID] = &cp
	return nil
}

type prefJobRepo struct{ intentJobRepo }

func (prefJobRepo) FindAll(context.Context) ([]models.JobCategory, error) {
	return []models.JobCategory{{ID: 1, Code: "ENG", Name: "エンジニア"}, {ID: 3, Code: "ENG-WEB", Name: "Webエンジニア"}}, nil
}

func (prefJobRepo) FindByID(_ context.Context, id uint) (*models.JobCategory, error) {
	if id == 3 {
		return &models.JobCategory{ID: 3, Code: "ENG-WEB", Name: "Webエンジニア"}, nil
	}
	return nil, errors.New("not found")
}

// prefCtxRepo は、保存した職種を覚える会話コンテキスト。
type prefCtxRepo struct {
	intentCtxRepo
	jobIDs []uint
	setErr error
}

func (r *prefCtxRepo) GetJobCategoryID(string) (uint, error) {
	if len(r.jobIDs) == 0 {
		return 0, nil
	}
	return r.jobIDs[len(r.jobIDs)-1], nil
}

func (r *prefCtxRepo) SetJobCategoryID(_ uint, _ string, id uint) error {
	if r.setErr != nil {
		return r.setErr
	}
	r.jobIDs = append(r.jobIDs, id)
	return nil
}

func newPrefService(store *memPrefStore, consultIntent string) (*ChatService, *prefCtxRepo, *intentMsgRepo) {
	ctxRepo, msgs := &prefCtxRepo{intentCtxRepo: intentCtxRepo{intent: consultIntent}}, &intentMsgRepo{}
	s := &ChatService{
		conversationContextRepo: ctxRepo,
		chatMessageRepo:         msgs,
		jobCategoryRepo:         prefJobRepo{},
		jobValidator:            &JobCategoryValidator{jobCategoryRepo: prefJobRepo{}},
	}
	s.SetPreferenceStore(store)
	return s, ctxRepo, msgs
}

// 受け入れ条件1: 最初の自由入力に「バックエンド」「東京」があれば、職種を一から聞き直さない（確認はする）。
func TestResolveJobCategory_ConsultFreeTextWithJob(t *testing.T) {
	s, ctxRepo, _ := newPrefService(newMemPrefStore(), "")
	req := ChatRequest{UserID: 1, SessionID: "s1", Message: "バックエンドの仕事がしたいです。東京で働きたいです。", ConsultIntent: ConsultIntentFree}
	got, err := s.resolveJobCategoryForChat(context.Background(), req, []models.ChatMessage{{Role: "user", Content: req.Message}})
	if err != nil {
		t.Fatal(err)
	}
	if got.earlyResponse != nil {
		t.Fatalf("職種を聞き直さない: %q", got.earlyResponse.Response)
	}
	if got.jobCategoryID != 3 || !got.jobJustResolved || !got.jobFromFreeText {
		t.Fatalf("自由入力の職種を使う: %+v", got)
	}
	if len(ctxRepo.jobIDs) != 1 || ctxRepo.jobIDs[0] != 3 || len(ctxRepo.intentSet) != 1 || ctxRepo.intentSet[0] != ConsultIntentFree {
		t.Fatalf("職種と意図を保存する: jobs=%v intents=%v", ctxRepo.jobIDs, ctxRepo.intentSet)
	}
}

// 職種が拾えない・否定・系統が割れる自由入力と、切り戻し中は、従来どおり職種を聞く。
func TestResolveJobCategory_ConsultFreeTextWithoutJob(t *testing.T) {
	cases := []struct{ name, env, msg string }{
		{"職種が拾えない", "", "就活の進め方がわからない"},
		{"否定", "", "エンジニアにはなりたくない"},
		{"向いていない", "", "営業は向いていない。事務がいい"},
		{"系統が割れる", "", "商品開発の営業"},
		{"切り戻し中", "off", "バックエンドの仕事がしたい"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MATCHING_PREFERENCE_TIER", tt.env)
			s, ctxRepo, _ := newPrefService(newMemPrefStore(), "")
			req := ChatRequest{UserID: 1, SessionID: "s1", Message: tt.msg, ConsultIntent: ConsultIntentFree}
			got, err := s.resolveJobCategoryForChat(context.Background(), req, []models.ChatMessage{{Role: "user", Content: tt.msg}})
			if err != nil {
				t.Fatal(err)
			}
			if got.earlyResponse == nil || len(ctxRepo.jobIDs) != 0 {
				t.Fatalf("職種を聞くはず: %+v jobs=%v", got, ctxRepo.jobIDs)
			}
		})
	}
}

type prefTurn struct {
	msg          string
	job          *jobCategoryResolutionResult // nil なら職種は決まったまま（jobCategoryID=3）
	wantConsumed bool
	wantAsk      string // 返した質問に含まれる語。空なら質問を返さない（診断に進む）
}

type prefScenario struct {
	consultIntent string
	history       []models.ChatMessage // 聞き取りを始めるまでの会話
	first         *jobCategoryResolutionResult
	firstAsk      string
	turns         []prefTurn
}

func runPreference(t *testing.T, sc prefScenario) (*models.ChatSessionPreference, *prefCtxRepo, []models.ChatMessage) {
	t.Helper()
	store := newMemPrefStore()
	s, ctxRepo, msgs := newPrefService(store, sc.consultIntent)
	ctx := context.Background()
	history := append([]models.ChatMessage(nil), sc.history...)
	last := history[len(history)-1].Content

	resp, consumed, err := s.handlePreferenceStep(ctx, ChatRequest{UserID: 1, SessionID: "s1", Message: last}, history, sc.first)
	if err != nil || consumed || resp == nil || !strings.Contains(resp.Response, sc.firstAsk) {
		t.Fatalf("職種が決まったら希望を聞き始める（%q）: %+v %v %v", sc.firstAsk, resp, consumed, err)
	}
	history = append(history, models.ChatMessage{Role: "assistant", Content: resp.Response})
	for i, turn := range sc.turns {
		job := turn.job
		if job == nil {
			job = &jobCategoryResolutionResult{jobCategoryID: 3}
		}
		history = append(history, models.ChatMessage{Role: "user", Content: turn.msg})
		resp, consumed, err = s.handlePreferenceStep(ctx, ChatRequest{UserID: 1, SessionID: "s1", Message: turn.msg}, history, job)
		if err != nil {
			t.Fatal(err)
		}
		if consumed != turn.wantConsumed {
			t.Fatalf("turn %d (%q): consumed=%v", i, turn.msg, consumed)
		}
		if turn.wantAsk == "" {
			if resp != nil {
				t.Fatalf("turn %d: 質問を返さないはず: %q", i, resp.Response)
			}
			continue
		}
		if resp == nil || !strings.Contains(resp.Response, turn.wantAsk) {
			t.Fatalf("turn %d (%q): %q を聞くはず: %+v", i, turn.msg, turn.wantAsk, resp)
		}
		history = append(history, models.ChatMessage{Role: "assistant", Content: resp.Response})
	}
	assistant := 0
	for _, m := range history {
		if m.Role == "assistant" {
			assistant++
		}
	}
	if want := assistant - countAssistant(sc.history); len(msgs.created) != want {
		t.Fatalf("聞いた質問を会話に保存する: %d 件 want %d", len(msgs.created), want)
	}
	return store.rows["s1"], ctxRepo, history
}

// prefQuestionFor は、asking の状態で直前に出している希望の質問（答えは必ず質問のあとに来る）。
func prefQuestionFor(asking string) models.ChatMessage {
	if strings.HasPrefix(asking, "confirm") {
		return assistant(leadConfirm + "合っていますか？")
	}
	return assistant(leadIndustry)
}

func countAssistant(h []models.ChatMessage) int {
	n := 0
	for _, m := range h {
		if m.Role == "assistant" {
			n++
		}
	}
	return n
}

var (
	resolvedFromFree = &jobCategoryResolutionResult{jobCategoryID: 3, jobJustResolved: true, jobFromFreeText: true}
	resolvedByAnswer = &jobCategoryResolutionResult{jobCategoryID: 3, jobJustResolved: true}
	user             = func(s string) models.ChatMessage { return models.ChatMessage{Role: "user", Content: s} }
	assistant        = func(s string) models.ChatMessage { return models.ChatMessage{Role: "assistant", Content: s} }
	jobQuestion      = assistant("どの職種に興味がありますか？\n1. エンジニア\n2. 営業")
)

func TestPreferenceStep_Flows(t *testing.T) {
	t.Run("自由入力の職種と勤務地を確認し、分野だけ聞く（増える質問は2問）", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			history: []models.ChatMessage{user("バックエンドの仕事がしたいです。東京で働きたいです。")},
			first:   resolvedFromFree, firstAsk: "職種: Webエンジニア",
			turns: []prefTurn{{"1", nil, true, leadIndustry}, {"1", nil, true, ""}},
		})
		if got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" || got.Asking != "" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("職種の回答（Webエンジニア）は分野の抽出に使わない", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			history: []models.ChatMessage{jobQuestion, user("Webエンジニア")},
			first:   resolvedByAnswer, firstAsk: leadIndustry,
			turns: []prefTurn{
				{"こだわらない", nil, true, leadLocation},
				{"大阪か兵庫で働きたい", nil, true, "勤務地: 大阪府、兵庫県"}, // 文章の答えは確認する
				{"合っている", nil, true, ""},
			},
		})
		if got.Industries != jobpref.Any || got.Prefectures != "大阪府,兵庫県" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("相談の自由入力から拾った分野・勤務地を、職種を選んだあとに確認する（1問）", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			consultIntent: ConsultIntentFree,
			history:       []models.ChatMessage{user("東京のSaaSの会社で働きたい"), jobQuestion, user("1")},
			first:         resolvedByAnswer, firstAsk: "分野: IT・ソフトウェア",
			turns: []prefTurn{{"合っている", nil, true, ""}},
		})
		if got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("自由入力の職種を直すと、職種も消して職種の質問に戻る", func(t *testing.T) {
		got, ctxRepo, _ := runPreference(t, prefScenario{
			history: []models.ChatMessage{user("バックエンドで東京")},
			first:   resolvedFromFree, firstAsk: "職種: Webエンジニア",
			turns: []prefTurn{
				{"2", nil, true, "どの職種"},
				{"エンジニア", &jobCategoryResolutionResult{jobCategoryID: 1, jobJustResolved: true}, false, leadIndustry},
				{"2", nil, true, leadLocation},
				{"6", nil, true, ""},
			},
		})
		if ctxRepo.jobIDs[len(ctxRepo.jobIDs)-1] != 0 {
			t.Fatalf("職種を消す: %v", ctxRepo.jobIDs)
		}
		if got.Industries != "金融・保険" || got.Prefectures != jobpref.Any {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("抽出を先に見る（東京ならどこでも → 東京都）", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			history: []models.ChatMessage{jobQuestion, user("Webエンジニア")},
			first:   resolvedByAnswer, firstAsk: leadIndustry,
			turns: []prefTurn{{"6", nil, true, leadLocation}, {"東京ならどこでも", nil, true, "勤務地: 東京都"}, {"1", nil, true, ""}},
		})
		if got.Prefectures != "東京都" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("読み取れなければ1回だけ聞き直し、2回目はこだわらない", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			history: []models.ChatMessage{jobQuestion, user("Webエンジニア")},
			first:   resolvedByAnswer, firstAsk: leadIndustry,
			turns: []prefTurn{
				{"ふつうの会社", nil, true, leadRetry},
				{"よくわからない会社", nil, true, leadLocation},
				{"6", nil, true, ""},
			},
		})
		if got.Industries != jobpref.Any {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("質問文どおり「合っています」と答えたら1回で確定する", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			consultIntent: ConsultIntentFree,
			history:       []models.ChatMessage{user("東京のIT企業"), jobQuestion, user("1")},
			first:         resolvedByAnswer, firstAsk: leadConfirm,
			turns: []prefTurn{{"合っています", nil, true, ""}},
		})
		if got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" || got.Asking != "" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("確認に読み取れない答えが2回続いたら、直すとして聞き直す", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			consultIntent: ConsultIntentFree,
			history:       []models.ChatMessage{user("東京のSaaSの会社で働きたい"), jobQuestion, user("1")},
			first:         resolvedByAnswer, firstAsk: leadConfirm,
			turns: []prefTurn{
				{"はい、違います", nil, true, leadConfirmAgain},
				{"うーん", nil, true, leadIndustry},
				{"2", nil, true, leadLocation},
				{"2", nil, true, ""},
			},
		})
		if got.Industries != "金融・保険" || got.Prefectures != "神奈川県" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("確認に合っている・直す以外で答えたら、もう一度確認する", func(t *testing.T) {
		got, _, _ := runPreference(t, prefScenario{
			consultIntent: ConsultIntentFree,
			history:       []models.ChatMessage{user("東京のSaaSの会社で働きたい"), jobQuestion, user("1")},
			first:         resolvedByAnswer, firstAsk: leadConfirm,
			turns: []prefTurn{
				{"大丈夫だと思うけど直すかも", nil, true, leadConfirmAgain},
				{"直す", nil, true, leadIndustry},
				{"1", nil, true, leadLocation},
				{"1", nil, true, ""},
			},
		})
		if got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" {
			t.Fatalf("%+v", got)
		}
	})
}

// 聞かない場合: 職種が決まった直後でない・聞き終わった・切り戻し中・読めない・保存できない（診断は続ける）。
func TestPreferenceStep_Skips(t *testing.T) {
	cases := []struct {
		name         string
		env          string
		store        *memPrefStore
		job          *jobCategoryResolutionResult
		wantConsumed bool
	}{
		{"職種が決まった直後でない", "", newMemPrefStore(), &jobCategoryResolutionResult{jobCategoryID: 3}, false},
		{"聞き終わった", "", &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 1, Industries: "*", Prefectures: "*"}}}, resolvedByAnswer, false},
		{"切り戻し中", "off", newMemPrefStore(), resolvedByAnswer, false},
		{"読めない", "", &memPrefStore{findErr: errors.New("db")}, resolvedByAnswer, false},
		{"保存できない", "", &memPrefStore{rows: map[string]*models.ChatSessionPreference{}, saveErr: errors.New("db")}, resolvedByAnswer, false},
		{"他人のセッションの行は読まない", "", &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 2, Asking: askIndustry}}}, &jobCategoryResolutionResult{jobCategoryID: 3}, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MATCHING_PREFERENCE_TIER", tt.env)
			s, _, msgs := newPrefService(tt.store, "")
			resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "1"},
				[]models.ChatMessage{user("1")}, tt.job)
			if err != nil || resp != nil || consumed != tt.wantConsumed || len(msgs.created) != 0 {
				t.Fatalf("聞かないはず: %v consumed=%v %v", resp, consumed, err)
			}
		})
	}
}

// 希望への答えを保存できなかったら、状態は進んでいないので同じ質問をもう一度聞く（診断へ進まない）。
// 自由入力の職種を「直す」のに職種を消せなかったときも、同じ確認をもう一度聞く。
func TestPreferenceStep_ReasksWhenAnswerNotStored(t *testing.T) {
	cases := []struct {
		name    string
		asking  string
		msg     string
		saveErr error
		setErr  error
		wantAsk string
	}{
		{"答えを保存できない", askIndustry, "1", errors.New("db"), nil, leadIndustry},
		{"確認の答えを保存できない", askConfirmLocation, "1", errors.New("db"), nil, "勤務地: 東京都"},
		{"職種を消せない", askConfirmJob, "2", nil, errors.New("db"), "職種: Webエンジニア"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 1, Prefectures: "東京都", Asking: tt.asking}}}
			s, ctxRepo, msgs := newPrefService(store, "")
			ctxRepo.setErr = tt.setErr
			store.saveErr = tt.saveErr
			resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: tt.msg},
				[]models.ChatMessage{prefQuestionFor(tt.asking), user(tt.msg)}, &jobCategoryResolutionResult{jobCategoryID: 3})
			if err != nil || !consumed {
				t.Fatalf("答えは診断に回さない: consumed=%v err=%v", consumed, err)
			}
			if resp == nil || !strings.Contains(resp.Response, tt.wantAsk) || len(msgs.created) != 1 {
				t.Fatalf("同じ質問をもう一度聞くはず（%q）: %+v", tt.wantAsk, resp)
			}
			if got := store.rows["s1"]; got.Asking != tt.asking || got.Prefectures != "東京都" {
				t.Fatalf("状態を進めない: %+v", got)
			}
		})
	}
}

// 職種の聞き直しに職種が決まらないまま診断の質問へ進んだら、聞き直しを終える（古い職種の無視を続けない）。
func TestPreferenceStep_LeavesAskJobWhenJobNotResolved(t *testing.T) {
	for _, job := range []*jobCategoryResolutionResult{{}, {jobCategoryID: 1}} {
		store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 1, Asking: askJob}}}
		s, _, msgs := newPrefService(store, "")
		req := ChatRequest{UserID: 1, SessionID: "s1", Message: "うーん", JobCategoryID: 3}
		resp, consumed, err := s.handlePreferenceStep(context.Background(), req, []models.ChatMessage{user("うーん")}, job)
		if err != nil || resp != nil || consumed || len(msgs.created) != 0 {
			t.Fatalf("診断へ進む: %+v consumed=%v err=%v", resp, consumed, err)
		}
		if got := store.rows["s1"].Asking; got != "" {
			t.Fatalf("聞き直しを終えるはず: asking=%q", got)
		}
		if s.awaitingJobAnswer(context.Background(), req) {
			t.Fatal("次のターンは画面の職種を使う")
		}
	}
}

// 確認への答え: 否定語を含む答えは「合っている」にしない。OK・大丈夫は合っている、いいえは直す。
func TestConfirmAnswer(t *testing.T) {
	cases := []struct {
		in   string
		want confirmResult
	}{
		{"1", confirmYes}, {"2", confirmNo},
		{"合っている", confirmYes}, {"はい", confirmYes}, {"OK", confirmYes}, {"ok です", confirmYes}, {"大丈夫です", confirmYes},
		{"直す", confirmNo}, {"違います", confirmNo}, {"いいえ", confirmNo}, {"いいえ、違います", confirmNo},
		{"はい、違います", confirmUnclear}, {"はい、直したい", confirmUnclear}, {"大丈夫じゃない", confirmUnclear},
		{"大丈夫だと思うけど直すかも", confirmUnclear}, {"たぶん", confirmUnclear},
		// 肯定の意味の言い回しは「合っている」にする（否定語の部分一致で落とさない）
		{"違いはない", confirmYes}, {"違いないです", confirmYes}, {"間違いありません", confirmYes}, {"間違いないです", confirmYes},
		{"問題ないです", confirmYes}, {"問題ありません", confirmYes}, {"ＯＫ", confirmYes},
		// 肯定の言い回しの一部だけ・訂正の併記では確定しない
		{"問題あります", confirmUnclear}, {"間違いがあります", confirmUnclear}, {"間違いあります", confirmUnclear},
		{"違いはないけど勤務地は違います", confirmUnclear}, {"問題ないけど直したい", confirmUnclear},
		// 「問題な」「違いな」で始まるだけの言い回しは肯定にしない（「問題なのは勤務地です」）
		{"問題なのは勤務地です", confirmUnclear}, {"間違いなのは職種です", confirmUnclear}, {"違いなんて分からない", confirmUnclear},
		// 質問文どおりの言い回しは1回で「合っている」（SOCAIAGENT-850 原さんの指摘）。否定形は肯定にしない
		{"合っています", confirmYes}, {"合ってます", confirmYes}, {"合ってる", confirmYes}, {"合っております", confirmYes},
		{"あっています", confirmYes}, {"あってます", confirmYes},
		{"合っていません", confirmUnclear}, {"合ってません", confirmUnclear}, {"合っていない", confirmUnclear}, {"合っておりません", confirmUnclear},
		{"問題なく合っています", confirmYes}, {"問題なし", confirmYes}, {"違いありません", confirmYes}, {"相違ありません", confirmYes},
	}
	for _, tt := range cases {
		if got := confirmAnswer(tt.in); got != tt.want {
			t.Errorf("confirmAnswer(%q)=%v want %v", tt.in, got, tt.want)
		}
	}
}

// 職種の聞き直しを待つあいだは、画面が覚えている古い職種を使わない。
func TestResolveJobCategory_IgnoresClientJobWhileReasking(t *testing.T) {
	store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 1, Asking: askJob}}}
	s, ctxRepo, _ := newPrefService(store, "")
	s.jobValidator = nil // 職種の判定には入らない（直前の質問が職種の質問でない）
	got, err := s.resolveJobCategoryForChat(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "x", JobCategoryID: 3},
		[]models.ChatMessage{assistant("ほかの話"), user("x")})
	if err != nil {
		t.Fatal(err)
	}
	if got.jobCategoryID != 0 || len(ctxRepo.jobIDs) != 0 {
		t.Fatalf("古い職種を使わない: %+v jobs=%v", got, ctxRepo.jobIDs)
	}
}

// 希望への答えは、診断の回答数（進捗・目安の回答数）に数えない。
func TestCountUserAnswers_ExcludesPreferenceAnswers(t *testing.T) {
	history := []models.ChatMessage{
		assistant("どの職種に興味がありますか？"), user("エンジニア"),
		assistant(leadIndustry + "近いものを選んでください。\n1. IT"), user("1"),
		assistant(leadRetry + "一覧から選ぶか…\n\n" + leadLocation), user("x"),
		assistant("チームで働くのは好きですか？"), user("はい"),
	}
	if got := countUserAnswers(history); got != 2 {
		t.Fatalf("回答数=%d want 2", got)
	}
}

type recalcMsgRepo struct {
	repository.ChatMessageRepository
	msgs []models.ChatMessage
}

func (r recalcMsgRepo) FindBySessionIDForUser(string, uint) ([]models.ChatMessage, error) {
	return r.msgs, nil
}

// 再計算は希望への答えを採点しない（軸が無いので、以前はセッションごと再計算できなくなった）。
func TestRecalculateChatSession_SkipsPreferenceAnswers(t *testing.T) {
	s := &ChatService{chatMessageRepo: recalcMsgRepo{msgs: []models.ChatMessage{
		assistant(leadIndustry + "近いものを選んでください。\n\n1. IT・ソフトウェア\n2. 金融・保険"), user("1"),
		assistant(leadConfirm + "合っていますか？\n\n勤務地: 東京都\n\n1. 合っている\n2. 直す"), user("1"),
	}}}
	scores, err := s.RecalculateChatSession(context.Background(), 1, "s1")
	if err != nil || len(scores) != 0 {
		t.Fatalf("希望への答えは採点しない: %v %v", scores, err)
	}
}

// 希望の質問と答えのペアは、診断の材料（品質チェック・要約・質問生成）から除く。
// 相談の最初の自由入力・職種の答え・診断の答えは残す。
func TestDiagnosisMessages_ExcludesPreferencePairs(t *testing.T) {
	history := []models.ChatMessage{
		assistant("こんにちは。どんなことを相談したいですか？"), user("東京でWebの仕事がしたい"),
		assistant("どの職種に興味がありますか？"), user("エンジニア"),
		assistant(leadConfirm + "合っていますか？\n\n勤務地: 東京都\n\n1. 合っている\n2. 直す"), user("合っている"),
		assistant(leadIndustry + "近いものを選んでください。\n1. IT"), user("1"),
		assistant("チームで働くのは好きですか？"), user("はい、好きです"),
	}
	var got []string
	for _, m := range shared.DiagnosisMessages(history) {
		got = append(got, m.Content)
	}
	want := []string{"こんにちは。どんなことを相談したいですか？", "東京でWebの仕事がしたい", "どの職種に興味がありますか？", "エンジニア", "チームで働くのは好きですか？", "はい、好きです"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if texts := shared.DiagnosisUserTexts(history, len(history)); strings.Join(texts, "|") != "東京でWebの仕事がしたい|エンジニア|はい、好きです" {
		t.Fatalf("要約に渡す発言: %q", texts)
	}
}

// 自由入力の職種の確認で答えが2回読み取れなくても、確かめた職種は消さずに進む（2回目を「直す」に倒すのは職種以外の確認だけ）。
func TestApplyPreferenceAnswer_ConfirmJobUnclearTwiceKeepsJob(t *testing.T) {
	pref := &models.ChatSessionPreference{Asking: askConfirmJob, Industries: "IT・ソフトウェア", Prefectures: "東京都"}
	applyPreferenceAnswer(pref, "うーん", true)
	if pref.Asking == askJob {
		t.Fatalf("職種の聞き直しに入らない: asking=%q", pref.Asking)
	}
}

// 自由入力の職種の確認で、2回目の答えにも否定の語があれば職種から聞き直す（確かめた職種で確定しない）。
func TestApplyPreferenceAnswer_ConfirmJobNegatedTwiceReasksJob(t *testing.T) {
	pref := &models.ChatSessionPreference{Asking: askConfirmJob, Industries: "IT・ソフトウェア", Prefectures: "東京都"}
	if lead := applyPreferenceAnswer(pref, "職種が違います", false); lead != leadConfirmAgain+"\n\n" || pref.Asking != askConfirmJob {
		t.Fatalf("1回目は聞き直す: lead=%q asking=%q", lead, pref.Asking)
	}
	applyPreferenceAnswer(pref, "職種が違うんです", true)
	if pref.Asking != askJob {
		t.Fatalf("職種の聞き直しに入る: asking=%q", pref.Asking)
	}
}

// 文章で答えるべき質問の数え方に、希望の質問を入れない（診断の文章質問が窓から押し出されない）。
func TestShouldForceTextQuestion_IgnoresPreferenceQuestions(t *testing.T) {
	phase := &models.UserAnalysisProgress{QuestionsAsked: 1, Phase: &models.AnalysisPhase{PhaseName: "job_analysis"}}
	history := []models.ChatMessage{
		assistant("あなたが仕事で一番大切にしたいことを、具体的な経験とあわせて教えてください。"), user("人の役に立つこと"),
		assistant(leadIndustry + "\n1. IT・ソフトウェア\n2. 製造業"), user("1"),
	}
	if shouldForceTextQuestion(history, phase) {
		t.Fatal("直近の診断の質問は文章の質問なので、強制しない")
	}
}

// 希望の質問への答えは、希望を読めない・切り戻し中でも診断の回答として採点しない（診断へは進む）。
func TestPreferenceStep_AnswerToPreferenceQuestionNotScoredWhenStoreUnavailable(t *testing.T) {
	cases := []struct {
		name  string
		env   string
		store *memPrefStore
	}{
		{"読めない", "", &memPrefStore{findErr: errors.New("db")}},
		{"質問のあとに切り戻した", "off", newMemPrefStore()},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MATCHING_PREFERENCE_TIER", tt.env)
			s, _, msgs := newPrefService(tt.store, "")
			history := []models.ChatMessage{assistant(leadLocation + "\n\n1. 東京都"), user("1")}
			resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "1"}, history, &jobCategoryResolutionResult{jobCategoryID: 3})
			if err != nil || resp != nil || !consumed || len(msgs.created) != 0 {
				t.Fatalf("採点せず診断へ進むはず: %+v consumed=%v err=%v", resp, consumed, err)
			}
		})
	}
}

type failingMsgRepo struct{ intentMsgRepo }

func (failingMsgRepo) Create(*models.ChatMessage) error { return errors.New("db") }

// 次の質問を保存できなかったら、希望の状態と職種を答える前に戻す（再送した答えを次の項目に当てない）。
func TestPreferenceStep_RestoresStateWhenQuestionNotSaved(t *testing.T) {
	cases := []struct{ name, asking, msg string }{
		{"勤務地の答え（次は分野を聞く）", askLocation, "2"},
		{"自由入力の職種を直す", askConfirmJob, "2"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", UserID: 1, Prefectures: "東京都", Asking: tt.asking}}}
			s, ctxRepo, _ := newPrefService(store, "")
			ctxRepo.jobIDs = []uint{3}
			s.chatMessageRepo = &failingMsgRepo{}
			_, _, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: tt.msg},
				[]models.ChatMessage{prefQuestionFor(tt.asking), user(tt.msg)}, &jobCategoryResolutionResult{jobCategoryID: 3})
			if err == nil {
				t.Fatal("質問を保存できなければエラーにする")
			}
			if got := store.rows["s1"]; got.Asking != tt.asking || got.Industries != "" || got.Prefectures != "東京都" {
				t.Fatalf("状態を戻すはず: %+v", got)
			}
			if id, _ := ctxRepo.GetJobCategoryID("s1"); id != 3 {
				t.Fatalf("職種を戻すはず: %v", ctxRepo.jobIDs)
			}
		})
	}
}

// 希望を読めないときは、画面が覚えている職種でセッションの職種を上書きしない（職種の聞き直し中かもしれない）。
func TestResolveJobCategory_IgnoresClientJobWhenPreferenceUnreadable(t *testing.T) {
	s, ctxRepo, _ := newPrefService(&memPrefStore{findErr: errors.New("db")}, "")
	s.jobValidator = nil
	got, err := s.resolveJobCategoryForChat(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "x", JobCategoryID: 3},
		[]models.ChatMessage{assistant("ほかの話"), user("x")})
	if err != nil {
		t.Fatal(err)
	}
	if got.jobCategoryID != 0 || len(ctxRepo.jobIDs) != 0 {
		t.Fatalf("古い職種を保存しない: %+v jobs=%v", got, ctxRepo.jobIDs)
	}
}

// 直近N件の窓の先頭が希望への答えでも、窓の外の質問を見て除く（SOCAIAGENT-850）。
func TestDiagnosisWindow_ExcludesAnswerAtWindowStart(t *testing.T) {
	recent := []models.ChatMessage{
		assistant(leadLocation + "\n\n1. 東京都"), user("神奈川がいい"),
		assistant("チームで働くのは好きですか？"), user("はい、好きです"),
	}
	var got []string
	for _, m := range shared.DiagnosisWindow(recent, 3) {
		got = append(got, m.Content)
	}
	if strings.Join(got, "|") != "チームで働くのは好きですか？|はい、好きです" {
		t.Fatalf("got %q", got)
	}
	if n := len(shared.DiagnosisWindow(recent[2:], 3)); n != 2 {
		t.Fatalf("件数が窓より少なければそのまま: %d", n)
	}
}

type noValidationRepo struct {
	repository.SessionValidationRepository
}

func (noValidationRepo) GetOrCreate(string) (*models.SessionValidation, error) {
	return nil, errors.New("db")
}

// 無効回答への応答の回答数も、希望への答えを数えない（通常の応答と同じ countUserAnswers）。
func TestHandleInvalidAnswerFlow_AnsweredQuestionsExcludesPreferenceAnswers(t *testing.T) {
	phases := []models.AnalysisPhase{*charPhase(1, "interest_analysis", 3, 0)}
	s := &ChatService{
		sessionValidationRepo: noValidationRepo{},
		phaseRepo:             &charPhaseRepo{phases: phases},
		progressRepo:          &charProgressRepo{progresses: []models.UserAnalysisProgress{{ID: 10, PhaseID: 1, Phase: charPhase(1, "interest_analysis", 3, 0)}}},
	}
	history := []models.ChatMessage{
		jobQuestion, user("1"),
		assistant(leadIndustry + "\n1. IT"), user("1"),
		assistant(leadLocation + "\n1. 東京都"), user("1"),
		assistant("チームで働くのは好きですか？"), user("あ"),
	}
	resp, err := s.handleInvalidAnswerFlow(context.Background(), ChatRequest{UserID: 1, SessionID: "s1"}, history, "もう少し詳しく")
	if err != nil {
		t.Fatal(err)
	}
	if resp.AnsweredQuestions != 2 {
		t.Fatalf("AnsweredQuestions=%d want 2", resp.AnsweredQuestions)
	}
}

// 希望を読めなかったターンは診断へ進む。次の発言（診断の質問への答え）を、残っていた希望の質問の答えにしない。
// 確認前に拾っただけの分野・勤務地も、確かめられないので段に使わない（空に戻す）。
func TestPreferenceStep_StaleAskingAfterLoadFailure(t *testing.T) {
	cases := []struct {
		name   string
		row    models.ChatSessionPreference
		ask    string
		wantIn string
		wantPf string
	}{
		{"勤務地の質問", models.ChatSessionPreference{Industries: "IT・ソフトウェア", Asking: askLocation}, leadLocation + "\n\n1. 東京都", "IT・ソフトウェア", ""},
		{"確認（東京のIT企業）", models.ChatSessionPreference{Industries: "IT・ソフトウェア", Prefectures: "東京都", Asking: askConfirm}, leadConfirm + "合っていますか？", "", ""},
		{"文章で答えた勤務地の確認", models.ChatSessionPreference{Industries: "*", Prefectures: "東京都", Asking: askConfirmLocation}, leadConfirmAnswer + "合っていますか？", "*", ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			row := tt.row
			row.SessionID, row.UserID = "s1", 1
			store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": &row}, findErr: errors.New("db")}
			s, _, msgs := newPrefService(store, "")
			job := &jobCategoryResolutionResult{jobCategoryID: 3}
			history := []models.ChatMessage{assistant(tt.ask), user("2")}
			// 1ターン目: 希望を読めない。答えは採点しないが、診断へ進む
			if resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "2"}, history, job); err != nil || resp != nil || !consumed {
				t.Fatalf("1ターン目: %+v consumed=%v err=%v", resp, consumed, err)
			}
			// 2ターン目: 診断の質問への答え。希望の答えにしない
			store.findErr = nil
			history = append(history, assistant("チームで働くのと一人で働くのと、どちらが好きですか？\n1. チーム\n2. 一人"), user("2"))
			resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "2"}, history, job)
			if err != nil || resp != nil || consumed || len(msgs.created) != 0 {
				t.Fatalf("診断の答えとして扱うはず: %+v consumed=%v err=%v", resp, consumed, err)
			}
			got := store.rows["s1"]
			if got.Asking != "" || got.Industries != tt.wantIn || got.Prefectures != tt.wantPf {
				t.Fatalf("残っていた質問を終え、診断の答えを希望にしない: %+v", got)
			}
		})
	}
}

// 確認の状態はすべて「確認中」（推薦の段に使わない）。ほかの状態は確認中にしない。
func TestPreferenceAsking_Confirming(t *testing.T) {
	for _, a := range []string{askConfirm, askConfirmJob, askConfirmIndustry, askConfirmLocation} {
		if !(&models.ChatSessionPreference{Asking: a}).Confirming() {
			t.Errorf("%s は確認中", a)
		}
	}
	for _, a := range []string{"", askIndustry, askIndustryRetry, askLocation, askLocationRetry, askJob} {
		if (&models.ChatSessionPreference{Asking: a}).Confirming() {
			t.Errorf("%s は確認中ではない", a)
		}
	}
}
