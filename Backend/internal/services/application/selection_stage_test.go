package application

// 本選考の選考ステップと面接の予定のテスト（SOCAIAGENT-911）。
// 実行: cd Backend && go test ./internal/services/application/ -run Selection -v

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/shared"
)

type fakeSelectionApps struct {
	apps map[uint]*models.UserApplicationStatus
}

func (f *fakeSelectionApps) FindByID(id uint) (*models.UserApplicationStatus, error) {
	a, ok := f.apps[id]
	if !ok {
		return nil, errors.New("record not found")
	}
	cp := *a
	return &cp, nil
}

type fakeSelectionStore struct {
	stages     []models.ApplicationStage
	interviews []models.SelectionInterview
	saveErr    error

	savedCloseID     uint
	savedCloseResult string
	savedInserts     []models.ApplicationStage
	saveCalls        int
	createdFor       uint
	created          *models.SelectionInterview
}

func (f *fakeSelectionStore) ListStages(_ context.Context, ids []uint) ([]models.ApplicationStage, error) {
	var out []models.ApplicationStage
	for _, s := range f.stages {
		if slices.Contains(ids, s.ApplicationID) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeSelectionStore) SaveStageMove(_ context.Context, _ uint, closeID uint, closeResult string, inserts []models.ApplicationStage, _ time.Time) error {
	f.saveCalls++
	f.savedCloseID, f.savedCloseResult, f.savedInserts = closeID, closeResult, inserts
	return f.saveErr
}

func (f *fakeSelectionStore) CreateInterview(_ context.Context, iv *models.SelectionInterview, studentUserID uint) error {
	f.createdFor = studentUserID
	f.created = iv
	return nil
}

func (f *fakeSelectionStore) ListInterviews(_ context.Context, ids []uint) ([]models.SelectionInterview, error) {
	var out []models.SelectionInterview
	for _, iv := range f.interviews {
		if slices.Contains(ids, iv.ApplicationID) {
			out = append(out, iv)
		}
	}
	return out, nil
}

var errDBDown = errors.New("db down")

// fakeRejecter は ApplicationService.UpdateStatusForCompanyPortal の代わり。
type fakeRejecter struct {
	err        error
	calls      int
	gotApp     uint
	gotCompany uint
	gotStatus  string
	gotAt      *time.Time
}

func (f *fakeRejecter) UpdateStatusForCompanyPortal(appID, companyID uint, status string, _ *string, at *time.Time) (*models.UserApplicationStatus, error) {
	f.calls++
	f.gotApp, f.gotCompany, f.gotStatus, f.gotAt = appID, companyID, status, at
	if f.err != nil {
		return nil, f.err
	}
	return &models.UserApplicationStatus{ID: appID, CompanyID: companyID, Status: status, ResultDiscloseAt: at}, nil
}

func stageRow(id, appID uint, stage, result string) models.ApplicationStage {
	return models.ApplicationStage{ID: id, ApplicationID: appID, Stage: stage, Result: result}
}

func TestCanMoveStage(t *testing.T) {
	tests := []struct {
		current, next string
		want          bool
	}{
		{"screening", "first", true},
		{"first", "second", true},
		{"second", "final", true},
		{"final", "offer", true},
		{"screening", "rejected", true},
		{"first", "rejected", true},
		{"second", "rejected", true},
		{"final", "rejected", true},
		// 段飛ばし・逆行・同じ段階はしない（FR-1 の順のとおり）
		{"screening", "second", false},
		{"first", "final", false},
		{"second", "first", false},
		{"first", "first", false},
		{"final", "screening", false},
		// 終わった選考は動かさない。内定は既存の遷移表と同じく不合格にしない
		{"offer", "rejected", false},
		{"rejected", "first", false},
		{"rejected", "rejected", false},
		// 未知の値
		{"screening", "unknown", false},
		{"unknown", "first", false},
	}
	for _, tt := range tests {
		t.Run(tt.current+"->"+tt.next, func(t *testing.T) {
			if got := CanMoveStage(tt.current, tt.next); got != tt.want {
				t.Errorf("CanMoveStage(%q, %q) = %v, want %v", tt.current, tt.next, got, tt.want)
			}
		})
	}
}

func TestCurrentStage(t *testing.T) {
	tests := []struct {
		name string
		rows []models.ApplicationStage
		want string
	}{
		{"行が無ければ書類（既存の応募）", nil, "screening"},
		{"最後の行の段階", []models.ApplicationStage{stageRow(1, 5, "screening", "passed"), stageRow(2, 5, "first", "pending")}, "first"},
		{"最後の行が不合格なら rejected", []models.ApplicationStage{stageRow(1, 5, "screening", "passed"), stageRow(2, 5, "first", "rejected")}, "rejected"},
		{"内定", []models.ApplicationStage{stageRow(9, 5, "offer", "pending")}, "offer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := currentStage(tt.rows)
			if got != tt.want {
				t.Errorf("currentStage = %q, want %q", got, tt.want)
			}
		})
	}
}

