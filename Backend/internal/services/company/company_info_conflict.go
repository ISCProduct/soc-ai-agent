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
	// 従業員数のみ。連結/単体の定義(正規化後。不明は空のまま、連結と決め打ちしない)。
	OfficialBasis, AIBasis string
}

// DetectConflicts は、取得済みの公的値(official)と AI 値(ai)を比べて食い違いを返す。
// 追加の検索・LLM 呼び出しはしない。どちらかが 0(未取得)のフィールドは比べない。
// 従業員数は連結/単体が違っても比べる(定義が違う=食い違いの原因として basis をログに残す)。
// 採用値は常に公的値で、AI 値で上書きしない(SOCAIAGENT-825 と同じ規則)。
func DetectConflicts(official, ai *CompanyInfoResult) []Conflict {
	if official == nil || ai == nil {
		return nil
	}
	var out []Conflict
	if official.EmployeeCount > 0 && ai.EmployeeCount > 0 {
		o, a := float64(official.EmployeeCount), float64(ai.EmployeeCount)
		if r := math.Abs(a-o) / o; r > EmployeeCountTolerance {
			out = append(out, Conflict{Field: FieldEmployeeCount, Official: o, AI: a, DiffRatio: r,
				OfficialBasis: models.NormalizeEmployeeCountBasis(official.EmployeeCountBasis),
				AIBasis:       models.NormalizeEmployeeCountBasis(ai.EmployeeCountBasis)})
		}
	}
	if official.FoundedYear > 0 && ai.FoundedYear > 0 {
		if d := math.Abs(float64(ai.FoundedYear - official.FoundedYear)); d > FoundedYearTolerance {
			out = append(out, Conflict{Field: FieldFoundedYear, Official: float64(official.FoundedYear), AI: float64(ai.FoundedYear), DiffRatio: d / float64(official.FoundedYear)})
		}
	}
	return out
}

// logConflicts は食い違いを構造化ログに出す。採用値は常に公的値。
func logConflicts(companyID uint, cs []Conflict) {
	for _, c := range cs {
		slog.Warn("公的値とAI値が食い違いました。公的値を採用します",
			"company_id", companyID, "field", c.Field,
			"official", c.Official, "ai", c.AI, "diff_ratio", c.DiffRatio,
			"official_basis", c.OfficialBasis, "ai_basis", c.AIBasis)
	}
}
