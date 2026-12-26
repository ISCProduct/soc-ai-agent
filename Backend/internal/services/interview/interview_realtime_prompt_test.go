package interview

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
)

func TestRealtimeQuestionRules(t *testing.T) {
	start := realtimeQuestionRules(true, &questionDirective{Category: interviewTopics[0], Text: interviewTopics[0]})
	if !strings.Contains(start, "自己紹介だけ") || !strings.Contains(start, "志望動機") {
		t.Fatalf("start rules = %q", start)
	}
	if strings.Contains(start, "自己紹介と、なぜ") {
		t.Fatalf("start rules ask both = %q", start)
	}
	plain := realtimeQuestionRules(false, &questionDirective{Category: interviewTopics[1], Text: interviewTopics[1]})
	if strings.Contains(plain, "成果・役割・数字") {
		t.Fatalf("non-deepening rules = %q", plain)
	}
	follow := realtimeQuestionRules(false, &questionDirective{Category: interviewTopics[1], IsDeepening: true})
	if !strings.Contains(follow, "成果・役割・数字") {
		t.Fatalf("follow rules = %q", follow)
	}
	focused := realtimeQuestionRules(false, &questionDirective{Category: interviewTopics[1], IsDeepening: true, DeepeningFocus: "直前の回答には「結果」が含まれていません。"})
	if strings.Contains(focused, "成果・役割・数字") {
		t.Fatalf("focused deepening overwrote the missing STAR element: %q", focused)
	}
	motivation := realtimeQuestionRules(false, &questionDirective{Category: interviewTopics[0], Text: realtimeMotivationQuestion})
	if !strings.Contains(motivation, "志望動機だけ") || strings.Contains(motivation, "自己紹介だけ") {
		t.Fatalf("motivation rules = %q", motivation)
	}
}

type memoryQuestionRepo struct {
	mu     sync.Mutex
	nextID uint
	states []models.InterviewQuestionState
}

func (r *memoryQuestionRepo) CountBySessionID(uint) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return int64(len(r.states)), nil
}
func (r *memoryQuestionRepo) CreateBatch(states []models.InterviewQuestionState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range states {
		r.nextID++
		states[i].ID = r.nextID
		r.states = append(r.states, states[i])
	}
	return nil
}
func (r *memoryQuestionRepo) Create(state *models.InterviewQuestionState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextID++
	state.ID = r.nextID
	r.states = append(r.states, *state)
	return nil
}
func (r *memoryQuestionRepo) Update(state *models.InterviewQuestionState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.states {
		if r.states[i].ID == state.ID {
			r.states[i] = *state
			return nil
		}
	}
	return nil
}
func (r *memoryQuestionRepo) FindBySessionID(uint) ([]models.InterviewQuestionState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]models.InterviewQuestionState, len(r.states))
	copy(out, r.states)
	return out, nil
}
func (r *memoryQuestionRepo) FindLatestAsked(uint) (*models.InterviewQuestionState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.states) - 1; i >= 0; i-- {
		if r.states[i].Status == questionStatusAsked {
			state := r.states[i]
			return &state, nil
		}
	}
	return nil, nil
}

