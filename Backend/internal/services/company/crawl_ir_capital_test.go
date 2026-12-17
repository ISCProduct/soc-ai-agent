package company

// 企業の IR・プレスリリースからの資本関係の取り込み（SOCAIAGENT-1002）。
// 実在のサイト・OpenAI・国税庁には接続しない。サイトと LLM は httptest、社名・人名は架空。
// 実行: cd Backend && go test ./internal/services/company/ -run TestIRCapital -v

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/houjinbangou"
	"Backend/internal/services/shared/untrustedtest"
)

// 架空のグループ会社一覧ページの本文（normalizeHTMLText 後の形）。
const irGroupText = "グループ会社一覧 株式会社架空子会社 所在地 東京都港区 出資比率 60％（2025年3月31日現在） " +
	"株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5% 前年比 売上 120% 増"

func irPagesOf(t *testing.T, text string) []irPage {
	t.Helper()
	p, ok := newIRPage("https://kakuu.example.invalid/ir/group/", "<p>"+text+"</p>", "グループ会社", sourceTypeIR)
	require.True(t, ok, "資本の記述があるページになるはず")
	return []irPage{p}
}

// trustedCompany は公的ソース由来の公式サイトURLを持つ架空の企業。
func trustedCompany(id uint, url string) models.Company {
	return models.Company{
		ID: id, Name: "株式会社架空本社", IsActive: true, WebsiteURL: url,
		FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcGBiz},
	}
}

func TestIRCapital_抜き出しの検証(t *testing.T) {
	valid := irCapitalItem{
		Page: 1, PartnerName: "株式会社架空子会社", PartnerLocation: "東京都港区", Direction: "owns",
		Ratio: 60, AsOf: "2025-03-31", Excerpt: "株式会社架空子会社 所在地 東京都港区 出資比率 60％",
	}
	const moveText = "株式会社架空本社は、株式会社架空子会社（本社：東京都港区）の株式を追加取得しました。" +
		"議決権所有割合 異動前20%→異動後100%（2025年4月1日）"
	tests := []struct {
		name   string
		text   string // 空なら irGroupText
		edit   func(*irCapitalItem)
		reason string // 空なら保存してよい
	}{
		{name: "本文どおりの抜き出し", edit: func(*irCapitalItem) {}},
		{name: "半角・小数の比率", edit: func(it *irCapitalItem) {
			it.PartnerName, it.PartnerLocation, it.Ratio = "株式会社架空関連", "大阪府大阪市", 25.5
			it.Excerpt = "株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5%"
		}},
		{name: "抜き出しに比率の数値が無い", edit: func(it *irCapitalItem) {
			it.Excerpt = "株式会社架空子会社 所在地 東京都港区"
		}, reason: "ratio_not_in_excerpt"},
		{name: "抜き出しの比率と値が違う", edit: func(it *irCapitalItem) { it.Ratio = 100 }, reason: "ratio_not_in_excerpt"},
		{name: "本文に無い抜き出し（幻覚）", edit: func(it *irCapitalItem) {
			it.Ratio = 100
			it.Excerpt = "株式会社架空子会社は当社の100%子会社です"
		}, reason: "excerpt_not_in_source"},
		{name: "断片をまたぐ抜き出し", edit: func(it *irCapitalItem) {
			it.PartnerName, it.PartnerLocation, it.Ratio = "株式会社架空関連", "大阪府大阪市", 25.5
			it.Excerpt = "（2025年3月31日現在） 株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5%"
		}, reason: "excerpt_not_in_source"},
		{name: "抜き出しに相手の社名が無い", edit: func(it *irCapitalItem) {
			it.Excerpt = "所在地 東京都港区 出資比率 60％"
		}, reason: "partner_not_in_excerpt"},
		{name: "比率の直前に出資・議決権などの語が無い", text: "子会社一覧 株式会社架空子会社 東京都港区 60%（2025年3月31日現在）",
			edit: func(it *irCapitalItem) { it.Excerpt = "株式会社架空子会社 東京都港区 60%" }, reason: "ratio_context"},
		{name: "異動前後で20を選ぶ", text: moveText, edit: func(it *irCapitalItem) {
			it.Ratio, it.AsOf = 20, "2025-04-01"
			it.Excerpt = "株式会社架空子会社（本社：東京都港区）の株式を追加取得しました。議決権所有割合 異動前20%"
		}, reason: "ratio_ambiguous"},
		{name: "異動前後を両方含む抜き出し", text: moveText, edit: func(it *irCapitalItem) {
			it.Ratio, it.AsOf = 100, "2025-04-01"
			it.Excerpt = "株式会社架空子会社（本社：東京都港区）の株式を追加取得しました。議決権所有割合 異動前20%→異動後100%"
		}, reason: "ratio_ambiguous"},
		{name: "比率が0", edit: func(it *irCapitalItem) { it.Ratio = 0 }, reason: "ratio_range"},
		{name: "比率が100を超える", edit: func(it *irCapitalItem) { it.Ratio = 120 }, reason: "ratio_range"},
		{name: "所在地が無い", edit: func(it *irCapitalItem) { it.PartnerLocation = "" }, reason: "location"},
		{name: "所在地が抜き出しに無い", edit: func(it *irCapitalItem) { it.PartnerLocation = "大阪府大阪市" }, reason: "location"},
		{name: "ページ番号が範囲外", edit: func(it *irCapitalItem) { it.Page = 2 }, reason: "page"},
		{name: "向きが不明", edit: func(it *irCapitalItem) { it.Direction = "unknown" }, reason: "direction"},
		{name: "親会社と書いてあるのに相手を持つ向き", text: "当社の親会社 株式会社架空親会社 所在地 東京都港区 議決権被所有割合 60％（2025年3月31日現在）",
			edit: func(it *irCapitalItem) {
				it.PartnerName = "株式会社架空親会社"
				it.Excerpt = "当社の親会社 株式会社架空親会社 所在地 東京都港区 議決権被所有割合 60％"
			}, reason: "direction_conflict"},
		{name: "相手が対象企業自身", edit: func(it *irCapitalItem) { it.PartnerName = "株式会社架空本社" }, reason: "self"},
		{name: "抜き出しが長すぎる", edit: func(it *irCapitalItem) { it.Excerpt = strings.Repeat("あ", irMaxExcerptRunes+1) }, reason: "excerpt_length"},
		{name: "基準日が無い", edit: func(it *irCapitalItem) { it.AsOf = "" }, reason: "as_of"},
		{name: "基準日の年が本文に無い", edit: func(it *irCapitalItem) { it.AsOf = "2019-03-31" }, reason: "as_of"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := tt.text
			if text == "" {
				text = irGroupText
			}
			it := valid
			tt.edit(&it)
			assert.Equal(t, tt.reason, checkIRCapitalItem(it, irPagesOf(t, text), "株式会社架空本社"))
		})
	}
}

