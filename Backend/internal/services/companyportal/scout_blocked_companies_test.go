package companyportal

import (
	"context"
	"errors"
	"testing"

	"Backend/internal/services/shared"
)

// SOCAIAGENT-1019: ブロック中の企業は本人の分だけ返す。利用者の分からない呼び出しはストアへ行かせない。
func TestScoutService_ListBlockedCompanies(t *testing.T) {
	store := newFakeScoutStore()
	_ = store.BlockCompany(101, 1)
	_ = store.BlockCompany(202, 2)
	svc := NewScoutService(store, fakeVisible{ok: true}, fakeUserReader{}, fakeCompanyReader{}, &fakeMailer{}, "http://localhost:3000")

	got, err := svc.ListBlockedCompanies(context.Background(), 101)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("本人のブロックだけ返すべき: %+v", got)
	}

	if _, err := svc.ListBlockedCompanies(context.Background(), 0); !errors.Is(err, shared.ErrForbidden) {
		t.Fatalf("利用者なしは ErrForbidden であるべき: %v", err)
	}
}
