package company

// 企業の IR・プレスリリースからの資本関係の取り込み（SOCAIAGENT-1002）。
// 実在のサイト・OpenAI・国税庁には接続しない。サイトと LLM は httptest、社名は架空。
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
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/houjinbangou"
	"Backend/internal/services/shared/untrustedtest"
)

// 架空のグループ会社一覧ページの本文（normalizeHTMLText 後の形）。
const irGroupText = "グループ会社一覧 株式会社架空子会社 所在地 東京都港区 出資比率 60％（2025年3月31日現在） " +
	"株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5% 前年比 売上 120% 増"

func irPages() []irPage {
	return []irPage{{url: "https://example.invalid/ir/group/", sourceType: sourceTypeIR, text: irGroupText}}
}

func TestIRCapital_抜き出しの検証(t *testing.T) {
	valid := irCapitalItem{
		Page: 1, PartnerName: "株式会社架空子会社", PartnerLocation: "東京都港区", Direction: "owns",
		Ratio: 60, AsOf: "2025-03-31", Excerpt: "株式会社架空子会社 所在地 東京都港区 出資比率 60％",
	}
	tests := []struct {
		name   string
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
		{name: "抜き出しに相手の社名が無い", edit: func(it *irCapitalItem) {
			it.Excerpt = "所在地 東京都港区 出資比率 60％"
		}, reason: "partner_not_in_excerpt"},
		{name: "比率が0", edit: func(it *irCapitalItem) { it.Ratio = 0 }, reason: "ratio_range"},
		{name: "比率が100を超える", edit: func(it *irCapitalItem) { it.Ratio = 120 }, reason: "ratio_range"},
		{name: "所在地が無い", edit: func(it *irCapitalItem) { it.PartnerLocation = "" }, reason: "location"},
		{name: "所在地が本文に無い", edit: func(it *irCapitalItem) { it.PartnerLocation = "福岡県福岡市" }, reason: "location"},
		{name: "ページ番号が範囲外", edit: func(it *irCapitalItem) { it.Page = 2 }, reason: "page"},
		{name: "向きが不明", edit: func(it *irCapitalItem) { it.Direction = "unknown" }, reason: "direction"},
		{name: "相手が対象企業自身", edit: func(it *irCapitalItem) { it.PartnerName = "株式会社架空本社" }, reason: "self"},
		{name: "基準日が無い", edit: func(it *irCapitalItem) { it.AsOf = "" }, reason: "as_of"},
		{name: "基準日の年が本文に無い", edit: func(it *irCapitalItem) { it.AsOf = "2019-03-31" }, reason: "as_of"},
		{name: "抜き出しが長すぎる", edit: func(it *irCapitalItem) { it.Excerpt = strings.Repeat("あ", irMaxExcerptRunes+1) }, reason: "excerpt_length"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := valid
			tt.edit(&it)
			assert.Equal(t, tt.reason, checkIRCapitalItem(it, irPages(), "株式会社架空本社"))
		})
	}
}

func TestIRCapital_基準日は本文にある年だけ(t *testing.T) {
	assert.NotNil(t, parseIRAsOf("2025-03-31", irGroupText))
	assert.Nil(t, parseIRAsOf("2019-03-31", irGroupText), "本文に無い年")
	assert.Nil(t, parseIRAsOf("2025/03/31", irGroupText), "形式が違う")
	assert.Nil(t, parseIRAsOf("2999-03-31", "2999年"), "未来の日付")
	assert.NotNil(t, parseIRAsOf("2025-03-31", "令和７年３月31日現在"), "和暦（全角）")
	assert.NotNil(t, parseIRAsOf("2019-03-31", "平成31年3月31日現在"), "改元の年")
}

