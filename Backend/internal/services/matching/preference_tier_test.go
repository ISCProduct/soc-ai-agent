package matching

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"Backend/internal/jobpref"
	"Backend/internal/models"
)

type fakePreference struct {
	pref jobpref.Preference
	err  error
}

func (f fakePreference) SessionPreference(context.Context, uint, string) (jobpref.Preference, error) {
	return f.pref, f.err
}

// 志向の近さは C > B > A > D（C が最も近い）。希望は 分野=IT・ソフトウェア、勤務地=東京都、職種あり。
//
//	A: IT・東京・募集あり   → 希望に合う
//	B: 業界なし・東京       → 確かめられない
//	C: IT・大阪             → 条件外（志向は最も近い）
//	D: IT・東京・募集なし   → 職種は確かめられない
func runTiered(t *testing.T, pref PreferenceReader) map[uint]*models.UserCompanyMatch {
	t.Helper()
	profile := func(id uint, tech int) *models.CompanyWeightProfile {
		return &models.CompanyWeightProfile{CompanyID: id, TechnicalOrientation: tech, TeamworkOrientation: 50}
	}
	companyRepo := &matchingCompanyRepo{
		companies: []models.Company{
			{ID: 1, Name: "A社", Industry: "IT・ソフトウェア", Location: "東京都港区"},
			{ID: 2, Name: "B社", Industry: "", Location: "東京都"},
			{ID: 3, Name: "C社", Industry: "IT・ソフトウェア", Location: "大阪府大阪市"},
			{ID: 4, Name: "D社", Industry: "IT・ソフトウェア", Location: "東京都"},
		},
		profiles: map[uint]*models.CompanyWeightProfile{1: profile(1, 70), 2: profile(2, 75), 3: profile(3, 80), 4: profile(4, 60)},
	}
	scoreRepo := &matchingScoreRepo{scores: []models.UserWeightScore{{WeightCategory: "技術志向", Score: 80}, {WeightCategory: "チームワーク志向", Score: 50}}}
	matchRepo := &matchingMatchRepo{}
	svc := NewMatchingService(scoreRepo, companyRepo, matchRepo, nil)
	svc.SetJobPreferenceReader(fakeJobPref{categoryID: 3, hiring: map[uint]bool{1: true, 2: true, 3: true}})
	if pref != nil {
		svc.SetPreferenceReader(pref)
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

var tokyoIT = fakePreference{pref: jobpref.Preference{JobCategoryID: 3, JobName: "Webエンジニア", Industries: []string{"IT・ソフトウェア"}, Prefectures: []string{"東京都"}}}

func TestPreferenceTier_JudgesEachCompany(t *testing.T) {
	got := runTiered(t, tokyoIT)
	want := map[uint]struct {
		tier   jobpref.Tier
		checks string
	}{
		1: {jobpref.TierMet, "job=met,industry=met,location=met"},
		2: {jobpref.TierUnknown, "job=met,industry=unknown,location=met"},
		3: {jobpref.TierUnmet, "job=met,industry=met,location=unmet"},
		4: {jobpref.TierUnknown, "job=unknown,industry=met,location=met"},
	}
	for id, w := range want {
		m := got[id]
		if jobpref.Tier(m.PreferenceTier) != w.tier || m.PreferenceChecks != w.checks {
			t.Errorf("企業%d: tier=%d checks=%q want %d %q", id, m.PreferenceTier, m.PreferenceChecks, w.tier, w.checks)
		}
	}
}

// 職種の加点は段に吸収する（二重に効かせない）。募集の有無は保存する。
func TestPreferenceTier_AbsorbsJobBonus(t *testing.T) {
	base := runTiered(t, nil)
	got := runTiered(t, tokyoIT)
	t.Setenv("MATCHING_JOB_BONUS", "off")
	noBonus := runTiered(t, nil)
	if !got[1].JobMatched {
		t.Fatal("募集の有無は保存する")
	}
	if base[1].MatchScore == noBonus[1].MatchScore {
		t.Fatal("前提: 希望なしでは職種の加点が効く")
	}
	if got[1].MatchScore != noBonus[1].MatchScore {
		t.Fatalf("段で並べるときは加点しない: %.1f（加点なし %.1f）", got[1].MatchScore, noBonus[1].MatchScore)
	}
	for _, m := range base {
		if m.PreferenceTier != 0 || m.PreferenceChecks != "" {
			t.Fatalf("希望が読めないときは段を付けない: %+v", m)
		}
	}
}

// 満たす → 確かめられない → 条件外 の順。条件外は除外しない。各段の中は志向の近さ。
func TestPreferenceTier_TopMatchesOrder(t *testing.T) {
	got := runTiered(t, tokyoIT)
	pending := []*models.UserCompanyMatch{got[1], got[2], got[3], got[4]}
	top := topMatchesByScore(pending, 10)
	var order []uint
	for _, m := range top {
		order = append(order, m.CompanyID)
	}
	if want := []uint{1, 2, 4, 3}; !slices.Equal(order, want) {
		t.Fatalf("並び=%v want %v", order, want)
	}
}

func TestPreferenceTier_FallsBackToLegacy(t *testing.T) {
	base := runTiered(t, nil)
	cases := map[string]PreferenceReader{
		"こだわらない":     fakePreference{pref: jobpref.Preference{JobCategoryID: 3}},
		"希望の読み出しに失敗": fakePreference{err: errors.New("db")},
	}
	for name, pref := range cases {
		t.Run(name, func(t *testing.T) {
			got := runTiered(t, pref)
			for id, m := range got {
				if m.PreferenceTier != 0 || m.MatchScore != base[id].MatchScore {
					t.Fatalf("企業%d: 従来どおりのはず: tier=%d score=%.1f want %.1f", id, m.PreferenceTier, m.MatchScore, base[id].MatchScore)
				}
			}
		})
	}
	t.Run("MATCHING_PREFERENCE_TIER=off", func(t *testing.T) {
		t.Setenv("MATCHING_PREFERENCE_TIER", "off")
		got := runTiered(t, tokyoIT)
		for id, m := range got {
			if m.PreferenceTier != 0 || m.MatchScore != base[id].MatchScore {
				t.Fatalf("企業%d: off は従来どおり: %+v", id, m)
			}
		}
	})
}

func TestAttachPreference_ReasonLines(t *testing.T) {
	matches := []*models.UserCompanyMatch{
		{Company: models.Company{ID: 1, Industry: "IT・ソフトウェア", Location: "東京都港区"}, PreferenceTier: 3, PreferenceChecks: "job=met,industry=met,location=met"},
		{Company: models.Company{ID: 2, Location: "東京都"}, PreferenceTier: 2, PreferenceChecks: "job=unknown,industry=unknown,location=met"},
		{Company: models.Company{ID: 3, Industry: "IT・ソフトウェア", Location: "大阪府大阪市"}, PreferenceTier: 1, PreferenceChecks: "location=unmet"},
		{Company: models.Company{ID: 4}},
	}
	recs := BuildRecommendations(matches, nil)
	AttachPreference(recs, matches, tokyoIT.pref)

	texts := func(r Recommendation) string {
		var s []string
		for _, c := range r.PreferenceChecks {
			s = append(s, c.Status+":"+c.Text)
		}
		return strings.Join(s, " / ")
	}
	want := []string{
		"met:職種: Webエンジニアの募集あり / met:分野: IT・ソフトウェア / met:本社所在地: 東京都",
		"unknown:職種: Webエンジニアの募集は確かめられない / unknown:分野: 企業の情報がないため確かめられない / met:本社所在地: 東京都",
		"unmet:本社所在地: 大阪府（希望の勤務地は東京都）",
		"",
	}
	for i, w := range want {
		if got := texts(recs[i]); got != w {
			t.Errorf("%d: %q want %q", i, got, w)
		}
	}
	if recs[0].PreferenceTier != 3 || recs[3].PreferenceTier != 0 {
		t.Fatalf("段: %d %d", recs[0].PreferenceTier, recs[3].PreferenceTier)
	}
}

func TestPreferenceSummaryOf(t *testing.T) {
	if PreferenceSummaryOf(jobpref.Preference{JobCategoryID: 3}) != nil {
		t.Fatal("段で並べないときは要約を返さない")
	}
	s := PreferenceSummaryOf(tokyoIT.pref)
	if s == nil || s.Job != "Webエンジニア" || !slices.Equal(s.Industries, []string{"IT・ソフトウェア"}) || !slices.Equal(s.Prefectures, []string{"東京都"}) {
		t.Fatalf("%+v", s)
	}
}
