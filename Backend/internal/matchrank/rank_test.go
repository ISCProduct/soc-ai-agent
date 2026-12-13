package matchrank

import (
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestTieKeyMatchesZlibCRC32(t *testing.T) {
	// Python zlib.crc32 と一致する固定値。MySQL の CRC32 も同じ多項式。
	tests := []struct {
		user, company uint
		want          uint32
	}{
		{1, 2, 932632908},
		{1, 4, 3740630137},
		{7, 2, 857449982},
		{7, 4, 3665297611},
	}
	for _, tt := range tests {
		got := TieKey(tt.user, tt.company)
		if got != tt.want {
			t.Errorf("TieKey(%d,%d)=%d want %d", tt.user, tt.company, got, tt.want)
		}
		raw := crc32.ChecksumIEEE([]byte(strconv.FormatUint(uint64(tt.user), 10) + ":" + strconv.FormatUint(uint64(tt.company), 10)))
		if got != raw {
			t.Errorf("TieKey が IEEE CRC32 と違う: %d vs %d", got, raw)
		}
	}
}

func TestOrderSQLUsesNeutralTieBreak(t *testing.T) {
	sql := OrderSQL
	for _, want := range []string{
		"match_score DESC",
		"match_tie_key ASC",
		"company_id ASC",
		"id ASC",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("並びSQLに %q が無い: %s", want, sql)
		}
	}
	if strings.Contains(sql, "CRC32") {
		t.Fatalf("ORDER BY に CRC32 を書くと索引順にならない: %s", sql)
	}
	lower := strings.ToLower(sql)
	for _, banned := range []string{"plan", "paid", "priority", "advert", "billing", "boost"} {
		if strings.Contains(lower, banned) {
			t.Errorf("副キーに %q が入っている: %s", banned, sql)
		}
	}
}

func TestTieKeyColumnUsesTheSameCRC32(t *testing.T) {
	matches, err := filepath.Glob("../../migrations/*_user_company_match_tie_key.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("生成列のマイグレーションが %d 件: %v", len(matches), matches)
	}
	body, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	sql := string(body)
	for _, want := range []string{
		"CRC32(CONCAT(user_id, ':', company_id))",
		"idx_ucm_user_session_rank",
		"match_tie_key",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("マイグレーションに %q が無い", want)
		}
	}
	lower := strings.ToLower(sql)
	for _, banned := range []string{"plan", "paid", "priority", "advert", "billing", "boost"} {
		if strings.Contains(lower, banned) {
			t.Errorf("副キーに %q が入っている", banned)
		}
	}
}

func TestLessIsTotalAndIgnoresInput(t *testing.T) {
	// 同点なら CRC の小さい企業 2 が、入力順に関係なく企業 4 より前。
	if !Less(50, 1, 2, 9, 50, 1, 4, 1) {
		t.Fatal("企業2が企業4より前になっていない")
	}
	if Less(50, 1, 4, 1, 50, 1, 2, 9) {
		t.Fatal("企業4が企業2より前になっている")
	}
	if !Less(80, 1, 4, 1, 50, 1, 2, 9) {
		t.Fatal("高スコアが負けている")
	}
	if !Less(50, 1, 3, 1, 50, 1, 3, 2) {
		t.Fatal("同じ企業の行で id の小さい方が前になっていない")
	}
}

// 希望への適合の段（SOCAIAGENT-850）が志向の近さより先。段が同じなら従来の並び。
// 索引も同じ順に先頭から並べる（並びの先頭が索引に無いと filesort に戻る）。
func TestOrderSQLPutsPreferenceTierFirst(t *testing.T) {
	if !strings.HasPrefix(OrderSQL, "preference_tier DESC, match_score DESC") {
		t.Fatalf("並びの先頭が希望の段でない: %s", OrderSQL)
	}
	matches, err := filepath.Glob("../../migrations/*_add_preference_rank_index_to_user_company_matches.up.sql")
	if err != nil || len(matches) != 1 {
		t.Fatalf("希望の段の索引のマイグレーションが %d 件: %v %v", len(matches), matches, err)
	}
	body, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	sql := string(body)
	if !strings.Contains(sql, "user_id, session_id, preference_tier DESC, match_score DESC, match_tie_key, company_id, id") {
		t.Fatalf("索引が並びと同じ順でない")
	}
	// 切り戻し（LegacyOrderSQL）と推薦一覧以外の読み出しが使う旧索引は残す
	if strings.Contains(sql, "DROP INDEX idx_ucm_user_session_rank") {
		t.Fatalf("旧索引を消している")
	}
	colFiles, _ := filepath.Glob("../../migrations/*_add_preference_tier_to_user_company_matches.up.sql")
	if len(colFiles) != 1 {
		t.Fatalf("列のマイグレーションが %d 件", len(colFiles))
	}
	cols, err := os.ReadFile(colFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	if body := stripSQLComments(string(cols)); strings.Contains(body, " AFTER ") || strings.Contains(body, "INDEX") {
		t.Fatalf("列の追加は INSTANT にする（AFTER・索引を同じ文に入れない）")
	}
}

// MATCHING_PREFERENCE_TIER=off で、保存済みの段があっても従来の並びに戻る（切り戻し）。
func TestOrderFollowsPreferenceSwitch(t *testing.T) {
	t.Setenv("MATCHING_PREFERENCE_TIER", "")
	if Order() != OrderSQL {
		t.Fatalf("既定は段つき: %s", Order())
	}
	t.Setenv("MATCHING_PREFERENCE_TIER", "off")
	if Order() != "match_score DESC, match_tie_key ASC, company_id ASC, id ASC" {
		t.Fatalf("off は従来の並び: %s", Order())
	}
}

func stripSQLComments(sql string) string {
	var out []string
	for _, line := range strings.Split(sql, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