// IR では 20% 未満は保存しない。50% 超を子会社、20% 以上 50% 以下を関連会社とする。
func TestIRCapital_比率から種別を決める(t *testing.T) {
	tests := []struct {
		ratio float64
		want  string // 空なら保存しない
	}{
		{19.9, ""}, {20, irRelationAffiliate}, {50, irRelationAffiliate}, {50.1, irRelationSubsidiary}, {100, irRelationSubsidiary},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.ratio), func(t *testing.T) {
			assert.Equal(t, tt.want, irRelationType(tt.ratio))
		})
	}
	// 検証でも 20% 未満は落とす
	text := "グループ会社 株式会社架空少数 所在地 東京都港区 出資比率 19.9％（2025年3月31日現在）"
	it := irCapitalItem{Page: 1, PartnerName: "株式会社架空少数", PartnerLocation: "東京都港区", Direction: "owns",
		Ratio: 19.9, AsOf: "2025-03-31", Excerpt: "株式会社架空少数 所在地 東京都港区 出資比率 19.9％"}
	assert.Equal(t, "ratio_below_affiliate", checkIRCapitalItem(it, irPagesOf(t, text), "株式会社架空本社"))
}

func TestIRCapital_基準日は本文にある年だけ(t *testing.T) {
	tests := []struct {
		name, asOf, text string
		ok               bool
	}{
		{"西暦", "2025-03-31", irGroupText, true},
		{"本文に無い年", "2019-03-31", irGroupText, false},
		{"形式が違う", "2025/03/31", irGroupText, false},
		{"未来の日付", "2999-03-31", "2999年", false},
		{"和暦（全角）", "2025-03-31", "令和７年３月31日現在", true},
		{"令和元年", "2019-03-31", "令和元年3月31日現在", true},
		{"改元の年は平成31年も", "2019-03-31", "平成31年3月31日現在", true},
		{"平成元年", "1989-03-31", "平成元年3月31日現在", true},
		{"平成3年", "1991-03-31", "平成3年3月31日現在", true},
		{"平成3年は平成30年に当たらない", "1991-03-31", "平成30年3月31日現在", false},
		{"平成9年", "1997-03-31", "平成9年3月31日現在", true},
		{"平成9年は平成19年に当たらない", "1997-03-31", "平成19年3月31日現在", false},
		{"西暦は前後の数字に当たらない", "2025-03-31", "120250 株", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.ok, parseIRAsOf(tt.asOf, tt.text) != nil)
		})
	}
}

