package company

// 企業の公式サイトの IR・グループ会社一覧・プレスリリースから、資本関係の比率を出典つきで取り込む（SOCAIAGENT-1002）。
//
// 有価証券報告書（EDINET）を出していない会社の比率は国のデータにほぼ無く、IR ページや
// プレスリリース（子会社化・資本提携のお知らせ）に載っていることが多い。
//
//   - 読むのは公式サイトURLの出所が公的ソース（gBizINFO・法人番号・EDINET）の会社か、出所の記録が無く
//     審査済み・公開中の会社だけ（irWebsiteTrusted）。企業がポータルで変えたURLや AI 推定のURLは読まない。
//     未審査の企業が自分のサイトを読ませて、実在の企業との資本関係を書き込めないようにするため。
//   - 読むのは website_url と同じホストだけ。robots.txt を確認し（website_robots.go）、連続アクセスは
//     politeDelay を空ける。別ホストへの転送は追従しない。30日以内に取り込んだ会社は読まない。
//   - LLM へ送るのは、「%」ごとの断片のうち、直前の名前に法人格（株式会社など）があり、資本の語を含むものだけ
//     （capitalFragments）。法人格の無い名前（個人株主）の比率は送らない。送る前に役職語・大株主に続く氏名を伏字にする。
//   - LLM の出力は1件ずつ本文と突き合わせ（checkIRCapitalItem）、通らない行は保存しない。特に、抜き出し
//     （source_excerpt）に比率の数値（%）が無い値・比率が1つに決まらない値は保存しない（幻覚対策）。
//   - 相手の会社は、社名と所在地で国税庁の法人番号を一意に決め、その法人番号の有効な企業が DB にあるときだけ結ぶ。
//     社名だけでは結ばず、DB に無い会社は作らない（決められない行は保存しない）。
//   - 種別は IR 側で決める。20% 未満は保存しない。50% 超を子会社、20% 以上 50% 以下を関連会社とする。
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
	"errors"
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

	"Backend/domain/repository"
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
	// v2: 返す件数の上限（irMaxItems）をプロンプトとスキーマに入れた。v3: スキーマから maxItems を外した。
	irCapitalPromptStage   = "ir_capital_relations"
	irCapitalPromptVersion = "v3"

	// irMaxPages はトップに加えて読むページ数。irMaxTries はそのために送るリクエストの上限。
	irMaxPages = 3
	irMaxTries = 5

	// irSnippetRunesPerPage は1ページから LLM へ送る本文の上限（4ページで8,000字まで）。
	irSnippetRunesPerPage = 2000
	// irMaxTextRunes は正規表現にかける前の本文の上限。
	irMaxTextRunes = 200_000
	// irLeadRunes は「%」の前に含める字数、irNameWindowRunes は法人格を探す「%」の直前の範囲。
	irLeadRunes       = 120
	irNameWindowRunes = 60
	// irTailParenRunes は「%」の直後の括弧（「（2025年3月31日現在）」など）として含める上限。
	irTailParenRunes = 30
	// irRatioContextRunes は比率の直前に「出資・議決権・持株・保有」を探す範囲。
	irRatioContextRunes = 30

	// irMaxExcerptRunes は抜き出しの上限。長い抜き出しは「何でも含む」ので根拠にならない。
	irMaxExcerptRunes = 200
	// irMaxItems は LLM が返す件数の上限。irMaxTokens はそれに見合う出力の上限。
	irMaxItems  = 10
	irMaxTokens = 4000

	// irRecentDays 以内に IR から取り込んだ会社は読み直さない。
	irRecentDays = 30

	// source_type の値（models.RelationSourceIR / RelationSourcePressRelease）
	sourceTypeIR           = models.RelationSourceIR
	sourceTypePressRelease = models.RelationSourcePressRelease

	irRelationSubsidiary = "capital_subsidiary"
	irRelationAffiliate  = "capital_affiliate"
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

