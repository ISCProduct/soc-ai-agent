package matching

import (
	"context"
	"strings"
	"testing"

	"Backend/internal/models"
)

// fakeChatPref はチャット診断／希望条件の読み取りスタブ（SOCAIAGENT-850）。
type fakeChatPref struct {
	industryName string
	location     string
	err          error
}

func (f fakeChatPref) SessionPreferences(context.Context, uint, string) (ChatPreferences, error) {
	if f.err != nil {
		return ChatPreferences{}, f.err
	}
	return ChatPreferences{
		DesiredIndustryName: f.industryName,
		DesiredLocation:     f.location,
	}, nil
}

func runWithPrefs(t *testing.T, jobPref JobPreferenceReader, chatPref ChatPreferenceReader, companies []models.Company) map[uint]*models.UserCompanyMatch {
	t.Helper()
	profiles := map[uint]*models.CompanyWeightProfile{}
	for _, c := range companies {
		// 志向スコアを企業IDで差をつける（IDが大きいほど志向が遠い＝低スコア）
		tech := 90 - int(c.ID)*10
		if tech < 10 {
			tech = 10
		}
		profiles[c.ID] = &models.CompanyWeightProfile{CompanyID: c.ID, TechnicalOrientation: tech, TeamworkOrientation: 60}
	}
	companyRepo := &matchingCompanyRepo{companies: companies, profiles: profiles}
	scoreRepo := &matchingScoreRepo{scores: []models.UserWeightScore{
		{WeightCategory: "技術志向", Score: 80},
		{WeightCategory: "チームワーク志向", Score: 50},
	}}
	matchRepo := &matchingMatchRepo{}
	svc := NewMatchingService(scoreRepo, companyRepo, matchRepo, nil)
	if jobPref != nil {
		svc.SetJobPreferenceReader(jobPref)
	}
	if chatPref != nil {
		svc.SetChatPreferenceReader(chatPref)
	}
	if err := svc.CalculateMatching(context.Background(), 1, "s1"); err != nil {
		t.Fatal(err)
	}
	out := map[uint]*models.UserCompanyMatch{}
	for _, m := range matchRepo.savedMatches {
		out[m.CompanyID] = m
	}
	return out
}

// 希望勤務地に合う企業は PreferenceMatched になり、志向が近くても希望外の企業より優先フラグが立つ。
func TestPreferenceMatching_LocationMarksPreferenceMatched(t *testing.T) {
	got := runWithPrefs(t, nil, fakeChatPref{location: "東京"}, []models.Company{
		{ID: 1, Name: "希望外だが志向近い", Location: "大阪府", Industry: "製造"},
		{ID: 2, Name: "希望地だが志向遠い", Location: "東京都渋谷区", Industry: "IT"},
	})
	if !got[2].PreferenceMatched || !got[2].LocationMatched {
		t.Fatalf("希望勤務地の企業2が PreferenceMatched であるべき: %+v", got[2])
	}
	if got[1].PreferenceMatched || got[1].LocationMatched {
		t.Fatalf("希望外の企業1は PreferenceMatched でないべき: %+v", got[1])
	}
}

func TestPreferenceMatching_IndustryMarksPreferenceMatched(t *testing.T) {
	got := runWithPrefs(t, nil, fakeChatPref{industryName: "IT・ソフトウェア"}, []models.Company{
		{ID: 1, Name: "製造", Location: "東京", Industry: "製造"},
		{ID: 2, Name: "IT", Location: "大阪", Industry: "IT・ソフトウェア"},
	})
	if !got[2].IndustryMatched || !got[2].PreferenceMatched {
		t.Fatalf("希望分野の企業2が IndustryMatched であるべき: %+v", got[2])
	}
	if got[1].IndustryMatched || got[1].PreferenceMatched {
		t.Fatalf("希望外の企業1は IndustryMatched でないべき: %+v", got[1])
	}
}

// マスタ名「情報通信業」と企業表記「IT・ソフトウェア」も一致させる。
func TestPreferenceMatching_IndustrySynonymMasterVsCompanyLabel(t *testing.T) {
	got := runWithPrefs(t, nil, fakeChatPref{industryName: "情報通信業"}, []models.Company{
		{ID: 1, Name: "製造", Location: "東京", Industry: "製造業"},
		{ID: 2, Name: "IT", Location: "大阪", Industry: "IT・ソフトウェア"},
	})
	if !got[2].IndustryMatched {
		t.Fatalf("情報通信業希望が IT・ソフトウェア企業に一致するべき: %+v", got[2])
	}
	if got[1].IndustryMatched {
		t.Fatalf("製造は不一致: %+v", got[1])
	}
}

