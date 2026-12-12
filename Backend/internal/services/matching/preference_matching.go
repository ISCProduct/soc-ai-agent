package matching

import (
	"context"
	"log"
	"strings"

	"Backend/internal/models"
	"Backend/internal/prefecture"
)

// チャット診断で伝えた希望（職種・分野・勤務地）の候補優先（SOCAIAGENT-850）。
//
// 志向スコア（10軸の近さ）はそのままにし、希望に合う企業へ PreferenceMatched を付ける。
// 推薦の並びは preference_matched DESC → match_score DESC（matchrank.OrderSQL）。
// 希望が無いときはフラグが全て false のままなので、従来どおり志向スコア順になる。

// ChatPreferences はセッション／プロフィールから読んだ希望条件。
type ChatPreferences = models.ChatPreference

// HasChatPreferences は分野か勤務地の希望があるか。職種は JobPreferenceReader 側。
func HasChatPreferences(p ChatPreferences) bool {
	return strings.TrimSpace(p.DesiredIndustryName) != "" || strings.TrimSpace(p.DesiredLocation) != ""
}

// ChatPreferenceReader は分野・勤務地の希望を返す。未注入なら分野・勤務地は見ない。
type ChatPreferenceReader interface {
	SessionPreferences(ctx context.Context, userID uint, sessionID string) (ChatPreferences, error)
}

// SetChatPreferenceReader は分野・勤務地の希望反映を有効にする。
func (s *MatchingService) SetChatPreferenceReader(r ChatPreferenceReader) { s.chatPref = r }

// applyPreferenceFlags は企業1社に希望一致フラグを付ける。MatchScore は変えない。
// jobRanks が false のとき（MATCHING_JOB_BONUS=off）、職種一致は表示用 JobMatched のみで並び優先には使わない。
func applyPreferenceFlags(match *models.UserCompanyMatch, company *models.Company, jobHiring bool, prefs ChatPreferences, jobRanks bool) {
	if jobHiring {
		match.JobMatched = true
	}
	if industryMatches(company.Industry, prefs.DesiredIndustryName) {
		match.IndustryMatched = true
	}
	if prefecture.Matches(company.Location, prefs.DesiredLocation) {
		match.LocationMatched = true
	}
	prefJob := match.JobMatched && jobRanks
	match.PreferenceMatched = prefJob || match.IndustryMatched || match.LocationMatched
}

// loadChatPreferences は希望を読む。失敗しても空（推薦は続ける）。
func (s *MatchingService) loadChatPreferences(ctx context.Context, userID uint, sessionID string) ChatPreferences {
	if s.chatPref == nil {
		return ChatPreferences{}
	}
	prefs, err := s.chatPref.SessionPreferences(ctx, userID, sessionID)
	if err != nil {
		log.Printf("[CalculateMatching] chat preferences unavailable: %v\n", err)
		return ChatPreferences{}
	}
	prefs.DesiredIndustryName = strings.TrimSpace(prefs.DesiredIndustryName)
	prefs.DesiredLocation = strings.TrimSpace(prefs.DesiredLocation)
	return prefs
}

// industryMatches は企業の業界文字列と希望分野名の緩い一致。
func industryMatches(companyIndustry, desiredName string) bool {
	a := normalizeIndustry(companyIndustry)
	b := normalizeIndustry(desiredName)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.Contains(a, b) || strings.Contains(b, a)
}

func normalizeIndustry(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "　", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "・", "")
	return s
}

// BuildPreferenceNote は希望に合う理由（志向の近さとは別表示）。
func BuildPreferenceNote(match *models.UserCompanyMatch) string {
	if match == nil {
		return ""
	}
	var parts []string
	if match.JobMatched {
		parts = append(parts, "希望の職種の募集がある")
	}
	if match.IndustryMatched {
		parts = append(parts, "希望の分野に近い")
	}
	if match.LocationMatched {
		parts = append(parts, "希望の勤務地に合う")
	}
	if len(parts) == 0 {
		return ""
	}
	return "あなたの希望: " + strings.Join(parts, "・") + "。"
}

// locationMatches はテスト互換の薄いラッパ。
func locationMatches(companyLocation, desired string) bool {
	return prefecture.Matches(companyLocation, desired)
}