func TestRealtimeInstructionsAskMotivationBeforeAdvancing(t *testing.T) {
	repo := &memoryQuestionRepo{}
	s := &InterviewService{questionStateRepo: repo}
	session := &models.InterviewSession{ID: 1, UserID: 1}
	ctx := context.Background()
	in := RealtimeCallInput{TotalQuestions: 1}

	start, directive, err := s.realtimeInstructions(ctx, session, 1, in, "", true)
	if err != nil || directive == nil {
		t.Fatalf("start = %v, %+v", err, directive)
	}
	if !strings.Contains(start, "自己紹介だけ") {
		t.Fatalf("start instructions missing self-intro rule: %s", start)
	}
	if strings.Contains(start, "次の質問文をそのまま面接官として投げかけてください（1問のみ）:\n"+interviewTopics[0]) ||
		strings.Contains(start, interviewTopics[0]+"\n（カテゴリ:") {
		t.Fatalf("冒頭の【今回の質問】が自己紹介・志望動機のまま: %s", start)
	}
	if !strings.Contains(start, "自己紹介をしてください") {
		t.Fatalf("冒頭の【今回の質問】が自己紹介になっていない: %s", start)
	}

	answer := "大学では情報系を専攻し、授業でWebアプリを3つ作りました。チームでは進行役を担当し、資料も作りました。"
	next, nextDirective, err := s.realtimeInstructions(ctx, session, 1, in, answer, false)
	if err != nil || nextDirective == nil {
		t.Fatalf("after self-intro = %v, %+v", err, nextDirective)
	}
	if nextDirective.IsDeepening {
		t.Fatal("自己紹介の回答だけで深掘りに進んだ")
	}
	if !strings.Contains(next, "志望動機だけ") {
		t.Fatalf("志望動機を聞いていない: %s", next)
	}
	if strings.Contains(next, interviewTopics[0]+"\n（カテゴリ:") {
		t.Fatalf("志望動機の【今回の質問】が自己紹介・志望動機のまま: %s", next)
	}
	if !strings.Contains(next, "志望動機を一文で教えてください") {
		t.Fatalf("志望動機の【今回の質問】が質問文になっていない: %s", next)
	}
	asked, err := repo.FindLatestAsked(1)
	if err != nil || asked == nil || asked.Category != interviewTopics[0] || asked.Status != questionStatusAsked {
		t.Fatalf("冒頭の質問が消費された: %+v, %v", asked, err)
	}
	states, err := repo.FindBySessionID(1)
	if err != nil {
		t.Fatal(err)
	}
	if states[1].Status != questionStatusPending {
		t.Fatalf("次のトピックが先に開いた: %+v", states[1])
	}

	motivation := "御社の自社サービスで、自分が作ったWebアプリの経験を活かして利用者の課題を3件は解きたいと考えています。"
	after, afterDirective, err := s.realtimeInstructions(ctx, session, 1, in, motivation, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(after, "志望動機だけ") {
		t.Fatalf("志望動機の回答後も同じ質問を繰り返した: %s", after)
	}
	if afterDirective != nil && afterDirective.Category == interviewTopics[0] && !afterDirective.IsDeepening && afterDirective.Text == realtimeMotivationQuestion {
		t.Fatal("志望動機のあとも冒頭スロットが残った")
	}
	asked, err = repo.FindLatestAsked(1)
	if err != nil || asked == nil || asked.Category == interviewTopics[0] && asked.QuestionText == interviewTopics[0] {
		t.Fatalf("志望動機のあと冒頭が未回答のまま: %+v, %v", asked, err)
	}
}

// failMotivationUpdateRepo は、自己紹介のあとの志望動機への更新だけを一度失敗させる。
type failMotivationUpdateRepo struct {
	memoryQuestionRepo
	failed bool
}

func (r *failMotivationUpdateRepo) Update(state *models.InterviewQuestionState) error {
	if !r.failed && state.QuestionText == realtimeMotivationQuestion {
		r.failed = true
		return errors.New("motivation update failed")
	}
	return r.memoryQuestionRepo.Update(state)
}

func TestSaveRealtimeUtteranceReplayRetriesMotivationAfterUpdateFailure(t *testing.T) {
	t.Setenv("INTERVIEW_REALTIME_EXPERIMENT", "true")
	questions := &failMotivationUpdateRepo{}
	utterances := &utterRepoStub{}
	session := &models.InterviewSession{ID: 1, UserID: 1, Status: "in_progress"}
	s := &InterviewService{
		sessionRepo:       newSessionRepoStub(session),
		utterRepo:         utterances,
		questionStateRepo: questions,
	}
	ctx := context.Background()
	in := RealtimeCallInput{TotalQuestions: 1}
	if _, _, err := s.realtimeInstructions(ctx, session, 1, in, "", true); err != nil {
		t.Fatal(err)
	}
	answer := "大学では情報系を専攻し、授業でWebアプリを3つ作りました。チームでは進行役を担当し、資料も作りました。"
	if _, err := s.SaveRealtimeUtterance(ctx, 1, 1, "user", answer, "answer-1", in); err == nil {
		t.Fatal("志望動機への更新失敗が保存成功になった")
	}
	replay, err := s.SaveRealtimeUtterance(ctx, 1, 1, "user", answer, "answer-1", in)
	if err != nil || replay == nil {
		t.Fatalf("replay = %+v, %v", replay, err)
	}
	if !strings.Contains(replay.Instructions, "志望動機だけ") {
		t.Fatalf("更新失敗後の再送が自己紹介を聞き直した: %s", replay.Instructions)
	}
	asked, err := questions.FindLatestAsked(1)
	if err != nil || asked == nil || asked.QuestionText != realtimeMotivationQuestion {
		t.Fatalf("再送後も志望動機に進んでいない: %+v, %v", asked, err)
	}
}

func TestSaveRealtimeUtteranceReplayDoesNotSkipMotivation(t *testing.T) {
	t.Setenv("INTERVIEW_REALTIME_EXPERIMENT", "true")
	questions := &memoryQuestionRepo{}
	utterances := &utterRepoStub{}
	session := &models.InterviewSession{ID: 1, UserID: 1, Status: "in_progress"}
	s := &InterviewService{
		sessionRepo:       newSessionRepoStub(session),
		utterRepo:         utterances,
		questionStateRepo: questions,
	}
	ctx := context.Background()
	in := RealtimeCallInput{TotalQuestions: 1}
	if _, _, err := s.realtimeInstructions(ctx, session, 1, in, "", true); err != nil {
		t.Fatal(err)
	}
	answer := "大学では情報系を専攻し、授業でWebアプリを3つ作りました。チームでは進行役を担当し、資料も作りました。"
	first, err := s.SaveRealtimeUtterance(ctx, 1, 1, "user", answer, "answer-1", in)
	if err != nil || first == nil || !strings.Contains(first.Instructions, "志望動機だけ") {
		t.Fatalf("first save = %+v, %v", first, err)
	}
	replay, err := s.SaveRealtimeUtterance(ctx, 1, 1, "user", answer, "answer-1", in)
	if err != nil || replay == nil {
		t.Fatalf("replay = %+v, %v", replay, err)
	}
	if !strings.Contains(replay.Instructions, "志望動機だけ") {
		t.Fatalf("再送で志望動機を飛ばした: %s", replay.Instructions)
	}
	asked, err := questions.FindLatestAsked(1)
	if err != nil || asked == nil || asked.Status != questionStatusAsked || asked.QuestionText != realtimeMotivationQuestion {
		t.Fatalf("再送で冒頭が進んだ: %+v, %v", asked, err)
	}
	states, err := questions.FindBySessionID(1)
	if err != nil {
		t.Fatal(err)
	}
	if states[1].Status != questionStatusPending {
		t.Fatalf("再送で次のトピックが開いた: %+v", states[1])
	}
}

// racingUtterRepo は、未保存の読み取りが重なる隙間を作る。
type racingUtterRepo struct {
	utterRepoStub
	mu sync.Mutex
}

func (r *racingUtterRepo) FindBySessionID(sessionID uint) ([]models.InterviewUtterance, error) {
	r.mu.Lock()
	out, err := r.utterRepoStub.FindBySessionID(sessionID)
	r.mu.Unlock()
	if err == nil && len(out) == 0 {
		time.Sleep(40 * time.Millisecond)
	}
	return out, err
}

func (r *racingUtterRepo) Create(u *models.InterviewUtterance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.utterances {
		if existing.ClientUtteranceID != nil && u.ClientUtteranceID != nil && *existing.ClientUtteranceID == *u.ClientUtteranceID {
			return nil
		}
	}
	return r.utterRepoStub.Create(u)
}

func TestSaveRealtimeUtteranceConcurrentReplayDoesNotSkipMotivation(t *testing.T) {
	t.Setenv("INTERVIEW_REALTIME_EXPERIMENT", "true")
	questions := &memoryQuestionRepo{}
	utterances := &racingUtterRepo{}
	session := &models.InterviewSession{ID: 1, UserID: 1, Status: "in_progress"}
	s := &InterviewService{
		sessionRepo:       newSessionRepoStub(session),
		utterRepo:         utterances,
		questionStateRepo: questions,
	}
	ctx := context.Background()
	in := RealtimeCallInput{TotalQuestions: 1}
	if _, _, err := s.realtimeInstructions(ctx, session, 1, in, "", true); err != nil {
		t.Fatal(err)
	}
	answer := "大学では情報系を専攻し、授業でWebアプリを3つ作りました。チームでは進行役を担当し、資料も作りました。"
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.SaveRealtimeUtterance(ctx, 1, 1, "user", answer, "answer-1", in)
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	asked, err := questions.FindLatestAsked(1)
	if err != nil || asked == nil || asked.QuestionText != realtimeMotivationQuestion {
		t.Fatalf("同時再送で志望動機を飛ばした: %+v, %v", asked, err)
	}
	states, err := questions.FindBySessionID(1)
	if err != nil {
		t.Fatal(err)
	}
	if states[1].Status != questionStatusPending {
		t.Fatalf("同時再送で次のトピックが開いた: %+v", states[1])
	}
}
