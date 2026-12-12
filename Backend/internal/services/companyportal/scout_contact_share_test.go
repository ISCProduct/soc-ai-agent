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

	cases := []struct {
		name       string
		status     string
		user       *models.User
		share      bool
		enabled    bool
		wantErr    bool
		wantShared bool
	}{
		{name: "同意して承諾すると同意日時を記録する", status: models.ScoutStatusViewed, user: student, share: true, enabled: true, wantShared: true},
		{name: "未読からでも同意できる", status: models.ScoutStatusSent, user: student, share: true, enabled: true, wantShared: true},
		{name: "同意しない承諾は記録しない", status: models.ScoutStatusViewed, user: student, share: false, enabled: true},
		{name: "ゲストは同意しても記録しない", status: models.ScoutStatusViewed, user: guest, share: true, enabled: true},
		{name: "機能が無効なら同意しても記録しない", status: models.ScoutStatusViewed, user: student, share: true, enabled: false},
		{name: "承諾済みには遡って開示しない", status: models.ScoutStatusAccepted, user: student, share: true, enabled: true},
		{name: "辞退済みは承諾も開示もできない", status: models.ScoutStatusDeclined, user: student, share: true, enabled: true, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeScoutStore()
			store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 10, Status: tc.status}}
			svc := NewScoutService(store, fakeVisible{ok: true}, fakeUserReader{user: tc.user}, nil, nil, "")
			svc.now = func() time.Time { return now }
			svc.contactShareEnabled = func() bool { return tc.enabled }

			got, err := svc.Accept(context.Background(), 10, 1, tc.share)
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
		store.contactEmails = map[uint]string{1: "student-a@example.test"}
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
				t.Fatalf("有効時のメール: %v", got)
			}
		} else {
			if got[1] != "" || store.contactEmailsCalled {
				t.Fatalf("無効時にメールを引いている: %v called=%v", got, store.contactEmailsCalled)
			}
		}
	}
}