func newSelectionFixture(status string, stages ...models.ApplicationStage) (*SelectionService, *fakeSelectionStore) {
	s, store, _ := newSelectionFixtureWithRejecter(status, stages...)
	return s, store
}

func newSelectionFixtureWithRejecter(status string, stages ...models.ApplicationStage) (*SelectionService, *fakeSelectionStore, *fakeRejecter) {
	apps := &fakeSelectionApps{apps: map[uint]*models.UserApplicationStatus{
		5: {ID: 5, UserID: 7, CompanyID: 3, Status: status},
	}}
	store := &fakeSelectionStore{stages: stages}
	rejecter := &fakeRejecter{}
	return NewSelectionService(apps, store, rejecter), store, rejecter
}

func TestMoveStage(t *testing.T) {
	tests := []struct {
		name        string
		companyID   uint
		appID       uint
		status      string
		stages      []models.ApplicationStage
		next        string
		saveErr     error
		rejectErr   error
		wantErr     error
		wantClose   uint
		wantResult  string
		wantInserts []string // stage:result
	}{
		{
			name: "行が無い応募を一次へ進めると書類を通過で閉じ一次を足す", companyID: 3, appID: 5, status: "applied",
			next: "first", wantInserts: []string{"screening:passed", "first:pending"},
		},
		{
			name: "一次から二次へ進める", companyID: 3, appID: 5, status: "interview_scheduled",
			stages: []models.ApplicationStage{stageRow(1, 5, "screening", "passed"), stageRow(2, 5, "first", "pending")},
			next:   "second", wantClose: 2, wantResult: "passed", wantInserts: []string{"second:pending"},
		},
		{
			name: "最終から内定", companyID: 3, appID: 5, status: "interview_in_progress",
			stages: []models.ApplicationStage{stageRow(4, 5, "final", "pending")},
			next:   "offer", wantClose: 4, wantResult: "passed", wantInserts: []string{"offer:pending"},
		},
		{
			name: "行が無い応募を不合格にすると書類を不合格で残す", companyID: 3, appID: 5, status: "applied",
			next: "rejected", wantInserts: []string{"screening:rejected"},
		},
		{
			name: "二次で不合格", companyID: 3, appID: 5, status: "interview_scheduled",
			stages: []models.ApplicationStage{stageRow(3, 5, "second", "pending")},
			next:   "rejected", wantClose: 3, wantResult: "rejected",
		},
		{name: "他社の応募は403", companyID: 4, appID: 5, status: "applied", next: "first", wantErr: shared.ErrForbidden},
		{name: "存在しない応募も403", companyID: 3, appID: 99, status: "applied", next: "first", wantErr: shared.ErrForbidden},
		{name: "企業IDが無ければ403", companyID: 0, appID: 5, status: "applied", next: "first", wantErr: shared.ErrForbidden},
		{name: "未知の段階は422", companyID: 3, appID: 5, status: "applied", next: "interview", wantErr: ErrSelectionInvalid},
		{name: "書類へ戻すのは409", companyID: 3, appID: 5, status: "applied", next: "screening", wantErr: ErrSelectionConflict},
		{
			name: "段飛ばしは409", companyID: 3, appID: 5, status: "applied",
			stages: []models.ApplicationStage{stageRow(2, 5, "first", "pending")},
			next:   "final", wantErr: ErrSelectionConflict,
		},
		{
			name: "不合格の後は409", companyID: 3, appID: 5, status: "applied",
			stages: []models.ApplicationStage{stageRow(2, 5, "first", "rejected")},
			next:   "second", wantErr: ErrSelectionConflict,
		},
		{name: "辞退した応募は409", companyID: 3, appID: 5, status: "withdrawn", next: "first", wantErr: ErrSelectionConflict},
		{name: "旧表記の辞退も409", companyID: 3, appID: 5, status: "declined", next: "first", wantErr: ErrSelectionConflict},
		{name: "不採用の応募は409", companyID: 3, appID: 5, status: "rejected", next: "first", wantErr: ErrSelectionConflict},
		{name: "未応募は409", companyID: 3, appID: 5, status: "not_applied", next: "first", wantErr: ErrSelectionConflict},
		{
			name: "同時更新で先を越されたら409", companyID: 3, appID: 5, status: "applied",
			next: "first", saveErr: repositories.ErrStageConflict, wantErr: ErrSelectionConflict,
		},
		{
			name: "DB障害は409にしない", companyID: 3, appID: 5, status: "applied",
			next: "first", saveErr: errDBDown, wantErr: errDBDown,
		},
		// 不合格はステータスも不採用にする（SOCAIAGENT-911）
		{
			name: "公開日時の誤りは422でステップも残さない", companyID: 3, appID: 5, status: "applied",
			next: "rejected", rejectErr: fmt.Errorf("%w: 14日以内", ErrInvalidResultDiscloseAt), wantErr: ErrSelectionInvalid,
		},
		{
			name: "ステータスの遷移表で不採用にできなければ409", companyID: 3, appID: 5, status: "offered",
			stages: []models.ApplicationStage{stageRow(4, 5, "final", "pending")},
			next:   "rejected", rejectErr: errors.New("invalid_status_transition: offered から rejected"), wantErr: ErrSelectionConflict,
		},
		{
			name: "ステータスの同時更新は409", companyID: 3, appID: 5, status: "applied",
			next: "rejected", rejectErr: errors.New("application_status_conflict: 先に更新"), wantErr: ErrSelectionConflict,
		},
		{
			name: "ステータス更新のDB障害は409にしない", companyID: 3, appID: 5, status: "applied",
			next: "rejected", rejectErr: errDBDown, wantErr: errDBDown,
		},
		{
			name: "ステータスを不採用にした後の明細の保存失敗は成功のまま", companyID: 3, appID: 5, status: "applied",
			next: "rejected", saveErr: errDBDown, wantInserts: []string{"screening:rejected"},
		},
	}
	discloseAt := time.Date(2027, 1, 12, 1, 0, 0, 0, time.UTC)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, store, rejecter := newSelectionFixtureWithRejecter(tt.status, tt.stages...)
			store.saveErr = tt.saveErr
			rejecter.err = tt.rejectErr
			app, got, err := s.MoveStage(context.Background(), tt.companyID, tt.appID, tt.next, &discloseAt)
			if tt.next == StageRejected && (tt.wantErr == nil || tt.rejectErr != nil) {
				if rejecter.calls != 1 || rejecter.gotApp != tt.appID || rejecter.gotCompany != tt.companyID ||
					rejecter.gotStatus != "rejected" || rejecter.gotAt == nil || !rejecter.gotAt.Equal(discloseAt) {
					t.Fatalf("ステータスを不採用にしていない: %+v", rejecter)
				}
			} else if rejecter.calls != 0 {
				t.Fatal("不合格以外でステータスを書き換えた")
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if tt.saveErr == nil && store.saveCalls != 0 {
					t.Fatal("拒否したのに保存した")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tt.next || app == nil || app.ID != tt.appID {
				t.Fatalf("got stage=%q app=%v", got, app)
			}
			if tt.next == StageRejected && app.Status != "rejected" {
				t.Fatalf("不採用にした応募を返していない: %+v", app)
			}
			if store.savedCloseID != tt.wantClose || (tt.wantClose != 0 && store.savedCloseResult != tt.wantResult) {
				t.Errorf("close = %d/%q, want %d/%q", store.savedCloseID, store.savedCloseResult, tt.wantClose, tt.wantResult)
			}
			var ins []string
			for _, r := range store.savedInserts {
				if r.ApplicationID != tt.appID {
					t.Errorf("別の応募に行を足した: %d", r.ApplicationID)
				}
				if (r.Result == "pending") != (r.DecidedAt == nil) {
					t.Errorf("結果と決定日時が食い違う: %+v", r)
				}
				ins = append(ins, r.Stage+":"+r.Result)
			}
			if !slices.Equal(ins, tt.wantInserts) {
				t.Errorf("inserts = %v, want %v", ins, tt.wantInserts)
			}
		})
	}
}

