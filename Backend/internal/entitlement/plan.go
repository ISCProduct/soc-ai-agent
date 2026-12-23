package entitlement

import (
	"os"
	"strings"
	"time"
)

type PlanID string

const (
	PlanFree     PlanID = "free"
	PlanStandard PlanID = "standard"
	PlanPro      PlanID = "pro"
)

type Feature string

const (
	FeatureMatching     Feature = "matching"
	FeatureInterview    Feature = "interview"
	FeatureResume       Feature = "resume"
	FeatureCompanyGraph Feature = "company_graph"
	FeatureAdmin        Feature = "admin"
	FeatureExport       Feature = "export"
)

// matrix はプラン×機能。未契約は Free。
// ponytail: Stripe 契約は #612。DEFAULT_PLAN 未設定時は pro（CEATEC デモを壊さない）。
var matrix = map[PlanID]map[Feature]bool{
	PlanFree: {
		FeatureMatching: true, FeatureInterview: true, FeatureResume: true,
		FeatureCompanyGraph: false, FeatureAdmin: false, FeatureExport: false,
	},
	PlanStandard: {
		FeatureMatching: true, FeatureInterview: true, FeatureResume: true,
		FeatureCompanyGraph: true, FeatureAdmin: true, FeatureExport: false,
	},
	PlanPro: {
		FeatureMatching: true, FeatureInterview: true, FeatureResume: true,
		FeatureCompanyGraph: true, FeatureAdmin: true, FeatureExport: true,
	},
}

func CurrentPlan() PlanID {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DEFAULT_PLAN"))) {
	case "free":
		return PlanFree
	case "standard":
		return PlanStandard
	default:
		return PlanPro
	}
}

// contractPlan は契約のplan文字列と終了日から有効なプランを返す。
// 契約終了日が過去、またはplan文字列が不正/未設定なら ok=false。契約開始日は見ない（既存の挙動）。
func contractPlan(planStr string, end *time.Time) (PlanID, bool) {
	if end != nil && end.Before(time.Now()) {
		return PlanFree, false
	}
	switch strings.ToLower(strings.TrimSpace(planStr)) {
	case "free":
		return PlanFree, true
	case "standard":
		return PlanStandard, true
	case "pro":
		return PlanPro, true
	default:
		return PlanFree, false
	}
}

// PlanForContract は契約のplan文字列と契約終了日から適用プランを決定する(#985)。
// 契約終了日が過去の場合、またはplan文字列が不正/未設定の場合は安全側のFreeにフォールバックする
// (グローバル環境変数DEFAULT_PLAN基準だと、契約が切れた組織でも機能が使え続けてしまっていた)。
func PlanForContract(planStr string, end *time.Time) PlanID {
	p, _ := contractPlan(planStr, end)
	return p
}

// EffectivePlan は学校の契約を優先し、学校の契約が無い・使えない（plan 未設定・不正・期限切れ）ときは
// 学園の契約で決める（SOCAIAGENT-989）。学校の契約が使えないときに free へ落とさず学園へ戻す。
// school が nil（学校が未確定）なら学園の契約。
func EffectivePlan(schoolPlan *string, schoolEnd *time.Time, orgPlan string, orgEnd *time.Time) PlanID {
	if schoolPlan != nil {
		if p, ok := contractPlan(*schoolPlan, schoolEnd); ok {
			return p
		}
	}
	return PlanForContract(orgPlan, orgEnd)
}

// HigherPlan は2つのプランのうち高い方（pro > standard > free）を返す。
func HigherPlan(a, b PlanID) PlanID {
	rank := map[PlanID]int{PlanFree: 0, PlanStandard: 1, PlanPro: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func Can(plan PlanID, feature Feature) bool {
	features, ok := matrix[plan]
	if !ok {
		return false
	}
	return features[feature]
}

func FeaturesFor(plan PlanID) map[Feature]bool {
	src := matrix[plan]
	out := make(map[Feature]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