func TestIRCapital_送る断片(t *testing.T) {
	t.Run("資本の語を含み法人格のある名前の後のパーセントだけ", func(t *testing.T) {
		text := "当社の沿革。" + strings.Repeat("一般的な説明文です。", 30) + "株式会社架空子会社 出資比率 60％。" +
			strings.Repeat("無関係な文章です。", 30) + "顧客満足度 95%"
		got := strings.Join(capitalFragments(text, 2000), " … ")
		assert.Contains(t, got, "株式会社架空子会社 出資比率 60％")
		assert.NotContains(t, got, "顧客満足度", "資本の語が無いパーセントは送らない")
		assert.NotContains(t, got, "当社の沿革")
		assert.Empty(t, capitalFragments("パーセントの無い本文", 2000))
	})
	t.Run("個人株主の行は送らない", func(t *testing.T) {
		text := "大株主の状況 株式会社架空親会社 持株比率 40.0% 架空花子 持株比率 35.2% 架空一郎 保有 3.1%"
		got := strings.Join(capitalFragments(text, 2000), " … ")
		assert.Contains(t, got, "株式会社架空親会社 持株比率 40.0%")
		assert.NotContains(t, got, "架空花子")
		assert.NotContains(t, got, "架空一郎")
	})
	t.Run("直前の名前が個人なら、前に法人の名前があっても送らない", func(t *testing.T) {
		text := "株式会社架空本社 株主の状況 株主名 持株比率 架空花子 30.0% 株式会社架空親会社 25.0%"
		got := strings.Join(capitalFragments(text, 2000), " … ")
		assert.NotContains(t, got, "架空花子")
		assert.NotContains(t, got, "30.0%")
		assert.Contains(t, got, "株式会社架空親会社 25.0%")
	})
	t.Run("法人の名前の後でも資本の語が無いパーセントは送らない", func(t *testing.T) {
		assert.Empty(t, capitalFragments("主要取引先 株式会社架空商事 30%", 2000))
	})
	t.Run("法人格と社名の間に空白があっても法人として扱う", func(t *testing.T) {
		got := strings.Join(capitalFragments("グループ会社 株式会社 架空商事 所在地 東京都港区 出資比率 60%", 2000), " … ")
		assert.Contains(t, got, "株式会社 架空商事 所在地 東京都港区 出資比率 60%")
	})
	t.Run("60行を超えるグループ会社一覧でも上限まで送る", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("グループ会社一覧（2025年3月31日現在） ")
		for i := range 70 {
			fmt.Fprintf(&b, "株式会社架空子会社%02d 所在地 東京都港区 出資比率 100%% ", i)
		}
		frags := capitalFragments(b.String(), irSnippetRunesPerPage)
		got := strings.Join(frags, " … ")
		assert.Contains(t, got, "株式会社架空子会社00 所在地 東京都港区 出資比率 100%")
		total := 0
		for _, f := range frags {
			total += len([]rune(f))
		}
		assert.LessOrEqual(t, total, irSnippetRunesPerPage)
		assert.Greater(t, len(frags), 30)
	})
	t.Run("上限を超える断片は落として後ろの断片を続けて見る", func(t *testing.T) {
		text := strings.Repeat("あ", 200) + "株式会社架空大 出資比率 60% 株式会社架空小 出資比率 30%"
		got := capitalFragments(text, 50)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "株式会社架空小 出資比率 30%")
	})
	t.Run("1MBの本文でも1秒以内", func(t *testing.T) {
		text := strings.Repeat("株式会社架空子会社 所在地 東京都港区 出資比率 50% ", 1<<20/60)
		start := time.Now()
		_ = capitalFragments(text, irSnippetRunesPerPage)
		assert.Less(t, time.Since(start), time.Second)
	})
}

