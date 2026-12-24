package entitlement

import (
	"testing"
	"time"
)

func TestCan_FreeRejectsExport(t *testing.T) {
	if Can(PlanFree, FeatureExport) {
		t.Fatal("free は export 不可")
	}
	if !Can(PlanPro, FeatureExport) {
		t.Fatal("pro は export 可")
	}
}

func TestCan_UnknownPlanFailClosed(t *testing.T) {
	if Can(PlanID("unknown"), FeatureMatching) {
		t.Fatal("未知プランは拒否")
	}
}

func TestCan_AppliedToAcceptedNotRelevant(t *testing.T) {
	if !Can(PlanFree, FeatureInterview) {
		t.Fatal("free でも面接は可（回数上限は #612）")
	}
}

// #985: 組織のplan/contract_end_dateから正しいプランが決定されることを確認する。
func TestPlanForContract(t *testing.T) {
	future := time.Now().Add(24 * time.Hour)
	past := time.Now().Add(-24 * time.Hour)

	cases := []struct {
		name            string
		planStr         string
		contractEndDate *time.Time
		want            PlanID
	}{
		{"standard, no contract end date", "standard", nil, PlanStandard},
		{"pro, contract not yet expired", "pro", &future, PlanPro},
		{"pro, but contract expired -> Free", "pro", &past, PlanFree},
		{"unknown plan string -> Free", "enterprise", nil, PlanFree},
		{"empty plan string -> Free", "", nil, PlanFree},
		{"case-insensitive", "STANDARD", nil, PlanStandard},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PlanForContract(c.planStr, c.contractEndDate)
			if got != c.want {
				t.Errorf("PlanForContract(%q, %v) = %v, want %v", c.planStr, c.contractEndDate, got, c.want)
			}
		})
	}
}

func TestEffectivePlan(t *testing.T) {
	past := time.Now().Add(-48 * time.Hour)
	future := time.Now().Add(48 * time.Hour)
	str := func(v string) *string { return &v }
	tests := []struct {
		name       string
		schoolPlan *string
		schoolEnd  *time.Time
		orgPlan    string
		orgEnd     *time.Time
		want       PlanID
	}{
		{"学校のみ契約（学園は未契約）", str("standard"), &future, "", nil, PlanStandard},
		{"学校未確定は学園の契約", nil, nil, "pro", nil, PlanPro},
		{"学校が未契約（空）なら学園を継承", nil, nil, "pro", &future, PlanPro},
		{"学校も学園も未契約は free", nil, nil, "", nil, PlanFree},
		{"学校の契約が期限切れなら学園の契約", str("standard"), &past, "pro", &future, PlanPro},
		{"学校の契約が期限切れで学園も未契約は free", str("standard"), &past, "", nil, PlanFree},
		{"学校の plan が不正値なら学園の契約", str("enterprise"), nil, "pro", nil, PlanPro},
		{"学校の plan が空文字なら学園の契約", str(""), nil, "standard", nil, PlanStandard},
		{"学校の free は明示的な契約（学園が pro でも free）", str("free"), nil, "pro", nil, PlanFree},
		{"大文字・前後の空白は無視", str(" PRO "), nil, "", nil, PlanPro},
		{"学園の契約も期限切れなら free", nil, nil, "pro", &past, PlanFree},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EffectivePlan(tt.schoolPlan, tt.schoolEnd, tt.orgPlan, tt.orgEnd); got != tt.want {
				t.Errorf("EffectivePlan = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestHigherPlan(t *testing.T) {
	plans := []PlanID{PlanFree, PlanStandard, PlanPro}
	for i, a := range plans {
		for j, b := range plans {
			want := a
			if j > i {
				want = b
			}
			if got := HigherPlan(a, b); got != want {
				t.Errorf("HigherPlan(%s, %s) = %s, want %s", a, b, got, want)
			}
		}
	}
}

// TestIsContractExpired は契約終了日当日（JST）を有料扱いにし、翌日 JST 0:00 から期限切れにする(SOCAIAGENT-1070)。
// end は DATE 列の読み出しを模して UTC / JST の両ロケーションで作り、どちらでも同じ結果になることを確かめる。
func TestIsContractExpired(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	ends := map[string]time.Time{
		"end=UTC": time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC),
		"end=JST": time.Date(2026, 3, 31, 0, 0, 0, 0, jst),
	}
	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"当日0:00 JSTは有料", time.Date(2026, 3, 31, 0, 0, 0, 0, jst), false},
		{"当日8:59 JSTは有料", time.Date(2026, 3, 31, 8, 59, 0, 0, jst), false},
		{"当日9:00 JSTは有料", time.Date(2026, 3, 31, 9, 0, 0, 0, jst), false},
		{"当日23:59:59 JSTは有料", time.Date(2026, 3, 31, 23, 59, 59, 0, jst), false},
		{"翌日0:00 JSTは期限切れ", time.Date(2026, 4, 1, 0, 0, 0, 0, jst), true},
		{"翌日0:00 JSTをUTCで表しても期限切れ", time.Date(2026, 3, 31, 15, 0, 0, 0, time.UTC), true},
		{"当日23:59 JSTをUTCで表しても有料", time.Date(2026, 3, 31, 14, 59, 0, 0, time.UTC), false},
		{"前日は有料", time.Date(2026, 3, 30, 12, 0, 0, 0, jst), false},
	}
	for endName, end := range ends {
		for _, tc := range cases {
			t.Run(endName+"/"+tc.name, func(t *testing.T) {
				if got := isContractExpired(end, tc.now); got != tc.want {
					t.Fatalf("isContractExpired(%v, %v) = %v, want %v", end, tc.now, got, tc.want)
				}
			})
		}
	}
}

// SOCAIAGENT-1070: 学校の契約も終了日当日（JST）は有効、翌日から学園の契約に戻る。
func TestEffectivePlan_SchoolEndDateInclusive(t *testing.T) {
	pro := "pro"
	now := time.Now().In(jst)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	yesterday := today.AddDate(0, 0, -1)
	if got := EffectivePlan(&pro, &today, "", nil); got != PlanPro {
		t.Errorf("終了日が今日: got %s, want pro", got)
	}
	if got := EffectivePlan(&pro, &yesterday, "standard", nil); got != PlanStandard {
		t.Errorf("終了日が昨日: got %s, want standard（学園へ戻る）", got)
	}
}
