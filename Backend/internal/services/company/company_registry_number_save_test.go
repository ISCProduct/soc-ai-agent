package company

// PR #3545 のレビュー対応。登記で分かった法人番号の保存が、企業レコード全体を書き戻さないこと、
// 名前検索に既存の所在地を渡して照合すること、商号が同じ別企業の結果を共有しないことを確かめる。
// 合成データのみ。実在の企業名・法人番号・住所は使わない。

import (
	"context"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/houjinbangou"
)

// fetchSaveRepoStub は FetchAndSave が使う3つだけを持つ。他のメソッドが呼ばれたら nil の埋め込みで panic する。
type fetchSaveRepoStub struct {
	repository.CompanyRepository
	stored      *models.Company
	updateCalls int
	saved       *models.Company
	savedFields []string
}

func (s *fetchSaveRepoStub) FindByID(uint) (*models.Company, error) { return s.stored, nil }
func (s *fetchSaveRepoStub) Update(*models.Company) error           { s.updateCalls++; return nil }
func (s *fetchSaveRepoStub) SaveFetchedInfo(_ context.Context, c *models.Company, fields []string) error {
	cp := *c
	s.saved, s.savedFields = &cp, fields
	return nil
}

// recordingHoujin は名前検索の引数を記録する。番号での照会は number が一致したときだけ返す。
type recordingHoujin struct {
	corp         *houjinbangou.Corporation
	resolveCalls int
	gotName      string
	gotHint      string
}

func (*recordingHoujin) Enabled() bool { return true }
func (h *recordingHoujin) FindByNumber(_ context.Context, number string) (*houjinbangou.Corporation, error) {
	if h.corp == nil || number != h.corp.CorporateNumber {
		return nil, nil
	}
	corp := *h.corp
	return &corp, nil
}
func (h *recordingHoujin) ResolveCorporateNumber(_ context.Context, name, hint string) (*houjinbangou.Corporation, error) {
	h.resolveCalls++
	h.gotName, h.gotHint = name, hint
	if h.corp == nil {
		return nil, nil
	}
	corp := *h.corp
	return &corp, nil
}

const aiInfoNoLocation = `{"description":"架空の事業","industry":"IT","location":"","website_url":"https://example.invalid","founded_year":2000,"employee_count":10,"main_business":"開発","culture":"","work_style":"","tech_stack":"","welfare_details":""}`

func TestFetchAndSave_登記の法人番号は行全体を保存せず差分保存に含める(t *testing.T) {
	ai := companyInfoAIServer(t, aiInfoNoLocation)
	repo := &fetchSaveRepoStub{stored: &models.Company{ID: 7, Name: "テスト架空商事株式会社"}}

	f := NewCompanyInfoFetcher(repo, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"))
	f.SetHoujinAddressFinder(&recordingHoujin{corp: &houjinbangou.Corporation{
		CorporateNumber: "9000000000001", Name: "テスト架空商事株式会社", PrefectureName: "東京都", CityName: "架空区", StreetNumber: "1-1",
	}})

	if _, err := f.FetchAndSave(context.Background(), 7, true); err != nil {
		t.Fatal(err)
	}
	if repo.updateCalls != 0 {
		t.Fatalf("企業レコード全体を保存した（Update=Save）: %d 回", repo.updateCalls)
	}
	saved := repo.saved
	if saved == nil {
		t.Fatal("差分保存が呼ばれていない")
	}
	if saved.CorporateNumber != "9000000000001" {
		t.Fatalf("法人番号が差分保存に渡っていない: %q", saved.CorporateNumber)
	}
	if saved.Location != "東京都架空区1-1" || saved.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
		t.Fatalf("登記の所在地が保存されない: loc=%q src=%v fields=%v", saved.Location, saved.FieldSources, repo.savedFields)
	}
}

func TestAcquireForCompany_法人番号なしの名前検索に既存の所在地を渡す(t *testing.T) {
	ai := companyInfoAIServer(t, aiInfoNoLocation)
	h := &recordingHoujin{} // 照合で拒否された（候補なし）とする
	f := NewCompanyInfoFetcher(nil, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"))
	f.SetHoujinAddressFinder(h)

	company := &models.Company{ID: 3, Name: "テスト架空商事株式会社", Location: "大阪府架空市"}
	got, err := f.acquireForCompany(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	if h.resolveCalls != 1 || h.gotName != "テスト架空商事株式会社" || h.gotHint != "大阪府架空市" {
		t.Fatalf("名前検索の引数が違う: calls=%d name=%q hint=%q", h.resolveCalls, h.gotName, h.gotHint)
	}
	if got.CorporateNumber != "" || company.CorporateNumber != "" {
		t.Fatalf("照合を通らない番号が入った: result=%q company=%q", got.CorporateNumber, company.CorporateNumber)
	}
}

func TestAcquire_法人番号なしは商号と空のヒントで登記を引いて採用する(t *testing.T) {
	ai := companyInfoAIServer(t, aiInfoNoLocation)
	h := &recordingHoujin{corp: &houjinbangou.Corporation{
		CorporateNumber: "9000000000002", Name: "テスト架空工業株式会社", PrefectureName: "福岡県", CityName: "架空市", StreetNumber: "2-2",
	}}
	f := NewCompanyInfoFetcher(nil, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"))
	f.SetHoujinAddressFinder(h)

	got, err := f.Acquire(context.Background(), "テスト架空工業株式会社", "")
	if err != nil {
		t.Fatal(err)
	}
	if h.resolveCalls != 1 || h.gotName != "テスト架空工業株式会社" || h.gotHint != "" {
		t.Fatalf("名前検索の引数が違う: calls=%d name=%q hint=%q", h.resolveCalls, h.gotName, h.gotHint)
	}
	if got.Location != "福岡県架空市2-2" || got.CorporateNumber != "9000000000002" || got.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
		t.Fatalf("登記が採用されない: loc=%q number=%q src=%v", got.Location, got.CorporateNumber, got.FieldSources)
	}
}

func TestInfoFlightKey_商号が同じでも法人番号か所在地が違えば共有しない(t *testing.T) {
	a := &models.Company{Name: "テスト架空商事株式会社", CorporateNumber: "9000000000001"}
	b := &models.Company{Name: "テスト架空商事株式会社", CorporateNumber: "9000000000003"}
	c := &models.Company{Name: "テスト架空商事株式会社", Location: "大阪府架空市"}
	d := &models.Company{Name: "テスト架空商事株式会社", Location: "東京都架空区"}
	if infoFlightKey(a) == infoFlightKey(b) || infoFlightKey(c) == infoFlightKey(d) {
		t.Fatal("別企業の取得結果を共有するキーになっている")
	}
	if infoFlightKey(a) != infoFlightKey(&models.Company{Name: "テスト架空商事株式会社", CorporateNumber: "9000000000001"}) {
		t.Fatal("同じ企業の同時取得はまとめる")
	}
}
