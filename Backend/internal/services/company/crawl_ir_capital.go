package company

// 企業の公式サイトの IR・グループ会社一覧・プレスリリースから、資本関係の比率を出典つきで取り込む（SOCAIAGENT-1002）。
//
// 有価証券報告書（EDINET）を出していない会社の比率は国のデータにほぼ無く、IR ページや
// プレスリリース（子会社化・資本提携のお知らせ）に載っていることが多い。
//
//   - 読むのは companies.website_url と同じホストだけ。robots.txt を確認し（website_robots.go）、
//     連続アクセスは politeDelay を空ける。別ホストへの転送は追従しない。
//   - LLM へ送るのは、本文のうち「%」の前後で資本の語（出資・議決権など）を含む部分だけ。
//     費用と、人名などを外へ送る量を絞るため。送る前に「代表取締役：氏名」の形の氏名を伏字にする。
//   - LLM の出力は1件ずつ本文と突き合わせ（checkIRCapitalItem）、通らない行は保存しない。
//     特に、抜き出し（source_excerpt）に比率の数値（%）が無い値は保存しない（幻覚対策）。
//   - 相手の会社は、社名と所在地で国税庁の法人番号を一意に決め、その法人番号の企業が DB にあるときだけ結ぶ。
//     社名だけでは結ばず、DB に無い会社は作らない（決められない行は保存しない）。
//   - 基準日が本文から読めない比率は保存しない（いつの値か分からないため）。
//   - 保存は verification_status=unverified、source_type=ir / press_release。同じ2社に確認済み・
//     EDINET 由来の行があれば書かない（SaveUnverifiedCapitalRelation）。EDINET 由来の資本関係がある会社は
//     そもそも読まない（EDINET を優先し、LLM の費用もかけない）。
//   - AI の費用は api_call_logs に機能名 company_crawl・工程 ir_capital_relations で残り、クロールのバッチの
//     費用の上限（CRAWL_BATCH_MAX_COST_USD）にも数える。1回に読む企業数は IR_CAPITAL_RELATIONS_LIMIT（既定30）。
//   - ジョブは自動では作らない。管理 API でクロールソース（target_type=ir_capital_relations）を作って実行する。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
	appopenai "Backend/internal/openai"
	"Backend/internal/services/houjinbangou"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
)

const (
	irCapitalTarget = "ir_capital_relations"

	// irCapitalPromptStage / irCapitalPromptVersion は使用量ログ（api_call_logs）の工程と版。本文を変えたら版を上げる。
	irCapitalPromptStage   = "ir_capital_relations"
	irCapitalPromptVersion = "v1"

	// irMaxPages はトップに加えて読むページ数。irMaxTries はそのために送るリクエストの上限。
	irMaxPages = 3
	irMaxTries = 5

	// irSnippetRunesPerPage は1ページから LLM へ送る本文の上限（4ページで8,000字まで）。
	irSnippetRunesPerPage = 2000

	// irMaxExcerptRunes は抜き出しの上限。長い抜き出しは「何でも含む」ので根拠にならない。
	irMaxExcerptRunes = 200

	// source_type の値。相関図（SOCAIAGENT-1003）はこの値の許可リストで比率を表示する
	sourceTypeIR           = "ir"
	sourceTypePressRelease = "press_release"
)

// irCapitalStore は repositories.CompanyRelationRepository が満たす。
type irCapitalStore interface {
	GetRelationsByCompanyID(companyID uint) ([]models.CompanyRelation, error)
	SaveUnverifiedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) (bool, error)
}

// SetIRCapitalStore は IR からの資本関係の保存先を注入する（未設定ならジョブは失敗で終わる）。
func (s *CrawlService) SetIRCapitalStore(store irCapitalStore) { s.irStore = store }

func irCapitalLimit() int {
	if v, err := strconv.Atoi(os.Getenv("IR_CAPITAL_RELATIONS_LIMIT")); err == nil && v > 0 {
		return v
	}
	return 30
}

// irCapitalStats は1回の取り込みの件数。
type irCapitalStats struct {
	tried, edinet, saved, protected, rejected, unresolved, failed int
}

