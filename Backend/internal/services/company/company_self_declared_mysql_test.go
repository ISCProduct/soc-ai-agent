package company_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/repositories"
	"Backend/internal/services/company"
	"Backend/internal/services/companyportal"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// 実 MySQL で、企業が自社プロフィールで書いた項目を AI の再取得が上書きしないことを確かめる（SOCAIAGENT-957）。
// AI は makeChatCompletionsServer のスタブで、概要「テスト企業の概要」・業種「IT・ソフトウェア」などを返す。

// newSelfDeclaredTestDB は TEST_MYSQL_DSN のサーバーに使い捨てのデータベースを作り、companies を用意する。
func newSelfDeclaredTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	config, err := mysqlDriver.ParseDSN(dsn)
	require.NoError(t, err)
	config.DBName = ""
	adminDB, err := sql.Open("mysql", config.FormatDSN())
	require.NoError(t, err)
	suffix := make([]byte, 8)
	_, err = rand.Read(suffix)
	require.NoError(t, err)
	name := fmt.Sprintf("self_declared_%x", suffix)
	_, err = adminDB.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = adminDB.Exec("DROP DATABASE `" + name + "`")
		_ = adminDB.Close()
	})

	config.DBName = name
	config.ParseTime = true
	db, err := gorm.Open(gormMySQL.New(gormMySQL.Config{DSN: config.FormatDSN()}), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	// 使い捨てのテスト用データベースにだけ表を作る（本番のスキーマは migrations が正）。
	require.NoError(t, db.AutoMigrate(&models.Company{}))
	return db
}

func loadCompany(t *testing.T, db *gorm.DB, id uint) models.Company {
	t.Helper()
	var c models.Company
	require.NoError(t, db.First(&c, id).Error)
	return c
}