// irCapitalStats は1回の取り込みの件数。tried は実際にサイトを取りに行った会社の数。
type irCapitalStats struct {
	tried, untrusted, edinet, recent, saved, protected, rejected, unresolved, failed int
}

// executeIRCapitalRelations は企業を上限まで読み、IR・プレスリリースの資本関係を保存する。
// 前回どこまで見たかを source.ProgressCursor（最後に処理を終えた企業のID）に持ち、続きから再開する。
// 上限・費用の上限・停止で止まったときはカーソルを残し、最後まで見たときだけ空に戻す。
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
	var lastSeen uint
	err := s.forEachActiveCompanyAIPage(200, func(ctx context.Context, c models.Company) error {
		if (after != 0 && uint64(c.ID) >= after) || st.tried >= limit {
			return nil
		}
		if c.IsGuestEntry || strings.TrimSpace(c.WebsiteURL) == "" {
			lastSeen = c.ID
			return nil
		}
		err := s.importIRCapitalRelations(ctx, c, &st)
		// 停止で途中まで読んだ会社は見たことにしない（次の実行で読み直す）。1社の期限切れは見たことにする
		if !errors.Is(ctx.Err(), context.Canceled) {
			lastSeen = c.ID
		}
		return err
	}, irCapitalTarget)
	interrupted := errors.Is(err, errCrawlBatchBudget) || errors.Is(err, errCrawlStopped)
	switch {
	case st.tried >= limit || interrupted:
		if lastSeen != 0 {
			source.ProgressCursor = strconv.FormatUint(uint64(lastSeen), 10)
		}
	default:
		source.ProgressCursor = "" // 最後まで見たので、次回は先頭（新しく登録された企業）から
	}
	log.Printf("%s: tried=%d untrusted=%d edinet_skip=%d recent_skip=%d saved=%d protected=%d rejected=%d unresolved=%d failed=%d limit=%d cursor=%q",
		irCapitalTarget, st.tried, st.untrusted, st.edinet, st.recent, st.saved, st.protected, st.rejected, st.unresolved, st.failed, limit, source.ProgressCursor)
	return err
}

// irWebsiteTrusted は、公式サイトURLを他社との資本関係の根拠として読んでよいかを返す。
// 出所が公的ソースなら読む。出所の記録が無いとき（旧データ・管理者の手入力）は、審査済みで公開中の会社だけ読む。
// 企業がポータルで変えたURL（company。以前の記録は portal）・AI 推定・サイト抽出・求人サイト由来は読まない。
func irWebsiteTrusted(c models.Company) bool {
	switch c.FieldSources[companyfetch.FieldWebsiteURL] {
	case companyfetch.FieldSrcGBiz, companyfetch.FieldSrcHoujin, companyfetch.FieldSrcEDINET:
		return true
	case "":
		return c.IsVerified && c.DataStatus == "published"
	}
	return false
}