func TestIRCapital_人名は伏字にする(t *testing.T) {
	tests := []struct {
		in, gone, keep string
	}{
		{"代表者 架空太郎 所在地 東京都港区", "架空太郎", "所在地 東京都港区"},
		{"代表取締役社長 架空太郎 出資比率 60%", "架空太郎", "60%"},
		{"代表取締役社長：架空 太郎、以下「架空社」", "太郎", "以下"},
		{"大株主 架空太郎 35.2%", "架空太郎", "35.2%"},
		{"株式会社架空子会社（本社：東京都港区、代表取締役社長：架空太郎）の株式の51%を取得", "架空太郎", "本社：東京都港区"},
		{"大株主 株式会社架空親会社 60%", "", "株式会社架空親会社"},
		{"株式会社長野架空 出資比率 60%", "", "株式会社長野架空"},
		{"代表 架空太郎 所在地 東京都港区", "架空太郎", "所在地 東京都港区"},
		{"創業者の架空太郎が設立", "架空太郎", "創業者の＊＊＊が設立"},
		{"オーナーである架空太郎氏が保有", "架空太郎", "が保有"},
		{"代表者 所在地 代表取締役：架空太郎", "架空太郎", "代表者 所在地"},
		{"相談役 架空太郎", "架空太郎", "相談役"},
		{"監査役：架空 太郎、顧問 架空次郎", "架空次郎", "監査役"},
		{"専務 架空太郎 常務 架空次郎", "架空次郎", "専務"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := redactRepresentatives(tt.in)
			if tt.gone != "" {
				assert.NotContains(t, got, tt.gone)
			}
			assert.Contains(t, got, tt.keep)
		})
	}
}

func TestIRCapital_読んでよい公式サイトURL(t *testing.T) {
	src := func(s string) map[string]string { return map[string]string{companyfetch.FieldWebsiteURL: s} }
	tests := []struct {
		name string
		c    models.Company
		want bool
	}{
		{"gBizINFO 由来", models.Company{FieldSources: src(companyfetch.FieldSrcGBiz)}, true},
		{"法人番号由来", models.Company{FieldSources: src(companyfetch.FieldSrcHoujin)}, true},
		{"EDINET 由来", models.Company{FieldSources: src(companyfetch.FieldSrcEDINET)}, true},
		{"ポータルで企業が変えた", models.Company{FieldSources: src(companyfetch.FieldSrcCompany), IsVerified: true, DataStatus: "published"}, false},
		{"ポータルで企業が変えた（以前の記録）", models.Company{FieldSources: src(companyfetch.FieldSrcPortal), IsVerified: true, DataStatus: "published"}, false},
		{"職員が確定保存で変えた", models.Company{FieldSources: src(companyfetch.FieldSrcManualConfirm), IsVerified: true, DataStatus: "published"}, false},
		{"AI 推定", models.Company{FieldSources: src(companyfetch.FieldSrcAI), IsVerified: true, DataStatus: "published"}, false},
		{"出所なし・審査済み・公開", models.Company{IsVerified: true, DataStatus: "published"}, true},
		{"出所なし・未審査", models.Company{DataStatus: "published"}, false},
		{"出所なし・下書き", models.Company{IsVerified: true, DataStatus: "draft"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, irWebsiteTrusted(tt.c))
		})
	}
}

// --- 取り込み全体 ---

type fakeIRStore struct {
	mu    sync.Mutex
	rels  []models.CompanyRelation
	saved []models.CompanyRelation
}

func (f *fakeIRStore) GetRelationsByCompanyID(uint) ([]models.CompanyRelation, error) {
	return f.rels, nil
}

func (f *fakeIRStore) SaveUnverifiedCapitalRelation(_ context.Context, rel *models.CompanyRelation) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, *rel)
	return true, nil
}

// fakeIRCompanyRepo は企業の一覧と法人番号の引き当てだけを持つ（controllers/mocks は import の循環になる）。
type fakeIRCompanyRepo struct {
	repository.CompanyRepository
	companies []models.Company
	byNumber  map[string]*models.Company
	numberErr error
}

