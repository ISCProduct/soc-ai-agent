package edinet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/width"
)

// 「関係会社の状況」の表から、関係会社ごとの議決権の所有（被所有）割合を取り出す（SOCAIAGENT-1001）。
//
// CSV（type=5）のテキストブロックではなく、書類取得 API の type=1（インライン XBRL の XHTML）から読む。
// 比率は表の列で決まるので、セルの区切りが確実に残る XHTML の <table> を使う。

// Affiliate は「関係会社の状況」の表の1行。
type Affiliate struct {
	Name     string  // 相手の会社名（幅をそろえ、注記の記号を除いたもの）
	Address  string  // 住所欄
	Category string  // 表の区分（連結子会社・持分法適用関連会社・親会社・その他の関係会社 など）
	Ratio    float64 // 議決権の所有（被所有）割合の合計（％）。( ) の間接所有は内数なので足さない。[ ] の緊密者等は外数なので含めない
	Owned    bool    // 被所有（相手がこの会社の議決権を持つ）なら true
	Excerpt  string  // 該当行の抜き出し（区分とセルを「 | 」でつないだもの）
}

const affiliatesElement = "OverviewOfAffiliatedEntitiesTextBlock"

// ZIP を読む上限。エントリ数と、本文の htm を読む合計バイト数（1ファイルは 20MB まで）。
var (
	maxAffiliateZipEntries       = 5000
	maxAffiliateReadBytes  int64 = 100 * 1024 * 1024
)

const maxAffiliateFileBytes = 20 * 1024 * 1024

// errAffiliateTooLarge は読む上限を超えたこと。途中で切れたファイルの表を一部だけ使わないためのエラー。
var errAffiliateTooLarge = errors.New("edinet: 本文が読む上限を超えています")

// ParseAffiliatesZip は書類取得 API（type=1）の ZIP から「関係会社の状況」の表を読み、関係会社の行と、
// 見出しの後で捨てた行の数（比率が決まらない・列がずれた・区分が分からないなど）を返す。
// 表が無い書類は空で返す。読めないファイルは飛ばして次を読むが、表が見つからず読めないファイルがあればエラーにする。
// インライン XBRL の本文が無い ZIP・上限を超える ZIP もエラーにする。
func ParseAffiliatesZip(zipBytes []byte) ([]Affiliate, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, 0, fmt.Errorf("edinet: ZIP を開けません: %w", err)
	}
	if len(zr.File) > maxAffiliateZipEntries {
		return nil, 0, fmt.Errorf("edinet: ZIP のエントリが %d 件を超えています", maxAffiliateZipEntries)
	}
	var (
		found   bool
		readErr error
		budget  = maxAffiliateReadBytes
	)
	for _, zf := range zr.File {
		if !strings.HasPrefix(zf.Name, "XBRL/PublicDoc/") || !strings.HasSuffix(zf.Name, "_ixbrl.htm") {
			continue
		}
		found = true
		rows, ok, n, err := readAffiliateFile(zf, max(min(budget, maxAffiliateFileBytes), 0))
		budget -= n
		if err != nil {
			readErr = fmt.Errorf("edinet: %s を読めません: %w", zf.Name, err)
			continue
		}
		if ok {
			affiliates, dropped := parseAffiliateRows(rows)
			return affiliates, dropped, nil
		}
	}
	if !found {
		return nil, 0, errors.New("edinet: ZIP にインライン XBRL の本文がありません")
	}
	return nil, 0, readErr
}