// importIRCapitalRelations は1社の公式サイトを読み、検証を通った資本関係を保存する。
// ログには企業IDと件数・理由だけを出す（本文・社名・抜き出しは出さない）。
func (s *CrawlService) importIRCapitalRelations(ctx context.Context, c models.Company, st *irCapitalStats) error {
	if !irWebsiteTrusted(c) {
		st.untrusted++
		return nil
	}
	rels, err := s.irStore.GetRelationsByCompanyID(c.ID)
	if err != nil {
		return err
	}
	for _, r := range rels {
		if !models.IsCapitalRelationType(r.RelationType) {
			continue
		}
		if r.SourceType == models.ResearchSourceEDINET {
			st.edinet++
			return nil
		}
		if (r.SourceType == sourceTypeIR || r.SourceType == sourceTypePressRelease) && r.SourceFetchedAt != nil &&
			time.Since(*r.SourceFetchedAt) < irRecentDays*24*time.Hour {
			st.recent++
			return nil
		}
	}

	st.tried++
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
	if len(items) > irMaxItems {
		items = items[:irMaxItems]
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
			continue
		}
		if corp == nil {
			st.unresolved++ // 社名と所在地で一意に決まらない
			continue
		}
		partner, err := s.companyRepo.FindByCorporateNumber(corp.CorporateNumber)
		switch {
		case err != nil && !errors.Is(err, repository.ErrNotFound):
			st.failed++
			continue
		case err != nil || partner == nil || !partner.IsActive || partner.ID == c.ID:
			st.unresolved++ // DB に無い・無効の会社とは結ばない（作らない）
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
			RelationType:       irRelationType(ratio),
			Ratio:              &ratio,
			SourceType:         page.sourceType,
			SourceURL:          page.url,
			SourceTitle:        page.title,
			SourceLocator:      page.label,
			SourceExcerpt:      redactRepresentatives(strings.TrimSpace(it.Excerpt)),
			SourceAsOf:         parseIRAsOf(it.AsOf, page.text),
			SourceFetchedAt:    &now,
			VerificationStatus: models.RelationVerificationUnverified,
			IsActive:           true,
		})
		switch {
		case err != nil:
			st.failed++
			log.Printf("%s: company_id=%d 保存に失敗: %v", irCapitalTarget, c.ID, err)
		case saved:
			st.saved++
		default:
			st.protected++ // 確認済み・EDINET 由来・管理者が無効にした値があるので書かなかった
		}
	}
	return nil
}

// irRelationType は IR の比率から種別を決める。20% 未満は空（保存しない）。
// 共有の capitalRelationType（50% 以上を子会社）は AI 推定の経路で使っているので変えない。
func irRelationType(ratio float64) string {
	switch {
	case ratio < 20:
		return ""
	case ratio > 50:
		return irRelationSubsidiary
	default:
		return irRelationAffiliate
	}
}

// --- 公式サイトの取得 ---