func (f *fakeIRCompanyRepo) FindAllActive(limit, offset int) ([]models.Company, error) {
	if offset >= len(f.companies) {
		return nil, nil
	}
	return f.companies[offset:min(offset+limit, len(f.companies))], nil
}

func (f *fakeIRCompanyRepo) FindByCorporateNumber(n string) (*models.Company, error) {
	if f.numberErr != nil {
		return nil, f.numberErr
	}
	if c, ok := f.byNumber[n]; ok {
		return c, nil
	}
	return nil, repository.ErrNotFound
}

type fakeIRFinder struct{ byName map[string]string }

func (f *fakeIRFinder) Enabled() bool { return true }
func (f *fakeIRFinder) ResolveCorporateNumber(_ context.Context, name, location string) (*houjinbangou.Corporation, error) {
	if n, ok := f.byName[name+"|"+location]; ok {
		return &houjinbangou.Corporation{Name: name, CorporateNumber: n}, nil
	}
	return nil, nil
}

// irSite は架空の公式サイト。robots.txt で /private/ を禁止する。
func irSite(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
		case "/":
			fmt.Fprint(w, `<html><body>
				<a href="/ir/group/">グループ会社</a>
				<a href="/private/ir/">IR資料（非公開）</a>
				<a href="/recruit/">採用情報</a>
				<p>トップページ</p></body></html>`)
		case "/ir/group/":
			fmt.Fprintf(w, `<html><head><title>グループ会社一覧</title></head><body><p>%s</p></body></html>`, irGroupText)
		default:
			fmt.Fprint(w, `<html><body>その他</body></html>`)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	allowTestServer(t, srv)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

// irLLM は決めた JSON を返す偽の OpenAI。届いたユーザープロンプトと回数を残す。
func irLLM(t *testing.T, content string) (*openai.Client, *atomic.Int32, *string) {
	t.Helper()
	var calls atomic.Int32
	var userPrompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		for _, m := range body.Messages {
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
		})
	}))
	t.Cleanup(srv.Close)
	return openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), &calls, &userPrompt
}

const numIRChild = "8000000000001" // 架空の法人番号

func irLLMResponse() string {
	return `{"relations":[
		{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社 所在地 東京都港区 出資比率 60％"},
		{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":100,"as_of":"","excerpt":"株式会社架空子会社は当社の100%子会社です"},
		{"page":1,"partner_name":"株式会社架空関連","partner_location":"大阪府大阪市","direction":"owns","ratio":25.5,"as_of":"2025-03-31","excerpt":"株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5%"}
	]}`
}

func newIRTestService(t *testing.T, repo *fakeIRCompanyRepo, store *fakeIRStore, client *openai.Client) *CrawlService {
	t.Helper()
	s := NewCrawlService(nil, repo, nil, client)
	s.SetIRCapitalStore(store)
	s.SetCorporateNumberFinder(&fakeIRFinder{byName: map[string]string{"株式会社架空子会社|東京都港区": numIRChild}})
	return s
}

func TestIRCapital_公式サイトから出典つきで保存する(t *testing.T) {
	srv, paths := irSite(t)
	// トップページには資本の記述が無いので送らない。グループ会社一覧がページ1になる
	client, calls, userPrompt := irLLM(t, irLLMResponse())
	var usages []openai.Usage
	client.OnUsage = func(u openai.Usage) { usages = append(usages, u) }
	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, Name: "株式会社架空子会社", IsActive: true}}}
	store := &fakeIRStore{}
	s := newIRTestService(t, repo, store, client)

	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), trustedCompany(1, srv.URL+"/"), &st))

	assert.Equal(t, int32(1), calls.Load(), "LLM は1社1回")
	untrustedtest.AssertInside(t, *userPrompt, "ページ本文", "出資比率 60％")
	assert.NotContains(t, *userPrompt, "トップページ", "資本の記述が無いページは送らない")
	assert.NotContains(t, *userPrompt, "120%", "法人格の無い名前のパーセントは送らない")
	assert.NotContains(t, paths(), "/private/ir/", "robots.txt で禁止されたページは読まない")
	assert.NotContains(t, paths(), "/recruit/", "IR と関係の無いページは読まない")
	// 費用は企業クロールの機能名と工程・版つきで記録される（バッチの費用の上限にも数えられる）
	require.Len(t, usages, 1)
	assert.Equal(t, "company_crawl", usages[0].Feature)
	assert.Equal(t, irCapitalPromptStage, usages[0].PromptStage)
	assert.Equal(t, irCapitalPromptVersion, usages[0].PromptVersion)

	// 幻覚の100%は保存しない。所在地から法人番号が決まらない架空関連も保存しない
	require.Len(t, store.saved, 1)
	got := store.saved[0]
	assert.Equal(t, uint(1), *got.ParentID)
	assert.Equal(t, uint(2), *got.ChildID)
	assert.Equal(t, irRelationSubsidiary, got.RelationType)
	assert.InDelta(t, 60.0, *got.Ratio, 0.001)
	assert.Equal(t, sourceTypeIR, got.SourceType)
	assert.Equal(t, srv.URL+"/ir/group/", got.SourceURL)
	assert.Equal(t, "グループ会社一覧", got.SourceTitle)
	assert.Equal(t, "株式会社架空子会社 所在地 東京都港区 出資比率 60％", got.SourceExcerpt)
	assert.Equal(t, models.RelationVerificationUnverified, got.VerificationStatus)
	require.NotNil(t, got.SourceAsOf)
	assert.Equal(t, "2025-03-31", got.SourceAsOf.Format("2006-01-02"))
	assert.Equal(t, 1, st.saved)
	assert.Equal(t, 1, st.rejected)
	assert.Equal(t, 1, st.unresolved)
	assert.Equal(t, 1, st.tried)
}

