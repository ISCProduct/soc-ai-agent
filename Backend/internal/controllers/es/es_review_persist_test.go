package es

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/esreview"

	"github.com/labstack/echo/v4"
)

// esRepoSpy は保存されたものを記録する。
type esRepoSpy struct {
	created  []*models.ESReview
	previous *models.ESReview
	nextID   uint
	seenText bool
}

func (s *esRepoSpy) Create(r *models.ESReview) error {
	s.nextID++
	r.ID = s.nextID
	s.created = append(s.created, r)
	return nil
}

func (s *esRepoSpy) FindPreviousByQuestion(userID uint, questionKey string, excludeID uint) (*models.ESReview, error) {
	return s.previous, nil
}

func (s *esRepoSpy) HasScoredSameText(uint, string, uint) (bool, error) { return s.seenText, nil }

func (s *esRepoSpy) LastScoredAt(uint, uint) (*time.Time, error) { return nil, nil }

func (s *esRepoSpy) MarkScored(uint, time.Time) error { return nil }

func (s *esRepoSpy) WithUserScoringLock(_ uint, fn func()) (bool, error) {
	fn()
	return true, nil
}

type scoreSpy struct{ calls int }

func (s *scoreSpy) UpdateScoresFromESReview(uint, *models.ESReview) (bool, error) {
	s.calls++
	return true, nil
}

// newReviewCtxWithUser は実行者を積んだコンテキストを作る。
// orgID=0 は「本人は分かったが所属が確定しない」状態（EchoOptionalUserAuth では
// 実際には起きないが、コントローラ側のガードを直接確かめるために作る）。
func newReviewCtxWithUser(body string, userID, orgID uint) (echo.Context, *httptest.ResponseRecorder) {
	ctx, rec := newCtx(http.MethodPost, "/api/es/review", body)
	r := ctx.Request()
	c := r.Context()
	if userID > 0 {
		c = context.WithValue(c, middleware.UserIDContextKey, userID)
	}
	if orgID > 0 {
		c = context.WithValue(c, middleware.OrganizationIDContextKey, orgID)
	}
	ctx.SetRequest(r.WithContext(c))
	return ctx, rec
}

// ES添削は未ログインでも使える経路なので、実行者が取れないときは保存しない（#1531）。
// ここが崩れると、ゲストの添削が user_id=0 で溜まるか、保存時に落ちて添削自体が壊れる。
func TestReview_DoesNotPersistWithoutUser(t *testing.T) {
	srv := ragStub(t, http.StatusOK, ragOKBody, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	scores := &scoreSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, scores))

	ctx, rec := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 0, 0)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("添削そのものは成功するべき: %d", rec.Code)
	}
	if len(repo.created) != 0 {
		t.Fatalf("未ログインなのに保存している: %d件", len(repo.created))
	}
	if scores.calls != 0 {
		t.Fatalf("未ログインなのにスコアを反映している: %d回", scores.calls)
	}
}

// ログイン中は保存し、RAG の評価をそのまま持つ。
func TestReview_PersistsWithUser(t *testing.T) {
	srv := ragStub(t, http.StatusOK, ragOKBody, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	scores := &scoreSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, scores))

	ctx, _ := newReviewCtxWithUser(
		`{"es_text":"文章","question":"学生時代に 力を入れたことは？","question_type":"ガクチカ","company_name":"テスト社"}`, 42, 7)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("保存されていない: %d件", len(repo.created))
	}
	got := repo.created[0]
	if got.UserID != 42 {
		t.Errorf("user_id = %d, want 42", got.UserID)
	}
	// ragOKBody の値がそのまま入ること。取り違えるとスコア連携まで狂う。
	if got.SpecificityScore != 7 || got.StarScore != 6 || got.LengthBalanceScore != 5 {
		t.Errorf("評価の取り込みが違う: %+v", got)
	}
	if got.CompanyFitScore != nil {
		t.Errorf("企業名ありでも RAG が null を返せば未評価のまま: %v", *got.CompanyFitScore)
	}
	if got.QuestionKey != models.NormalizeESQuestion("学生時代に 力を入れたことは？") {
		t.Errorf("設問キーが正規化されていない: %q", got.QuestionKey)
	}
	if scores.calls != 1 {
		t.Errorf("スコア反映が呼ばれていない: %d回", scores.calls)
	}
}

