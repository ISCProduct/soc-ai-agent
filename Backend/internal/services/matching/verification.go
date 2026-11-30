package matching

import (
	"os"
	"strings"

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