func TestIRCapital_読まない会社(t *testing.T) {
	recent := time.Now().Add(-10 * 24 * time.Hour)
	old := time.Now().Add(-40 * 24 * time.Hour)
	portal := func(c models.Company) models.Company {
		c.FieldSources = map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcPortal}
		c.IsVerified, c.DataStatus = true, "published"
		return c
	}
	unreviewed := func(c models.Company) models.Company { c.FieldSources = nil; c.DataStatus = "published"; return c }
	tests := []struct {
		name    string
		company func(models.Company) models.Company
		rels    []models.CompanyRelation
		read    bool
	}{
		{name: "EDINET の値がある", company: func(c models.Company) models.Company { return c },
			rels: []models.CompanyRelation{{RelationType: irRelationSubsidiary, SourceType: models.ResearchSourceEDINET}}},
		{name: "30日以内に IR から取り込んだ", company: func(c models.Company) models.Company { return c },
			rels: []models.CompanyRelation{{RelationType: irRelationSubsidiary, SourceType: sourceTypeIR, SourceFetchedAt: &recent}}},
		{name: "ポータルで URL を変えた", company: portal},
		{name: "未審査で出所が無い", company: unreviewed},
		{name: "40日前に取り込んだ会社は読む", company: func(c models.Company) models.Company { return c },
			rels: []models.CompanyRelation{{RelationType: irRelationSubsidiary, SourceType: sourceTypePressRelease, SourceFetchedAt: &old}}, read: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, paths := irSite(t)
			client, calls, _ := irLLM(t, `{"relations":[]}`)
			store := &fakeIRStore{rels: tt.rels}
			s := newIRTestService(t, &fakeIRCompanyRepo{}, store, client)
			var st irCapitalStats
			require.NoError(t, s.importIRCapitalRelations(context.Background(), tt.company(trustedCompany(1, srv.URL+"/")), &st))
			if tt.read {
				assert.NotEmpty(t, paths())
				assert.Equal(t, 1, st.tried)
				return
			}
			assert.Empty(t, paths(), "サイトへ取りに行かない")
			assert.Zero(t, calls.Load(), "LLM を呼ばない")
			assert.Zero(t, st.tried, "取りに行っていない会社は tried に数えない")
		})
	}
}

func TestIRCapital_相手の会社の引き当て(t *testing.T) {
	tests := []struct {
		name           string
		repo           *fakeIRCompanyRepo
		wantSaved      int
		wantUnresolved int
		wantFailed     int
	}{
		{name: "無効の会社とは結ばない", repo: &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, IsActive: false}}}, wantUnresolved: 1},
		{name: "見つからない", repo: &fakeIRCompanyRepo{}, wantUnresolved: 1},
		{name: "DB の障害は失敗に数える", repo: &fakeIRCompanyRepo{numberErr: errors.New("db down")}, wantFailed: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := irSite(t)
			client, _, _ := irLLM(t, `{"relations":[{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社 所在地 東京都港区 出資比率 60％"}]}`)
			store := &fakeIRStore{}
			s := newIRTestService(t, tt.repo, store, client)
			var st irCapitalStats
			require.NoError(t, s.importIRCapitalRelations(context.Background(), trustedCompany(1, srv.URL+"/"), &st))
			assert.Len(t, store.saved, tt.wantSaved)
			assert.Equal(t, tt.wantUnresolved, st.unresolved)
			assert.Equal(t, tt.wantFailed, st.failed)
		})
	}
}

