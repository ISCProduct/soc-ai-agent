package matching

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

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
		basis  string // 判定に使った職種 ID・業種・都道府県（SOCAIAGENT-977）
	}{
		1: {jobpref.TierMet, "job=met,industry=met,location=met", "job=3,industry=IT・ソフトウェア,location=東京都"},
		2: {jobpref.TierUnknown, "job=met,industry=unknown,location=met", "job=3,industry=,location=東京都"},
		3: {jobpref.TierUnmet, "job=met,industry=met,location=unmet", "job=3,industry=IT・ソフトウェア,location=大阪府"},
		4: {jobpref.TierUnknown, "job=unknown,industry=met,location=met", "job=3,industry=IT・ソフトウェア,location=東京都"},
	}
	for id, w := range want {
		m := got[id]
		if jobpref.Tier(m.PreferenceTier) != w.tier || m.PreferenceChecks != w.checks || m.PreferenceBasis != w.basis {
			t.Errorf("企業%d: tier=%d checks=%q basis=%q want %d %q %q", id, m.PreferenceTier, m.PreferenceChecks, m.PreferenceBasis, w.tier, w.checks, w.basis)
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
		if m.PreferenceTier != 0 || m.PreferenceChecks != "" || m.PreferenceBasis != "" {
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
				if m.PreferenceTier != 0 || m.PreferenceBasis != "" || m.MatchScore != base[id].MatchScore {
					t.Fatalf("企業%d: 従来どおりのはず: tier=%d score=%.1f want %.1f", id, m.PreferenceTier, m.MatchScore, base[id].MatchScore)
				}
			}
		})
	}
	t.Run("MATCHING_PREFERENCE_TIER=off", func(t *testing.T) {
		t.Setenv("MATCHING_PREFERENCE_TIER", "off")
		got := runTiered(t, tokyoIT)
		for id, m := range got {
			if m.PreferenceTier != 0 || m.PreferenceBasis != "" || m.MatchScore != base[id].MatchScore {
				t.Fatalf("企業%d: off は従来どおり: %+v", id, m)
			}
		}
	})
}

