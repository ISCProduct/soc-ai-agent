package repositories

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"Backend/internal/companyfetch"
	"Backend/internal/models"

	"gorm.io/gorm"
)

// 企業の自己申告と AI 取得の保存（SOCAIAGENT-957）。
//
// どちらも行全体の保存（Save）をやめ、変えた列だけを書く。Save だと、AI 取得の最中に企業が保存した内容を、
// 取得を始めたときに読んだ古い値で上書きしてしまう。
// 企業が書いた項目は field_sources に company（企業の自己申告）として記録し、AI 取得はその項目を書かない。
// 書く時点の field_sources を SQL の中で見るので、取得の途中で企業が保存しても企業の値が残る。

// companyFieldColumns は field_sources のキー（companyfetch.Field*）→ companies の列。
var companyFieldColumns = map[string][]string{
	companyfetch.FieldDescription:    {"description"},
	companyfetch.FieldIndustry:       {"industry"},
	companyfetch.FieldLocation:       {"location"},
	companyfetch.FieldWebsiteURL:     {"website_url"},
	companyfetch.FieldFoundedYear:    {"founded_year"},
	companyfetch.FieldEmployeeCount:  {"employee_count", "employee_count_basis"},
	companyfetch.FieldMainBusiness:   {"main_business"},
	companyfetch.FieldCulture:        {"culture"},
	companyfetch.FieldWorkStyle:      {"work_style"},
	companyfetch.FieldTechStack:      {"tech_stack"},
	companyfetch.FieldWelfareDetails: {"welfare_details"},
}

// selfDeclaredProfileColumns は企業が自社プロフィールで書ける列 → field_sources のキー（取得元を持たない列は空）。
var selfDeclaredProfileColumns = map[string]string{
	"name":           "",
	"logo_url":       "",
	"description":    companyfetch.FieldDescription,
	"industry":       companyfetch.FieldIndustry,
	"location":       companyfetch.FieldLocation,
	"website_url":    companyfetch.FieldWebsiteURL,
	"founded_year":   companyfetch.FieldFoundedYear,
	"employee_count": companyfetch.FieldEmployeeCount,
	// 基準（連結・単体）は人数と組みで意味を持つので、人数と同じ取得元にする。
	"employee_count_basis": companyfetch.FieldEmployeeCount,
	"main_business":        companyfetch.FieldMainBusiness,
	"culture":              companyfetch.FieldCulture,
	"work_style":           companyfetch.FieldWorkStyle,
	"welfare_details":      companyfetch.FieldWelfareDetails,
}

// companyColumnValue は列の値を返す。上の2つの表に載る列だけを扱う。
func companyColumnValue(c *models.Company, column string) any {
	switch column {
	case "name":
		return c.Name
	case "logo_url":
		return c.LogoURL
	case "description":
		return c.Description
	case "industry":
		return c.Industry
	case "location":
		return c.Location
	case "website_url":
		return c.WebsiteURL
	case "founded_year":
		return c.FoundedYear
	case "employee_count":
		return c.EmployeeCount
	case "employee_count_basis":
		return c.EmployeeCountBasis
	case "main_business":
		return c.MainBusiness
	case "culture":
		return c.Culture
	case "work_style":
		return c.WorkStyle
	case "tech_stack":
		return c.TechStack
	case "welfare_details":
		return c.WelfareDetails
	}
	panic("companyColumnValue: 表に無い列 " + column)
}

// fieldSourcesObjectSQL は field_sources を JSON オブジェクトとして扱う式（NULL・JSON の null なら空のオブジェクト）。
const fieldSourcesObjectSQL = "IF(JSON_TYPE(`field_sources`) = 'OBJECT', `field_sources`, JSON_OBJECT())"

// selfDeclaredGuardSQL は、書く時点で field の取得元が company（企業の自己申告）なら真になる式。
// field は companyFieldColumns のキーだけ（固定の識別子）なので、そのまま JSON パスに入れてよい。
func selfDeclaredGuardSQL(field string) string {
	return fmt.Sprintf("COALESCE(JSON_UNQUOTE(JSON_EXTRACT(`field_sources`, '$.%s')) = '%s', FALSE)", field, companyfetch.FieldSrcCompany)
}

