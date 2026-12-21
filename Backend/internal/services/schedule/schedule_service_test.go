package schedule_test

// スケジュールサービスのユニットテスト (Issue #188)
//
// 実行: cd Backend && go test ./internal/services/... -run Schedule -v

import (
	"Backend/internal/models"
	"Backend/internal/services/schedule"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- mock ScheduleRepository ----

type mockScheduleRepo struct {
	events map[uint]*models.ScheduleEvent
	nextID uint
	errOn  string // メソッド名でエラーを注入
}

func newMockScheduleRepo() *mockScheduleRepo {
	return &mockScheduleRepo{events: map[uint]*models.ScheduleEvent{}, nextID: 1}
}

func (r *mockScheduleRepo) Create(event *models.ScheduleEvent) error {
	if r.errOn == "Create" {
		return errors.New("db error")
	}
	event.ID = r.nextID
	r.nextID++
	r.events[event.ID] = event
	return nil
}

func (r *mockScheduleRepo) FindByID(id uint) (*models.ScheduleEvent, error) {
	if r.errOn == "FindByID" {
		return nil, errors.New("db error")
	}
	ev, ok := r.events[id]
	if !ok {
		return nil, errors.New("record not found")
	}
	copy := *ev
	return &copy, nil
}

func (r *mockScheduleRepo) Update(event *models.ScheduleEvent) error {
	if r.errOn == "Update" {
		return errors.New("db error")
	}
	r.events[event.ID] = event
	return nil
}

func (r *mockScheduleRepo) UpdateGoogleCalendarEventID(_ context.Context, id uint, googleEventID string) error {
	if r.errOn == "UpdateGoogleCalendarEventID" {
		return errors.New("db error")
	}
	ev, ok := r.events[id]
	if !ok {
		return errors.New("record not found")
	}
	ev.GoogleCalendarEventID = googleEventID
	return nil
}

func (r *mockScheduleRepo) Delete(id uint) error {
	if r.errOn == "Delete" {
		return errors.New("db error")
	}
	delete(r.events, id)
	return nil
}

func (r *mockScheduleRepo) ListByUser(userID uint) ([]models.ScheduleEvent, error) {
	var result []models.ScheduleEvent
	for _, ev := range r.events {
		if ev.UserID == userID {
			result = append(result, *ev)
		}
	}
	return result, nil
}

func (r *mockScheduleRepo) ListByUserAndRange(userID uint, from, to time.Time) ([]models.ScheduleEvent, error) {
	return r.ListByUser(userID)
}

// ---- tests ----

func TestScheduleService_Create_Success(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "株式会社テスト", "書類選考", "ES提出", time.Now().Add(24*time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, uint(1), ev.UserID)
	assert.Equal(t, "株式会社テスト", ev.CompanyName)
}

func TestScheduleService_Create_MissingCompanyName(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	_, err := svc.Create(1, "  ", "書類選考", "ES提出", time.Now().Add(24*time.Hour), "")
	assert.Error(t, err, "company_nameが空の場合はエラー")
	// controller は型で 400 にする。文言は API の本文にそのまま出るので変えない（SOCAIAGENT-840）
	assert.ErrorIs(t, err, schedule.ErrCompanyNameRequired)
	assert.Equal(t, "company_name is required", err.Error())
}

func TestScheduleService_Create_MissingScheduledAt(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	_, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Time{}, "")
	assert.Error(t, err, "scheduled_atがゼロの場合はエラー")
	assert.ErrorIs(t, err, schedule.ErrScheduledAtRequired)
	assert.Equal(t, "scheduled_at is required", err.Error())
}

func TestScheduleService_Get_ForbiddenForOtherUser(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	// 別ユーザーからアクセス
	_, err = svc.Get(2, ev.ID)
	assert.Error(t, err, "他ユーザーのイベントは取得不可")
	assert.Contains(t, err.Error(), "forbidden")
}

func TestScheduleService_Get_Success(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	got, err := svc.Get(1, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, "テスト", got.CompanyName)
}

