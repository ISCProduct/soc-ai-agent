package companyportal

import (
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"testing"
	"time"
)

// SOCAIAGENT-897: 承諾時のメール開示同意。
// 同意は「学生が明示した」「ゲストでない」「機能が有効」のときだけ記録し、既存の承諾済みには遡らない。
func TestScoutService_Accept_連絡先開示の同意(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	student := &models.User{ID: 10, Name: "学生A", Email: "student-a@example.test"}
	guest := &models.User{ID: 10, Name: "ゲスト", Email: "guest@example.test", IsGuest: true}
	withdrawnAt := now.Add(-time.Hour)
	withdrawn := &models.User{ID: 10, Name: "退会", Email: "w@example.test", WithdrawnAt: &withdrawnAt}
	noEmail := &models.User{ID: 10, Name: "メールなし", Email: " "}
	lookupErr := errors.New("db down")

	cases := []struct {
		name    string
		status  string
		user    *models.User
		userErr error
		share   bool
		enabled bool
		wantErr bool
		// wantFatal は承諾ごと止めて ValidationError 以外のエラーを返すこと
		wantFatal  bool
		wantShared bool
	}{
		{name: "同意して承諾すると同意日時を記録する", status: models.ScoutStatusViewed, user: student, share: true, enabled: true, wantShared: true},
		{name: "未読からでも同意できる", status: models.ScoutStatusSent, user: student, share: true, enabled: true, wantShared: true},
		{name: "同意しない承諾は記録しない", status: models.ScoutStatusViewed, user: student, share: false, enabled: true},
		{name: "ゲストは同意しても記録しない", status: models.ScoutStatusViewed, user: guest, share: true, enabled: true},
		{name: "機能が無効なら同意しても記録しない", status: models.ScoutStatusViewed, user: student, share: true, enabled: false},
		{name: "承諾済みには遡って開示しない", status: models.ScoutStatusAccepted, user: student, share: true, enabled: true},
		{name: "退会済みは同意しても記録しない", status: models.ScoutStatusViewed, user: withdrawn, share: true, enabled: true},
		{name: "メールが空なら記録しない", status: models.ScoutStatusViewed, user: noEmail, share: true, enabled: true},
		{name: "学生の取得に失敗したら承諾もしない", status: models.ScoutStatusViewed, userErr: lookupErr, share: true, enabled: true, wantFatal: true},
		{name: "同意しない承諾は学生の取得失敗に影響されない", status: models.ScoutStatusViewed, userErr: lookupErr, share: false, enabled: true},
		{name: "辞退済みは承諾も開示もできない", status: models.ScoutStatusDeclined, user: student, share: true, enabled: true, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeScoutStore()
			store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 10, Status: tc.status}}
			svc := NewScoutService(store, fakeVisible{ok: true}, fakeUserReader{user: tc.user, err: tc.userErr}, nil, nil, "")
			svc.now = func() time.Time { return now }
			svc.contactShareEnabled = func() bool { return tc.enabled }

			got, err := svc.Accept(context.Background(), 10, 1, tc.share)
			if tc.wantFatal {
				var ve *shared.ValidationError
				if err == nil || errors.As(err, &ve) {
					t.Fatalf("内部エラーで止めるべき: %v", err)
				}
				if store.scouts[0].Status != tc.status || store.scouts[0].ContactSharedAt != nil {
					t.Fatalf("承諾が進んでいる: %+v", store.scouts[0])
				}
				return
			}
			if tc.wantErr {
				var ve *shared.ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("validation expected, got %v", err)
				}
				if store.scouts[0].ContactSharedAt != nil {
					t.Fatal("辞退済みに同意が記録された")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != models.ScoutStatusAccepted {
				t.Fatalf("status=%s", got.Status)
			}
			shared := store.scouts[0].ContactSharedAt
			if tc.wantShared {
				if shared == nil || !shared.Equal(now) {
					t.Fatalf("同意日時が記録されていない: %v", shared)
				}
				if got.ContactSharedAt == nil {
					t.Fatal("応答に同意日時が無い")
				}
			} else if shared != nil {
				t.Fatalf("同意していないのに記録された: %v", shared)
			}
		})
	}
}

func TestScoutService_ListCompanyScouts_開示済みのメールだけ付ける(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		store := newFakeScoutStore()
		store.scouts = []models.Scout{
			{ID: 1, CompanyID: 1, UserID: 10, Status: models.ScoutStatusAccepted},
			{ID: 2, CompanyID: 1, UserID: 11, Status: models.ScoutStatusSent},
		}
		// 2 は一覧を読んだ後に同意付きで承諾された行（SQL はメールを返すが、返す行の状態はまだ sent）。
		store.contactEmails = map[uint]string{1: "student-a@example.test", 2: "late@example.test"}
		svc := NewScoutService(store, fakeVisible{ok: true}, nil, nil, nil, "")
		svc.contactShareEnabled = func() bool { return enabled }

		views, _, err := svc.ListCompanyScouts(context.Background(), 1, 30, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := map[uint]string{}
		for _, v := range views {
			got[v.ID] = v.StudentEmail
		}
		if enabled {
			if got[1] != "student-a@example.test" || got[2] != "" {
				t.Fatalf("有効時のメール（承諾済みの行だけに付ける）: %v", got)
			}
		} else {
			if got[1] != "" || store.contactEmailsCalled {
				t.Fatalf("無効時にメールを引いている: %v called=%v", got, store.contactEmailsCalled)
			}
		}
	}
}

// 同じスカウトを2回続けて承諾したとき、後着が「見つからない」にならないこと。
func TestScoutService_Accept_同時承諾の後着も成功として返す(t *testing.T) {
	store := newFakeScoutStore()
	store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 10, Status: models.ScoutStatusViewed}}
	store.beforeAccept = func() { store.scouts[0].Status = models.ScoutStatusAccepted }
	svc := NewScoutService(store, fakeVisible{ok: true}, nil, nil, nil, "")
	svc.contactShareEnabled = func() bool { return false }

	got, err := svc.Accept(context.Background(), 10, 1, false)
	if err != nil {
		t.Fatalf("後着の承諾がエラー: %v", err)
	}
	if got.Status != models.ScoutStatusAccepted {
		t.Fatalf("status=%s", got.Status)
	}
}

// ゲストには同意欄を出さない（機能が有効でも false）。
// 学生の取得失敗は「機能無効」と区別してエラーで返す（同意欄が消えたまま承諾させない）。
func TestScoutService_ContactShareEnabledFor(t *testing.T) {
	cases := []struct {
		name    string
		user    *models.User
		err     error
		enabled bool
		want    bool
		wantErr bool
	}{
		{name: "学生で有効", user: &models.User{ID: 10, Email: "a@example.test"}, enabled: true, want: true},
		{name: "機能無効", user: &models.User{ID: 10, Email: "a@example.test"}, enabled: false},
		{name: "機能無効なら取得失敗でもエラーにしない", err: errors.New("db down"), enabled: false},
		{name: "ゲスト", user: &models.User{ID: 10, Email: "g@example.test", IsGuest: true}, enabled: true},
		{name: "取得失敗はエラーで返す", err: errors.New("db down"), enabled: true, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewScoutService(newFakeScoutStore(), fakeVisible{ok: true}, fakeUserReader{user: tc.user, err: tc.err}, nil, nil, "")
			svc.contactShareEnabled = func() bool { return tc.enabled }
			got, err := svc.ContactShareEnabledFor(10)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got=%v want=%v", got, tc.want)
			}
		})
	}
}