// SaveSelfDeclaredProfile は企業が自社プロフィールで変えた列（columns）だけを company の値で書き、
// そのうち取得元を持つ項目の field_sources を company（企業の自己申告）にする。他の項目の取得元はそのまま残す。
// company.FieldSources も同じように書き換える。columns が空なら何もしない。
func (r *CompanyRepository) SaveSelfDeclaredProfile(ctx context.Context, company *models.Company, columns []string) error {
	if len(columns) == 0 {
		return nil
	}
	fields := map[string]any{}
	var declared []string
	for _, col := range columns {
		field, ok := selfDeclaredProfileColumns[col]
		if !ok {
			return fmt.Errorf("SaveSelfDeclaredProfile: 企業が書けない列 %q", col)
		}
		fields[col] = companyColumnValue(company, col)
		if field != "" && !slices.Contains(declared, field) {
			declared = append(declared, field)
		}
	}
	slices.Sort(declared)
	if len(declared) > 0 {
		expr := fieldSourcesObjectSQL
		for _, field := range declared {
			expr = fmt.Sprintf("JSON_SET(%s, '$.%s', '%s')", expr, field, companyfetch.FieldSrcCompany)
		}
		fields["field_sources"] = gorm.Expr(expr)
	}
	if err := r.db.WithContext(ctx).Model(&models.Company{}).Where("id = ?", company.ID).Updates(fields).Error; err != nil {
		return err
	}
	if len(declared) > 0 && company.FieldSources == nil {
		company.FieldSources = map[string]string{}
	}
	for _, field := range declared {
		company.FieldSources[field] = companyfetch.FieldSrcCompany
	}
	return nil
}

// SaveFetchedInfo は企業情報の取得（AI・gBiz 等）の結果のうち、変わった項目（fields: field_sources のキー）と、
// 取得の記録（取得元・URL・取得日時・モデル・確度・プロンプトの版）だけを書く。
// 書く時点で取得元が company（企業の自己申告）の項目は、列も取得元も書かない（取得中に企業が保存した値を残す）。
//
// company.CorporateNumber があれば、同じ UPDATE で法人番号が空の行にだけ書く（登記で分かった番号。PR #3545）。
// 番号と取得結果を1文で書くので、片方だけ保存されることはない。取得中に別の法人番号が入った行は書かず、
// ErrCompanyChangedDuringFetch を返す（取得した法人の所在地を、別の法人番号の企業に書かない）。
func (r *CompanyRepository) SaveFetchedInfo(ctx context.Context, company *models.Company, fields []string) error {
	fields = slices.Clone(fields)
	slices.Sort(fields)
	fields = slices.Compact(fields)

	var sets []string
	var args []any
	for _, field := range fields {
		cols, ok := companyFieldColumns[field]
		if !ok {
			return fmt.Errorf("SaveFetchedInfo: 表に無い項目 %q", field)
		}
		guard := selfDeclaredGuardSQL(field)
		for _, col := range cols {
			sets = append(sets, fmt.Sprintf("`%s` = IF(%s, `%s`, ?)", col, guard, col))
			args = append(args, companyColumnValue(company, col))
		}
	}
	for _, m := range []struct {
		col string
		v   any
	}{
		{"source_type", company.SourceType},
		{"source_url", company.SourceURL},
		{"source_fetched_at", company.SourceFetchedAt},
		{"info_fetched_at", company.InfoFetchedAt},
		{"last_model_used", company.LastModelUsed},
		{"last_fetch_confidence", company.LastFetchConfidence},
		{"info_prompt_version", company.InfoPromptVersion},
		{"updated_at", time.Now()},
	} {
		sets = append(sets, fmt.Sprintf("`%s` = ?", m.col))
		args = append(args, m.v)
	}
	// field_sources は最後に書く。MySQL の UPDATE は SET を左から順に評価し、後の式は先に書いた値を見るため、
	// 上の列の判定（guard）が、書き換える前の field_sources を見るようにする。
	expr := ""
	for _, field := range fields {
		src := company.FieldSources[field]
		if src == "" {
			continue
		}
		if expr == "" {
			expr = fieldSourcesObjectSQL
		}
		expr = fmt.Sprintf("JSON_SET(%s, '$.%s', IF(%s, '%s', ?))", expr, field, selfDeclaredGuardSQL(field), companyfetch.FieldSrcCompany)
		args = append(args, src)
	}
	if expr != "" {
		sets = append(sets, "`field_sources` = "+expr)
	}
	const emptyNumber = "(`corporate_number` IS NULL OR `corporate_number` = '')"
	where := " WHERE `id` = ? AND `deleted_at` IS NULL"
	number := strings.TrimSpace(company.CorporateNumber)
	if number != "" {
		sets = append(sets, "`corporate_number` = IF("+emptyNumber+", ?, `corporate_number`)")
		args = append(args, number)
	}
	args = append(args, company.ID)
	if number != "" {
		where += " AND (" + emptyNumber + " OR `corporate_number` = ?)"
		args = append(args, number)
	}
	res := r.db.WithContext(ctx).Exec("UPDATE `companies` SET "+strings.Join(sets, ", ")+where, args...)
	if res.Error != nil {
		return res.Error
	}
	if number != "" && res.RowsAffected == 0 {
		return ErrCompanyChangedDuringFetch
	}
	return nil
}

// ErrCompanyChangedDuringFetch は、取得中に企業の法人番号が別の値に変わった（または削除された）ため、取得結果を保存しなかったことを表す。
var ErrCompanyChangedDuringFetch = errors.New("取得中に企業の法人番号が変わったため、取得結果を保存しませんでした")
