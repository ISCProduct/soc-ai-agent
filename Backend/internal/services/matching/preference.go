package matching

import (
	"Backend/internal/jobpref"
	"Backend/internal/models"
	"context"
	"log"
	"strconv"
	"strings"
)

// 本人の希望（職種・分野・勤務地）で並べる（SOCAIAGENT-850）。
//
// 企業ごとに希望への適合を「満たす／確かめられない／条件外」の段に分け、段 → 志向の近さ（match_score）の順に並べる。
// 条件外の企業も除外しない（母集団が小さいと 0 件になるため）。10軸の近さの採点（calculateMatchScoreFor）は変えないが、
// 段で並べるセッションでは職種の加点を match_score に足さない（MATCHING_PREFERENCE_TIER=off に戻したら再計算が要る）。
// 段で並べるときは、職種の加点（JobMatchBonus）を段に吸収する（二重に効かせない）。

// PreferenceReader は、セッションで本人が伝えた希望を返す。任意の依存（未注入なら段で並べない）。
type PreferenceReader interface {
	SessionPreference(ctx context.Context, userID uint, sessionID string) (jobpref.Preference, error)
}

// SetPreferenceReader は、希望の段で並べることを有効にする。
func (s *MatchingService) SetPreferenceReader(r PreferenceReader) { s.preference = r }

// SessionPreference は、段で並べるときの希望。段で並べない（無効・未注入・読めない・こだわらない）ときは ok=false。
func (s *MatchingService) SessionPreference(ctx context.Context, userID uint, sessionID string) (jobpref.Preference, bool) {
	if s.preference == nil || !jobpref.Enabled() {
		return jobpref.Preference{}, false
	}
	pref, err := s.preference.SessionPreference(ctx, userID, sessionID)
	if err != nil {
		log.Printf("[CalculateMatching] preference unavailable: %v\n", err)
		return jobpref.Preference{}, false
	}
	return pref, pref.Specified()
}

// logPreferenceTiers は、希望を指定したか・上位10社のうち希望に合う企業の数を残す（「合う／合わない」と突き合わせる）。
func logPreferenceTiers(userID uint, tiered bool, pending []*models.UserCompanyMatch) {
	if !tiered {
		log.Printf("[CalculateMatching] preference user=%d specified=false\n", userID)
		return
	}
	met := 0
	for _, m := range topMatchesByScore(pending, 10) {
		if jobpref.Tier(m.PreferenceTier) == jobpref.TierMet {
			met++
		}
	}
	log.Printf("[CalculateMatching] preference user=%d specified=true top10_met=%d\n", userID, met)
}

// PreferenceCheck は、結果カードの「希望に合う理由」の1行。
type PreferenceCheck struct {
	Item   string `json:"item"`   // job / industry / location
	Status string `json:"status"` // met / unknown / unmet
	Text   string `json:"text"`
}

// PreferenceSummary は、結果画面の「あなたの希望」。
type PreferenceSummary struct {
	Job         string   `json:"job,omitempty"`
	Industries  []string `json:"industries,omitempty"`
	Prefectures []string `json:"prefectures,omitempty"`
}

// PreferenceSummaryOf は、段で並べる希望の要約。段で並べないときは nil。
func PreferenceSummaryOf(p jobpref.Preference) *PreferenceSummary {
	if !p.Specified() {
		return nil
	}
	return &PreferenceSummary{Job: p.JobName, Industries: p.Industries, Prefectures: p.Prefectures}
}

// PreferenceIsCurrent は、保存済みの判定がいまの希望で計算されたものか。
// 推薦を計算したあとに希望を保存し直していたら、判定は古い希望のものなので、いまの希望の文言を付けない。
// 職種は希望の行とは別に変わりうる（診断中の職種の同期）ので、判定に使った職種 ID とも比べる。
// 判定に使った値が無い段（SOCAIAGENT-977 より前に計算した行）も、何で判定したか分からないので出さない（SOCAIAGENT-977）。
func PreferenceIsCurrent(p jobpref.Preference, matches []*models.UserCompanyMatch) bool {
	job := strconv.FormatUint(uint64(p.JobCategoryID), 10)
	for _, m := range matches {
		reason := ""
		switch basis := jobpref.DecodeBasis(m.PreferenceBasis); {
		case m.UpdatedAt.Before(p.UpdatedAt):
			reason = "preference_updated"
		case m.PreferenceTier == 0:
			continue
		case basis == nil:
			reason = "no_basis"
		case basis[jobpref.ItemJob] != job:
			reason = "job_changed"
		default:
			continue
		}
		// 職種名・自由入力は出さない
		log.Printf("[GetRecommendations] preference not shown user=%d reason=%s\n", m.UserID, reason)
		return false
	}
	return true
}

// AttachPreference は、推薦に段と「希望に合う理由」を付ける。recs と matches は同じ順（BuildRecommendations の入出力）。
func AttachPreference(recs []Recommendation, matches []*models.UserCompanyMatch, p jobpref.Preference) {
	for i := range recs {
		if i >= len(matches) || matches[i].PreferenceTier == 0 {
			continue
		}
		m := matches[i]
		recs[i].PreferenceTier = m.PreferenceTier
		for _, c := range jobpref.DecodeChecks(m.PreferenceChecks) {
			recs[i].PreferenceChecks = append(recs[i].PreferenceChecks, PreferenceCheck{
				Item: string(c.Item), Status: string(c.Status), Text: preferenceText(c, p, jobpref.DecodeBasis(m.PreferenceBasis)),
			})
		}
	}
}

// preferenceText は理由の1行。分野・所在地は判定に使った値（basis）で書く。表示時点の企業情報を使うと、
// 判定のあとに企業情報が変わったとき判定と理由が食い違う（SOCAIAGENT-977）。
func preferenceText(c jobpref.Check, p jobpref.Preference, basis map[jobpref.Item]string) string {
	const unknown = "企業の情報がないため確かめられない"
	switch c.Item {
	case jobpref.ItemJob:
		job := p.JobName
		if job == "" {
			job = "選んだ職種"
		}
		if c.Status == jobpref.Met {
			return "職種: " + job + "の募集あり"
		}
		return "職種: " + job + "の募集は確かめられない"
	case jobpref.ItemIndustry:
		switch c.Status {
		case jobpref.Met:
			return "分野: " + basis[jobpref.ItemIndustry]
		case jobpref.Unmet:
			return "分野: " + basis[jobpref.ItemIndustry] + "（希望は" + strings.Join(p.Industries, "、") + "）"
		}
		return "分野: " + unknown
	default:
		// 勤務地は企業の本社所在地（companies.location）で判定している。求人ごとの勤務地ではないことを文言で示す。
		pref := basis[jobpref.ItemLocation]
		switch c.Status {
		case jobpref.Met:
			return "本社所在地: " + pref
		case jobpref.Unmet:
			return "本社所在地: " + pref + "（希望の勤務地は" + strings.Join(p.Prefectures, "、") + "）"
		}
		return "本社所在地: " + unknown
	}
}
