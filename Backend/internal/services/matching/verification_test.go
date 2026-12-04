package matching

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"Backend/internal/models"
)

func TestIsVerifiedForMatching(t *testing.T) {
	tests := []struct {
		name string
		c    *models.Company
		want bool
	}{
		{"nil は未検証", nil, false},
		{"web_search は AI 推定", &models.Company{SourceType: "web_search"}, false},
		{"llm_extract は AI 推定", &models.Company{SourceType: "llm_extract"}, false},
		{"scrape は AI 推定", &models.Company{SourceType: "scrape"}, false},
		{"gbizinfo+web_search は AI 側を含むので未検証", &models.Company{SourceType: "gbizinfo+web_search"}, false},
		{"大文字小文字は無視", &models.Company{SourceType: "Web_Search"}, false},
		{"gbizinfo は公的", &models.Company{SourceType: "gbizinfo"}, true},
		{"official は公的", &models.Company{SourceType: "official"}, true},
		{"manual は人手", &models.Company{SourceType: "manual"}, true},
		{"空は旧データとして外さない", &models.Company{}, true},
		// is_verified は公開時に必ず true になる項目で、フィールドの確認を意味しない
		{"IsVerified=true でも AI 推定は未検証", &models.Company{SourceType: "web_search", IsVerified: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isVerifiedForMatching(tt.c); got != tt.want {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}

// 同じ入力でスイッチ ON/OFF を比べる。AI 推定の企業は ON で結果に出ず、OFF で従来どおり。
// 検証済み企業の順位・スコアは、AI 推定の企業の有無で動かない。
func TestCalculateMatching_ExcludeUnverifiedSwitch(t *testing.T) {
	setMinCandidates(t, 1)
	companies := []models.Company{
		{ID: 1, Name: "公的", SourceType: "gbizinfo"},
		{ID: 2, Name: "AI推定", SourceType: "web_search"},
		{ID: 3, Name: "手入力", SourceType: "manual"},
	}
	profiles := map[uint]*models.CompanyWeightProfile{
		1: flatProfile(1, 70),
		2: flatProfile(2, 50), // 学生に最も近い値。AI 推定でなければ1位になる
		3: flatProfile(3, 30),
	}
	tests := []struct {
		name    string
		env     string
		wantIDs []uint
		wantTop uint
	}{
		{"既定(ON): AI 推定は外れる", "", []uint{1, 3}, 1},
		{"明示 ON", "on", []uint{1, 3}, 1},
		{"OFF: 従来どおり全社", "off", []uint{1, 2, 3}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MATCHING_EXCLUDE_UNVERIFIED", tt.env)
			matchRepo := &matchingMatchRepo{}
			svc := NewMatchingService(&matchingScoreRepo{scores: scoresFor(50)},
				&matchingCompanyRepo{companies: companies, profiles: profiles}, matchRepo, nil)
			if err := svc.CalculateMatching(context.Background(), 1, "s"); err != nil {
				t.Fatal(err)
			}
			got := map[uint]float64{}
			var top *models.UserCompanyMatch
			var ids []uint
			for _, m := range matchRepo.savedMatches {
				got[m.CompanyID] = m.MatchScore
				ids = append(ids, m.CompanyID)
				if top == nil || m.MatchScore > top.MatchScore {
					top = m
				}
			}
			if len(ids) != len(tt.wantIDs) {
				t.Fatalf("ids=%v want %v", ids, tt.wantIDs)
			}
			for _, id := range tt.wantIDs {
				if _, ok := got[id]; !ok {
					t.Errorf("company %d が結果に無い: %v", id, ids)
				}
			}
			if top == nil || top.CompanyID != tt.wantTop {
				t.Errorf("1位=%v want %d", top, tt.wantTop)
			}
		})
	}
}

// AI 推定の値が、他企業のスコアに影響しない（ばらつき集計 InformativeAxes にも入らない）。
// AI 推定の企業がどんな値でも、ON のときの検証済み企業のスコアは同一。
func TestCalculateMatching_UnverifiedValuesDoNotAffectOthers(t *testing.T) {
	setMinCandidates(t, 1)
	t.Setenv("MATCHING_EXCLUDE_UNVERIFIED", "")
	run := func(aiValue int) map[uint]float64 {
		profiles := map[uint]*models.CompanyWeightProfile{
			1: flatProfile(1, 70),
			2: flatProfile(2, aiValue),
			3: flatProfile(3, 40),
		}
		matchRepo := &matchingMatchRepo{}
		svc := NewMatchingService(&matchingScoreRepo{scores: scoresFor(50)},
			&matchingCompanyRepo{companies: []models.Company{
				{ID: 1, SourceType: "gbizinfo"}, {ID: 2, SourceType: "web_search"}, {ID: 3, SourceType: "manual"},
			}, profiles: profiles}, matchRepo, nil)
		if err := svc.CalculateMatching(context.Background(), 1, "s"); err != nil {
			t.Fatal(err)
		}
		out := map[uint]float64{}
		for _, m := range matchRepo.savedMatches {
			out[m.CompanyID] = m.MatchScore
		}
		return out
	}
	base := run(50)
	for _, v := range []int{0, 10, 90, 100} {
		if got := run(v); !reflect.DeepEqual(got, base) {
			t.Errorf("AI 推定の値=%d でスコアが変わった: %v vs %v", v, got, base)
		}
	}
}

// 全社が AI 推定のとき、除外すると候補が 0 件になる。安全弁で除外せず、従来どおり全社を対象にする。
func TestCalculateMatching_AllUnverifiedFallsBackToAll(t *testing.T) {
	setMinCandidates(t, 1)
	matchRepo := &matchingMatchRepo{}
	svc := NewMatchingService(&matchingScoreRepo{scores: scoresFor(50)},
		&matchingCompanyRepo{
			companies: []models.Company{{ID: 1, SourceType: "web_search"}, {ID: 2, SourceType: "scrape"}},
			profiles:  map[uint]*models.CompanyWeightProfile{1: flatProfile(1, 60), 2: flatProfile(2, 40)},
		}, matchRepo, nil)
	if err := svc.CalculateMatching(context.Background(), 1, "s"); err != nil {
		t.Fatal(err)
	}
	if len(matchRepo.savedMatches) != 2 {
		t.Errorf("saved=%d want 2（0件になるので除外しない）", len(matchRepo.savedMatches))
	}
}

func setMinCandidates(t *testing.T, n int) {
	t.Helper()
	old := minCandidatesAfterExclusion
	minCandidatesAfterExclusion = n
	t.Cleanup(func() { minCandidatesAfterExclusion = old })
}

// 安全弁と件数の見積もり（テーブル駆動）。
func TestPlanExclusion(t *testing.T) {
	companies := []models.Company{
		{ID: 1, SourceType: "gbizinfo"},
		{ID: 2, SourceType: "manual"},
		{ID: 3, SourceType: ""},
		{ID: 4, SourceType: "web_search"},
		{ID: 5, SourceType: "gbizinfo+web_search"},
		{ID: 6, SourceType: "scrape"}, // プロファイル無し
	}
	profiles := map[uint]*models.CompanyWeightProfile{
		1: flatProfile(1, 50), 2: flatProfile(2, 50), 3: flatProfile(3, 50),
		4: flatProfile(4, 50), 5: flatProfile(5, 50),
	}
	tests := []struct {
		name     string
		enabled  bool
		min      int
		applied  bool
		wantExcl int
	}{
		{"下限ちょうど: 適用", true, 3, true, 3},
		{"下限未満: 適用しない（従来どおり）", true, 4, false, 0},
		{"無効: 適用しない", false, 1, false, 0},
		{"下限0: 常に適用", true, 0, true, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setMinCandidates(t, tt.min)
			p := PlanExclusion(companies, profiles, tt.enabled)
			if p.Applied != tt.applied || len(p.ExcludedIDs) != tt.wantExcl {
				t.Errorf("applied=%v excluded=%d want %v/%d", p.Applied, len(p.ExcludedIDs), tt.applied, tt.wantExcl)
			}
			// 見積もりは適用の可否によらず同じ
			if p.Total != 6 || p.WithProfile != 5 || p.Unverified != 3 || p.UnverifiedWithProfile != 2 || p.CandidatesAfter != 3 {
				t.Errorf("counts=%+v", p)
			}
			if p.BySource["web_search"] != 1 || p.BySource["gbizinfo+web_search"] != 1 || p.BySource["scrape"] != 1 {
				t.Errorf("bySource=%v", p.BySource)
			}
		})
	}
}

// 課金企業を優遇しない（SOCAIAGENT-829 受け入れ条件）。
//  1. 企業の付随項目（公開・認証フラグ等）を変えても、同じプロファイルのスコアは同じ。
//  2. Company / CompanyWeightProfile に課金・プラン系の項目が無い。足すと落ちるので、
//     優遇に使っていないことを確認してから許可リストを更新する。
func TestMatching_BillingStateNeverAffectsScore(t *testing.T) {
	score := func(c models.Company) float64 {
		matchRepo := &matchingMatchRepo{}
		c.ID = 1
		svc := NewMatchingService(&matchingScoreRepo{scores: scoresFor(50)},
			&matchingCompanyRepo{companies: []models.Company{c},
				profiles: map[uint]*models.CompanyWeightProfile{1: flatProfile(1, 65)}}, matchRepo, nil)
		if err := svc.CalculateMatching(context.Background(), 1, "s"); err != nil {
			t.Fatal(err)
		}
		if len(matchRepo.savedMatches) != 1 {
			t.Fatalf("saved=%d", len(matchRepo.savedMatches))
		}
		return matchRepo.savedMatches[0].MatchScore
	}
	base := score(models.Company{SourceType: "manual"})
	for name, c := range map[string]models.Company{
		"認証済み":     {SourceType: "manual", IsVerified: true},
		"非暫定":      {SourceType: "manual", IsProvisional: false},
		"従業員多数":    {SourceType: "manual", EmployeeCount: 100000},
		"信頼度 high": {SourceType: "manual", LastFetchConfidence: "high"},
	} {
		if got := score(c); got != base {
			t.Errorf("%s でスコアが変わった: %v vs %v", name, got, base)
		}
	}

	banned := []string{"plan", "billing", "paid", "subscription", "premium", "contract", "payment", "tier"}
	for _, typ := range []reflect.Type{reflect.TypeOf(models.Company{}), reflect.TypeOf(models.CompanyWeightProfile{})} {
		for i := range typ.NumField() {
			name := strings.ToLower(typ.Field(i).Name)
			for _, b := range banned {
				if strings.Contains(name, b) {
					t.Errorf("%s.%s: 課金系の項目はマッチングで使わない。優遇に使っていないことを確認してから許可すること", typ.Name(), typ.Field(i).Name)
				}
			}
		}
	}
}

// AI 推定の企業は「企業間のばらつき」(InformativeAxes) の集計にも入らない。
// 検証済み5社が全軸同じ値（ばらつき無し）のとき、極端な値の AI 推定企業が1社いても、
// 検証済み企業に「ずれる軸」の減点が掛からない。
func TestCalculateMatching_UnverifiedExcludedFromSpread(t *testing.T) {
	setMinCandidates(t, 1)
	t.Setenv("MATCHING_EXCLUDE_UNVERIFIED", "")
	var cs []models.Company
	profiles := map[uint]*models.CompanyWeightProfile{}
	for id := uint(1); id <= 5; id++ {
		cs = append(cs, models.Company{ID: id, SourceType: "manual"})
		profiles[id] = flatProfile(id, 70)
	}
	cs = append(cs, models.Company{ID: 6, SourceType: "web_search"})
	profiles[6] = flatProfile(6, 0)

	matchRepo := &matchingMatchRepo{}
	svc := NewMatchingService(&matchingScoreRepo{scores: scoresFor(10)},
		&matchingCompanyRepo{companies: cs, profiles: profiles}, matchRepo, nil)
	if err := svc.CalculateMatching(context.Background(), 1, "s"); err != nil {
		t.Fatal(err)
	}
	if len(matchRepo.savedMatches) != 5 {
		t.Fatalf("saved=%d want 5", len(matchRepo.savedMatches))
	}
	for _, m := range matchRepo.savedMatches {
		if m.FitMismatchAxes != "" || m.MatchScore != 40 {
			t.Errorf("company %d: score=%v mismatch=%q（AI 推定がばらつき集計に混ざっている）", m.CompanyID, m.MatchScore, m.FitMismatchAxes)
		}
	}
}
