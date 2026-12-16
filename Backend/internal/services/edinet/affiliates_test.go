package edinet

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// affiliatesHTML はインライン XBRL（XHTML）の「関係会社の状況」を模した合成データ。社名・所在地はすべて架空。
const affiliatesHTML = `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:ix="http://www.xbrl.org/2013/inlineXBRL">
<body>
<ix:nonNumeric name="jpcrp_cor:VotingRightsTextBlock" contextRef="FilingDateInstant" escape="true">
<table><tr><td>名称</td><td>議決権の数</td></tr><tr><td>架空おとり株式会社</td><td>100</td></tr></table>
</ix:nonNumeric>
<ix:nonNumeric name="jpcrp_cor:OverviewOfAffiliatedEntitiesTextBlock" contextRef="FilingDateInstant" escape="true">
<h3>４【関係会社の状況】</h3>
<table>
<tr><td><p>名称</p></td><td><p>住所</p></td><td><p>資本金又は出資金<br/>（百万円）</p></td><td><p>主要な事業の内容</p></td><td><p>議決権の所有<br/>（又は被所有）<br/>割合（％）</p></td><td><p>関係内容</p></td></tr>
<tr><td colspan="6"><p>（親会社）</p></td></tr>
<tr><td><p>架空持株会社株式会社</p></td><td><p>東京都千代田区</p></td><td><p>1,000</p></td><td><p>持株会社</p></td><td><p>被所有</p><p>52.3</p></td><td><p>役員の兼任</p></td></tr>
<tr><td colspan="6"><p>（連結子会社）</p></td></tr>
<tr><td><p>株式会社テストアルファ（注）２</p></td><td><p>東京都港区</p></td><td><p>100</p></td><td><p>ソフトウェア開発</p></td><td><p>１００．０</p></td><td><p>役員の兼任</p></td></tr>
<tr><td><p>株式会社テストベータ</p></td><td><p>大阪府大阪市北区</p></td><td><p>50</p></td><td><p>受託開発</p></td><td><p>60.0</p><p>(10.0)</p></td><td>&#160;</td></tr>
<tr><td><p>株式会社名古屋テスト</p></td><td><p>愛知県名古屋市中区</p></td><td><p>10</p></td><td><p>運輸</p></td><td><p>80.0</p></td><td></td></tr>
<tr><td><p>株式会社名古屋ゼロ</p></td><td><p>愛知県名古屋市中区</p></td><td><p>10</p></td><td><p>運輸</p></td><td><p>－</p></td><td></td></tr>
<tr><td><p>名称未来株式会社</p></td><td><p>東京都港区</p></td><td><p>10</p></td><td><p>開発</p></td><td><p>70.0</p></td><td></td></tr>
<tr><td><p>ＴＥＳＴ　ＧＡＭＭＡ　ＩＮＣ.</p></td><td><p>米国カリフォルニア州</p></td><td><p>千米ドル 10</p></td><td><p>販売</p></td><td><p>100.0</p><p>(100.0)</p></td><td></td></tr>
<tr><td colspan="6"><p>（持分法適用関連会社）</p></td></tr>
<tr><td><p>株式会社テストデルタ</p></td><td><p>福岡県福岡市</p></td><td><p>30</p></td><td><p>保守</p></td><td><p>20.0</p><p>[5.0]</p></td><td></td></tr>
<tr><td><p>株式会社テストイプシロン</p></td><td><p>東京都渋谷区</p></td><td><p>10</p></td><td><p>研究</p></td><td><p>－</p></td><td></td></tr>
<tr><td><p>その他　３社</p></td><td></td><td></td><td></td><td></td><td></td></tr>
<tr><td colspan="6"><p>（その他の関係会社）</p></td></tr>
<tr><td><p>架空商事株式会社</p></td><td><p>東京都中央区</p></td><td><p>500</p></td><td><p>商社</p></td><td><p>(被所有)</p><p>25.0</p><p>[1.0]</p></td><td></td></tr>
<tr><td><p>株式会社テスト二値</p></td><td><p>東京都中央区</p></td><td><p>5</p></td><td><p>不明</p></td><td><p>40.0　10.0</p></td><td></td></tr>
<tr><td colspan="6"><p>（その他）</p></td></tr>
<tr><td><p>株式会社テストラムダ</p></td><td><p>東京都港区</p></td><td><p>5</p></td><td><p>不明</p></td><td><p>40.0</p></td><td></td></tr>
</table>
<p>（注）２　特定子会社に該当しております。</p>
<table>
<tr><td><p>（持分法適用関連会社）</p><p>株式会社テストイータ</p></td><td><p>愛知県名古屋市</p></td><td><p>20</p></td><td><p>物流</p></td><td><p>33.4</p></td><td></td></tr>
<tr><td><p>列のずれた株式会社</p></td><td><p>33.4</p></td></tr>
</table>
<p>主要な損益情報等</p>
<table>
<tr><td><p>名称</p></td><td><p>売上高</p></td><td><p>経常利益</p></td><td><p>当期純利益</p></td><td><p>純資産額</p></td><td><p>総資産額</p></td></tr>
<tr><td colspan="6"><p>（連結子会社）</p></td></tr>
<tr><td><p>株式会社テストアルファ</p></td><td><p>1,000</p></td><td><p>100</p></td><td><p>50</p></td><td><p>80</p></td><td><p>900</p></td></tr>
</table>
</ix:nonNumeric>
</body>
</html>`

func xbrlZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(files[name]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseAffiliatesZip(t *testing.T) {
	z := xbrlZip(t, map[string]string{
		"XBRL/PublicDoc/0000000_header_jpcrp030000-asr-001_E99999-000_2025-03-31_01_2025-06-25_ixbrl.htm": `<html xmlns="http://www.w3.org/1999/xhtml"><body>表紙</body></html>`,
		"XBRL/PublicDoc/0101010_honbun_jpcrp030000-asr-001_E99999-000_2025-03-31_01_2025-06-25_ixbrl.htm": affiliatesHTML,
		"XBRL/AuditDoc/jpaud-aar-cn-001_E99999-000_2025-03-31_01_2025-06-25_ixbrl.htm":                    `<html/>`,
		"XBRL/PublicDoc/jpcrp030000-asr-001_E99999-000_2025-03-31_01_2025-06-25.xbrl":                     `<xbrl/>`,
	})
	got, dropped, err := ParseAffiliatesZip(z)
	if err != nil {
		t.Fatal(err)
	}
	// 捨てた行: 比率が「－」（2行。うち1行は「会社名」を含むが見出しではない）・比率なし（その他3社）・数字が2つ・区分を読み損ねた後の行・列のずれた行・後続の表の行
	if dropped != 7 {
		t.Errorf("捨てた行数 = %d, want 7", dropped)
	}

	want := []struct {
		name, address, category string
		ratio                   float64
		owned                   bool
	}{
		{"架空持株会社株式会社", "東京都千代田区", "親会社", 52.3, true},
		{"株式会社テストアルファ", "東京都港区", "連結子会社", 100, false},   // 注記の記号を落とし、全角数字も読む
		{"株式会社テストベータ", "大阪府大阪市北区", "連結子会社", 60, false},  // (10.0) は間接所有の内数
		{"株式会社名古屋テスト", "愛知県名古屋市中区", "連結子会社", 80, false}, // 「会社名」を含むが見出しではない
		{"名称未来株式会社", "東京都港区", "連結子会社", 70, false},       // 見出し語で始まるが、比率が読めるので見出しではない
		{"TEST GAMMA INC.", "米国カリフォルニア州", "連結子会社", 100, false},
		{"株式会社テストデルタ", "福岡県福岡市", "持分法適用関連会社", 20, false}, // [5.0] は緊密者等で外数
		{"架空商事株式会社", "東京都中央区", "その他の関係会社", 25, true},
		{"株式会社テストイータ", "愛知県名古屋市", "持分法適用関連会社", 33.4, false}, // 見出しの無い続きの表・社名欄の区分
	}
	if len(got) != len(want) {
		for _, a := range got {
			t.Logf("got: %+v", a)
		}
		t.Fatalf("行数 = %d, want %d（比率の無い行・数字が2つある行・区分を読み損ねた後の行・列のずれた行・別の表・後続の損益の表は除く）", len(got), len(want))
	}
	for i, w := range want {
		a := got[i]
		if a.Name != w.name || a.Address != w.address || a.Category != w.category || a.Ratio != w.ratio || a.Owned != w.owned {
			t.Errorf("[%d] = {%q %q %q %v %v}, want %+v", i, a.Name, a.Address, a.Category, a.Ratio, a.Owned, w)
		}
	}
	if !strings.Contains(got[2].Excerpt, "株式会社テストベータ") || !strings.Contains(got[2].Excerpt, "60.0 (10.0)") {
		t.Errorf("抜き出しに該当行の社名と比率の原文を残す: %q", got[2].Excerpt)
	}
}

func TestParseAffiliatesZip_NoSection(t *testing.T) {
	z := xbrlZip(t, map[string]string{
		"XBRL/PublicDoc/0101010_honbun_ixbrl.htm": `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>関係会社はありません</p></body></html>`,
	})
	got, _, err := ParseAffiliatesZip(z)
	if err != nil || len(got) != 0 {
		t.Errorf("「関係会社の状況」が無ければ空で返す: %v %v", got, err)
	}
}

func TestParseAffiliatesZip_NotInlineXBRL(t *testing.T) {
	for name, z := range map[string][]byte{
		"ZIPでない":    []byte("not a zip"),
		"本文のhtmが無い": xbrlZip(t, map[string]string{"PublicDoc/0101010_honbun.htm": "<html/>"}),
	} {
		if _, _, err := ParseAffiliatesZip(z); err == nil {
			t.Errorf("%s: エラーにする", name)
		}
	}
}

func TestParseVotingRatio(t *testing.T) {
	for _, c := range []struct {
		in    string
		ratio float64
		owned bool
		ok    bool
	}{
		{"100.0", 100, false, true},
		{"100", 100, false, true},
		{"60.0\n(10.0)", 60, false, true},
		{"51.0\n(51.0)", 51, false, true},
		{"20.0\n[5.0]", 20, false, true},
		{"被所有\n52.3", 52.3, true, true},
		{"(被所有)\n25.0\n[1.0]", 25, true, true},
		{"100.0\n(注)3", 100, false, true},
		{"－", 0, false, false},
		{"", 0, false, false},
		{"(100.0)", 0, false, false}, // 内数だけで合計が無い
		{"[5.0]", 0, false, false},
		{"40.0 10.0", 0, false, false}, // どちらが比率か決められない
		{"120.0", 0, false, false},
		{"0.0", 0, false, false},
	} {
		r, owned, ok := parseVotingRatio(c.in)
		if r != c.ratio || owned != c.owned || ok != c.ok {
			t.Errorf("parseVotingRatio(%q) = %v %v %v, want %v %v %v", c.in, r, owned, ok, c.ratio, c.owned, c.ok)
		}
	}
}

// 1ファイルが壊れていても、次のファイルを読む（レビュー指摘）。
func TestParseAffiliatesZip_SkipsBrokenFile(t *testing.T) {
	z := xbrlZip(t, map[string]string{
		"XBRL/PublicDoc/0000000_header_ixbrl.htm": `<html><body><p`, // タグの途中で切れている
		"XBRL/PublicDoc/0101010_honbun_ixbrl.htm": affiliatesHTML,
	})
	got, _, err := ParseAffiliatesZip(z)
	if err != nil || len(got) == 0 {
		t.Errorf("壊れたファイルを飛ばして表を読む: n=%d err=%v", len(got), err)
	}
	z = xbrlZip(t, map[string]string{"XBRL/PublicDoc/0000000_header_ixbrl.htm": `<html><body><p`})
	if _, _, err := ParseAffiliatesZip(z); err == nil {
		t.Error("読めたファイルが無ければエラーにする")
	}
}

// ZIP のエントリ数・読む合計の大きさに上限を設ける（レビュー指摘）。
func TestParseAffiliatesZip_Limits(t *testing.T) {
	files := map[string]string{"XBRL/PublicDoc/0101010_honbun_ixbrl.htm": affiliatesHTML}
	for i := range maxAffiliateZipEntries {
		files[fmt.Sprintf("XBRL/PublicDoc/images/%05d.png", i)] = "x"
	}
	if _, _, err := ParseAffiliatesZip(xbrlZip(t, files)); err == nil {
		t.Error("エントリ数が上限を超えたらエラーにする")
	}

	old := maxAffiliateReadBytes
	t.Cleanup(func() { maxAffiliateReadBytes = old })
	maxAffiliateReadBytes = int64(len(affiliatesHTML)) + 100
	z := xbrlZip(t, map[string]string{
		"XBRL/PublicDoc/0000000_header_ixbrl.htm": `<html xmlns="http://www.w3.org/1999/xhtml"><body>` + strings.Repeat("表紙", 100) + `</body></html>`,
		"XBRL/PublicDoc/0101010_honbun_ixbrl.htm": affiliatesHTML,
	})
	if _, _, err := ParseAffiliatesZip(z); !errors.Is(err, errAffiliateTooLarge) {
		t.Errorf("読む合計が上限を超えたら、途中までの表を返さずエラーにする: %v", err)
	}
}