func TestValidMeetingURL(t *testing.T) {
	tests := []struct {
		provider, url string
		want          bool
	}{
		{"zoom", "https://zoom.us/j/1234567890", true},
		{"zoom", "https://us02web.zoom.us/j/1234567890?pwd=abc", true},
		{"zoom", "HTTPS://Zoom.US/j/1", true},
		{"meet", "https://meet.google.com/abc-defg-hij", true},
		{"meet", "https://meet.google.com/abc-defg-hij?authuser=0", true},
		{"zoom", "https://zoom.us/my/sample.room", true},
		{"zoom", "https://zoom.us/w/123", true},
		// プロバイダとホストが合わない
		{"meet", "https://zoom.us/j/1", false},
		{"zoom", "https://meet.google.com/abc-defg-hij", false},
		// 正規ホストに見せかけたもの
		{"zoom", "https://zoom.us.example.com/j/1", false},
		{"zoom", "https://evilzoom.us/j/1", false},
		{"zoom", "https://example.com/zoom.us/j/1", false},
		{"zoom", "https://zoom.us@example.com/j/1", false},
		{"zoom", "https://user@zoom.us/j/1", false},
		{"zoom", "https://zoom.us./j/1", false},
		{"meet", "https://meet.google.com.example.com/abc", false},
		{"meet", "https://x.meet.google.com/abc", false},
		// https 以外・ポート指定・パス無し
		{"zoom", "http://zoom.us/j/1", false},
		{"zoom", "javascript:alert(1)", false},
		{"zoom", "//zoom.us/j/1", false},
		{"zoom", "https://zoom.us:8443/j/1", false},
		{"zoom", "https://zoom.us", false},
		{"meet", "https://meet.google.com/", false},
		{"zoom", "", false},
		{"teams", "https://teams.microsoft.com/l/meetup-join/1", false},
		{"zoom", "https://zoom.us/j/" + strings.Repeat("1", 600), false},
		// 全角記号でホストを偽る・正規ホスト上の転送ページ・会議以外のパス
		{"zoom", "https://evil.com／.zoom.us/j/1", false},
		{"zoom", "https://evil.com%ef%bc%8f.zoom.us/j/1", false},
		{"meet", "https://meet.google.com/linkredirect?dest=https://example.com/", false},
		{"meet", "https://meet.google.com/abc-defg-hij/x", false},
		{"zoom", "https://zoom.us/s/1", false},
		{"zoom", "https://zoom.us/j/1%2F..%2Fx", false},
	}
	for _, tt := range tests {
		t.Run(tt.provider+" "+tt.url, func(t *testing.T) {
			if got := validMeetingURL(tt.provider, tt.url); got != tt.want {
				t.Errorf("validMeetingURL(%q, %q) = %v, want %v", tt.provider, tt.url, got, tt.want)
			}
		})
	}
}

