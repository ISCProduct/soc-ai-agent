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
		want := "FROM `" + table + "`\nWHERE `source_type` = '" + models.ResearchSourceEDINET + "' AND `as_of` IS NOT NULL"
		if !strings.Contains(sql, want) {
			t.Errorf("%s の控えを EDINET 由来の行だけに絞る条件が無い", table)
		}
	}
	if got := strings.Count(sql, "INTERVAL 1 DAY"); got != 4 {
		t.Errorf("1日進めるのは控えの記録と更新の2表分（4か所）だけ: %d", got)
	}
}