func TestIRCapital_LLMの返却は10件まで(t *testing.T) {
	srv, _ := irSite(t)
	items := make([]string, 0, 15)
	for range 15 {
		items = append(items, `{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社 所在地 東京都港区 出資比率 60％"}`)
	}
	client, _, _ := irLLM(t, `{"relations":[`+strings.Join(items, ",")+`]}`)
	store := &fakeIRStore{}
	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, IsActive: true}}}
	s := newIRTestService(t, repo, store, client)
	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), trustedCompany(1, srv.URL+"/"), &st))
	assert.Len(t, store.saved, irMaxItems)
}

func TestIRCapital_相手を特定できなければジョブを動かさない(t *testing.T) {
	client, calls, _ := irLLM(t, irLLMResponse())
	s := NewCrawlService(nil, &fakeIRCompanyRepo{}, nil, client)
	s.SetIRCapitalStore(&fakeIRStore{})
	err := s.executeIRCapitalRelations(&models.CrawlSource{})
	require.Error(t, err)
	assert.Zero(t, calls.Load())
}

// 資本の記述が無い公式サイト（AI を呼ばずに終わる）を持つ企業の一覧。ID の降順（FindAllActive と同じ）。
func irJobCompanies(url string) []models.Company {
	guest := trustedCompany(4, url)
	guest.IsGuestEntry = true
	noURL := trustedCompany(3, "")
	return []models.Company{trustedCompany(5, url), guest, noURL, trustedCompany(2, url), trustedCompany(1, url)}
}

type stepCost struct {
	mu    sync.Mutex
	calls int
	after int // この回数を超えたら上限に達したことにする
}

func (c *stepCost) TotalCostForFeaturesSince(context.Context, time.Time, []string) (float64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.calls > c.after {
		return 100, nil
	}
	return 0, nil
}

func TestIRCapital_ジョブの上限とカーソル(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><body>会社案内</body></html>`)
	}))
	t.Cleanup(plain.Close)
	allowTestServer(t, plain)
	client, calls, _ := irLLM(t, `{"relations":[]}`)

	t.Run("上限で止めて続きの位置を残し、次は続きから最後まで読む", func(t *testing.T) {
		t.Setenv("IR_CAPITAL_RELATIONS_LIMIT", "2")
		s := newIRTestService(t, &fakeIRCompanyRepo{companies: irJobCompanies(plain.URL + "/")}, &fakeIRStore{}, client)
		src := &models.CrawlSource{}
		require.NoError(t, s.executeIRCapitalRelations(src))
		assert.Equal(t, "2", src.ProgressCursor, "ゲスト・URL 空は数えず、5 と 2 で上限")

		require.NoError(t, s.executeIRCapitalRelations(src))
		assert.Equal(t, "", src.ProgressCursor, "最後まで見たら先頭に戻す")
	})
	t.Run("費用の上限で中断したら最後に見た会社を残す", func(t *testing.T) {
		t.Setenv("CRAWL_BATCH_MAX_COST_USD", "1")
		s := newIRTestService(t, &fakeIRCompanyRepo{companies: irJobCompanies(plain.URL + "/")}, &fakeIRStore{}, client)
		s.SetBatchCostReader(&stepCost{after: 2}) // 5 と 4 を見たあと、3 の前で止まる
		src := &models.CrawlSource{}
		err := s.executeIRCapitalRelations(src)
		require.Error(t, err)
		assert.True(t, errors.Is(err, errCrawlBatchBudget), "err = %v", err)
		assert.Equal(t, "4", src.ProgressCursor)
	})
	t.Run("停止で中断したらカーソルを消さない", func(t *testing.T) {
		s := newIRTestService(t, &fakeIRCompanyRepo{companies: irJobCompanies(plain.URL + "/")}, &fakeIRStore{}, client)
		s.Stop()
		src := &models.CrawlSource{ProgressCursor: "3"}
		err := s.executeIRCapitalRelations(src)
		require.True(t, errors.Is(err, errCrawlStopped), "err = %v", err)
		assert.Equal(t, "3", src.ProgressCursor)
	})
	assert.Zero(t, calls.Load(), "資本の記述が無いサイトでは AI を呼ばない")
}

func TestIRCapital_別ホストへの転送は追従しない(t *testing.T) {
	other, hits := countingServer(t)
	allowTestServer(t, other)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/ir/", http.StatusFound)
	}))
	t.Cleanup(site.Close)
	allowTestServer(t, site)

	_, err := fetchPageHTMLOn(context.Background(), parseRobots(""), site.URL+"/ir/", true)
	require.Error(t, err)
	assert.True(t, errors.Is(err, errOffSiteRedirect), "err = %v", err)
	assert.Zero(t, hits.Load())
}

func TestIRCapital_相手に持たれている向きは親子を入れ替える(t *testing.T) {
	srv, _ := irSite(t)
	client, _, _ := irLLM(t, `{"relations":[{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owned_by","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社 所在地 東京都港区 出資比率 60％"}]}`)
	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, IsActive: true}}}
	store := &fakeIRStore{}
	s := newIRTestService(t, repo, store, client)

	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), trustedCompany(1, srv.URL+"/"), &st))
	require.Len(t, store.saved, 1)
	assert.Equal(t, uint(2), *store.saved[0].ParentID)
	assert.Equal(t, uint(1), *store.saved[0].ChildID)
}