func TestAttachPreference_ReasonLines(t *testing.T) {
	matches := []*models.UserCompanyMatch{
		{Company: models.Company{ID: 1, Industry: "IT・ソフトウェア", Location: "東京都港区"}, PreferenceTier: 3, PreferenceChecks: "job=met,industry=met,location=met", PreferenceBasis: "job=3,industry=IT・ソフトウェア,location=東京都"},
		{Company: models.Company{ID: 2, Location: "東京都"}, PreferenceTier: 2, PreferenceChecks: "job=unknown,industry=unknown,location=met", PreferenceBasis: "job=3,industry=,location=東京都"},
		{Company: models.Company{ID: 3, Industry: "IT・ソフトウェア", Location: "大阪府大阪市"}, PreferenceTier: 1, PreferenceChecks: "location=unmet", PreferenceBasis: "job=3,location=大阪府"},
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

// 理由文は判定に使った企業情報で作る。判定のあとに企業の業種・所在地が変わっても、判定と理由を食い違わせない（SOCAIAGENT-977）。
func TestAttachPreference_UsesJudgedCompanyInfo(t *testing.T) {
	matches := []*models.UserCompanyMatch{
		// 判定時は東京都・IT。いまは大阪府・金融に変わっている
		{Company: models.Company{ID: 1, Industry: "金融・保険", Location: "大阪府大阪市"}, PreferenceTier: 3,
			PreferenceChecks: "industry=met,location=met", PreferenceBasis: "job=3,industry=IT・ソフトウェア,location=東京都"},
		// 判定時は金融（条件外）。いまは IT に変わっている
		{Company: models.Company{ID: 2, Industry: "IT・ソフトウェア", Location: "東京都"}, PreferenceTier: 1,
			PreferenceChecks: "industry=unmet,location=met", PreferenceBasis: "job=3,industry=金融・保険,location=東京都"},
	}
	recs := BuildRecommendations(matches, nil)
	AttachPreference(recs, matches, tokyoIT.pref)
	want := [][]string{
		{"分野: IT・ソフトウェア", "本社所在地: 東京都"},
		{"分野: 金融・保険（希望はIT・ソフトウェア）", "本社所在地: 東京都"},
	}
	for i, w := range want {
		var got []string
		for _, c := range recs[i].PreferenceChecks {
			got = append(got, c.Text)
		}
		if !slices.Equal(got, w) {
			t.Errorf("%d: %q want %q", i, got, w)
		}
	}
}

// 保存済みの判定が、いまの希望（更新時刻と職種）で計算されたものか（SOCAIAGENT-977）。
func TestPreferenceIsCurrent(t *testing.T) {
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	pref := jobpref.Preference{JobCategoryID: 3, Prefectures: []string{"東京都"}, UpdatedAt: at.Add(-time.Minute)}
	row := func(tier int, basis string) *models.UserCompanyMatch {
		return &models.UserCompanyMatch{PreferenceTier: tier, PreferenceChecks: "location=met", PreferenceBasis: basis, UpdatedAt: at}
	}
	tests := []struct {
		name    string
		pref    jobpref.Preference
		matches []*models.UserCompanyMatch
		want    bool
	}{
		{"同じ職種で判定", pref, []*models.UserCompanyMatch{row(3, "job=3,location=東京都"), row(1, "job=3,location=大阪府")}, true},
		{"判定のあとに職種だけ変わった", jobpref.Preference{JobCategoryID: 5, Prefectures: []string{"東京都"}, UpdatedAt: pref.UpdatedAt}, []*models.UserCompanyMatch{row(3, "job=3,location=東京都")}, false},
		{"職種を選ばずに判定・いまも未選択", jobpref.Preference{Prefectures: []string{"東京都"}, UpdatedAt: pref.UpdatedAt}, []*models.UserCompanyMatch{row(3, "job=0,location=東京都")}, true},
		{"職種を選ばずに判定・あとで選んだ", pref, []*models.UserCompanyMatch{row(3, "job=0,location=東京都")}, false},
		{"判定に使った値が無い（修正前に計算）", pref, []*models.UserCompanyMatch{row(3, "")}, false},
		{"段の無い行は値が無くてよい", pref, []*models.UserCompanyMatch{row(0, "")}, true},
		{"判定より新しい希望", jobpref.Preference{JobCategoryID: 3, Prefectures: []string{"東京都"}, UpdatedAt: at.Add(time.Minute)}, []*models.UserCompanyMatch{row(3, "job=3,location=東京都")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PreferenceIsCurrent(tt.pref, tt.matches); got != tt.want {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}

// racyJobPref は、職種を読むたびに値が変わる（計算の途中で職種が 3→5 に変わった）読み手。
// 募集は職種ごとに返し、問い合わせに使われた職種 ID を記録する。
type racyJobPref struct {
	ids     []uint
	hiring  map[uint]map[uint]bool
	queried []uint
}

func (f *racyJobPref) SessionJobCategoryID(string) (uint, error) {
	id := f.ids[0]
	if len(f.ids) > 1 {
		f.ids = f.ids[1:]
	}
	return id, nil
}

func (f *racyJobPref) CompanyIDsHiringCategory(_ []uint, jobCategoryID uint) (map[uint]bool, error) {
	f.queried = append(f.queried, jobCategoryID)
	return f.hiring[jobCategoryID], nil
}

// 募集の検索・判定・basis の保存は、同じ時点で読んだ職種 ID を使う（SOCAIAGENT-977 のレビュー指摘）。
// 職種3で募集を引き、basis に職種5を保存すると、表示時に職種5なら PreferenceIsCurrent を通り、
// 職種3しか募集していない企業に「職種5の募集あり」と出る。
func TestPreferenceTier_HiringUsesSameJobAsBasis(t *testing.T) {
	jobs := &racyJobPref{ids: []uint{3, 5}, hiring: map[uint]map[uint]bool{3: {1: true}}}
	companyRepo := &matchingCompanyRepo{
		companies: []models.Company{{ID: 1, Name: "A社", Industry: "IT・ソフトウェア", Location: "東京都"}},
		profiles:  map[uint]*models.CompanyWeightProfile{1: {CompanyID: 1, TechnicalOrientation: 70, TeamworkOrientation: 50}},
	}
	scoreRepo := &matchingScoreRepo{scores: []models.UserWeightScore{{WeightCategory: "技術志向", Score: 80}, {WeightCategory: "チームワーク志向", Score: 50}}}
	matchRepo := &matchingMatchRepo{}
	svc := NewMatchingService(scoreRepo, companyRepo, matchRepo, nil)
	svc.SetJobPreferenceReader(jobs)
	// 希望の読み手は職種5（募集を引いたあとに職種が変わった）
	svc.SetPreferenceReader(fakePreference{pref: jobpref.Preference{JobCategoryID: 5, Industries: []string{"IT・ソフトウェア"}}})
	if err := svc.CalculateMatching(context.Background(), 1, "s1"); err != nil {
		t.Fatal(err)
	}
	m := matchRepo.savedMatches[0]
	if !slices.Equal(jobs.queried, []uint{5}) {
		t.Fatalf("募集の検索に使った職種=%v、basis=%q（同じ職種で判定していない）", jobs.queried, m.PreferenceBasis)
	}
	if m.PreferenceBasis != "job=5,industry=IT・ソフトウェア" || m.PreferenceChecks != "job=unknown,industry=met" {
		t.Fatalf("basis=%q checks=%q", m.PreferenceBasis, m.PreferenceChecks)
	}
}