func TestScheduleService_Delete_ForbiddenForOtherUser(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	err = svc.Delete(2, ev.ID)
	assert.Error(t, err, "他ユーザーのイベントは削除不可")
	assert.Contains(t, err.Error(), "forbidden")
}

func TestScheduleService_Delete_Success(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	err = svc.Delete(1, ev.ID)
	require.NoError(t, err)

	// 削除後は取得できない
	_, err = svc.Get(1, ev.ID)
	assert.Error(t, err)
}

func TestScheduleService_Update_ForbiddenForOtherUser(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)

	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	_, err = svc.Update(2, ev.ID, "新テスト", "", nil, time.Time{}, nil)
	assert.Error(t, err, "他ユーザーのイベントは更新不可")
	assert.Contains(t, err.Error(), "forbidden")
}

func strPtr(s string) *string { return &s }

// SOCAIAGENT-777: 送っていない title・notes（nil）は空で上書きしない。空文字を送ったときだけ空にする
func TestScheduleService_Update_TitleAndNotes(t *testing.T) {
	tests := []struct {
		name      string
		stage     string
		title     *string
		notes     *string
		wantStage models.ScheduleStage
		wantTitle string
		wantNotes string
	}{
		{name: "ステージだけを送ると、タイトルとメモは元のまま", stage: "2次面接", wantStage: "2次面接", wantTitle: "二次面接 13:00〜", wantNotes: "持ち物: 筆記用具"},
		{name: "メモを空文字で送ると、メモだけが空になる", notes: strPtr(""), wantStage: "1次面接", wantTitle: "二次面接 13:00〜", wantNotes: ""},
		{name: "タイトルを空文字で送ると、タイトルだけが空になる", title: strPtr(""), wantStage: "1次面接", wantTitle: "", wantNotes: "持ち物: 筆記用具"},
		{name: "両方を値つきで送ると、両方が変わる", title: strPtr("新"), notes: strPtr("新メモ"), wantStage: "1次面接", wantTitle: "新", wantNotes: "新メモ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newMockScheduleRepo()
			svc := schedule.NewScheduleService(repo)
			ev, err := svc.Create(1, "テスト株式会社", "1次面接", "二次面接 13:00〜", time.Now().Add(time.Hour), "持ち物: 筆記用具")
			require.NoError(t, err)

			updated, err := svc.Update(1, ev.ID, "", tt.stage, tt.title, time.Time{}, tt.notes)
			require.NoError(t, err)
			assert.Equal(t, tt.wantStage, updated.Stage)
			assert.Equal(t, tt.wantTitle, updated.Title)
			assert.Equal(t, tt.wantNotes, updated.Notes)

			// 保存された値も同じ
			saved := repo.events[ev.ID]
			assert.Equal(t, tt.wantTitle, saved.Title)
			assert.Equal(t, tt.wantNotes, saved.Notes)
			assert.Equal(t, "テスト株式会社", saved.CompanyName)
		})
	}
}

// SOCAIAGENT-776: 他人の予定の操作は shared.ErrForbidden を返す。controller は文字列ではなく errors.Is で 403 にする
func TestScheduleService_ForbiddenIsSentinel(t *testing.T) {
	repo := newMockScheduleRepo()
	svc := schedule.NewScheduleService(repo)
	ev, err := svc.Create(1, "テスト", "書類選考", "ES提出", time.Now().Add(time.Hour), "")
	require.NoError(t, err)

	_, err = svc.Get(2, ev.ID)
	assert.True(t, errors.Is(err, shared.ErrForbidden), "Get: %v", err)
	_, err = svc.Update(2, ev.ID, "新テスト", "", nil, time.Time{}, nil)
	assert.True(t, errors.Is(err, shared.ErrForbidden), "Update: %v", err)
	err = svc.Delete(2, ev.ID)
	assert.True(t, errors.Is(err, shared.ErrForbidden), "Delete: %v", err)
	// 文言は今までと同じ（API の本文や既存の照合が変わらない）
	assert.Equal(t, "forbidden", err.Error())
}
