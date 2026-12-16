package migrations

import (
	"strings"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-1000 のレビュー: 20261216100000 の up は、推定で入った子会社の 100% を空に戻す。
// シードの行（有価証券報告書などで裏取りした比率）は、説明の末尾と親子の法人番号の両方で除外する。
// シード一覧に親子を足したのに SQL へ足し忘れると、その比率が空になる。ここではそのずれを見る。
// （実際の MySQL での up→down→up は PR で確かめている。）
func TestClearDefaultSubsidiaryRatio_ExcludesSeedRows(t *testing.T) {
	data, err := migrationFiles.ReadFile("20261216100000_clear_default_subsidiary_ratio.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	// コメントを除いた SQL 本体で確かめる（コメントの中の文字列で通らないように）
	var body []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		body = append(body, line)
	}
	sql := strings.Join(body, "\n")

	if want := "NOT LIKE '%" + models.FactRelationDescSuffix + "'"; !strings.Contains(sql, want) {
		t.Errorf("up にシードの説明の末尾の除外 %q が無い", want)
	}
	pairs := models.SeedCapitalRelationCorporateNumbers()
	if len(pairs) == 0 {
		t.Fatal("シードの資本関係が取れない")
	}
	for _, p := range pairs {
		if want := "('" + p[0] + "', '" + p[1] + "')"; !strings.Contains(sql, want) {
			t.Errorf("up にシードの親子 %s の除外が無い", want)
		}
	}
}
