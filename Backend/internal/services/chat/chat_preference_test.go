package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Backend/internal/jobpref"
	"Backend/internal/models"
)

type memPrefStore struct {
	rows    map[string]*models.ChatSessionPreference
	findErr error
}

func (m *memPrefStore) Find(_ context.Context, sessionID string) (*models.ChatSessionPreference, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	if p, ok := m.rows[sessionID]; ok {
		cp := *p
		return &cp, nil
	}
	return nil, nil
}

func (m *memPrefStore) Save(_ context.Context, p *models.ChatSessionPreference) error {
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

func newPrefService(store *memPrefStore) (*ChatService, *intentCtxRepo, *intentMsgRepo) {
	ctxRepo, msgs := &intentCtxRepo{}, &intentMsgRepo{}
	s := newIntentService(ctxRepo, msgs)
	s.jobCategoryRepo = prefJobRepo{}
	s.jobValidator = &JobCategoryValidator{jobCategoryRepo: prefJobRepo{}}
	s.SetPreferenceStore(store)
	return s, ctxRepo, msgs
}

// 受け入れ条件1: 最初の自由入力に「バックエンド」「東京」があれば、職種を一から聞き直さない。
func TestResolveJobCategory_ConsultFreeTextWithJob(t *testing.T) {
	s, ctxRepo, _ := newPrefService(&memPrefStore{rows: map[string]*models.ChatSessionPreference{}})
	req := ChatRequest{UserID: 1, SessionID: "s1", Message: "バックエンドの仕事がしたいです。東京で働きたいです。", ConsultIntent: ConsultIntentFree}
	got, err := s.resolveJobCategoryForChat(context.Background(), req, []models.ChatMessage{{Role: "user", Content: req.Message}})
	if err != nil {
		t.Fatal(err)
	}
	if got.earlyResponse != nil {
		t.Fatalf("職種を聞き直さない: %q", got.earlyResponse.Response)
	}
	if !ctxRepo.jobSet || got.jobCategoryID != 3 || !got.jobJustResolved {
		t.Fatalf("自由入力の職種を保存する: %+v jobSet=%v", got, ctxRepo.jobSet)
	}
	if len(ctxRepo.intentSet) != 1 || ctxRepo.intentSet[0] != ConsultIntentFree {
		t.Fatalf("意図も保存する: %v", ctxRepo.intentSet)
	}
}

// 職種が拾えない自由入力・切り戻し中は、従来どおり職種を聞く。
func TestResolveJobCategory_ConsultFreeTextWithoutJob(t *testing.T) {
	for name, env := range map[string]string{"職種が拾えない": "", "切り戻し中": "off"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MATCHING_PREFERENCE_TIER", env)
			s, ctxRepo, _ := newPrefService(&memPrefStore{rows: map[string]*models.ChatSessionPreference{}})
			msg := "就活の進め方がわからない"
			if env == "off" {
				msg = "バックエンドの仕事がしたい"
			}
			req := ChatRequest{UserID: 1, SessionID: "s1", Message: msg, ConsultIntent: ConsultIntentFree}
			got, err := s.resolveJobCategoryForChat(context.Background(), req, []models.ChatMessage{{Role: "user", Content: msg}})
			if err != nil {
				t.Fatal(err)
			}
			if got.earlyResponse == nil || ctxRepo.jobSet {
				t.Fatalf("職種を聞くはず: %+v", got)
			}
		})
	}
}

type prefTurn struct {
	msg          string
	wantConsumed bool
	wantAsk      string // 返した質問に含まれる語。空なら質問を返さない（診断に進む）
}

func runPreferenceTurns(t *testing.T, first string, turns []prefTurn) (*models.ChatSessionPreference, int) {
	t.Helper()
	store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{}}
	s, _, msgs := newPrefService(store)
	ctx := context.Background()
	history := []models.ChatMessage{{Role: "user", Content: first}}
	asked := 0

	resp, consumed, err := s.handlePreferenceStep(ctx, ChatRequest{UserID: 1, SessionID: "s1", Message: first}, history, &jobCategoryResolutionResult{jobCategoryID: 3, jobJustResolved: true})
	if err != nil || consumed || resp == nil {
		t.Fatalf("職種が決まったら希望を聞き始める: %v %v %v", resp, consumed, err)
	}
	asked++
	for i, turn := range turns {
		history = append(history, models.ChatMessage{Role: "user", Content: turn.msg})
		resp, consumed, err = s.handlePreferenceStep(ctx, ChatRequest{UserID: 1, SessionID: "s1", Message: turn.msg}, history, &jobCategoryResolutionResult{jobCategoryID: 3})
		if err != nil {
			t.Fatal(err)
		}
		if consumed != turn.wantConsumed {
			t.Fatalf("turn %d consumed=%v", i, consumed)
		}
		if turn.wantAsk == "" {
			if resp != nil {
				t.Fatalf("turn %d: 質問を返さないはず: %q", i, resp.Response)
			}
			continue
		}
		if resp == nil || !strings.Contains(resp.Response, turn.wantAsk) {
			t.Fatalf("turn %d: %q を聞くはず: %+v", i, turn.wantAsk, resp)
		}
		asked++
	}
	if len(msgs.created) != asked {
		t.Fatalf("聞いた質問を会話に保存する: %d 件 want %d", len(msgs.created), asked)
	}
	return store.rows["s1"], asked
}

