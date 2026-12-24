package auth

import (
	"testing"
	"time"

	"Backend/internal/models"
)

// SOCAIAGENT-1046: 本人と最後に確かめた時刻は、最終ログインとメールの確認のうち新しいほう。
// まだ一度もログインしていなければ nil（再確認を求めない）。
func TestLastConfirmedAt(t *testing.T) {
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	at := func(d int) *time.Time { v := base.Add(time.Duration(d) * time.Hour); return &v }
	tests := []struct {
		name      string
		lastLogin *time.Time
		verified  *time.Time
		want      *time.Time
	}{
		{"ログインが無ければ nil", nil, at(5), nil},
		{"ログインも確認も無ければ nil", nil, nil, nil},
		{"確認が新しければ確認の時刻", at(0), at(5), at(5)},
		{"ログインが新しければログインの時刻", at(5), at(0), at(5)},
		{"同じ時刻ならログインの時刻", at(3), at(3), at(3)},
		{"確認が無ければログインの時刻", at(2), nil, at(2)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lastConfirmedAt(&models.User{LastLoginAt: tt.lastLogin, EmailVerifiedAt: tt.verified})
			if (got == nil) != (tt.want == nil) || (got != nil && !got.Equal(*tt.want)) {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}