func TestIRCapital_送る本文は資本の語を含むパーセントの前後だけ(t *testing.T) {
	text := "当社の沿革。" + strings.Repeat("一般的な説明文です。", 30) + "株式会社架空子会社 出資比率 60％。" +
		strings.Repeat("無関係な文章です。", 30) + "顧客満足度 95%"
	got := capitalSnippets(text, 2000)
	assert.Contains(t, got, "株式会社架空子会社 出資比率 60％")
	assert.NotContains(t, got, "顧客満足度", "資本の語が無いパーセントは送らない")
	assert.NotContains(t, got, "当社の沿革")
	assert.Empty(t, capitalSnippets("パーセントの無い本文", 2000))
}

func TestIRCapital_代表者名は伏字にする(t *testing.T) {
	got := redactRepresentatives("株式会社架空子会社（本社：東京都港区、代表取締役社長：架空太郎、以下「架空社」）の株式の51%を取得")
	assert.NotContains(t, got, "架空太郎")
	assert.Contains(t, got, "本社：東京都港区")
	assert.Contains(t, got, "51%")
}

// --- 取り込み全体 ---

type fakeIRStore struct {
	rels  []models.CompanyRelation
	saved []models.CompanyRelation
}

func (f *fakeIRStore) GetRelationsByCompanyID(uint) ([]models.CompanyRelation, error) {
	return f.rels, nil
}

func (f *fakeIRStore) SaveUnverifiedCapitalRelation(_ context.Context, rel *models.CompanyRelation) (bool, error) {
	f.saved = append(f.saved, *rel)
	return true, nil
}

// fakeIRCompanyRepo は法人番号で企業を引くだけの企業リポジトリ（controllers/mocks は import の循環になる）。
type fakeIRCompanyRepo struct {
	repository.CompanyRepository
	byNumber map[string]*models.Company
}

func (f *fakeIRCompanyRepo) FindByCorporateNumber(n string) (*models.Company, error) {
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
func irSite(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var paths []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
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
	return srv, &paths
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

func irLLMResponse(pageOfGroup int) string {
	return fmt.Sprintf(`{"relations":[
		{"page":%[1]d,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":60,"as_of":"2025-03-31","excerpt":"株式会社架空子会社 所在地 東京都港区 出資比率 60％"},
		{"page":%[1]d,"partner_name":"株式会社架空子会社","partner_location":"東京都港区","direction":"owns","ratio":100,"as_of":"","excerpt":"株式会社架空子会社は当社の100%%子会社です"},
		{"page":%[1]d,"partner_name":"株式会社架空関連","partner_location":"大阪府大阪市","direction":"owns","ratio":25.5,"as_of":"2025-03-31","excerpt":"株式会社架空関連 所在地 大阪府大阪市 議決権所有割合 25.5%%"}
	]}`, pageOfGroup)
}

func TestIRCapital_公式サイトから出典つきで保存する(t *testing.T) {
	srv, paths := irSite(t)
	// トップページには資本の記述が無いので送らない。グループ会社一覧がページ1になる
	client, calls, userPrompt := irLLM(t, irLLMResponse(1))

	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2, Name: "株式会社架空子会社"}}}
	var usages []openai.Usage
	client.OnUsage = func(u openai.Usage) { usages = append(usages, u) }
	store := &fakeIRStore{}
	s := NewCrawlService(nil, repo, nil, client)
	s.SetIRCapitalStore(store)
	s.SetCorporateNumberFinder(&fakeIRFinder{byName: map[string]string{"株式会社架空子会社|東京都港区": numIRChild}})

	var st irCapitalStats
	err := s.importIRCapitalRelations(context.Background(), models.Company{ID: 1, Name: "株式会社架空本社", WebsiteURL: srv.URL + "/"}, &st)
	require.NoError(t, err)

	assert.Equal(t, int32(1), calls.Load(), "LLM は1社1回")
	untrustedtest.AssertInside(t, *userPrompt, "ページ本文", "出資比率 60％")
	assert.NotContains(t, *userPrompt, "トップページ", "資本の記述が無いページは送らない")
	// 費用は企業クロールの機能名と工程・版つきで記録される（バッチの費用の上限にも数えられる）
	require.Len(t, usages, 1)
	assert.Equal(t, "company_crawl", usages[0].Feature)
	assert.Equal(t, irCapitalPromptStage, usages[0].PromptStage)
	assert.Equal(t, irCapitalPromptVersion, usages[0].PromptVersion)
	assert.NotContains(t, *paths, "/private/ir/", "robots.txt で禁止されたページは読まない")
	assert.NotContains(t, *paths, "/recruit/", "IR と関係の無いページは読まない")

	// 幻覚の100%は保存しない。所在地から法人番号が決まらない架空関連も保存しない
	require.Len(t, store.saved, 1)
	got := store.saved[0]
	assert.Equal(t, uint(1), *got.ParentID)
	assert.Equal(t, uint(2), *got.ChildID)
	assert.Equal(t, "capital_subsidiary", got.RelationType)
	assert.InDelta(t, 60.0, *got.Ratio, 0.001)
	assert.Equal(t, sourceTypeIR, got.SourceType)
	assert.Equal(t, srv.URL+"/ir/group/", got.SourceURL)
	assert.Equal(t, "グループ会社一覧", got.SourceTitle)
	assert.Equal(t, "株式会社架空子会社 所在地 東京都港区 出資比率 60％", got.SourceExcerpt)
	assert.Equal(t, "unverified", got.VerificationStatus)
	require.NotNil(t, got.SourceAsOf)
	assert.Equal(t, "2025-03-31", got.SourceAsOf.Format("2006-01-02"))
	assert.Equal(t, 1, st.saved)
	assert.Equal(t, 1, st.rejected)
	assert.Equal(t, 1, st.unresolved)
}

