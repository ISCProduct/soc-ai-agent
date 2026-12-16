package migrations

import (
	"strconv"
	"strings"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-1001: 20261216100100 の up は、説明が書き換わって列ではシードと分からなくなった資本関係を、
// シード一覧（models.SeedCapitalRelations）どおりの説明・比率に戻す（API が比率を返せるように）。
// シード一覧と SQL がずれる（足し忘れ・消し忘れ・説明や比率の食い違い）とここで落ちる。
// （実際の MySQL での up→down→up は PR で確かめている。）
func TestRestoreSeedCapitalRelations_MatchesSeedList(t *testing.T) {
	data, err := migrationFiles.ReadFile("20261216100100_restore_seed_capital_relations.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		body = append(body, line)
	}
	sql := strings.Join(body, "\n")

	seeds := models.SeedCapitalRelations()
	if len(seeds) == 0 {
		t.Fatal("シードの資本関係が取れない")
	}
	if got := strings.Count(sql, "INSERT IGNORE INTO `company_relation_seed_restore_backup`"); got != len(seeds) {
		t.Errorf("控えへの INSERT が %d 件、シードは %d 件（足し忘れ・消し忘れ）", got, len(seeds))
	}
	if want := "NOT LIKE '%" + models.FactRelationDescSuffix + "'"; strings.Count(sql, want) != len(seeds)+1 {
		t.Errorf("説明がシードの末尾で終わる行（書き換わっていない行）を除く条件 %q が各 INSERT と UPDATE に無い", want)
	}
	if want := "  AND relation_row.`deleted_at` IS NULL"; strings.Count(sql, want) != len(seeds)+1 {
		t.Errorf("論理削除された行を除く条件が各 INSERT と UPDATE に無い")
	}
	// 出典つき・確認済み・CSV 取込の行は書き換えない。20261216100000 と同じ「推定」の条件を各 INSERT と UPDATE に置く。
	if got := strings.Count(sql, strings.TrimSuffix(seedRestoreEstimatedCond, "\n")); got != len(seeds)+1 {
		t.Errorf("推定の行に絞る条件が %d か所、want %d（各 INSERT と UPDATE）", got, len(seeds)+1)
	}

	down, err := migrationFiles.ReadFile("20261216100100_restore_seed_capital_relations.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	// down は up の後に書き換わっていない行（シードの値のまま）だけを戻す
	if !strings.Contains(string(down), "WHERE relation_row.`description` = backup_row.`seed_description`\n  AND relation_row.`ratio` <=> backup_row.`seed_ratio`;") {
		t.Error("down が、up の後に書き換わった行まで戻す")
	}
	for _, s := range seeds {
		want := "SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '" + s.Description + "', " +
			strconv.FormatFloat(s.Ratio, 'f', -1, 64) + "\n" +
			"FROM `company_relations` AS relation_row\n" +
			"JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`\n" +
			"JOIN `companies` AS child ON child.`id` = relation_row.`child_id`\n" +
			"WHERE parent.`corporate_number` = '" + s.ParentCorporateNumber + "' AND child.`corporate_number` = '" + s.ChildCorporateNumber + "'\n" +
			"  AND relation_row.`relation_type` = '" + s.RelationType + "'"
		if !strings.Contains(sql, want) {
			t.Errorf("up にシード %s→%s（%s）の戻し方が無い、または説明・比率が違う", s.ParentCorporateNumber, s.ChildCorporateNumber, s.RelationType)
		}
	}
}

// seedRestoreEstimatedCond は 20261216100000 が「推定」とみなす出典の列の条件（models.CompanyRelation.SourceRank の 0 と同じ）。
const seedRestoreEstimatedCond = "  AND relation_row.`source_type` = 'legacy'\n" +
	"  AND relation_row.`verification_status` = 'legacy'\n" +
	"  AND relation_row.`source_url` = ''\n" +
	"  AND relation_row.`source_title` = ''\n" +
	"  AND relation_row.`source_locator` = ''\n" +
	"  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')\n" +
	"  AND relation_row.`source_as_of` IS NULL\n" +
	"  AND relation_row.`source_fetched_at` IS NULL\n" +
	"  AND relation_row.`data_import_id` = ''\n"
