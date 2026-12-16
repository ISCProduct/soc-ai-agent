package models

import (
	"testing"
	"time"
)

// TestStatusForStudent は、公開日時前の不採用を学生に見せないことを検証する（SOCAIAGENT-911）。
func TestStatusForStudent(t *testing.T) {
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	before := now.Add(-time.Hour)
	after := now.Add(time.Hour)
	prevUpdated := now.Add(-48 * time.Hour)
	rejectedAt := now.Add(-time.Minute)
	str := func(s string) *string { return &s }

	tests := []struct {
		name        string
		app         UserApplicationStatus
		wantStatus  string
		wantUpdated *time.Time
	}{
		{"公開日時前の不採用は前の状態を見せる",
			UserApplicationStatus{Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &after, StatusBeforeResult: str("interview_scheduled"), StatusUpdatedAtBeforeResult: &prevUpdated},
			"interview_scheduled", &prevUpdated},
		{"公開日時ちょうどは不採用を見せる",
			UserApplicationStatus{Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &now, StatusBeforeResult: str("applied")},
			"rejected", &rejectedAt},
		{"公開日時を過ぎた不採用は見せる",
			UserApplicationStatus{Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &before},
			"rejected", &rejectedAt},
		{"公開日時の無い不採用（以前の応募）は見せる",
			UserApplicationStatus{Status: "rejected", StatusUpdatedAt: &rejectedAt},
			"rejected", &rejectedAt},
		{"前の状態が欠けていても不採用は出さない",
			UserApplicationStatus{Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &after},
			"applied", nil},
		{"不採用以外はそのまま",
			UserApplicationStatus{Status: "withdrawn", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &after, StatusBeforeResult: str("applied")},
			"withdrawn", &rejectedAt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, updated := tt.app.StatusForStudent(now)
			if status != tt.wantStatus {
				t.Errorf("status = %q, want %q", status, tt.wantStatus)
			}
			if (updated == nil) != (tt.wantUpdated == nil) || (updated != nil && !updated.Equal(*tt.wantUpdated)) {
				t.Errorf("updated = %v, want %v", updated, tt.wantUpdated)
			}
		})
	}
}