// executeIRCapitalRelations は企業を上限まで読み、IR・プレスリリースの資本関係を保存する。
// 前回どこまで試したかを source.ProgressCursor（最後に試した企業のID）に持ち、続きから再開する。
func (s *CrawlService) executeIRCapitalRelations(source *models.CrawlSource) error {
	if s.irStore == nil || s.aiClient == nil {
		return fmt.Errorf("IR からの資本関係の取り込みが設定されていません")
	}
	if s.numberFinder == nil || !s.numberFinder.Enabled() {
		// 相手の会社を法人番号で特定できないと、保存できる行が無いのに LLM の費用だけかかる
		return fmt.Errorf("法人番号APIが設定されていません（HOUJIN_BANGOU_APP_ID）")
	}
	var after uint64
	if source.ProgressCursor != "" {
		after, _ = strconv.ParseUint(source.ProgressCursor, 10, 64)
	}
	limit := irCapitalLimit()
	var st irCapitalStats
	var lastTried uint
	err := s.forEachActiveCompanyAIPage(200, func(ctx context.Context, c models.Company) error {
		if st.tried >= limit || c.IsGuestEntry || strings.TrimSpace(c.WebsiteURL) == "" || (after != 0 && uint64(c.ID) >= after) {
			return nil
		}
		st.tried++
		lastTried = c.ID
		return s.importIRCapitalRelations(ctx, c, &st)
	}, irCapitalTarget)
	if st.tried >= limit {
		source.ProgressCursor = strconv.FormatUint(uint64(lastTried), 10)
	} else {
		source.ProgressCursor = ""
	}
	log.Printf("%s: tried=%d edinet_skip=%d saved=%d protected=%d rejected=%d unresolved=%d failed=%d limit=%d cursor=%q",
		irCapitalTarget, st.tried, st.edinet, st.saved, st.protected, st.rejected, st.unresolved, st.failed, limit, source.ProgressCursor)
	return err
}

// importIRCapitalRelations は1社の公式サイトを読み、検証を通った資本関係を保存する。
// ログには企業IDと件数・理由だけを出す（本文・社名・抜き出しは出さない）。
func (s *CrawlService) importIRCapitalRelations(ctx context.Context, c models.Company, st *irCapitalStats) error {
	rels, err := s.irStore.GetRelationsByCompanyID(c.ID)
	if err != nil {
		return err
	}
	for _, r := range rels {
		if models.IsCapitalRelationType(r.RelationType) && r.SourceType == "edinet" {
			st.edinet++
			return nil
		}
	}

	pages, err := collectIRPages(ctx, c.WebsiteURL)
	if err != nil {
		st.failed++
		return err
	}
	if len(pages) == 0 {
		return nil // 資本の記述が無い。LLM は呼ばない
	}
	items, err := s.extractIRCapital(ctx, c.Name, pages)
	if err != nil {
		st.failed++
		return err
	}

	now := time.Now()
	for _, it := range items {
		if reason := checkIRCapitalItem(it, pages, c.Name); reason != "" {
			st.rejected++
			log.Printf("%s: company_id=%d rejected: %s", irCapitalTarget, c.ID, reason)
			continue
		}
		corp, err := s.numberFinder.ResolveCorporateNumber(ctx, strings.TrimSpace(it.PartnerName), strings.TrimSpace(it.PartnerLocation))
		if err != nil {
			st.failed++
			log.Printf("%s: company_id=%d 法人番号の特定に失敗: %v", irCapitalTarget, c.ID, err)
			continue
		}
		if corp == nil {
			st.unresolved++ // 社名と所在地で一意に決まらない
			continue
		}
		partner, err := s.companyRepo.FindByCorporateNumber(corp.CorporateNumber)
		if err != nil || partner == nil || partner.ID == c.ID {
			st.unresolved++ // DB に無い会社は作らない
			continue
		}

		parentID, childID := c.ID, partner.ID
		if it.Direction == "owned_by" {
			parentID, childID = partner.ID, c.ID
		}
		ratio := it.Ratio
		page := pages[it.Page-1]
		saved, err := s.irStore.SaveUnverifiedCapitalRelation(ctx, &models.CompanyRelation{
			ParentID:           &parentID,
			ChildID:            &childID,
			RelationType:       capitalRelationType("", &ratio),
			Ratio:              &ratio,
			SourceType:         page.sourceType,
			SourceURL:          page.url,
			SourceTitle:        page.title,
			SourceLocator:      page.label,
			SourceExcerpt:      strings.TrimSpace(it.Excerpt),
			SourceAsOf:         parseIRAsOf(it.AsOf, page.text),
			SourceFetchedAt:    &now,
			VerificationStatus: "unverified",
			IsActive:           true,
		})
		switch {
		case err != nil:
			st.failed++
			log.Printf("%s: company_id=%d 保存に失敗: %v", irCapitalTarget, c.ID, err)
		case saved:
			st.saved++
		default:
			st.protected++ // 確認済み・EDINET 由来の値があるので書かなかった
		}
	}
	return nil
}