// readAffiliateFile は ZIP の1ファイルから表の行を読み、読んだバイト数も返す。
// limit を超えて読もうとしたら errAffiliateTooLarge（途中で切れた表を使わない）。
func readAffiliateFile(zf *zip.File, limit int64) ([][]string, bool, int64, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, false, 0, err
	}
	defer rc.Close()
	cr := &countingReader{r: io.LimitReader(rc, limit+1)}
	rows, ok, err := affiliateTableRows(cr)
	if cr.n > limit {
		return nil, false, cr.n, errAffiliateTooLarge
	}
	return rows, ok, cr.n, err
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// affiliateTableRows は「関係会社の状況」のテキストブロック内の表の行を、セルの文字列の並びで返す。
// colspan のセルは先頭に文字を置き、残りを空のセルで埋める（列の位置をそろえるため）。
// ponytail: rowspan と ix:continuation（ページをまたいで分割されたテキストブロック）は追わない。列数の合わない行は捨てる。
func affiliateTableRows(r io.Reader) ([][]string, bool, error) {
	d := xml.NewDecoder(r)
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity

	var (
		rows           [][]string
		row            []string
		cell           strings.Builder
		inCell, inRow  bool
		colspan, depth int
		found          bool
	)
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return rows, found, nil
		}
		if err != nil {
			return nil, false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if t.Name.Local == "nonNumeric" && strings.HasSuffix(attr(t, "name"), ":"+affiliatesElement) {
					depth, found = 1, true
				}
				continue
			}
			depth++
			switch t.Name.Local {
			case "tr":
				inRow, row = true, nil
			case "td", "th":
				inCell, colspan = true, 1
				cell.Reset()
				if n, err := strconv.Atoi(attr(t, "colspan")); err == nil && n > 1 && n <= 50 {
					colspan = n
				}
			case "p", "br", "div":
				if inCell {
					cell.WriteByte('\n')
				}
			}
		case xml.EndElement:
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 {
				// テキストブロックの終わり。同じ書類に2つ目は無いので打ち切る。
				return rows, true, nil
			}
			switch t.Name.Local {
			case "td", "th":
				if inCell && inRow {
					row = append(row, cleanCell(cell.String()))
					for range colspan - 1 {
						row = append(row, "")
					}
				}
				inCell = false
			case "tr":
				if inRow {
					rows = append(rows, row)
				}
				inRow = false
			}
		case xml.CharData:
			if inCell {
				cell.Write(t)
			}
		}
	}
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// cleanCell は全角英数字・記号を半角にそろえ、行ごとの前後の空白と空行を落とす。
func cleanCell(s string) string {
	s = width.Fold.String(strings.ReplaceAll(s, " ", " "))
	var lines []string
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

type affiliateColumns struct {
	width, name, address, ratio int
}

// parseAffiliateRows は表の行から関係会社の行を取り出し、見出しの後で捨てた行の数も返す。
// 見出し（「名称」と「議決権」を含む行）で列を決め、区分の行（（連結子会社）など）で以降の行の区分を決める。
// 見出しらしいのに議決権の列が無い行（後続の「主要な損益情報等」の表など）では列を捨て、続く行を読まない。
// 区分と読めない括弧書きの行では区分を空にし、前の区分を引きずらない。
// 比率を1つに決められない行・列数の合わない行は捨てる。
func parseAffiliateRows(rows [][]string) ([]Affiliate, int) {
	var (
		cols       *affiliateColumns
		seenHeader bool
		category   string
		dropped    int
		out        []Affiliate
	)
	for _, row := range rows {
		if c, ok := headerColumns(row); ok {
			cols, seenHeader, category = &c, true, ""
			continue
		}
		if headerLike(row, cols) {
			cols, category = nil, ""
			continue
		}
		if c, single := categoryRow(row); single {
			if c != "" {
				category = c
				continue
			}
			if bracketedShort(row) {
				// 区分と読めない括弧書き（（その他）など）。前の区分を引きずらない。
				category = ""
				continue
			}
		}
		if !seenHeader {
			continue
		}
		a, ok := affiliateFromRow(cols, row, &category)
		if !ok {
			dropped++
			continue
		}
		out = append(out, a)
	}
	return out, dropped
}

// affiliateFromRow はデータの行を1件にする。区分が社名欄の先頭の行に書かれている形（「（連結子会社）\n株式会社…」）なら category を更新する。
func affiliateFromRow(cols *affiliateColumns, row []string, category *string) (Affiliate, bool) {
	if cols == nil || len(row) != cols.width {
		return Affiliate{}, false
	}
	nameLines := strings.Split(row[cols.name], "\n")
	for len(nameLines) > 1 {
		c, ok := categoryText(nameLines[0])
		if !ok {
			break
		}
		*category, nameLines = c, nameLines[1:]
	}
	name := cleanName(strings.Join(nameLines, " "))
	ratio, owned, ok := parseVotingRatio(row[cols.ratio])
	if name == "" || *category == "" || !ok {
		return Affiliate{}, false
	}
	addr := ""
	if cols.address >= 0 {
		addr = strings.ReplaceAll(row[cols.address], "\n", "")
	}
	return Affiliate{
		Name:     name,
		Address:  addr,
		Category: *category,
		Ratio:    ratio,
		Owned:    owned,
		Excerpt:  excerpt(*category, row),
	}, true
}

// headerWords は見出しの行に出る言葉。議決権の列が無ければ、関係会社の表ではない見出しとみなす。
var headerWords = []string{"名称", "会社名", "売上高", "経常利益", "当期純利益", "純資産", "総資産", "主要な損益情報"}

// headerCell はセル（空白を除く）が見出し語のどれかで始まるかを返す。部分一致にすると
// 「株式会社名古屋…」が「会社名」を含むため見出しと読み違える。
func headerCell(cell string, words ...string) bool {
	t := strings.Join(strings.Fields(cell), "")
	for _, w := range words {
		if strings.HasPrefix(t, w) {
			return true
		}
	}
	return false
}

// headerLike は、見出し語で始まるセルがあり、かつ今の列で議決権の欄が比率として読めない行かを返す。
func headerLike(row []string, cols *affiliateColumns) bool {
	if cols != nil && len(row) == cols.width {
		if _, _, ok := parseVotingRatio(row[cols.ratio]); ok {
			return false
		}
	}
	for _, cell := range row {
		if headerCell(cell, headerWords...) {
			return true
		}
	}
	return false
}

// bracketedShort は、空でないセルが1つだけで、短い括弧書きの行かを返す。
func bracketedShort(row []string) bool {
	for _, cell := range row {
		if cell == "" {
			continue
		}
		t := strings.Join(strings.Fields(cell), "")
		return strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") && len([]rune(t)) <= 30
	}
	return false
}

func headerColumns(row []string) (affiliateColumns, bool) {
	c := affiliateColumns{width: len(row), name: -1, address: -1, ratio: -1}
	for i, cell := range row {
		switch {
		case strings.Contains(cell, "議決権"):
			c.ratio = i
		case headerCell(cell, "名称", "会社名"):
			c.name = i
		case headerCell(cell, "住所", "所在地"):
			c.address = i
		}
	}
	return c, c.name >= 0 && c.ratio >= 0
}

// categoryRow は、空でないセルが1つだけの行か（single）と、それが区分の言葉ならその区分名を返す。
func categoryRow(row []string) (category string, single bool) {
	text := ""
	for _, cell := range row {
		if cell == "" {
			continue
		}
		if text != "" {
			return "", false
		}
		text = cell
	}
	if text == "" {
		return "", false
	}
	c, _ := categoryText(text)
	return c, true
}

var categoryWords = []string{"子会社", "関連会社", "親会社", "関係会社"}

// categoryText は「（連結子会社）」のような区分の文字列から区分名を返す。
func categoryText(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), "")
	s = strings.TrimSuffix(strings.TrimPrefix(s, "("), ")")
	if s == "" || len([]rune(s)) > 20 || strings.HasPrefix(s, "その他") && !strings.HasSuffix(s, "関係会社") {
		return "", false
	}
	for _, w := range categoryWords {
		if strings.HasSuffix(s, w) {
			return s, true
		}
	}
	return "", false
}