func TestPreferenceStep_Flows(t *testing.T) {
	t.Run("勤務地を拾えたら確認し、分野だけ聞く（増える質問は2問まで）", func(t *testing.T) {
		got, asked := runPreferenceTurns(t, "バックエンドの仕事がしたいです。東京で働きたいです。", []prefTurn{
			{"1", true, "事業の分野"},
			{"1", true, ""},
		})
		if asked != 2 || got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" || got.Asking != "" {
			t.Fatalf("asked=%d %+v", asked, got)
		}
	})
	t.Run("何も拾えなければ分野と勤務地を聞く（2問）", func(t *testing.T) {
		got, asked := runPreferenceTurns(t, "エンジニア", []prefTurn{
			{"こだわらない", true, "働きたい地域"},
			{"大阪か兵庫で働きたい", true, ""},
		})
		if asked != 2 || got.Industries != jobpref.Any || got.Prefectures != "大阪府,兵庫県" {
			t.Fatalf("asked=%d %+v", asked, got)
		}
	})
	t.Run("両方拾えたら確認の1問だけ", func(t *testing.T) {
		got, asked := runPreferenceTurns(t, "東京のSaaSの会社でバックエンド", []prefTurn{
			{"合っている", true, ""},
		})
		if asked != 1 || got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" {
			t.Fatalf("asked=%d %+v", asked, got)
		}
	})
	t.Run("直すと分野と勤務地を聞き直す", func(t *testing.T) {
		got, _ := runPreferenceTurns(t, "東京のSaaSの会社でバックエンド", []prefTurn{
			{"2", true, "事業の分野"},
			{"2", true, "働きたい地域"},
			{"6", true, ""},
		})
		if got.Industries != "金融・保険" || got.Prefectures != jobpref.Any {
			t.Fatalf("%+v", got)
		}
	})
}

func TestPreferenceStep_ConfirmShowsWhatWasHeard(t *testing.T) {
	store := &memPrefStore{rows: map[string]*models.ChatSessionPreference{}}
	s, _, _ := newPrefService(store)
	msg := "バックエンドの仕事がしたいです。東京で働きたいです。"
	resp, _, _ := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: msg},
		[]models.ChatMessage{{Role: "user", Content: msg}}, &jobCategoryResolutionResult{jobCategoryID: 3, jobJustResolved: true})
	for _, want := range []string{"職種: Webエンジニア", "勤務地: 東京都", "1. 合っている", "2. 直す"} {
		if !strings.Contains(resp.Response, want) {
			t.Errorf("確認に %q が無い: %q", want, resp.Response)
		}
	}
}

// 聞かない場合: 職種が決まった直後でない・聞き終わった・切り戻し中・読めない。
func TestPreferenceStep_Skips(t *testing.T) {
	justResolved := &jobCategoryResolutionResult{jobCategoryID: 3, jobJustResolved: true}
	cases := []struct {
		name  string
		env   string
		store *memPrefStore
		job   *jobCategoryResolutionResult
	}{
		{"職種が決まった直後でない", "", &memPrefStore{rows: map[string]*models.ChatSessionPreference{}}, &jobCategoryResolutionResult{jobCategoryID: 3}},
		{"聞き終わった", "", &memPrefStore{rows: map[string]*models.ChatSessionPreference{"s1": {SessionID: "s1", Industries: "*", Prefectures: "*"}}}, justResolved},
		{"切り戻し中", "off", &memPrefStore{rows: map[string]*models.ChatSessionPreference{}}, justResolved},
		{"読めない", "", &memPrefStore{findErr: errors.New("db")}, justResolved},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MATCHING_PREFERENCE_TIER", tt.env)
			s, _, msgs := newPrefService(tt.store)
			resp, consumed, err := s.handlePreferenceStep(context.Background(), ChatRequest{UserID: 1, SessionID: "s1", Message: "東京"},
				[]models.ChatMessage{{Role: "user", Content: "東京"}}, tt.job)
			if err != nil || resp != nil || consumed || len(msgs.created) != 0 {
				t.Fatalf("聞かないはず: %v %v %v", resp, consumed, err)
			}
		})
	}
}