func TestCreateInterview(t *testing.T) {
	at := time.Date(2027, 1, 20, 10, 0, 0, 0, time.UTC)
	valid := InterviewInput{Stage: "first", ScheduledAt: at, MeetingProvider: "zoom", MeetingURL: "https://zoom.us/j/1"}
	tests := []struct {
		name      string
		companyID uint
		appID     uint
		status    string
		stages    []models.ApplicationStage
		mutate    func(*InterviewInput)
		wantErr   error
	}{
		{name: "設定できる", companyID: 3, appID: 5, status: "document_passed"},
		{name: "最終面接を Meet で設定できる", companyID: 3, appID: 5, status: "interview_in_progress",
			mutate: func(in *InterviewInput) {
				in.Stage, in.MeetingProvider, in.MeetingURL = "final", "meet", "https://meet.google.com/abc-defg-hij"
			}},
		{name: "他社の応募は403", companyID: 4, appID: 5, status: "applied", wantErr: shared.ErrForbidden},
		{name: "存在しない応募は403", companyID: 3, appID: 99, status: "applied", wantErr: shared.ErrForbidden},
		{name: "URLがプロバイダのホストでなければ422", companyID: 3, appID: 5, status: "applied",
			mutate: func(in *InterviewInput) { in.MeetingURL = "https://example.com/j/1" }, wantErr: ErrSelectionInvalid},
		{name: "プロバイダが zoom/meet 以外は422", companyID: 3, appID: 5, status: "applied",
			mutate: func(in *InterviewInput) { in.MeetingProvider = "teams" }, wantErr: ErrSelectionInvalid},
		{name: "書類の段階には面接を付けない", companyID: 3, appID: 5, status: "applied",
			mutate: func(in *InterviewInput) { in.Stage = "screening" }, wantErr: ErrSelectionInvalid},
		{name: "日時が無ければ422", companyID: 3, appID: 5, status: "applied",
			mutate: func(in *InterviewInput) { in.ScheduledAt = time.Time{} }, wantErr: ErrSelectionInvalid},
		{name: "終了した応募は409", companyID: 3, appID: 5, status: "withdrawn", wantErr: ErrSelectionConflict},
		{name: "不合格のステップの応募は409", companyID: 3, appID: 5, status: "interview_scheduled",
			stages: []models.ApplicationStage{stageRow(2, 5, "first", "rejected")}, wantErr: ErrSelectionConflict},
		{name: "内定のステップの応募は409", companyID: 3, appID: 5, status: "offered",
			stages: []models.ApplicationStage{stageRow(5, 5, "offer", "pending")}, wantErr: ErrSelectionConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, store := newSelectionFixture(tt.status, tt.stages...)
			in := valid
			if tt.mutate != nil {
				tt.mutate(&in)
			}
			iv, err := s.CreateInterview(context.Background(), tt.companyID, tt.appID, in)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if store.created != nil {
					t.Fatal("拒否したのに保存した")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if iv.ApplicationID != 5 || store.createdFor != 7 || iv.MeetingURL != in.MeetingURL || !iv.ScheduledAt.Equal(at) ||
				iv.Stage != in.Stage || iv.MeetingProvider != in.MeetingProvider {
				t.Fatalf("保存内容が違う: %+v for=%d", iv, store.createdFor)
			}
		})
	}
}