// 本社が大阪でも、募集勤務地が東京なら東京希望に一致する。
func TestPreferenceMatching_WorkLocationOverridesHQ(t *testing.T) {
	got := runWithPrefs(t, fakeJobPref{
		categoryID: 1,
		hiring:     map[uint]bool{1: true},
		workLocs:   map[uint][]string{1: {"東京都"}},
	}, fakeChatPref{location: "東京"}, []models.Company{
		{ID: 1, Name: "大阪本社・東京勤務", Location: "大阪府", Industry: "IT"},
		{ID: 2, Name: "大阪のみ", Location: "大阪府", Industry: "IT"},
	})
	if !got[1].LocationMatched || !got[1].PreferenceMatched {
		t.Fatalf("募集勤務地が東京なら一致: %+v", got[1])
	}
	if got[2].LocationMatched {
		t.Fatalf("本社大阪のみは東京希望に不一致: %+v", got[2])
	}
}

// 希望ありのとき、希望一致企業の MatchScore（志向）は加点で歪めない。並びは PreferenceMatched で決める。
func TestPreferenceMatching_DoesNotDistortOrientationScore(t *testing.T) {
	base := runWithPrefs(t, nil, nil, []models.Company{
		{ID: 1, Name: "A", Location: "東京", Industry: "IT"},
		{ID: 2, Name: "B", Location: "大阪", Industry: "IT"},
	})
	with := runWithPrefs(t, nil, fakeChatPref{location: "大阪"}, []models.Company{
		{ID: 1, Name: "A", Location: "東京", Industry: "IT"},
		{ID: 2, Name: "B", Location: "大阪", Industry: "IT"},
	})
	if with[1].MatchScore != base[1].MatchScore {
		t.Fatalf("希望外企業の志向スコアが変わった: %.1f → %.1f", base[1].MatchScore, with[1].MatchScore)
	}
	if with[2].MatchScore != base[2].MatchScore {
		t.Fatalf("希望一致企業の志向スコアが変わった（加点禁止）: %.1f → %.1f", base[2].MatchScore, with[2].MatchScore)
	}
	if !with[2].PreferenceMatched {
		t.Fatal("希望一致は PreferenceMatched")
	}
}

// 希望が無いときは現行どおり（PreferenceMatched は全て false）。
func TestPreferenceMatching_NoPrefsKeepsCurrentBehavior(t *testing.T) {
	got := runWithPrefs(t, nil, fakeChatPref{}, []models.Company{
		{ID: 1, Name: "A", Location: "東京", Industry: "IT"},
	})
	if got[1].PreferenceMatched || got[1].IndustryMatched || got[1].LocationMatched {
		t.Fatalf("希望なしではフラグが立たない: %+v", got[1])
	}
}

func TestLocationMatches_NormalizesPrefecture(t *testing.T) {
	if !locationMatches("東京都", "東京") {
		t.Fatal("東京都 と 東京 は一致するべき")
	}
	if !locationMatches("大阪市北区", "大阪府") {
		t.Fatal("大阪市 と 大阪府 は一致するべき")
	}
	if locationMatches("北海道", "東京") {
		t.Fatal("別の地域は不一致")
	}
}

func TestBuildPreferenceNote(t *testing.T) {
	note := BuildPreferenceNote(&models.UserCompanyMatch{
		JobMatched: true, IndustryMatched: true, LocationMatched: true,
	})
	if note == "" {
		t.Fatal("希望一致の注記が空")
	}
	if !containsAll(note, "職種", "分野", "勤務地") {
		t.Fatalf("職種・分野・勤務地を含める: %q", note)
	}
	if BuildPreferenceNote(&models.UserCompanyMatch{}) != "" {
		t.Fatal("希望不一致は空文字")
	}
}

func TestBuildRecommendations_PreferenceNote(t *testing.T) {
	rec := BuildRecommendations([]*models.UserCompanyMatch{
		{Company: models.Company{ID: 1}, JobMatched: true, PreferenceMatched: true},
		{Company: models.Company{ID: 2}},
	}, nil)
	if len(rec) != 2 {
		t.Fatalf("len=%d", len(rec))
	}
	if rec[0].PreferenceNote == "" || rec[1].PreferenceNote != "" {
		t.Fatalf("希望一致だけ PreferenceNote: %+v", rec)
	}
	if rec[0].Reason == rec[0].PreferenceNote {
		t.Fatal("志向の理由と希望の注記は別フィールド")
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
