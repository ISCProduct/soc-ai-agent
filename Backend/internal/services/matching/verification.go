package matching

import (
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"Backend/internal/models"
)

// 未検証（AI 推定のみ）の企業プロファイルをマッチングの根拠から外す（SOCAIAGENT-829）。
//
// 目的は公平性と正確性。web 検索や LLM 抽出だけで作った文化・勤務スタイル由来の重視度を、
// 学生と企業の相性の根拠にしない。企業詳細などの表示は変えない（推定として表示は残す）。
// 外すのはマッチング計算だけ。
//
// 【課金企業を優遇しない（受け入れ条件）】
// マッチングの入力は「学生のスコア」と「企業の重視度プロファイル」だけで、
// 課金・契約・プランの状態は一切使わない。ここ（検証判定）でも使わない。
// 課金状態に当たる項目を Company / CompanyWeightProfile に足すときは、
// verification_test.go の TestMatching_BillingStateNeverAffectsScore が落ちるので、
// 優遇に使っていないことを確認してから許可リストを更新すること。

// excludeUnverifiedEnabled は、未検証の企業をマッチングから外すか。既定は ON。
// MATCHING_EXCLUDE_UNVERIFIED=off で従来どおり（切り戻し用）。
func excludeUnverifiedEnabled() bool { return os.Getenv("MATCHING_EXCLUDE_UNVERIFIED") != "off" }

// aiEstimatedSources は、取得元が AI 推定（web 検索・スクレイピング+LLM 抽出）であることを示す source_type。
// 公的ソース（gbizinfo / official / public_registry）・企業本人の入力・運営の手入力（manual）は含まない。
var aiEstimatedSources = map[string]bool{
	"web_search":     true,
	"llm_web_search": true,
	"llm_extract":    true,
	"scrape":         true,
	"scraping":       true,
}

// isVerifiedForMatching は、この企業のプロファイルをマッチングの根拠にしてよいか。
//
// 定義: 取得元が AI 推定のみ（"gbizinfo+web_search" のような複合も、AI 側を含むなら AI 推定）のものは未検証。
// 取得元が空・公的・manual は検証済みとして扱う（旧データを一括で外さない）。
//
// 制約: provenance は現状、企業単位（companies.source_type）でフィールド別ではない。
// フィールド別の取得元（field_sources）が入ったら、この関数の中だけを差し替える。
// companies.is_verified は公開時に運営が必ず true にする項目で、フィールドの確認を意味しないので使わない。
func isVerifiedForMatching(c *models.Company) bool {
	if c == nil {
		return false
	}
	for tok := range strings.SplitSeq(strings.ToLower(c.SourceType), "+") {
		if aiEstimatedSources[strings.TrimSpace(tok)] {
			return false
		}
	}
	return true
}

// minCandidatesAfterExclusion は、除外後に推薦候補（検証済み かつ プロファイルあり）がこの数を下回るなら、
// 除外を適用しない（従来どおり全社を対象にする）ための下限。AI 取得の企業が大半の環境で、
// 除外によって全学生の推薦が空・極端に少なくなるのを防ぐ安全弁。
// 候補は企業単位の判定で学生によらないため、判定は全学生に共通。テストで差し替えるため var。
var minCandidatesAfterExclusion = 10

// ExclusionPlan は、公開企業に対する未検証除外の見積もり。件数だけを持ち、企業名は持たない。
type ExclusionPlan struct {
	Enabled               bool           // MATCHING_EXCLUDE_UNVERIFIED が off でない
	Applied               bool           // 実際に除外する（有効 かつ 除外後の候補が下限以上）
	Total                 int            // 公開企業の総数
	WithProfile           int            // うちプロファイルあり
	Unverified            int            // 未検証（AI 推定のみ）の企業数
	UnverifiedWithProfile int            // うちプロファイルあり（= 推薦から外れる数）
	CandidatesAfter       int            // 除外した場合に残る推薦候補数（プロファイルあり かつ 検証済み）
	BySource              map[string]int // 未検証企業の source_type 別内訳
	ExcludedIDs           map[uint]bool  // 除外対象の企業 ID（Applied のときだけ中身がある）
}

// PlanExclusion は除外の見積もりと、適用するかの判断（安全弁）を返す。副作用なし。
// enabled が false のときは何も除外しない（件数の見積もりだけは出す）。
func PlanExclusion(companies []models.Company, profiles map[uint]*models.CompanyWeightProfile, enabled bool) ExclusionPlan {
	plan := ExclusionPlan{Enabled: enabled, Total: len(companies), BySource: map[string]int{}}
	ids := map[uint]bool{}
	for i := range companies {
		c := &companies[i]
		hasProfile := profiles[c.ID] != nil
		verified := isVerifiedForMatching(c)
		if hasProfile {
			plan.WithProfile++
		}
		if verified {
			if hasProfile {
				plan.CandidatesAfter++
			}
			continue
		}
		plan.Unverified++
		plan.BySource[strings.ToLower(strings.TrimSpace(c.SourceType))]++
		ids[c.ID] = true
		if hasProfile {
			plan.UnverifiedWithProfile++
		}
	}
	if enabled && plan.CandidatesAfter >= minCandidatesAfterExclusion {
		plan.Applied = true
		plan.ExcludedIDs = ids
	}
	return plan
}

var lastExclusionLog atomic.Int64

// logExclusionPlan は除外の概況を1行で出す。計算のたびではなく 1 時間に 1 回まで。
// 有効なのに安全弁で適用されない場合は警告として出す。
func logExclusionPlan(p ExclusionPlan) {
	if !p.Enabled || p.UnverifiedWithProfile == 0 {
		return
	}
	now := time.Now().Unix()
	if last := lastExclusionLog.Load(); now-last < 3600 || !lastExclusionLog.CompareAndSwap(last, now) {
		return
	}
	if !p.Applied {
		log.Printf("[CalculateMatching] WARN 未検証の除外を適用しません: 除外後の候補 %d 件が下限 %d 件未満（公開 %d / プロファイルあり %d / 未検証 %d）\n",
			p.CandidatesAfter, minCandidatesAfterExclusion, p.Total, p.WithProfile, p.Unverified)
		return
	}
	log.Printf("[CalculateMatching] 未検証の除外: 公開 %d / プロファイルあり %d / 除外 %d（うちプロファイルあり %d）/ 残る候補 %d\n",
		p.Total, p.WithProfile, p.Unverified, p.UnverifiedWithProfile, p.CandidatesAfter)
}