// --- 公式サイトの取得 ---

// irPage は LLM へ送る1ページ。text は伏字・抜粋の後の本文（抜き出しの照合もこれで行う）。
type irPage struct {
	url, title, label, sourceType string
	text                          string
}

var (
	irLinkLabels = []string{"グループ会社", "関係会社", "グループ企業", "子会社", "資本", "IR", "投資家", "株主", "プレスリリース", "ニュースリリース"}
	irPathHints  = []string{"/ir", "/group", "/investor", "/press", "/release", "/news"}
	irPressWords = []string{"プレスリリース", "ニュースリリース", "お知らせ", "press", "release", "news"}
	titleRe      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// scoreIRLink は IR・グループ会社一覧・プレスリリースらしいリンクを点数にする。0 は候補外。
func scoreIRLink(href, label string) int {
	score := 0
	for _, w := range irLinkLabels {
		if strings.Contains(label, w) {
			score += 100
			break
		}
	}
	lower := strings.ToLower(href)
	for _, w := range irPathHints {
		if strings.Contains(lower, w) {
			score += 20
			break
		}
	}
	return score
}

func irSourceType(link rankedLink) string {
	s := strings.ToLower(link.label + " " + link.url)
	for _, w := range irPressWords {
		if strings.Contains(s, w) {
			return sourceTypePressRelease
		}
	}
	return sourceTypeIR
}

// collectIRPages は公式サイトのトップと IR らしいページを読み、資本の記述があるページだけを返す。
func collectIRPages(ctx context.Context, websiteURL string) ([]irPage, error) {
	top := strings.TrimSpace(websiteURL)
	if top == "" {
		return nil, fmt.Errorf("公式サイトURLが空です")
	}
	robots, err := fetchRobots(ctx, top)
	if err != nil {
		return nil, fmt.Errorf("robots.txt を確認できないため取得しません: %w", err)
	}
	if !robots.allows(top) {
		return nil, fmt.Errorf("robots.txt で取得が禁止されています")
	}
	rawTop, err := fetchPageHTMLOn(ctx, robots, top, true)
	if err != nil {
		return nil, fmt.Errorf("公式サイトの取得に失敗しました: %w", err)
	}

	var pages []irPage
	if p, ok := newIRPage(top, rawTop, "トップページ", sourceTypeIR); ok {
		pages = append(pages, p)
	}
	read, tries := 0, 0
	for _, link := range rankLinks(rawTop, top, scoreIRLink) {
		if read >= irMaxPages || tries >= irMaxTries {
			break
		}
		if !robots.allows(link.url) {
			continue
		}
		tries++
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(politeDelay):
		}
		raw, err := fetchPageHTMLOn(ctx, robots, link.url, true)
		if err != nil {
			continue
		}
		read++
		if p, ok := newIRPage(link.url, raw, link.label, irSourceType(link)); ok {
			pages = append(pages, p)
		}
	}
	return pages, nil
}

// newIRPage は資本の記述がある部分だけを残したページを作る。記述が無い・列に入らないURLなら false。
func newIRPage(pageURL, rawHTML, label, sourceType string) (irPage, bool) {
	if len(pageURL) > 500 { // source_url の列幅
		return irPage{}, false
	}
	text := capitalSnippets(redactRepresentatives(normalizeHTMLText(rawHTML)), irSnippetRunesPerPage)
	if text == "" {
		return irPage{}, false
	}
	title := ""
	if m := titleRe.FindStringSubmatch(rawHTML); m != nil {
		title = truncateRunes(normalizeHTMLText(m[1]), 254) // 切るときは「…」が付くので列幅255に収める
	}
	return irPage{url: pageURL, title: title, label: truncateRunes(label, 254), sourceType: sourceType, text: text}, true
}

var (
	irPercentRe     = regexp.MustCompile(`[0-9０-９]+(?:[.．][0-9０-９]+)?[ 　]?[%％]`)
	irCapitalWordRe = regexp.MustCompile(`出資|議決権|持分|持株|株式|株主|子会社|関連会社|資本`)
)

