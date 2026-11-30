package company

import (
	"log/slog"
	"math"

	"Backend/internal/models"
)

// 公的値(gBizINFO)と AI 補完値の許容差。超えたら「食い違い」として記録する。
const (
	// EmployeeCountTolerance は従業員数の許容差(公的値に対する割合)。
	EmployeeCountTolerance = 0.10
	// FoundedYearTolerance は設立年の許容差(年)。
	FoundedYearTolerance = 1
)

// 食い違いを検知するフィールド名(ログのキー)。
const (
	FieldEmployeeCount = "employee_count"
	FieldFoundedYear   = "founded_year"
)

// Conflict は公的値と AI 値の食い違い1件。
type Conflict struct {
	Field     string
	Official  float64
	AI        float64
	DiffRatio float64 // |AI-Official| / Official
}

// DetectConflicts は、取得済みの公的値(official)と AI 値(ai)を比べて食い違いを返す。
// 追加の検索・LLM 呼び出しはしない。どちらかが 0(未取得)のフィールドは比べない。
// 従業員数は連結/単体が違うと別の数字なので、定義が揃うときだけ比べる(AI が定義を
// 返さないときは mergeCompanyInfoGaps と同じく連結として扱う)。
func DetectConflicts(official, ai *CompanyInfoResult) []Conflict {
	if official == nil || ai == nil {
		return nil
	}
	var out []Conflict
	if official.EmployeeCount > 0 && ai.EmployeeCount > 0 &&
		firstNonEmpty(models.NormalizeEmployeeCountBasis(official.EmployeeCountBasis), models.EmployeeCountBasisStandalone) ==
			firstNonEmpty(models.NormalizeEmployeeCountBasis(ai.EmployeeCountBasis), models.EmployeeCountBasisConsolidated) {
		o, a := float64(official.EmployeeCount), float64(ai.EmployeeCount)
		if r := math.Abs(a-o) / o; r > EmployeeCountTolerance {
			out = append(out, Conflict{Field: FieldEmployeeCount, Official: o, AI: a, DiffRatio: r})
		}
	}
	if official.FoundedYear > 0 && ai.FoundedYear > 0 {
		if d := math.Abs(float64(ai.FoundedYear - official.FoundedYear)); d > FoundedYearTolerance {
			out = append(out, Conflict{Field: FieldFoundedYear, Official: float64(official.FoundedYear), AI: float64(ai.FoundedYear), DiffRatio: d / float64(official.FoundedYear)})
		}
	}
	return out
}

func hasConflict(cs []Conflict, field string) bool {
	for _, c := range cs {
		if c.Field == field {
			return true
		}
	}
	return false
}

// logConflicts は食い違いを構造化ログに出す。採用値は常に公的値。
func logConflicts(companyID uint, cs []Conflict) {
	for _, c := range cs {
		slog.Warn("公的値とAI値が食い違いました。公的値を採用します",
			"company_id", companyID, "field", c.Field,
			"official", c.Official, "ai", c.AI, "diff_ratio", c.DiffRatio)
	}
}
