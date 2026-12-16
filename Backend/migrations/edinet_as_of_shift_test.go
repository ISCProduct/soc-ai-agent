package migrations

import (
	"strings"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-1001: 20261216100200 の up は、JST の0時で作って TZ が UTC の環境で1日前に保存された
// EDINET 由来の基準日（company_documents / company_facts の as_of）を1日進める。
// 対象を EDINET 由来の行（source_type = models.ResearchSourceEDINET）だけに絞っていることを確かめる。
// （実際の MySQL での up→down→up は PR で確かめている。）
func TestShiftEDINETAsOf_OnlyEDINETRows(t *testing.T) {
	data, err := migrationFiles.ReadFile("20261216100200_shift_edinet_as_of.up.sql")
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
	for _, table := range []string{"company_documents", "company_facts"} {
		// EDINET 由来の行で、1日進めると月末になる行（UTC で1日前に入った月末の決算日）だけを控えに入れる。
		// TZ=JST で正しく月末に入っていた行はずらさない。
		want := "FROM `" + table + "`\nWHERE `source_type` = '" + models.ResearchSourceEDINET + "' AND `as_of` IS NOT NULL\n" +
			"  AND DATE_ADD(`as_of`, INTERVAL 1 DAY) = LAST_DAY(`as_of`);"
		if !strings.Contains(sql, want) {
			t.Errorf("%s の控えを、EDINET 由来で1日進めると月末になる行だけに絞る条件が無い", table)
		}
	}
	// 二重に当てても +2 日にならないよう、控えの値の前日のままの行だけを控えの値にする
	for _, alias := range []string{"doc_row", "fact_row"} {
		want := "SET " + alias + ".`as_of` = backup_row.`shifted_as_of`\nWHERE " + alias + ".`as_of` = DATE_SUB(backup_row.`shifted_as_of`, INTERVAL 1 DAY);"
		if !strings.Contains(sql, want) {
			t.Errorf("%s の更新が、控えの値の前日の行だけを控えの値にする形でない", alias)
		}
	}
}