// capitalSnippets は「%」の前120字・後40字を切り出し、資本の語を含むものだけをつなげて返す。
func capitalSnippets(text string, maxRunes int) string {
	runes := []rune(text)
	type span struct{ from, to int }
	var spans []span
	for _, loc := range irPercentRe.FindAllStringIndex(text, -1) {
		from := max(utf8.RuneCountInString(text[:loc[0]])-120, 0)
		to := min(utf8.RuneCountInString(text[:loc[1]])+40, len(runes))
		if n := len(spans); n > 0 && from <= spans[n-1].to {
			spans[n-1].to = to
			continue
		}
		spans = append(spans, span{from, to})
	}
	var parts []string
	total := 0
	for _, sp := range spans {
		part := string(runes[sp.from:sp.to])
		if !irCapitalWordRe.MatchString(part) {
			continue
		}
		if total+sp.to-sp.from > maxRunes {
			break
		}
		parts = append(parts, part)
		total += sp.to - sp.from
	}
	return strings.Join(parts, " … ")
}

// irRepresentativeRe は「代表取締役社長：氏名」の形。
// ponytail: コロンの直後の1語だけを伏字にする。「代表取締役社長 山田太郎」（コロン無し）や
// 「山田 太郎」の名は残る。資本の記述の前後だけを送るので出る量は少ないが、全部は防げない。
var irRepresentativeRe = regexp.MustCompile(`((?:代表取締役|代表執行役|代表者|社長|会長|CEO)[^\s：:、,，(（)）]{0,8}[ 　]*[：:][ 　]*)[^\s、,，(（)）]{1,10}`)

func redactRepresentatives(text string) string {
	return irRepresentativeRe.ReplaceAllString(text, "${1}＊＊＊")
}

// --- LLM ---

// irCapitalItem は LLM が返す1件。
type irCapitalItem struct {
	Page            int     `json:"page"`
	PartnerName     string  `json:"partner_name"`
	PartnerLocation string  `json:"partner_location"`
	Direction       string  `json:"direction"`
	Ratio           float64 `json:"ratio"`
	AsOf            string  `json:"as_of"`
	Excerpt         string  `json:"excerpt"`
}

const irCapitalSystemPrompt = `あなたは日本企業の資本関係を、与えられた公式サイトの本文だけから取り出すアシスタントです。
- 本文に書かれている出資比率・議決権所有割合・持株比率（パーセント）だけを取り出す。推測・計算・一般知識で補わない。
- excerpt は根拠として本文から一字一句変えずに写した短い部分（200文字以内）。相手の社名と比率の数値（%）を必ず含める。
- direction は、対象企業が相手の株式を持つなら owns、相手が対象企業の株式を持つなら owned_by。
- partner_location は本文に書かれた相手の所在地（都道府県から）。書かれていなければ空文字。
- as_of は本文に書かれた基準日を YYYY-MM-DD で。書かれていなければ空文字。
- page は根拠のページ番号。
- 該当が無ければ relations を空配列にする。`

func irCapitalResponseSchema() *appopenai.ResponseSchema {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	raw, err := json.Marshal(map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"relations"},
		"properties": map[string]any{
			"relations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"page", "partner_name", "partner_location", "direction", "ratio", "as_of", "excerpt"},
					"properties": map[string]any{
						"page":             map[string]any{"type": "integer", "description": "根拠のページ番号"},
						"partner_name":     str("相手の社名（本文の表記どおり）"),
						"partner_location": str("相手の所在地（都道府県から）。無ければ空文字"),
						"direction":        map[string]any{"type": "string", "enum": []string{"owns", "owned_by"}},
						"ratio":            map[string]any{"type": "number", "description": "比率（パーセント。0より大きく100以下）"},
						"as_of":            str("基準日 YYYY-MM-DD。無ければ空文字"),
						"excerpt":          str("本文からそのまま写した根拠。相手の社名と比率の数値を含む"),
					},
				},
			},
		},
	})
	if err != nil {
		return nil // リテラルから組むので失敗しない。失敗したら JSON mode で続ける（検証は外さない）
	}
	return &appopenai.ResponseSchema{Name: "ir_capital_relations", Schema: raw}
}

// buildIRCapitalUserPrompt はページ本文を非信頼データとして囲んで並べる。
func buildIRCapitalUserPrompt(companyName string, pages []irPage) string {
	var b strings.Builder
	b.WriteString("次の対象企業の公式サイトの本文から、資本関係をJSONで取り出してください。\n")
	b.WriteString(shared.UntrustedSection(companyName, "対象企業"))
	for i, p := range pages {
		fmt.Fprintf(&b, "\n[ページ%d]\n%s\n", i+1, shared.WrapUntrustedText(p.text, "ページ本文"))
	}
	return b.String()
}

