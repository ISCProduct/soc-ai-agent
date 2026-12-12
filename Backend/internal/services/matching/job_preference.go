package matching

import (
	"context"
	"os"
)

// 本人の希望（選んだ職種）の反映（SOCAIAGENT-670 / SOCAIAGENT-850）。
//
// 選んだ職種の募集がある企業は JobMatched / PreferenceMatched を立て、推薦の並びで優先する。
// 志向スコア（MatchScore）には加点しない（希望の理由と志向の近さを分けて見せるため）。
// 除外はしない（募集データが無い企業を不利にしない。職種を選んでいない人は従来どおり）。
const JobMatchBonus = 8.0 // 互換のため残す。CalculateMatching では使わない。

// JobPreferenceReader は、本人が選んだ職種と、その職種の募集がある企業を返す。任意の依存（未注入なら職種一致を見ない）。
type JobPreferenceReader interface {
	// SessionJobCategoryID は、セッションで本人が選んだ職種。選んでいなければ 0。
	SessionJobCategoryID(sessionID string) (uint, error)
	// CompanyIDsHiringCategory は、companyIDs のうち、その職種（または親子の職種）の募集がある企業。
	CompanyIDsHiringCategory(companyIDs []uint, jobCategoryID uint) (map[uint]bool, error)
	// WorkLocationsByCompany は公開中募集の勤務地（本社所在地とは別。SOCAIAGENT-850）。
	WorkLocationsByCompany(ctx context.Context, companyIDs []uint) (map[uint][]string, error)
}

// SetJobPreferenceReader は、選んだ職種の希望優先を有効にする。
func (s *MatchingService) SetJobPreferenceReader(r JobPreferenceReader) { s.jobPref = r }

// jobBonusEnabled は、職種希望を PreferenceMatched に載せるか。MATCHING_JOB_BONUS=off で切り戻せる。
// 名前は旧加点スイッチのまま（環境変数の互換）。
func jobBonusEnabled() bool { return os.Getenv("MATCHING_JOB_BONUS") != "off" }

// applyJobBonus は旧加点（互換・単体テスト用）。本番の CalculateMatching では呼ばない。
func applyJobBonus(score float64) float64 {
	if score+JobMatchBonus > 100 {
		return 100
	}
	return score + JobMatchBonus
}
