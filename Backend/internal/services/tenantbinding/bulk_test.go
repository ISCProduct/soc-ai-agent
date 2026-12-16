package tenantbinding_test

import (
	"context"
	"maps"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/tenantbinding/bindingtest"
)

// SOCAIAGENT-988（J7）: 既定組織にいる、学園のドメインの確認済みの利用者を一括で移す。dry-run では何も変えない。
func TestBinder_BindDefaultUsers(t *testing.T) {
	users := []models.User{
		{ID: 1, Email: "s1@a.example.ac.jp", SchoolName: "A1校", OrganizationID: models.DefaultOrganizationID},
		{ID: 2, Email: "s2@A.Example.ac.jp", OrganizationID: models.DefaultOrganizationID},
		{ID: 3, Email: "s3@b.example.ac.jp", OrganizationID: models.DefaultOrganizationID},
		{ID: 4, Email: "s4@gmail.com", OrganizationID: models.DefaultOrganizationID},
	}
	wantCounts := map[string]int{"a": 2, "b": 1}
	for _, dryRun := range []bool{true, false} {
		name := "実行"
		if dryRun {
			name = "dry-run"
		}
		t.Run(name, func(t *testing.T) {
			binder, repo := bindingtest.New()
			repo.DefaultUsers = users
			// 4 は対象外なので数えない
			repo.Related = map[uint]map[string]int64{
				1: {"chat_messages": 4, "api_call_logs": 3},
				3: {"chat_messages": 1, "user_weight_scores": 40, "api_call_logs": 2},
				4: {"chat_messages": 99, "api_call_logs": 9},
			}
			summary, err := binder.BindDefaultUsers(context.Background(), dryRun)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(summary.BySlug, wantCounts) {
				t.Fatalf("件数 = %v, want %v", summary.BySlug, wantCounts)
			}
			wantRelated := map[string]int64{"chat_messages": 5, "user_weight_scores": 40, "api_call_logs": 5}
			if !maps.Equal(summary.Related, wantRelated) {
				t.Fatalf("移す関連データ = %v, want %v", summary.Related, wantRelated)
			}
			if summary.Skipped != 1 {
				t.Fatalf("対象外 = %d, want 1", summary.Skipped)
			}
			if dryRun {
				if len(repo.Moves) != 0 || summary.Moved != 0 {
					t.Fatalf("dry-run で移した: %+v", repo.Moves)
				}
				return
			}
			if summary.Moved != 3 || len(repo.Moves) != 3 {
				t.Fatalf("moved=%d moves=%+v, want 3", summary.Moved, repo.Moves)
			}
			if m := repo.Moves[0]; m.UserID != 1 || m.OrgID != bindingtest.OrgA || m.SchoolID == nil || *m.SchoolID != bindingtest.SchoolA {
				t.Fatalf("1人目の移し先 = %+v, want 学園A・学校A1", m)
			}
			if m := repo.Moves[1]; m.UserID != 2 || m.OrgID != bindingtest.OrgA || m.SchoolID != nil {
				t.Fatalf("2人目の移し先 = %+v, want 学園A・学校は未設定", m)
			}
		})
	}
}