func TestFetchAndSave_KeepsSelfDeclaredFieldsMySQL(t *testing.T) {
	db := newSelfDeclaredTestDB(t)
	repo := repositories.NewCompanyRepository(db)
	c := &models.Company{Name: "テスト株式会社", Description: "AI の古い概要", Industry: "旧業種",
		FieldSources: map[string]string{companyfetch.FieldDescription: companyfetch.FieldSrcAI, companyfetch.FieldIndustry: companyfetch.FieldSrcAI}}
	require.NoError(t, db.Create(c).Error)

	// 企業が概要だけを直す
	desc := "企業が書いた概要"
	_, err := companyportal.NewProfileService(repo).Update(context.Background(), c.ID, companyportal.ProfileInput{Description: &desc})
	require.NoError(t, err)

	srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer srv.Close()
	fetcher := company.NewCompanyInfoFetcher(repo, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
	_, err = fetcher.FetchAndSave(context.Background(), c.ID, true)
	require.NoError(t, err)

	got := loadCompany(t, db, c.ID)
	assert.Equal(t, "企業が書いた概要", got.Description, "企業が書いた概要を AI の値で上書きしない")
	assert.Equal(t, companyfetch.FieldSrcCompany, got.FieldSources[companyfetch.FieldDescription])
	assert.Equal(t, "IT・ソフトウェア", got.Industry, "企業が書いていない項目は AI の値で更新する")
	assert.Equal(t, companyfetch.FieldSrcAI, got.FieldSources[companyfetch.FieldIndustry])
	assert.NotNil(t, got.InfoFetchedAt, "取得の記録は書く")
}

func TestProfileUpdate_ClearsEmployeeCountBasisMySQL(t *testing.T) {
	db := newSelfDeclaredTestDB(t)
	repo := repositories.NewCompanyRepository(db)
	c := &models.Company{Name: "テスト株式会社", EmployeeCount: 5000, EmployeeCountBasis: models.EmployeeCountBasisConsolidated,
		FieldSources: map[string]string{companyfetch.FieldEmployeeCount: companyfetch.FieldSrcAI}}
	require.NoError(t, db.Create(c).Error)

	// 企業が単体の人数に直す（基準は入力できない）
	count := 300
	_, err := companyportal.NewProfileService(repo).Update(context.Background(), c.ID, companyportal.ProfileInput{EmployeeCount: &count})
	require.NoError(t, err)

	got := loadCompany(t, db, c.ID)
	assert.Equal(t, 300, got.EmployeeCount)
	assert.Equal(t, "", got.EmployeeCountBasis, "前の人数の基準（連結）を残さない")
	assert.Equal(t, companyfetch.FieldSrcCompany, got.FieldSources[companyfetch.FieldEmployeeCount])
}

func TestFetchAndSave_KeepsProfileSavedDuringFetchMySQL(t *testing.T) {
	db := newSelfDeclaredTestDB(t)
	repo := repositories.NewCompanyRepository(db)
	c := &models.Company{Name: "テスト株式会社"}
	require.NoError(t, db.Create(c).Error)

	// AI の応答を待っている間に、企業が自社プロフィールを保存する
	inner := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer inner.Close()
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() {
			desc, culture := "取得中に企業が書いた概要", "取得中に企業が書いた社風"
			_, err := companyportal.NewProfileService(repo).Update(context.Background(), c.ID,
				companyportal.ProfileInput{Description: &desc, Culture: &culture})
			assert.NoError(t, err)
		})
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	fetcher := company.NewCompanyInfoFetcher(repo, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
	_, err := fetcher.FetchAndSave(context.Background(), c.ID, true)
	require.NoError(t, err)

	got := loadCompany(t, db, c.ID)
	assert.Equal(t, "取得中に企業が書いた概要", got.Description, "取得中に企業が保存した概要が残る")
	assert.Equal(t, "取得中に企業が書いた社風", got.Culture, "取得中に企業が保存した社風が残る")
	assert.Equal(t, companyfetch.FieldSrcCompany, got.FieldSources[companyfetch.FieldDescription])
	assert.Equal(t, companyfetch.FieldSrcCompany, got.FieldSources[companyfetch.FieldCulture])
	assert.Equal(t, "IT・ソフトウェア", got.Industry, "企業が書いていない項目は AI の値で更新する")
	assert.Equal(t, "クラウドサービスの開発", got.MainBusiness)
	assert.WithinDuration(t, time.Now(), *got.InfoFetchedAt, time.Minute)
}

// SOCAIAGENT-1002・957: 企業がポータルで公式サイトURLを変えたら、出所を company にする（IR の取り込みが読まない）。
// 変えずに送り直しただけなら、公的ソースの出所はそのまま残す。
func TestProfileUpdate_URLの出所を自己申告にするMySQL(t *testing.T) {
	db := newSelfDeclaredTestDB(t)
	repo := repositories.NewCompanyRepository(db)
	newCompany := func() *models.Company {
		c := &models.Company{Name: "テスト株式会社", WebsiteURL: "https://kakuu.example.invalid/",
			FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcGBiz}}
		require.NoError(t, db.Create(c).Error)
		return c
	}

	changed := newCompany()
	url := "https://changed.example.invalid/"
	_, err := companyportal.NewProfileService(repo).Update(context.Background(), changed.ID, companyportal.ProfileInput{WebsiteURL: &url})
	require.NoError(t, err)
	got := loadCompany(t, db, changed.ID)
	assert.Equal(t, url, got.WebsiteURL)
	assert.Equal(t, companyfetch.FieldSrcCompany, got.FieldSources[companyfetch.FieldWebsiteURL], "企業が変えたURLに公的ソースの出所を残さない")

	same := newCompany()
	sameURL := "https://kakuu.example.invalid/"
	_, err = companyportal.NewProfileService(repo).Update(context.Background(), same.ID, companyportal.ProfileInput{WebsiteURL: &sameURL})
	require.NoError(t, err)
	got = loadCompany(t, db, same.ID)
	assert.Equal(t, companyfetch.FieldSrcGBiz, got.FieldSources[companyfetch.FieldWebsiteURL], "変えていないURLの出所はそのまま")
}
