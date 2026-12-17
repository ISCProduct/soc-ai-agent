package company

import (
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// crawlCompanyRepoStub は企業クロールが使う FindByName・Create だけを持つ偽物（ほかを呼ぶと nil で落ちる）。
type crawlCompanyRepoStub struct {
	repository.CompanyRepository
	created *models.Company
}

func (r *crawlCompanyRepoStub) FindByName(string) (*models.Company, error) {
	return nil, repository.ErrNotFound
}

func (r *crawlCompanyRepoStub) Create(c *models.Company) error {
	r.created = c
	return nil
}

// 企業クロールで見つけた企業は、有効（IsActive=true）で作る（SOCAIAGENT-959 のレビュー指摘）。
// IsActive の gorm の default タグを外したので、書き忘れると false のまま保存され、一覧・検索から黙って消える。
func TestExecuteCompanyCrawl_CreatesActiveCompany(t *testing.T) {
	repo := &crawlCompanyRepoStub{}
	s := &CrawlService{companyRepo: repo}

	if err := s.executeCompanyCrawl(&models.CrawlSource{Name: "新しい株式会社", SourceType: "crawl"}); err != nil {
		t.Fatalf("executeCompanyCrawl: %v", err)
	}
	if repo.created == nil {
		t.Fatal("企業を作っていない")
	}
	if !repo.created.IsActive {
		t.Error("クロールで見つけた企業が無効（IsActive=false）で作られた")
	}
	if repo.created.DataStatus != "draft" || !repo.created.IsProvisional {
		t.Errorf("下書き・仮の企業として作る: status=%q provisional=%v", repo.created.DataStatus, repo.created.IsProvisional)
	}
}