func TestIRCapital_EDINETの値がある会社は読まない(t *testing.T) {
	srv, paths := irSite(t)
	client, calls, _ := irLLM(t, irLLMResponse(1))
	store := &fakeIRStore{rels: []models.CompanyRelation{{RelationType: "capital_subsidiary", SourceType: "edinet"}}}
	s := NewCrawlService(nil, &fakeIRCompanyRepo{}, nil, client)
	s.SetIRCapitalStore(store)
	s.SetCorporateNumberFinder(&fakeIRFinder{})

	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), models.Company{ID: 1, Name: "株式会社架空本社", WebsiteURL: srv.URL + "/"}, &st))
	assert.Empty(t, *paths, "サイトへ取りに行かない")
	assert.Zero(t, calls.Load(), "LLM を呼ばない")
	assert.Empty(t, store.saved)
	assert.Equal(t, 1, st.edinet)
}

func TestIRCapital_相手を特定できなければジョブを動かさない(t *testing.T) {
	client, calls, _ := irLLM(t, irLLMResponse(1))
	s := NewCrawlService(nil, &fakeIRCompanyRepo{}, nil, client)
	s.SetIRCapitalStore(&fakeIRStore{})
	err := s.executeIRCapitalRelations(&models.CrawlSource{})
	require.Error(t, err)
	assert.Zero(t, calls.Load())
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
	repo := &fakeIRCompanyRepo{byNumber: map[string]*models.Company{numIRChild: {ID: 2}}}
	store := &fakeIRStore{}
	s := NewCrawlService(nil, repo, nil, client)
	s.SetIRCapitalStore(store)
	s.SetCorporateNumberFinder(&fakeIRFinder{byName: map[string]string{"株式会社架空子会社|東京都港区": numIRChild}})

	var st irCapitalStats
	require.NoError(t, s.importIRCapitalRelations(context.Background(), models.Company{ID: 1, Name: "株式会社架空本社", WebsiteURL: srv.URL + "/"}, &st))
	require.Len(t, store.saved, 1)
	assert.Equal(t, uint(2), *store.saved[0].ParentID)
	assert.Equal(t, uint(1), *store.saved[0].ChildID)
}