// 保存する抜き出しにも伏字をかける。LLM が伏字の前の氏名を書き戻しても、保存されない。
func TestIRCapital_保存する抜き出しも伏字にする(t *testing.T) {
	page := "グループ会社 株式会社架空子会社（所在地 東京都港区、代表取締役：架空太郎）出資比率 60％（2025年3月31日現在）"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `<html><body><p>%s</p></body></html>`, page)
	}))
	t.Cleanup(site.Close)
	allowTestServer(t, site)
	client, _, userPrompt := irLLM(t, `{"relations":[{"page":1,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社（所在地 東京都港区、代表取締役：架空太郎）出資比率 60％"}]}`)
	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, IsActive: true}}}
	store := &fakeIRStore{}
	s := newIRTestService(t, repo, store, client)

	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), trustedCompany(1, site.URL+"/"), &st))
	assert.NotContains(t, *userPrompt, "架空太郎", "外部の LLM へ氏名を送らない")
	require.Len(t, store.saved, 1)
	assert.NotContains(t, store.saved[0].SourceExcerpt, "架空太郎")
	assert.Contains(t, store.saved[0].SourceExcerpt, "出資比率 60％")
}

// 件数の上限はプロンプトとコードの切り詰めで守り、スキーマには入れない（maxItems を受け付けないモデルで毎回 400 にしない）。
func TestIRCapital_スキーマに件数の上限を入れない(t *testing.T) {
	assert.NotContains(t, string(irCapitalResponseSchema().Schema), "maxItems")
	assert.Contains(t, irCapitalSystemPrompt, fmt.Sprintf("多くて%d件", irMaxItems))
}

// 停止で途中まで読んだ会社は、次の実行で読み直す（カーソルを進めない）。
func TestIRCapital_停止で打ち切った会社はカーソルを進めない(t *testing.T) {
	var s *CrawlService
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1社目は robots.txt とトップの2回。2社目の最初のリクエストで止める
		if hits.Add(1) == 3 {
			s.Stop()
			time.Sleep(200 * time.Millisecond)
		}
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><body>会社案内</body></html>`)
	}))
	t.Cleanup(site.Close)
	allowTestServer(t, site)
	client, _, _ := irLLM(t, `{"relations":[]}`)
	s = newIRTestService(t, &fakeIRCompanyRepo{companies: []models.Company{trustedCompany(5, site.URL+"/"), trustedCompany(2, site.URL+"/"), trustedCompany(1, site.URL+"/")}}, &fakeIRStore{}, client)
	src := &models.CrawlSource{}
	err := s.executeIRCapitalRelations(src)
	require.True(t, errors.Is(err, errCrawlStopped), "err = %v", err)
	assert.Equal(t, "5", src.ProgressCursor, "途中で打ち切った2は次回読み直す")
}