// irPage は LLM へ送る1ページ。frags は伏字・抜粋の後の断片で、抜き出しの照合は断片ごとに行う。
type irPage struct {
	url, title, label, sourceType string
	frags                         []string
	text                          string // frags を " … " でつないだもの（LLM へ送る本文）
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

// newIRPage は資本の記述がある断片だけを残したページを作る。記述が無い・列に入らないURLなら false。
func newIRPage(pageURL, rawHTML, label, sourceType string) (irPage, bool) {
	if len(pageURL) > 500 { // source_url の列幅
		return irPage{}, false
	}
	frags := capitalFragments(redactRepresentatives(truncateRunesPlain(normalizeHTMLText(rawHTML), irMaxTextRunes)), irSnippetRunesPerPage)
	if len(frags) == 0 {
		return irPage{}, false
	}
	title := ""
	if m := titleRe.FindStringSubmatch(rawHTML); m != nil {
		title = truncateRunes(normalizeHTMLText(m[1]), 254) // 切るときは「…」が付くので列幅255に収める
	}
	return irPage{
		url: pageURL, title: title, label: truncateRunes(label, 254), sourceType: sourceType,
		frags: frags, text: strings.Join(frags, " … "),
	}, true
}

func truncateRunesPlain(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

var (
	irPercentRe     = regexp.MustCompile(`[0-9０-９]+(?:[.．][0-9０-９]+)?[ 　]?[%％]`)
	irCapitalWordRe = regexp.MustCompile(`出資|議決権|持分|持株|保有|株主|子会社|関連会社|親会社|資本|株式(?:を|の|取得)`)
	irLegalFormRe   = regexp.MustCompile(`株式会社|有限会社|合同会社|合資会社|合名会社|（株）|\(株\)|㈱|(?i:co\.,? ?ltd|inc\.|corp\.|corporation|llc|ltd\.|limited|gmbh)`)
	// irContinuationWords は「異動前20%→異動後100%」「60%（うち間接所有10%）」のように、1つの記述の中で
	// 比率が続くときの語。断片の間がこの語と記号だけなら同じ断片につなぎ、比率が1つに決まらないものとして扱う。
	irContinuationWords = strings.NewReplacer(
		"異動前", "", "異動後", "", "間接所有", "", "直接所有", "", "間接", "", "直接", "", "うち", "",
		"所有割合", "", "議決権", "", "比率", "", "出資", "", "持株", "", "保有", "", "合計", "", "から", "", "及び", "", "および", "", "へ", "", "計", "",
	)
)

// capitalFragments は「%」ごとに断片を切り出し、直前の名前に法人格があり資本の語を含むものだけを返す。
//
// 断片は、前の断片の終わり（最大120字前）から「%」まで（直後の括弧を含む）。前の「%」との間の文字を
// 次の断片に入れないので、法人格の無い名前（個人株主）の行は、隣の会社の断片にも入らない。
// 上限を超える断片は落として続ける（break しない）。
func capitalFragments(text string, maxRunes int) []string {
	text = truncateRunesPlain(text, irMaxTextRunes)
	runes := []rune(text)
	type span struct{ from, start, to int } // start は断片の最初の「%」の位置（直前の名前の判定に使う）
	var spans []span
	byteAt, runeAt, prevTo := 0, 0, 0
	for _, loc := range irPercentRe.FindAllStringIndex(text, -1) {
		// 1パスで rune の位置を進める（「%」ごとに先頭から数え直さない）
		runeAt += utf8.RuneCountInString(text[byteAt:loc[0]])
		start := runeAt
		runeAt += utf8.RuneCountInString(text[loc[0]:loc[1]])
		byteAt = loc[1]
		end := runeAt
		if start < prevTo {
			continue
		}
		to := end + irParenTail(runes, end)
		if n := len(spans); n > 0 && spans[n-1].to == prevTo && irIsContinuation(runes[prevTo:start]) {
			spans[n-1].to = to
			prevTo = to
			continue
		}
		spans = append(spans, span{from: max(start-irLeadRunes, prevTo), start: start, to: to})
		prevTo = to
	}
	var frags []string
	total := 0
	for _, sp := range spans {
		// 上限に収まらない断片は判定しない（正規表現の判定が大半の時間を占める）
		if total+sp.to-sp.from > maxRunes {
			continue
		}
		head := string(runes[max(sp.start-irNameWindowRunes, sp.from):sp.start])
		if !irNamedByCompany(head) || !irCapitalWordRe.MatchString(string(runes[sp.from:sp.to])) {
			continue
		}
		frags = append(frags, string(runes[sp.from:sp.to]))
		total += sp.to - sp.from
	}
	return frags
}

var (
	irTokenSplitRe    = regexp.MustCompile(`[\s、。，,（）()「」『』：:・/]+`)
	irLegalFormOnlyRe = regexp.MustCompile(`^(?:株式会社|有限会社|合同会社|合資会社|合名会社|㈱)$`)
	// irNameSkipRe は名前ではない語（見出し・資本の語・役職語・数字を含む語）。
	irNameSkipRe = regexp.MustCompile(`出資|議決権|持分|持株|保有|所有|割合|比率|株主|株式|子会社|関連会社|親会社|資本|取得|異動|間接|直接|うち|` +
		`所在地|本社|住所|現在|基準日|合計|代表|取締役|役員|社長|会長|CEO|監査役|相談役|顧問|専務|常務|創業者|オーナー|[0-9０-９]`)
	// irPlaceRe は所在地の語（都道府県で始まる、市区町村郡で終わる）。
	irPlaceRe = regexp.MustCompile(`^(?:北海道|\p{Han}{2,3}[都府県])|\p{Han}[市区町村郡]$`)
)

// irNamedByCompany は「%」の直前の名前が法人かを返す。後ろから語を見て、見出し・資本の語・所在地・数字・記号を
// 飛ばした最初の語が法人格を含む（または直前の語が法人格だけ。「株式会社 架空商事」）ときだけ true。
// 前のほうに法人の名前があっても、% の直前が個人の名前（「株式会社架空本社 株主名 持株比率 架空花子 30.0%」）なら false。
func irNamedByCompany(head string) bool {
	toks := irTokenSplitRe.Split(strings.NewReplacer("（株）", "㈱", "(株)", "㈱").Replace(head), -1)
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		switch {
		case t == "":
			continue
		case irLegalFormRe.MatchString(t):
			return true
		case irNameSkipRe.MatchString(t) || irPlaceRe.MatchString(t) || !strings.ContainsFunc(t, unicode.IsLetter):
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if toks[j] != "" {
				return irLegalFormOnlyRe.MatchString(toks[j])
			}
		}
		return false
	}
	return false
}

// irParenTail は「%」の直後の括弧（中に「%」を含まない）の長さを返す。無ければ 0。
func irParenTail(runes []rune, end int) int {
	if end >= len(runes) || (runes[end] != '（' && runes[end] != '(') {
		return 0
	}
	for j := end + 1; j < len(runes) && j <= end+irTailParenRunes; j++ {
		switch runes[j] {
		case '%', '％':
			return 0
		case '）', ')':
			return j + 1 - end
		}
	}
	return 0
}

func irIsContinuation(seg []rune) bool {
	if len(seg) > 20 {
		return false
	}
	for _, r := range irContinuationWords.Replace(width.Fold.String(string(seg))) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// 役職語・大株主に続く氏名（姓名2語まで。区切りのコロンは任意）。
const (
	irRoleWords = `代表取締役(?:社長|会長|副社長)?(?:兼(?:社長)?(?:CEO|COO|執行役員|社長執行役員))?|代表執行役(?:社長)?|代表者名?|代表|` +
		`取締役(?:社長|会長)?|執行役員|社長|会長|CEO|創業者|オーナー|相談役|顧問|監査役|専務|常務|筆頭株主|主要株主|大株主`
	// irNameTok は氏名の1語（漢字・カタカナ）。ひらがなを含めると「架空太郎が設立」まで1語になる。
	// ponytail: ひらがなの名（「架空 さくら」）は名の部分が残る。
	irNameTok = `[\p{Han}\p{Katakana}ー々]{1,8}`
)

var (
	irRoleNameRe = regexp.MustCompile(`(` + irRoleWords + `)([ 　]*(?:[：:]|の|である|は)?[ 　]*)(` + irNameTok + `)((?:[ 　]` + irNameTok + `)?)`)
	// irNotNameRe は語の先頭が欄の見出し・役職語なら氏名ではない（「代表者 所在地 …」「専務 架空太郎 常務 …」の「常務」を食べない）。
	irNotNameRe = regexp.MustCompile(`^[ 　]*(?:所在地|本社|住所|出資|議決権|比率|割合|所有|保有|持株|設立|資本金|事業|株式|役員|` + irRoleWords + `)`)
)

// redactRepresentatives は役職語・大株主に続く氏名を伏字にする（「代表者 架空太郎」「代表取締役社長：架空 太郎」
// 「創業者の架空太郎」「大株主 架空太郎 35.2%」）。続く語に法人格があれば社名なので残す。
// ponytail: 役職語の無い氏名（本文中の「架空太郎氏は」など）は伏字にならない。capitalFragments が落とすのは
// 「%」の直前が個人の名前の比率だけで、法人の比率の断片（前120字・直後の括弧）に書かれた氏名は外部 LLM へ送られうる。
// 防ぐには氏名の辞書か固有表現の判定が要る。
func redactRepresentatives(text string) string {
	var b strings.Builder
	last := 0
	// 1つずつ探す。2語目を食べなかったときは、その語（「常務」など）から次を探せるようにする
	for pos := 0; pos < len(text); {
		rel := irRoleNameRe.FindStringSubmatchIndex(text[pos:])
		if rel == nil {
			break
		}
		m := make([]int, len(rel))
		for k, v := range rel {
			if v >= 0 {
				v += pos
			}
			m[k] = v
		}
		label, n1 := text[m[2]:m[3]], text[m[6]:m[7]]
		// 「株式会社長野…」の「社長」は役職ではない。社名・見出しが続くなら氏名ではない
		if (strings.HasPrefix(label, "社長") && strings.HasSuffix(text[:m[2]], "会")) ||
			irLegalFormRe.MatchString(n1) || irNotNameRe.MatchString(n1) {
			pos = m[3]
			continue
		}
		end := m[7]
		if m[8] < m[9] {
			if n2 := text[m[8]:m[9]]; !irLegalFormRe.MatchString(n2) && !irNotNameRe.MatchString(n2) {
				end = m[9]
			}
		}
		b.WriteString(text[last:m[6]])
		b.WriteString("＊＊＊")
		last, pos = end, end
	}
	b.WriteString(text[last:])
	return b.String()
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

var irCapitalSystemPrompt = fmt.Sprintf(`あなたは日本企業の資本関係を、与えられた公式サイトの本文だけから取り出すアシスタントです。
- 本文に書かれている出資比率・議決権所有割合・持株比率（パーセント）だけを取り出す。推測・計算・一般知識で補わない。
- excerpt は根拠として本文から一字一句変えずに写した短い部分（200文字以内）。相手の社名・所在地・比率の数値（%%）を必ず含める。
- direction は、対象企業が相手の株式を持つなら owns、相手が対象企業の株式を持つなら owned_by。
- partner_location は本文に書かれた相手の所在地（都道府県から）。書かれていなければ空文字。
- as_of は本文に書かれた基準日を YYYY-MM-DD で。書かれていなければ空文字。
- page は根拠のページ番号。
- relations は多くて%d件。該当が無ければ空配列にする。`, irMaxItems)

func irCapitalResponseSchema() *appopenai.ResponseSchema {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	raw, err := json.Marshal(map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"relations"},
		"properties": map[string]any{
			"relations": map[string]any{
				// 件数の上限（maxItems）はスキーマに入れない。受け付けないモデル（ファインチューニング済みなど）で毎回 400 になるため。
				// 上限はプロンプトとコードの切り詰め（irMaxItems）で守る
				"type":        "array",
				"description": fmt.Sprintf("多くて%d件", irMaxItems),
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
						"excerpt":          str("本文からそのまま写した根拠。相手の社名・所在地・比率の数値を含む"),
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
	raw, _, err := llm.ExtractJSONWithSchema(ctx, irCapitalSystemPrompt, buildIRCapitalUserPrompt(companyName, pages), irMaxTokens, irCapitalResponseSchema())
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

var (
	irRatioRe        = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%`)
	irRatioContextRe = regexp.MustCompile(`出資|議決権|持株|保有`)
)

// percentValues は畳んだ文字列の「%」の値を、出てきた順に重複なく返す。
func percentValues(folded string) []float64 {
	var out []float64
	for _, m := range irRatioRe.FindAllStringSubmatch(folded, -1) {
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || math.Abs(o-v) < 0.005
		}
		if !dup {
			out = append(out, v)
		}
	}
	return out
}

// checkIRCapitalItem は LLM の1件を送った本文と突き合わせる。保存してよければ空文字、だめなら理由を返す。
func checkIRCapitalItem(it irCapitalItem, pages []irPage, companyName string) string {
	if it.Page < 1 || it.Page > len(pages) {
		return "page"
	}
	if !(it.Ratio > 0 && it.Ratio <= 100) {
		return "ratio_range"
	}
	if irRelationType(it.Ratio) == "" {
		return "ratio_below_affiliate"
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
	raw := strings.TrimSpace(it.Excerpt)
	if raw == "" || utf8.RuneCountInString(raw) > irMaxExcerptRunes {
		return "excerpt_length"
	}
	// 照合は伏字の後の本文で行う。抜き出しが1つの断片に収まること（断片をまたいでつなげない）
	excerpt := foldForMatch(redactRepresentatives(raw))
	frag := ""
	for _, f := range pages[it.Page-1].frags {
		if ff := foldForMatch(f); strings.Contains(ff, excerpt) {
			frag = ff
			break
		}
	}
	if frag == "" {
		return "excerpt_not_in_source"
	}
	values := percentValues(excerpt)
	found := false
	for _, v := range values {
		found = found || math.Abs(v-it.Ratio) < 0.005
	}
	if !found {
		return "ratio_not_in_excerpt"
	}
	// 「異動前20%→異動後100%」のように比率が1つに決まらない記述は、抜き出しを短く切っても採らない
	if len(values) != 1 || len(percentValues(frag)) != 1 {
		return "ratio_ambiguous"
	}
	loc := irRatioRe.FindStringIndex(excerpt)
	before := []rune(excerpt[:loc[0]])
	if !irRatioContextRe.MatchString(string(before[max(len(before)-irRatioContextRunes, 0):])) {
		return "ratio_context"
	}
	if !strings.Contains(houjinbangou.NormalizeCompanyName(excerpt), partnerKey) {
		return "partner_not_in_excerpt"
	}
	// 所在地は法人番号を一意に決める手がかり。空だと社名だけで決まってしまう
	location := foldForMatch(it.PartnerLocation)
	if location == "" || !strings.Contains(excerpt, location) {
		return "location"
	}
	// ponytail: 「親会社」「子会社」の語だけを見る。「当社は○○の子会社となりました」は owned_by だが落ちる（取りこぼし側）
	// 社名に「子会社」「親会社」を含む会社（「株式会社架空子会社」）があるので、両社の名前を除いてから見る
	rest := strings.NewReplacer(foldForMatch(name), "", foldForMatch(companyName), "").Replace(excerpt)
	hasParent, hasChild := strings.Contains(rest, "親会社"), strings.Contains(rest, "子会社")
	if (hasParent && !hasChild && it.Direction == "owns") || (hasChild && !hasParent && it.Direction == "owned_by") {
		return "direction_conflict"
	}
	// 基準日の無い比率はいつの値か分からず、相関図にも出せない（SOCAIAGENT-1003）
	if parseIRAsOf(it.AsOf, pages[it.Page-1].text) == nil {
		return "as_of"
	}
	return ""
}

// parseIRAsOf は基準日を読む。形式が違う・未来・本文にその年（西暦か令和・平成）が無いときは nil。
// 年の後ろ（西暦は前も）が数字のものは別の年とみなす（「平成3」が「平成30」に当たらないように）。
// ponytail: 照合するのは年だけ。月日の取り違えは防げない（人の確認で直す）。
func parseIRAsOf(raw, pageText string) *time.Time {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil || t.After(time.Now()) {
		return nil
	}
	text := foldForMatch(pageText)
	y := t.Year()
	years := []string{strconv.Itoa(y)}
	switch {
	case y == 2019:
		years = append(years, "令和元", "令和1", "平成31")
	case y > 2019:
		years = append(years, "令和"+strconv.Itoa(y-2018))
	case y == 1989:
		years = append(years, "平成元", "平成1", "昭和64")
	case y > 1989:
		years = append(years, "平成"+strconv.Itoa(y-1988))
	}
	for _, s := range years {
		if containsNumberToken(text, s) {
			return &t
		}
	}
	return nil
}

// containsNumberToken は s が text に、前後を数字に挟まれずに現れるかを返す。
func containsNumberToken(text, s string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], s)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(s)
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		next, _ := utf8.DecodeRuneInString(text[end:])
		if !unicode.IsDigit(prev) && !unicode.IsDigit(next) {
			return true
		}
		i = start + 1
	}
}