func (s *CrawlService) extractIRCapital(ctx context.Context, companyName string, pages []irPage) ([]irCapitalItem, error) {
	ctx = usagectx.WithFeature(ctx, usagectx.FeatureCompanyCrawl)
	ctx = usagectx.WithPromptVersion(ctx, irCapitalPromptStage, irCapitalPromptVersion)
	llm := &companyfetch.LLM{Client: s.aiClient}
	raw, _, err := llm.ExtractJSONWithSchema(ctx, irCapitalSystemPrompt, buildIRCapitalUserPrompt(companyName, pages), 1500, irCapitalResponseSchema())
	if err != nil {
		return nil, fmt.Errorf("資本関係の抽出に失敗しました: %w", err)
	}
	obj, err := companyfetch.ExtractJSONObject(raw)
	if err != nil {
		return nil, err
	}
	var out struct {
		Relations []irCapitalItem `json:"relations"`
	}
	if err := json.Unmarshal([]byte(obj), &out); err != nil {
		return nil, fmt.Errorf("資本関係の JSON を読めません: %w", err)
	}
	return out.Relations, nil
}

// --- 検証 ---

// foldForMatch は全角英数字・記号を半角に揃え、空白を除く（抜き出しと本文の照合用）。
func foldForMatch(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, width.Fold.String(s))
}

var irRatioRe = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%`)

// ratioInExcerpt は抜き出しに比率と同じ数値の「%」があるか。
func ratioInExcerpt(excerpt string, ratio float64) bool {
	for _, m := range irRatioRe.FindAllStringSubmatch(foldForMatch(excerpt), -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && math.Abs(v-ratio) < 0.005 {
			return true
		}
	}
	return false
}

// checkIRCapitalItem は LLM の1件を送った本文と突き合わせる。保存してよければ空文字、だめなら理由を返す。
func checkIRCapitalItem(it irCapitalItem, pages []irPage, companyName string) string {
	if it.Page < 1 || it.Page > len(pages) {
		return "page"
	}
	if !(it.Ratio > 0 && it.Ratio <= 100) {
		return "ratio_range"
	}
	if it.Direction != "owns" && it.Direction != "owned_by" {
		return "direction"
	}
	name := strings.TrimSpace(it.PartnerName)
	partnerKey := houjinbangou.NormalizeCompanyName(name)
	if !companyfetch.IsClearOrganizationName(name) || partnerKey == "" {
		return "name"
	}
	if partnerKey == houjinbangou.NormalizeCompanyName(companyName) {
		return "self"
	}
	excerpt := strings.TrimSpace(it.Excerpt)
	if excerpt == "" || utf8.RuneCountInString(excerpt) > irMaxExcerptRunes {
		return "excerpt_length"
	}
	source := foldForMatch(pages[it.Page-1].text)
	if !strings.Contains(source, foldForMatch(excerpt)) {
		return "excerpt_not_in_source"
	}
	if !ratioInExcerpt(excerpt, it.Ratio) {
		return "ratio_not_in_excerpt"
	}
	if !strings.Contains(houjinbangou.NormalizeCompanyName(excerpt), partnerKey) {
		return "partner_not_in_excerpt"
	}
	// 所在地は法人番号を一意に決める手がかり。空だと社名だけで決まってしまう
	location := foldForMatch(it.PartnerLocation)
	if location == "" || !strings.Contains(source, location) {
		return "location"
	}
	// 基準日の無い比率はいつの値か分からず、相関図にも出せない（SOCAIAGENT-1003）
	if parseIRAsOf(it.AsOf, pages[it.Page-1].text) == nil {
		return "as_of"
	}
	return ""
}

// parseIRAsOf は基準日を読む。形式が違う・未来・本文にその年（西暦か令和・平成）が無いときは nil。
// ponytail: 照合するのは年だけ。月日の取り違えは防げない（人の確認で直す）。
func parseIRAsOf(raw, pageText string) *time.Time {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil || t.After(time.Now()) {
		return nil
	}
	text := foldForMatch(pageText)
	years := []string{strconv.Itoa(t.Year())}
	switch y := t.Year(); {
	case y == 2019:
		years = append(years, "令和元", "令和1", "平成31")
	case y > 2019:
		years = append(years, "令和"+strconv.Itoa(y-2018))
	case y >= 1989:
		years = append(years, "平成"+strconv.Itoa(y-1988))
	}
	for _, y := range years {
		if strings.Contains(text, y) {
			return &t
		}
	}
	return nil
}
