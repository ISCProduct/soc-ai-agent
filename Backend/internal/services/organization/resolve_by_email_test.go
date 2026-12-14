package organization

import (
	"context"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-988: メールアドレスのドメインから学園を引く。無効な学園は一致とみなさない。
func TestOrganizationService_ResolveByEmail(t *testing.T) {
	svc, repo := newEmailDomainService()
	repo.orgs[3] = &models.Organization{ID: 3, Name: "学園C", Slug: "c", Status: models.OrgStatusDisabled, EmailDomains: "c.example.ac.jp"}
	tests := []struct {
		email  string
		wantID uint
	}{
		{"s1@b.example.ac.jp", 2},
		{"S1@B.Example.AC.JP", 2},
		{"s1@x.b.example.ac.jp", 0},
		{"s1@c.example.ac.jp", 0}, // 無効な学園
		{"s1@gmail.com", 0},
		{"no-at-mark", 0},
		{"", 0},
	}
	for _, tt := range tests {
		t.Run(tt.email, func(t *testing.T) {
			org, err := svc.ResolveByEmail(context.Background(), tt.email)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var got uint
			if org != nil {
				got = org.ID
			}
			if got != tt.wantID {
				t.Fatalf("got %d want %d", got, tt.wantID)
			}
		})
	}
}
