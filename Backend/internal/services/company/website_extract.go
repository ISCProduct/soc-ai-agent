package company

// 企業の公式サイトを直接読んで本文テキストを集める。
//
// 企業情報の取得は web_search(OpenAI Responses API)に頼ってきた。検索結果が
// 固定8,000トークン/call として課金されるため、企業検索まわりのコストの大半を
// 占めている(#1124)。公式サイトのURLが分かっているなら、そのページからも
// 同じ事実が取れることがある。
//
// ただし web_search の置き換えにはならない。3社で実測した充足率は次のとおりで、
// web_search のほうが安定して埋まる（2026-09 計測 / #1338 時点のプロンプトとモデル）。
// 分母の9は CompanyInfoResult の主要9項目
// (説明・業種・所在地・URL・設立年・従業員数・主要事業・文化・勤務スタイル)。
//
//	メルカリ    サイト 7/9  web_search 9/9
//	freee      サイト 8/9  web_search 8/9
//	サイボウズ  サイト 4/9  web_search 9/9
//
// 特に「勤務スタイル」は会社概要ページに書かれている情報ではないため、ほぼ取れない。
// これが companyInfoHasGaps の穴判定に含まれている限り、結局 web_search は呼ばれる。
// 現状は「たまたま全部埋まれば Search を省ける」程度の位置づけで、情報量を
// 減らさないことを優先している。
//
// この経路は既定で無効（#1345）。有効化の条件は enrichGapsWithAI 側のコメントを見ること。
// 読む前に robots.txt を確認し、禁止されたページは読まない(website_robots.go)。
//
// 数値はプロンプト文面・抽出モデル・minWebsiteTextRunes に依存する。
// そのどれかを変えたら測り直すこと。
//
// JavaScript で本文を描画するサイトでは文字がほとんど取れない
// (トヨタで648字。同じく 2026-09 計測)。薄ければ呼び出し側が web_search へ戻す。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// minWebsiteTextRunes はこれを下回ったら「本文が取れなかった」と判断する閾値。
	// 実測ではJS描画中心のサイトが数百字、静的なコーポレートサイトは数千字になる。
	minWebsiteTextRunes = 1500

	// maxWebsiteTextRunes は LLM へ渡すテキストの上限。
	// 長さに比例して入力トークン課金が増えるので、会社概要が載る範囲で足切りする。
	maxWebsiteTextRunes = 20000

	// maxAboutPages はトップに加えて読む下位ページ数。
	// 「会社概要」は1ページに収まることが多く、増やすほど相手サーバへの負荷も増える。
	maxAboutPages = 2

	// maxAboutTries は下位ページへ送るリクエストの上限。
	// robots.txt で禁止された先へ転送された候補は maxAboutPages に数えないが、
	// 転送元へのリクエストは発生するので、候補が多いサイトでも送りすぎないよう別に抑える。
	maxAboutTries = 5

	// politeDelay は同一サイトへの連続アクセスの間隔。
	politeDelay = 700 * time.Millisecond
)

// errRobotsRedirect は robots.txt で禁止されたページへの転送を追従しなかったことを表す。
var errRobotsRedirect = errors.New("robots.txt で禁止されたページへのリダイレクトです")

