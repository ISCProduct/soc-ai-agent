package matching

import (
	"Backend/internal/models"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestMinMatchedAxisCount は根拠軸数の最小値の取り方を見る。
// 呼び出し側で表示対象の match だけに絞ってから渡す前提。
func TestMinMatchedAxisCount(t *testing.T) {
	tests := []struct {
		name    string
		matches []*models.UserCompanyMatch
		want    int
	}{
		{name: "空なら0", want: 0},
		{
			name: "最小値を返す",
			matches: []*models.UserCompanyMatch{
				{MatchedAxisCount: 6},
				{MatchedAxisCount: 2},
				{MatchedAxisCount: 4},
			},
			want: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MinMatchedAxisCount(tt.matches); got != tt.want {
				t.Fatalf("MinMatchedAxisCount() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestIsRecommendationProvisional_MinAxes は根拠軸数が薄いときに暫定表示になるかを見る。
func TestIsRecommendationProvisional_MinAxes(t *testing.T) {
	const enoughCategories = 10

	if IsRecommendationProvisional(enoughCategories, 90, nil, 6) {
		t.Fatal("根拠軸が十分なら暫定にしない")
	}
	if !IsRecommendationProvisional(enoughCategories, 90, nil, 2) {
		t.Fatal("根拠軸が薄いなら暫定にする")
	}
	if IsRecommendationProvisional(enoughCategories, 90, nil, 0) {
		t.Fatal("マッチが無い(0)ときは軸数を理由に暫定化しない")
	}
}

func TestIsRecommendationProvisional_EvaluatedCategories(t *testing.T) {
	if !IsRecommendationProvisional(MinEvaluatedCategoriesForFinal-1, 90, nil, 0) {
		t.Fatal("評価済みカテゴリが閾値未満なら暫定にする")
	}
	if IsRecommendationProvisional(MinEvaluatedCategoriesForFinal, 90, nil, 0) {
		t.Fatal("評価済みカテゴリが閾値ちょうどなら暫定にしない")
	}
}

func TestCountEvaluatedCategories(t *testing.T) {
	scores := []models.UserWeightScore{{Score: 3}, {Score: 0}, {Score: -1}, {Score: 5}}
	if got := CountEvaluatedCategories(scores); got != 3 {
		t.Fatalf("CountEvaluatedCategories() = %d, want 3（0だけ数えない）", got)
	}
}

// TestEmptyRecommendationReason は0件のときの理由コードの優先順位を固定する。
func TestEmptyRecommendationReason(t *testing.T) {
	tests := []struct {
		name string
		d    *MatchingDiagnostics
		want string
	}{
		{"診断が取れない", nil, "matching_results_empty"},
		{"ユーザースコア無し", &MatchingDiagnostics{UserScoreCount: 0, ActiveCompanyCount: 5}, "insufficient_user_scores"},
		{"公開企業が無い", &MatchingDiagnostics{UserScoreCount: 3, ActiveCompanyCount: 0}, "insufficient_company_data"},
		{"プロファイルが1社も無い", &MatchingDiagnostics{UserScoreCount: 3, ActiveCompanyCount: 5, CompaniesWithoutProfile: 5}, "insufficient_company_profiles"},
		{"原因が特定できない", &MatchingDiagnostics{UserScoreCount: 3, ActiveCompanyCount: 5, CompaniesWithoutProfile: 4}, "matching_results_empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EmptyRecommendationReason(tt.d); got != tt.want {
				t.Fatalf("EmptyRecommendationReason() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSplitTechStack(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"空は空配列", "", []string{}},
		{"JSON配列", `["Go","React"]`, []string{"Go", "React"}},
		{"カンマ区切り", "Go, React ,, Python", []string{"Go", "React", "Python"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SplitTechStack(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("SplitTechStack(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

// TestDisplayableMatches_DropsUnresolvedCompany は企業を解決できない match が
// 表示にも根拠軸数の集計にも入らないことを見る。
func TestDisplayableMatches_DropsUnresolvedCompany(t *testing.T) {
	matches := []*models.UserCompanyMatch{
		{MatchedAxisCount: 1}, // Company 無し
		{MatchedAxisCount: 8, Company: models.Company{ID: 7}},
		{MatchedAxisCount: 2, Company: models.Company{}}, // ID 0
	}
	got := DisplayableMatches(matches)
	if len(got) != 1 || got[0].Company.ID != 7 {
		t.Fatalf("DisplayableMatches() = %+v, want 企業7の1件だけ", got)
	}
	if MinMatchedAxisCount(got) != 8 {
		t.Fatal("解決できない match の軸数が集計に混ざっている")
	}
	if BuildRecommendations(nil, nil) != nil {
		t.Fatal("0件は nil（JSON で null）のまま。挙動を変えない")
	}
}

func TestBuildRecommendations_JobTitle(t *testing.T) {
	got := BuildRecommendations([]*models.UserCompanyMatch{
		{
			Company:     models.Company{ID: 1, Name: "A", Industry: "製造"},
			JobPosition: &models.CompanyJobPosition{ID: 3, Title: "生産管理"},
		},
		{Company: models.Company{ID: 2, Name: "B", Industry: "IT"}},
	}, nil)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].JobTitle != "生産管理" {
		t.Fatalf("JobTitle = %q, want 生産管理", got[0].JobTitle)
	}
	if got[1].JobTitle != "" {
		t.Fatalf("求人が無いマッチの職種は空のまま。got %q", got[1].JobTitle)
	}
}

func TestDedupedFavorites_KeepsNewestRowPerCompany(t *testing.T) {
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	got := DedupedFavorites([]*models.UserCompanyMatch{
		// 古い診断を後から閲覧しても、代表は新しい診断の行。
		{ID: 1, CompanyID: 10, MatchScore: 90, CreatedAt: older, UpdatedAt: newer.Add(time.Hour), Company: models.Company{ID: 10}},
		{ID: 2, CompanyID: 10, MatchScore: 40, CreatedAt: newer, UpdatedAt: newer, Company: models.Company{ID: 10}},
		{ID: 3, CompanyID: 11, MatchScore: 70, CreatedAt: older, Company: models.Company{ID: 11}},
		{ID: 4, CompanyID: 0, MatchScore: 99, CreatedAt: newer},
	}, 50)

	if len(got) != 2 {
		t.Fatalf("len = %d, want 2（同じ企業は1行、企業IDの無い行は捨てる）", len(got))
	}
	if got[0].CompanyID != 11 || got[0].MatchScore != 70 {
		t.Fatalf("1行目 = company %d score %v, want 11 / 70", got[0].CompanyID, got[0].MatchScore)
	}
	if got[1].ID != 2 || got[1].MatchScore != 40 {
		t.Fatalf("同じ企業は新しい診断の行を残す。got id %d score %v", got[1].ID, got[1].MatchScore)
	}
}

func TestDedupedFavorites_TieKeepsHigherIDAndRespectsLimit(t *testing.T) {
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	got := DedupedFavorites([]*models.UserCompanyMatch{
		{ID: 1, CompanyID: 5, MatchScore: 80, CreatedAt: at, Company: models.Company{ID: 5}},
		{ID: 8, CompanyID: 5, MatchScore: 80, CreatedAt: at, Company: models.Company{ID: 5}},
		{ID: 3, CompanyID: 6, MatchScore: 80, CreatedAt: at, Company: models.Company{ID: 6}},
	}, 1)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	// 同点は企業IDの昇順。5 の行は ID が大きい方。limit で 6 は落ちる。
	if got[0].CompanyID != 5 || got[0].ID != 8 {
		t.Fatalf("got company %d id %d, want company 5 id 8", got[0].CompanyID, got[0].ID)
	}
}

// SOCAIAGENT-827: 法人番号が未解決の企業は、推薦一覧の技術スタック・人数と AI 理由のプロンプトに
// AI 補完の項目を使わない。企業情報は合成データ。
func TestRecommendation_法人番号ゲート(t *testing.T) {
	for _, tc := range []struct {
		name            string
		corporateNumber string
		wantAI          bool
	}{
		{name: "未解決は使わない", corporateNumber: "", wantAI: false},
		{name: "解決済みは使う", corporateNumber: "1234567890123", wantAI: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			match := &models.UserCompanyMatch{Company: models.Company{
				ID: 1, Name: "合成社", CorporateNumber: tc.corporateNumber,
				TechStack: "Go,AI補完技術", EmployeeCount: 300, MainBusiness: "AI補完の事業", Culture: "AI補完の文化",
			}}
			got := BuildRecommendations([]*models.UserCompanyMatch{match}, nil)
			if len(got) != 1 {
				t.Fatalf("len = %d", len(got))
			}
			if hasAI := len(got[0].TechStack) > 0 || got[0].Employees != "未定"; hasAI != tc.wantAI {
				t.Errorf("TechStack=%v Employees=%q, want AI項目あり=%v", got[0].TechStack, got[0].Employees, tc.wantAI)
			}
			prompt := buildMatchingReasonUserPrompt(match, nil)
			if !strings.Contains(prompt, "合成社") {
				t.Fatalf("社名はプロンプトに入れる: %s", prompt)
			}
			if hasAI := strings.Contains(prompt, "AI補完"); hasAI != tc.wantAI {
				t.Errorf("プロンプトの AI 項目あり=%v, want %v: %s", hasAI, tc.wantAI, prompt)
			}
		})
	}
}