// 同一設問の前回結果を previous として本文へ足す。
func TestReview_AttachesPreviousResult(t *testing.T) {
	srv := ragStub(t, http.StatusOK, ragOKBody, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{previous: &models.ESReview{ID: 9, SpecificityScore: 3, StarScore: 3, LengthBalanceScore: 3}}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, &scoreSpy{}))

	ctx, rec := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 42, 7)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("応答が JSON ではない: %v", err)
	}
	prev, ok := body["previous"].(map[string]any)
	if !ok {
		t.Fatalf("previous が無い: %v", body)
	}
	if prev["specificity_score"] != float64(3) {
		t.Errorf("previous の値が違う: %v", prev)
	}
	// 既存の項目を壊していないこと（previous を足すために本文を組み直している）。
	if body["improved_text"] != "改善後の文章" {
		t.Errorf("本文の既存項目が壊れている: %v", body["improved_text"])
	}
}

// 所属学園が確定しないときは保存しない（#1531）。
//
// 既定組織へ倒すと、学園Bの学生のESが学園Aの行として永続化され、
// 教員向けクエリの学園一致条件に永久に当たらない。本人にも履歴画面は無いので
// 誰も気づけない。添削そのものは返すので、保存だけ諦める。
func TestReview_DoesNotPersistWithoutOrganization(t *testing.T) {
	srv := ragStub(t, http.StatusOK, ragOKBody, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	scores := &scoreSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, scores))

	ctx, rec := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 42, 0)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("添削そのものは成功するべき: %d", rec.Code)
	}
	if len(repo.created) != 0 {
		t.Fatalf("所属が確定しないのに保存している: %d件", len(repo.created))
	}
	if scores.calls != 0 {
		t.Fatalf("所属が確定しないのにスコアを反映している: %d回", scores.calls)
	}
}

// 保存された行は実行時点の所属学園を持つ。
func TestReview_PersistsOrganizationID(t *testing.T) {
	srv := ragStub(t, http.StatusOK, ragOKBody, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, &scoreSpy{}))

	ctx, _ := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 42, 9)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("保存されていない: %d件", len(repo.created))
	}
	if got := repo.created[0].OrganizationID; got != 9 {
		t.Errorf("organization_id = %d, want 9", got)
	}
}

// RAG が「測れなかった」評価を null で返したとき（SOCAIAGENT-662）、
// 応答はそのまま返して画面で「測定できませんでした」と出せるようにし、履歴には残さない。
// 欠けた行を残すと差分やスコア連携で「最低評価の回」として扱われてしまう。
func TestReview_NullScoreIsReturnedButNotPersisted(t *testing.T) {
	body := strings.Replace(ragOKBody, `"star_score": 6`, `"star_score": null`, 1)
	if body == ragOKBody {
		t.Fatal("ragOKBody の star_score を置き換えられなかった")
	}
	srv := ragStub(t, http.StatusOK, body, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	scores := &scoreSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, scores))

	ctx, rec := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 42, 7)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("添削そのものは返すべき: %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("応答の解析に失敗: %v", err)
	}
	if v, ok := got["star_score"]; !ok || v != nil {
		t.Errorf("star_score は null のまま返すべき: %v (ok=%v)", v, ok)
	}
	if got["specificity_score"] != float64(7) {
		t.Errorf("測れた評価はそのまま: %v", got["specificity_score"])
	}
	if len(repo.created) != 0 {
		t.Errorf("評価が欠けた応答を保存している: %d件", len(repo.created))
	}
	if scores.calls != 0 {
		t.Errorf("評価が欠けた応答をスコアへ反映している: %d回", scores.calls)
	}
}

// RAG が採点の出力を読めず 422 を返したとき（SOCAIAGENT-662）、状態と固定文言をそのまま返し、保存しない。
func TestReview_RAGInvalidOutput422IsForwarded(t *testing.T) {
	const msg = "AIの結果を使える形で受け取れませんでした。文章を少し直してから、もう一度お試しください。"
	srv := ragStub(t, http.StatusUnprocessableEntity, `{"detail": "`+msg+`"}`, nil)
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	repo := &esRepoSpy{}
	scores := &scoreSpy{}
	c := NewESReviewController(nil)
	c.SetReviewService(esreview.NewService(repo, scores))

	ctx, rec := newReviewCtxWithUser(`{"es_text":"文章","question":"設問","question_type":"ガクチカ"}`, 42, 7)
	if err := c.Review(ctx); err != nil {
		t.Fatalf("Review が失敗: %v", err)
	}
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d, want 422", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("応答の解析に失敗: %v", err)
	}
	if got["detail"] != msg {
		t.Errorf("RAG の案内文が変わった: %v", got)
	}
	if len(repo.created) != 0 || scores.calls != 0 {
		t.Errorf("失敗した添削を保存している: created=%d scores=%d", len(repo.created), scores.calls)
	}
}