var anchorRe = regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>`)

// aboutExactLabels はリンク文字列に現れる会社概要ページの呼び名。
// ラベルの一致が最も確度の高い手がかりになる。
var aboutExactLabels = []string{
	"会社概要", "企業情報", "会社情報", "会社案内", "企業概要", "会社紹介", "コーポレート",
}

// aboutPathHints は URL 側の手がかり。ラベルが画像等で取れない場合に効く。
var aboutPathHints = []string{"/company", "/corporate", "/about", "/profile", "/overview"}

// collectWebsiteText は公式サイトのトップと会社概要ページを読み、本文を連結して返す。
// 取れた文字数が minWebsiteTextRunes 未満ならエラーを返す(呼び出し側は web_search へ戻す)。
func collectWebsiteText(ctx context.Context, websiteURL string) (string, error) {
	top := strings.TrimSpace(websiteURL)
	if top == "" {
		return "", fmt.Errorf("公式サイトURLが空です")
	}

	robots, err := fetchRobots(ctx, top)
	if err != nil {
		return "", fmt.Errorf("robots.txt を確認できないため取得しません: %w", err)
	}
	if !robots.allows(top) {
		return "", fmt.Errorf("robots.txt で取得が禁止されています: %s", top)
	}

	rawTop, err := fetchPageHTML(ctx, robots, top)
	if err != nil {
		return "", fmt.Errorf("公式サイトの取得に失敗しました: %w", err)
	}

	var sb strings.Builder
	sb.WriteString(normalizeHTMLText(rawTop))

	read, tries := 0, 0
	for _, link := range rankAboutLinks(rawTop, top) {
		if read >= maxAboutPages || tries >= maxAboutTries {
			break
		}
		if !robots.allows(link) {
			continue
		}
		read++
		tries++
		// 相手は自社サーバではない。連続アクセスは間隔を空ける。
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(politeDelay):
		}

		rawSub, err := fetchPageHTML(ctx, robots, link)
		if err != nil {
			// 禁止先への転送は「読めないページ」なので枠を返し、次の候補を読む
			if errors.Is(err, errRobotsRedirect) {
				read--
			}
			continue // 1ページ落ちても残りで判断する
		}
		sb.WriteString(" ")
		sb.WriteString(normalizeHTMLText(rawSub))
	}

	text := strings.TrimSpace(sb.String())
	runes := []rune(text)
	if len(runes) < minWebsiteTextRunes {
		return "", fmt.Errorf("公式サイトから十分な本文を取得できませんでした(%d文字)", len(runes))
	}
	if len(runes) > maxWebsiteTextRunes {
		text = string(runes[:maxWebsiteTextRunes])
	}
	return text, nil
}

// fetchPageHTML は1ページ取得して文字コードをUTF-8へ揃える。
// fetchText は Content-Type の charset を見ないため、Shift-JIS のサイトが文字化けする。
// 同じホストへのリダイレクトは、追従する前に robots の規則と照合する。
func fetchPageHTML(ctx context.Context, robots *robotsRules, pageURL string) (string, error) {
	return fetchPageHTMLOn(ctx, robots, pageURL, false)
}

// errOffSiteRedirect は別ホストへの転送を追従しなかったことを表す（sameHostOnly のとき）。
var errOffSiteRedirect = errors.New("公式サイト外へのリダイレクトです")

// fetchPageHTMLOn は fetchPageHTML と同じ。sameHostOnly なら別ホストへの転送を追従しない
// （公式サイトのドメインだけを読む経路用。SOCAIAGENT-1002）。
func fetchPageHTMLOn(ctx context.Context, robots *robotsRules, pageURL string, sameHostOnly bool) (string, error) {
	origin, err := url.Parse(pageURL)
	if err != nil {
		return "", err
	}
	client := newFetchClient(30*time.Second, func(req *http.Request) error {
		if sameHostOnly && req.URL.Host != origin.Host {
			return fmt.Errorf("%w: %s", errOffSiteRedirect, req.URL.Host)
		}
		if req.URL.Host == origin.Host && !robots.allows(req.URL.String()) {
			return fmt.Errorf("%w: %s", errRobotsRedirect, req.URL)
		}
		return nil
	})

	type result struct {
		html string
		err  error
	}
	done := make(chan result, 1)

	// ここは結果を返す goroutine なので safego.Go は使わない。
	// panic を黙って握り潰すと done へ何も流れず、ctx に期限が無い呼び出し経路で
	// 受け側が永久に待つ。エラーとして送り返す。
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{err: fmt.Errorf("ページ取得中に panic しました: %v", r)}
			}
		}()
		body, charset, err := fetchBytesWith(client, pageURL)
		if err != nil {
			done <- result{err: err}
			return
		}
		decoded, err := decodeToUTF8(body, charset)
		if err != nil {
			done <- result{err: err}
			return
		}
		done <- result{html: string(decoded)}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-done:
		return r.html, r.err
	}
}

// rankAboutLinks は会社概要ページらしいリンクを確度の高い順に返す。
//
// 単純に「company を含む」で拾うと /company/books/ のような無関係なページを
// 先に読んでしまう。ラベルの一致を最優先し、階層の深さで減点する。
func rankAboutLinks(rawHTML, baseURL string) []string {
	ranked := rankLinks(rawHTML, baseURL, scoreAboutLink)
	out := make([]string, 0, len(ranked))
	for _, l := range ranked {
		out = append(out, l.url)
	}
	return out
}

// rankedLink は同じホスト内のリンクと、そのリンク文字列。
type rankedLink struct {
	url   string
	label string
}

// rankLinks は score が 0 より大きい同じホストのリンクを、点数の高い順に返す。
func rankLinks(rawHTML, baseURL string, score func(href, label string) int) []rankedLink {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}

	type candidate struct {
		link  rankedLink
		score int
	}
	seen := make(map[string]bool)
	var candidates []candidate

	for _, m := range anchorRe.FindAllStringSubmatch(rawHTML, -1) {
		href := m[1]
		label := strings.TrimSpace(normalizeHTMLText(m[2]))

		pts := score(href, label)
		if pts == 0 {
			continue
		}

		u, err := base.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		// 外部サイト(採用媒体やSNS)へ出ていかない。
		if u.Host != base.Host {
			continue
		}
		u.Fragment = ""

		s := u.String()
		if seen[s] {
			continue
		}
		seen[s] = true

		// 階層が深いほど会社概要そのものから遠い(/company/ より /company/books/)。
		depth := len(strings.Split(strings.Trim(u.Path, "/"), "/"))
		candidates = append(candidates, candidate{link: rankedLink{url: s, label: label}, score: pts - depth*5})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	out := make([]rankedLink, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.link)
	}
	return out
}

// scoreAboutLink はリンクが会社概要ページらしいかを点数にする。0 は候補外。
func scoreAboutLink(href, label string) int {
	score := 0
	for _, w := range aboutExactLabels {
		if label == w {
			score += 100
			break
		}
		if strings.Contains(label, w) {
			score += 40
			break
		}
	}
	lower := strings.ToLower(href)
	for _, w := range aboutPathHints {
		if strings.Contains(lower, w) {
			score += 20
			break
		}
	}
	return score
}
