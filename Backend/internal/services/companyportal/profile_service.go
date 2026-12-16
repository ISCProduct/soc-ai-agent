package companyportal

// 企業ポータルの自社プロフィール編集（#1322）。
//
// 企業ポータルは自社の情報を読むことしかできず、間違いの修正も
// 運営への依頼になっていた。導入社数が増えたときに真っ先に壊れる。

import (
	"context"
	"strings"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"errors"
	"fmt"
)

type companyRepository interface {
	FindByID(id uint) (*models.Company, error)
	// SaveSelfDeclaredProfile は変えた列だけを書き、取得元を企業の自己申告（company）にする（SOCAIAGENT-957）。
	SaveSelfDeclaredProfile(ctx context.Context, company *models.Company, columns []string) error
}

type ProfileService struct {
	repo companyRepository
}

func NewProfileService(repo companyRepository) *ProfileService {
	return &ProfileService{repo: repo}
}

// ProfileInput は企業が自分で編集できる項目。
//
// ここに無い項目は企業からは変えられない。特に data_status / is_active /
// corporate_number は意図的に外している。公開状態を自己申告で変えられると
// 審査の意味が無くなり、法人番号は本人確認の根拠になっているため。
//
// ポインタ型は「指定されなかった項目は変更しない」を表す。
// 未指定とゼロ値を区別しないと、一部だけ更新したつもりで他が消える。
type ProfileInput struct {
	// Name は企業名。未指定なら変えない。空文字は不可。
	Name           *string
	Description    *string
	Industry       *string
	Location       *string
	WebsiteURL     *string
	LogoURL        *string
	FoundedYear    *int
	EmployeeCount  *int
	Culture        *string
	WorkStyle      *string
	WelfareDetails *string
	MainBusiness   *string
}

const (
	maxProfileTextLen  = 5000
	maxProfileShortLen = 255
	minFoundedYear     = 1800
	maxEmployeeCount   = 3_000_000
)

func (in ProfileInput) validate() error {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return &shared.ValidationError{Message: "企業名を入力してください"}
		}
		if len([]rune(name)) > maxProfileShortLen {
			return &shared.ValidationError{Message: "企業名が長すぎます"}
		}
	}
	if in.Description != nil && len([]rune(*in.Description)) > maxProfileTextLen {
		return &shared.ValidationError{Message: "企業概要が長すぎます"}
	}
	for _, f := range []struct {
		v    *string
		name string
	}{
		{in.Industry, "業種"},
		{in.Location, "所在地"},
		{in.WebsiteURL, "URL"},
		{in.LogoURL, "ロゴURL"},
	} {
		if f.v != nil && len([]rune(*f.v)) > maxProfileShortLen {
			return &shared.ValidationError{Message: f.name + "が長すぎます"}
		}
	}
	// 年と人数は明らかな誤りだけ弾く。厳しくすると正しい値まで入らなくなる。
	if in.FoundedYear != nil && *in.FoundedYear != 0 && *in.FoundedYear < minFoundedYear {
		return &shared.ValidationError{Message: "設立年が不正です"}
	}
	if in.EmployeeCount != nil && (*in.EmployeeCount < 0 || *in.EmployeeCount > maxEmployeeCount) {
		return &shared.ValidationError{Message: "従業員数が不正です"}
	}
	return nil
}

// Get は自社のプロフィールを返す。
func (s *ProfileService) Get(companyID uint) (*models.Company, error) {
	if companyID == 0 {
		return nil, shared.ErrForbidden
	}
	company, err := s.repo.FindByID(companyID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		// DB 障害は 403 にせず、呼び出し元で 500 にする（SOCAIAGENT-967）
		return nil, fmt.Errorf("企業の取得に失敗: %w", err)
	}
	if err != nil || company == nil {
		return nil, shared.ErrForbidden
	}
	return company, nil
}

// Update は自社のプロフィールを更新する。
//
// companyID は JWT 由来の値のみを渡すこと。他社のIDを渡せば他社を書き換えられる。
// 書くのは値が変わった列だけで、その項目の取得元を企業の自己申告にする。企業情報の再取得（AI など）は
// 企業の自己申告の項目を書かないので、企業が直した概要などが AI の推定文に戻らない（SOCAIAGENT-957）。
func (s *ProfileService) Update(ctx context.Context, companyID uint, in ProfileInput) (*models.Company, error) {
	company, err := s.Get(companyID)
	if err != nil {
		return nil, err
	}
	if err := in.validate(); err != nil {
		return nil, err
	}

	before := *company
	applyString(&company.Name, in.Name)
	applyString(&company.Description, in.Description)
	applyString(&company.Industry, in.Industry)
	applyString(&company.Location, in.Location)
	// URL を変えたら、保存（SaveSelfDeclaredProfile）が出所を company にする。公的ソースの出所が残らないので、
	// IR の取り込みは他社との資本関係の根拠として読まない（SOCAIAGENT-1002）。
	applyString(&company.WebsiteURL, in.WebsiteURL)
	applyString(&company.LogoURL, in.LogoURL)
	applyString(&company.Culture, in.Culture)
	applyString(&company.WorkStyle, in.WorkStyle)
	applyString(&company.WelfareDetails, in.WelfareDetails)
	applyString(&company.MainBusiness, in.MainBusiness)
	if in.FoundedYear != nil {
		company.FoundedYear = *in.FoundedYear
	}
	if in.EmployeeCount != nil && *in.EmployeeCount != company.EmployeeCount {
		company.EmployeeCount = *in.EmployeeCount
		// 基準（連結・単体）は前の人数のもの。自己申告では基準を入力できないので、人数を変えたら基準を空にする。
		// 残すと、たとえば「連結」で登録された企業が単体の人数に直しても、新しい人数が連結として扱われる。
		company.EmployeeCountBasis = ""
	}

	if err := s.repo.SaveSelfDeclaredProfile(ctx, company, changedProfileColumns(&before, company)); err != nil {
		return nil, err
	}
	return company, nil
}

// changedProfileColumns は自社プロフィールの保存で値が変わった列を返す。
// 送られても値が同じ項目は書かない（取得元も企業の自己申告にしない）。画面が全項目を送り直すたびに、
// 企業が見ただけの AI の推定文まで企業の自己申告として固定してしまわないため。
func changedProfileColumns(before, after *models.Company) []string {
	var cols []string
	for _, c := range []struct {
		col     string
		changed bool
	}{
		{"name", before.Name != after.Name},
		{"logo_url", before.LogoURL != after.LogoURL},
		{"description", before.Description != after.Description},
		{"industry", before.Industry != after.Industry},
		{"location", before.Location != after.Location},
		{"website_url", before.WebsiteURL != after.WebsiteURL},
		{"founded_year", before.FoundedYear != after.FoundedYear},
		{"employee_count", before.EmployeeCount != after.EmployeeCount},
		{"employee_count_basis", before.EmployeeCountBasis != after.EmployeeCountBasis},
		{"main_business", before.MainBusiness != after.MainBusiness},
		{"culture", before.Culture != after.Culture},
		{"work_style", before.WorkStyle != after.WorkStyle},
		{"welfare_details", before.WelfareDetails != after.WelfareDetails},
	} {
		if c.changed {
			cols = append(cols, c.col)
		}
	}
	return cols
}

func applyString(dst *string, src *string) {
	if src != nil {
		*dst = strings.TrimSpace(*src)
	}
}