var (
	// 注記の記号（(注)2、(注2)、※1、*1 など）
	noteMarks = regexp.MustCompile(`\(注[^)]*\)\s*[0-9,、]*|※\s*[0-9]*|\*\s*[0-9]+`)
	// ( ) の間接所有（内数）と [ ] の緊密者等（外数）
	bracketed = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	number    = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)
)

func cleanName(s string) string {
	return strings.Join(strings.Fields(noteMarks.ReplaceAllString(s, "")), " ")
}

// parseVotingRatio は議決権の所有（被所有）割合の欄から合計の比率を返す。
// 「60.0\n(10.0)」は合計60%（うち間接10%）、「20.0\n[5.0]」は20%（緊密者等の5%は含めない）。
// 「被所有」があれば owned。合計の数字が1つに決まらない欄（－、内数だけ、数字が2つ、0以下・100超）は ok=false。
// cell は cleanCell で幅をそろえたもの。
func parseVotingRatio(cell string) (ratio float64, owned, ok bool) {
	owned = strings.Contains(cell, "被所有")
	s := bracketed.ReplaceAllString(noteMarks.ReplaceAllString(cell, ""), "")
	nums := number.FindAllString(s, -1)
	if len(nums) != 1 {
		return 0, false, false
	}
	v, err := strconv.ParseFloat(nums[0], 64)
	if err != nil || v <= 0 || v > 100 {
		return 0, false, false
	}
	return v, owned, true
}

func excerpt(category string, row []string) string {
	parts := []string{category}
	for _, c := range row {
		parts = append(parts, strings.ReplaceAll(c, "\n", " "))
	}
	s := strings.TrimSpace(strings.Join(parts, " | "))
	if r := []rune(s); len(r) > 1000 {
		s = string(r[:1000])
	}
	return s
}
