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
// workLocations は募集の勤務地（本社所在地だけだと大阪本社・東京勤務を見落とす）。
func applyPreferenceFlags(match *models.UserCompanyMatch, company *models.Company, jobHiring bool, prefs ChatPreferences, jobRanks bool, workLocations []string) {
	if jobHiring {
		match.JobMatched = true
	}
	if industryMatches(company.Industry, prefs.DesiredIndustryName) {
		match.IndustryMatched = true
	}
	if locationMatchedAny(company.Location, workLocations, prefs.DesiredLocation) {
		match.LocationMatched = true
	}
	prefJob := match.JobMatched && jobRanks
	match.PreferenceMatched = prefJob || match.IndustryMatched || match.LocationMatched
}

// locationMatchedAny は本社所在地または募集勤務地のいずれかが希望に合うか。
func locationMatchedAny(companyLocation string, workLocations []string, desired string) bool {
	if prefecture.Matches(companyLocation, desired) {
		return true
	}
	for _, w := range workLocations {
		if prefecture.Matches(w, desired) {
			return true
		}
	}
	return false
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
// マスタ名「情報通信業」と企業表記「IT・ソフトウェア」なども同義として扱う。
func industryMatches(companyIndustry, desiredName string) bool {
	a := industryTokens(companyIndustry)
	b := industryTokens(desiredName)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, x := range a {
		for _, y := range b {
			if x == y || strings.Contains(x, y) || strings.Contains(y, x) {
				return true
			}
		}
	}
	return false
}

func industryTokens(s string) []string {
	n := normalizeIndustry(s)
	if n == "" {
		return nil
	}
	out := []string{n}
	for canon, alts := range industrySynonyms {
		cn := normalizeIndustry(canon)
		hit := n == cn || strings.Contains(n, cn) || strings.Contains(cn, n)
		if !hit {
			for _, alt := range alts {
				if n == alt || strings.Contains(n, alt) || strings.Contains(alt, n) {
					hit = true
					break
				}
			}
		}
		if hit {
			out = append(out, cn)
			out = append(out, alts...)
		}
	}
	return out
}

func normalizeIndustry(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "　", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "・", "")
	return s
}

// マスタ名 → 企業表記・口語のゆれ（正規化後の比較用）。
var industrySynonyms = map[string][]string{
	"情報通信業":   {"it", "ソフトウェア", "web", "ウェブ", "情報通信", "webservice"},
	"医療・福祉":   {"医療", "福祉", "ヘルスケア", "healthcare"},
	"金融・保険業":  {"金融", "保険", "銀行"},
	"製造業":      {"製造", "メーカー"},
	"コンサルティング": {"コンサル", "consulting"},
	"教育・学習支援業": {"教育", "学習"},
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