func TestForCompanyApplications(t *testing.T) {
	future := time.Now().Add(time.Hour)
	beforeStatus := "interview_scheduled"
	s, store := newSelectionFixture("applied",
		stageRow(1, 5, "screening", "passed"), stageRow(2, 5, "first", "pending"),
		stageRow(3, 8, "first", "pending"),
	)
	store.interviews = []models.SelectionInterview{
		{ID: 1, ApplicationID: 5, Stage: "first"},
		{ID: 2, ApplicationID: 8, Stage: "first"},
	}
	apps := []*models.UserApplicationStatus{
		{ID: 5, CompanyID: 3},
		{ID: 6, CompanyID: 3},
		{ID: 8, CompanyID: 4},                      // 他社の応募が混ざっても返さない
		{ID: 10, CompanyID: 3, Status: "rejected"}, // ステータスで不採用にした応募は不合格の列
		// 公開日時前でも企業側は不合格の列
		{ID: 11, CompanyID: 3, Status: "rejected", ResultDiscloseAt: &future, StatusBeforeResult: &beforeStatus},
	}
	stages, interviews, err := s.ForCompanyApplications(context.Background(), 3, apps)
	if err != nil {
		t.Fatal(err)
	}
	if stages[5] != "first" || stages[6] != "screening" || stages[10] != "rejected" || stages[11] != "rejected" {
		t.Errorf("stages = %v", stages)
	}
	if _, ok := stages[8]; ok {
		t.Error("他社の応募の段階を返した")
	}
	if len(interviews[5]) != 1 || len(interviews[8]) != 0 {
		t.Errorf("interviews = %v", interviews)
	}
	if _, _, err := s.ForCompanyApplications(context.Background(), 0, apps); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("企業IDが無ければ403: %v", err)
	}
}

func TestInterviewsForStudent(t *testing.T) {
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Hour), now.Add(-time.Hour)
	before := "interview_scheduled"
	rejectedAt := now.Add(-time.Minute)
	s, store := newSelectionFixture("applied",
		stageRow(1, 6, "first", "rejected"),
	)
	s.now = func() time.Time { return now }
	store.interviews = []models.SelectionInterview{
		{ID: 1, ApplicationID: 5},  // 進行中 → 出す
		{ID: 2, ApplicationID: 6},  // 公開日時前の不採用 → 進行中に見えているので出す（消すと結果が分かる）
		{ID: 3, ApplicationID: 7},  // 辞退 → 出さない
		{ID: 4, ApplicationID: 9},  // 他人の応募 → 出さない
		{ID: 5, ApplicationID: 10}, // 公開日時を過ぎた不採用 → 出さない
		// 公開日時前の不採用で、不合格にした後に作られた面接（競合）→ 出さない
		{ID: 6, ApplicationID: 6, CreatedAt: rejectedAt.Add(time.Second)},
	}
	apps := []*models.UserApplicationStatus{
		{ID: 5, UserID: 7, Status: "interview_scheduled"},
		{ID: 6, UserID: 7, Status: "rejected", ResultDiscloseAt: &later, StatusBeforeResult: &before, StatusUpdatedAt: &rejectedAt},
		{ID: 7, UserID: 7, Status: "withdrawn"},
		{ID: 9, UserID: 8, Status: "interview_scheduled"},
		{ID: 10, UserID: 7, Status: "rejected", ResultDiscloseAt: &earlier},
	}
	got, err := s.InterviewsForStudent(context.Background(), 7, apps)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[5]) != 1 || len(got[6]) != 1 || got[6][0].ID != 2 || len(got[7]) != 0 || len(got[9]) != 0 || len(got[10]) != 0 {
		t.Errorf("got = %v", got)
	}
}
