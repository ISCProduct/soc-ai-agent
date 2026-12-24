package matching

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"Backend/internal/models"
)

// 未検証のうち登記照合済みの企業を数える（SOCAIAGENT-1037）。
// 照合済みでも AI 推定の取得元なら数え、検証済みの取得元や照合できていない企業は数えない。
func TestPlanExclusion_未検証のうち登記照合済みを数える(t *testing.T) {
	verified := models.RegistryStatusVerified
	companies := []models.Company{
		{ID: 1, SourceType: "gbizinfo+scrape", RegistryStatus: verified},                   // 数える
		{ID: 2, SourceType: "web_search", RegistryStatus: verified},                        // 数える（プロファイルなし）
		{ID: 3, SourceType: "gbizinfo", RegistryStatus: verified},                          // 検証済みなので数えない
		{ID: 4, SourceType: "web_search", RegistryStatus: models.RegistryStatusUnverified}, // 照合できていないので数えない
		{ID: 5, SourceType: "scrape", RegistryStatus: "foreign"},                           // 照合済みではないので数えない
	}
	profiles := map[uint]*models.CompanyWeightProfile{1: flatProfile(1, 50), 3: flatProfile(3, 50), 4: flatProfile(4, 50)}
	p := PlanExclusion(companies, profiles, true)
	if p.UnverifiedRegistryVerified != 2 {
		t.Errorf("UnverifiedRegistryVerified=%d want 2", p.UnverifiedRegistryVerified)
	}
	if p.Unverified != 4 {
		t.Errorf("Unverified=%d want 4", p.Unverified)
	}
}

func TestFormatSourceCounts(t *testing.T) {
	tests := []struct {
		name  string
		m     map[string]int
		limit int
		want  string
	}{
		{"空", map[string]int{}, 8, "なし"},
		{"nil", nil, 8, "なし"},
		{"多い順・同数は名前順", map[string]int{"web_search": 5, "gbizinfo+scrape": 9, "scrape": 5}, 8,
			"gbizinfo+scrape=9, scrape=5, web_search=5"},
		{"上限ちょうどはまとめない", map[string]int{"a": 3, "b": 2}, 2, "a=3, b=2"},
		{"上限を超えた分はまとめる", map[string]int{"a": 4, "b": 3, "c": 2, "d": 1}, 2, "a=4, b=3, 他 2 種 3 社"},
		{"1 種だけ超えてもまとめる", map[string]int{"a": 2, "b": 1}, 1, "a=2, 他 1 種 1 社"},
		{"空の取得元は (空) と書く", map[string]int{"": 2, "scrape": 1}, 8, "(空)=2, scrape=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatSourceCounts(tt.m, tt.limit); got != tt.want {
				t.Errorf("got %q want %q", got, tt.want)
			}
		})
	}
}

// captureExclusionLog は、1 時間に 1 回の抑止を外して logExclusionPlan を呼び、出た行を返す。
func captureExclusionLog(t *testing.T, p ExclusionPlan) string {
	t.Helper()
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	prevLast := lastExclusionLog.Load()
	lastExclusionLog.Store(0)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
		lastExclusionLog.Store(prevLast)
	})
	logExclusionPlan(p)
	return buf.String()
}

func TestLogExclusionPlan_未検証の内訳を出す(t *testing.T) {
	base := ExclusionPlan{
		Enabled: true, Total: 763, WithProfile: 763, Unverified: 136, UnverifiedWithProfile: 136, CandidatesAfter: 627,
		BySource:                   map[string]int{"gbizinfo+scrape": 80, "web_search": 56},
		UnverifiedRegistryVerified: 80,
	}
	wantTail := " 未検証の内訳: 登記照合済み 80 / 取得元 gbizinfo+scrape=80, web_search=56\n"

	t.Run("適用するとき", func(t *testing.T) {
		p := base
		p.Applied = true
		got := captureExclusionLog(t, p)
		want := "[CalculateMatching] 未検証の除外: 公開 763 / プロファイルあり 763 / 除外 136（うちプロファイルあり 136）/ 残る候補 627" + wantTail
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("安全弁で適用しないとき", func(t *testing.T) {
		got := captureExclusionLog(t, base)
		if !strings.HasPrefix(got, "[CalculateMatching] WARN 未検証の除外を適用しません") || !strings.HasSuffix(got, wantTail) {
			t.Errorf("got %q", got)
		}
	})
	t.Run("外す企業が無いときは出さない", func(t *testing.T) {
		p := base
		p.Applied = true
		p.UnverifiedWithProfile = 0
		if got := captureExclusionLog(t, p); got != "" {
			t.Errorf("got %q", got)
		}
	})
}
