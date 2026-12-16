package company_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/services/company"
	"Backend/internal/services/edinet"
	"Backend/internal/services/houjinbangou"
)

// fakeEDINET は日付ごとの書類一覧と、書類ごとの ZIP を返す。値は合成データ。
type fakeEDINET struct {
	docsByDate map[string][]edinet.Document
	rateAt     string // この日の一覧で 429 を返す
	fetchErr   map[string]error
	badZip     map[string]bool
	listed     []string
	fetched    []string
	// xbrl は書類ごとの type=1 の ZIP（関係会社の状況）。xbrlErr は type=1 の取得の失敗
	xbrl        map[string][]byte
	xbrlErr     map[string]error
	xbrlFetched []string
}

func (f *fakeEDINET) Enabled() bool { return true }
func (f *fakeEDINET) ListDocuments(_ context.Context, d time.Time) ([]edinet.Document, error) {
	k := d.Format("2006-01-02")
	f.listed = append(f.listed, k)
	if k == f.rateAt {
		return nil, edinet.ErrRateLimited
	}
	return f.docsByDate[k], nil
}
func (f *fakeEDINET) FetchCSVZip(_ context.Context, docID string) ([]byte, error) {
	f.fetched = append(f.fetched, docID)
	if err := f.fetchErr[docID]; err != nil {
		return nil, err
	}
	if f.badZip[docID] {
		return []byte("not a zip"), nil
	}
	return annualReportZip(), nil
}

func (f *fakeEDINET) FetchXBRLZip(_ context.Context, docID string) ([]byte, error) {
	f.xbrlFetched = append(f.xbrlFetched, docID)
	if err := f.xbrlErr[docID]; err != nil {
		return nil, err
	}
	return f.xbrl[docID], nil
}

func annualReportZip() []byte {
	text := "要素ID\t項目名\tコンテキストID\t相対年度\t連結・個別\t期間・時点\tユニットID\t単位\t値\r\n" +
		"jpcrp_cor:NumberOfEmployees\t\tCurrentYearInstant\t\t\t\t\t\t110\r\n" +
		"jpcrp_cor:DescriptionOfBusinessTextBlock\t\tFilingDateInstant\t\t\t\t\t\t事業の内容（合成データ）\r\n"
	u := utf16.Encode([]rune(text))
	raw := []byte{0xFF, 0xFE}
	for _, c := range u {
		raw = append(raw, byte(c), byte(c>>8))
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("XBRL_TO_CSV/jpcrp030000-asr-001_E99999-000_2025-03-31_01_2025-06-25.csv")
	_, _ = w.Write(raw)
	_ = zw.Close()
	return buf.Bytes()
}

// fakeResearch は保存された文章と数字を覚える。
type fakeResearch struct {
	docs  []models.CompanyDocument
	facts []models.CompanyFact
}

func (f *fakeResearch) UpsertDocument(_ context.Context, d *models.CompanyDocument) (bool, error) {
	for i := range f.docs {
		if f.docs[i].CompanyID == d.CompanyID && f.docs[i].SourceType == d.SourceType && f.docs[i].SourceRef == d.SourceRef {
			f.docs[i] = *d
			return true, nil
		}
	}
	f.docs = append(f.docs, *d)
	return true, nil
}
func (f *fakeResearch) ListDocuments(_ context.Context, id uint) ([]models.CompanyDocument, error) {
	var out []models.CompanyDocument
	for _, d := range f.docs {
		if d.CompanyID == id {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeResearch) UpsertFacts(_ context.Context, fs []models.CompanyFact) error {
	f.facts = append(f.facts, fs...)
	return nil
}
func (f *fakeResearch) ListFacts(context.Context, uint) ([]models.CompanyFact, error) {
	return f.facts, nil
}

func annual(docID, jcn, periodEnd string) edinet.Document {
	return edinet.Document{DocID: docID, JCN: jcn, DocTypeCode: "120", OrdinanceCode: "010", WithdrawalStatus: "0", CSVFlag: "1", PeriodEnd: periodEnd}
}

func day(offset int) string {
	jst := time.FixedZone("JST", 9*60*60)
	n := time.Now().In(jst)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, jst).AddDate(0, 0, offset).Format("2006-01-02")
}

func newEDINETService(t *testing.T, cursor string, fe *fakeEDINET, fr *fakeResearch, others ...models.Company) (*company.CrawlService, *fakeCrawlRepo) {
	t.Helper()
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByCorporateNumber", "1000000000001").Return(&models.Company{ID: 1, IsActive: true, CorporateNumber: "1000000000001"}, nil)
	repo.On("FindByCorporateNumber", "1000000000002").Return(&models.Company{ID: 2, IsActive: false}, nil)
	for _, c := range others {
		repo.On("FindByCorporateNumber", c.CorporateNumber).Return(&c, nil)
	}
	repo.On("FindByCorporateNumber", mock.Anything).Return(nil, gorm.ErrRecordNotFound)
	cr := &fakeCrawlRepo{src: models.CrawlSource{ID: 9, TargetType: "edinet_daily", ScheduleType: "daily", ScheduleTime: "05:00", ProgressCursor: cursor}}
	svc := company.NewCrawlService(cr, repo, nil, nil)
	svc.SetEDINETIngest(fe, fr)
	return svc, cr
}

// 前回の翌日から昨日まで処理し、自社の企業の有報だけを取り込んで位置を進める。
func TestCrawlService_EDINETDaily_IngestsAndAdvances(t *testing.T) {
	fe := &fakeEDINET{docsByDate: map[string][]edinet.Document{
		day(-2): {
			annual("S1", "1000000000001", "2025-03-31"),
			annual("S2", "9999999999999", "2025-03-31"), // 自社に無い会社
			annual("S3", "1000000000002", "2025-03-31"), // 停止中の会社
			{DocID: "S4", JCN: "1000000000001", DocTypeCode: "180", OrdinanceCode: "010", WithdrawalStatus: "0", CSVFlag: "1"}, // 臨時報告書
		},
	}}
	fr := &fakeResearch{}
	svc, cr := newEDINETService(t, day(-3), fe, fr)

	run, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, "success", run.Status)
	assert.Equal(t, []string{day(-2), day(-1)}, fe.listed, "当日は処理しない")
	assert.Equal(t, []string{"S1"}, fe.fetched)
	assert.Equal(t, day(-1), cr.src.ProgressCursor)
	require.Len(t, fr.docs, 1)
	assert.Equal(t, "annual_report:business", fr.docs[0].SourceRef)
	assert.Contains(t, fr.docs[0].Title, "2025年3月期")
	assert.Contains(t, fr.docs[0].URL, "S1")
	require.Len(t, fr.facts, 1)
	assert.Equal(t, "employees_consolidated", fr.facts[0].Field)
}

// 429 を受けた日は進めず、次回その日から再開する。
func TestCrawlService_EDINETDaily_RateLimitKeepsCursor(t *testing.T) {
	fe := &fakeEDINET{rateAt: day(-2)}
	svc, cr := newEDINETService(t, day(-4), fe, &fakeResearch{})
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, day(-3), cr.src.ProgressCursor)
}

// 1回で処理する日数に上限がある（初回のさかのぼりも少しずつ進む）。
func TestCrawlService_EDINETDaily_DaysPerRun(t *testing.T) {
	t.Setenv("EDINET_DAYS_PER_RUN", "3")
	fe := &fakeEDINET{}
	svc, cr := newEDINETService(t, "", fe, &fakeResearch{})
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Len(t, fe.listed, 3)
	assert.Equal(t, day(-456+2), cr.src.ProgressCursor, "初回は約15か月前から")
}

// 新しい期の有報を既に持っていれば、古い期で上書きしない。
func TestCrawlService_EDINETDaily_SkipsOlderPeriod(t *testing.T) {
	newer := time.Date(2025, 3, 31, 0, 0, 0, 0, time.FixedZone("JST", 9*60*60))
	fr := &fakeResearch{docs: []models.CompanyDocument{{CompanyID: 1, SourceType: "edinet", SourceRef: "annual_report:business", AsOf: &newer, Body: "新しい期"}}}
	fe := &fakeEDINET{docsByDate: map[string][]edinet.Document{day(-1): {annual("OLD", "1000000000001", "2024-03-31")}}}
	svc, _ := newEDINETService(t, day(-2), fe, fr)
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Empty(t, fe.fetched)
	assert.True(t, strings.Contains(fr.docs[0].Body, "新しい期"))
}

func (f *fakeResearch) ListDocumentsToIndex(_ context.Context, limit int) ([]models.CompanyDocument, error) {
	var out []models.CompanyDocument
	for _, d := range f.docs {
		if d.IndexedAt == nil && len(out) < limit {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeResearch) MarkIndexed(_ context.Context, docs []models.CompanyDocument, at time.Time) error {
	for i := range f.docs {
		for _, d := range docs {
			if f.docs[i].ID == d.ID && f.docs[i].ContentHash == d.ContentHash {
				f.docs[i].IndexedAt = &at
			}
		}
	}
	return nil
}

// 取り直せば直り得る失敗（通信・DB）はその日を進めず、読めない書類は飛ばして進める（レビュー指摘）。
func TestCrawlService_EDINETDaily_FailureHandling(t *testing.T) {
	t.Run("書類の取得に失敗したら日を進めない", func(t *testing.T) {
		fe := &fakeEDINET{
			docsByDate: map[string][]edinet.Document{day(-2): {annual("S1", "1000000000001", "2025-03-31")}},
			fetchErr:   map[string]error{"S1": errors.New("connection reset")},
		}
		svc, cr := newEDINETService(t, day(-3), fe, &fakeResearch{})
		_, _ = svc.RunSource(9)
		assert.Equal(t, day(-3), cr.src.ProgressCursor)
	})
	t.Run("読めない書類は飛ばして進める", func(t *testing.T) {
		fe := &fakeEDINET{
			docsByDate: map[string][]edinet.Document{day(-2): {annual("S1", "1000000000001", "2025-03-31")}},
			badZip:     map[string]bool{"S1": true},
		}
		svc, cr := newEDINETService(t, day(-3), fe, &fakeResearch{})
		_, _ = svc.RunSource(9)
		assert.Equal(t, day(-1), cr.src.ProgressCursor)
	})
	t.Run("法人番号の検索が DB エラーなら日を進めない", func(t *testing.T) {
		repo := &mocks.CompanyRepositoryMock{}
		repo.On("FindByCorporateNumber", mock.Anything).Return(nil, errors.New("db down"))
		cr := &fakeCrawlRepo{src: models.CrawlSource{ID: 9, TargetType: "edinet_daily", ScheduleType: "daily", ScheduleTime: "05:00", ProgressCursor: day(-3)}}
		svc := company.NewCrawlService(cr, repo, nil, nil)
		svc.SetEDINETIngest(&fakeEDINET{docsByDate: map[string][]edinet.Document{day(-2): {annual("S1", "1000000000001", "2025-03-31")}}}, &fakeResearch{})
		_, _ = svc.RunSource(9)
		assert.Equal(t, day(-3), cr.src.ProgressCursor)
	})
	t.Run("数字が新しい期なら古い期で上書きしない", func(t *testing.T) {
		newer := time.Date(2025, 3, 31, 0, 0, 0, 0, time.FixedZone("JST", 9*60*60))
		fr := &fakeResearch{facts: []models.CompanyFact{{CompanyID: 1, Field: "employees_consolidated", Value: "110", SourceType: "edinet", AsOf: &newer}}}
		fe := &fakeEDINET{docsByDate: map[string][]edinet.Document{day(-1): {annual("OLD", "1000000000001", "2024-03-31")}}}
		svc, _ := newEDINETService(t, day(-2), fe, fr)
		_, _ = svc.RunSource(9)
		assert.Empty(t, fe.fetched)
	})
}

// fakeRelations は保存された資本関係を (親, 子, 種別) ごとに1行として覚える。
type fakeRelations struct {
	saved map[string]models.CompanyRelation
	calls int
}

func (f *fakeRelations) UpsertSourcedCapitalRelation(_ context.Context, rel *models.CompanyRelation) error {
	f.calls++
	if f.saved == nil {
		f.saved = map[string]models.CompanyRelation{}
	}
	f.saved[relKey(*rel.ParentID, *rel.ChildID, rel.RelationType)] = *rel
	return nil
}

func relKey(parent, child uint, typ string) string {
	return fmt.Sprintf("%d>%d:%s", parent, child, typ)
}

// fakeNumberFinder は「社名|住所」ごとに法人番号の検索結果を返し、呼ばれた組を覚える。
type fakeNumberFinder struct {
	disabled bool
	byKey    map[string]string // 値は法人番号。無ければ「決められない」（nil）
	err      error
	calls    []string
}

func (f *fakeNumberFinder) Enabled() bool { return !f.disabled }
func (f *fakeNumberFinder) ResolveCorporateNumber(_ context.Context, name, hint string) (*houjinbangou.Corporation, error) {
	f.calls = append(f.calls, name+"|"+hint)
	if f.err != nil {
		return nil, f.err
	}
	if n, ok := f.byKey[name+"|"+hint]; ok {
		return &houjinbangou.Corporation{CorporateNumber: n, Name: name}, nil
	}
	return nil, nil
}

// affiliatesZip は type=1 の ZIP（インライン XBRL の「関係会社の状況」）を作る。社名・所在地はすべて架空。
func affiliatesZip(t *testing.T, rows string) []byte {
	t.Helper()
	html := `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:ix="http://www.xbrl.org/2013/inlineXBRL"><body>
<ix:nonNumeric name="jpcrp_cor:OverviewOfAffiliatedEntitiesTextBlock" contextRef="FilingDateInstant"><table>
<tr><td>名称</td><td>住所</td><td>資本金</td><td>主要な事業の内容</td><td>議決権の所有又は被所有割合(%)</td><td>関係内容</td></tr>
` + rows + `</table></ix:nonNumeric></body></html>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("XBRL/PublicDoc/0101010_honbun_jpcrp030000-asr-001_E99999-000_2025-03-31_01_2025-06-25_ixbrl.htm")
	require.NoError(t, err)
	_, _ = w.Write([]byte(html))
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func annualXBRL(docID string) edinet.Document {
	d := annual(docID, "1000000000001", "2025-03-31")
	d.XBRLFlag, d.PDFFlag = "1", "1"
	return d
}

// newAffiliatesService は1日分の書類 S1（type=1 の ZIP 付き）を処理するサービスを作る。
func newAffiliatesService(t *testing.T, fe *fakeEDINET, finder *fakeNumberFinder, others ...models.Company) (*company.CrawlService, *fakeCrawlRepo, *fakeRelations) {
	t.Helper()
	svc, cr := newEDINETService(t, day(-3), fe, &fakeResearch{}, others...)
	rel := &fakeRelations{}
	svc.SetEDINETRelationStore(rel)
	svc.SetCorporateNumberFinder(finder)
	return svc, cr, rel
}

// 関係会社の状況から、社名＋住所で法人番号が1件に決まり、その法人番号の有効・非仮の会社がある行だけを、出典つきで保存する（SOCAIAGENT-1001）。
func TestCrawlService_EDINETAffiliates_SavesOnlyMatchedRows(t *testing.T) {
	rows := `<tr><td colspan="6">（親会社）</td></tr>
<tr><td>架空持株会社株式会社</td><td>東京都千代田区</td><td>1,000</td><td>持株会社</td><td>被所有 52.3</td><td></td></tr>
<tr><td colspan="6">（連結子会社）</td></tr>
<tr><td>株式会社テストアルファ（注）２</td><td>東京都港区</td><td>100</td><td>開発</td><td>100.0</td><td></td></tr>
<tr><td>株式会社テストベータ</td><td>大阪府大阪市北区</td><td>50</td><td>開発</td><td><p>60.0</p><p>(10.0)</p></td><td></td></tr>
<tr><td>株式会社テストガンマ</td><td>東京都港区</td><td>50</td><td>開発</td><td>70.0</td><td></td></tr>
<tr><td>株式会社テストデルタ</td><td>福岡県福岡市</td><td>30</td><td>保守</td><td>80.0</td><td></td></tr>
<tr><td>株式会社テストイオタ</td><td>東京都港区</td><td>30</td><td>保守</td><td>80.0</td><td></td></tr>
<tr><td>株式会社テストイプシロン</td><td>東京都</td><td>10</td><td>研究</td><td>90.0</td><td></td></tr>
<tr><td>株式会社テストエータ</td><td>東京都港区</td><td>10</td><td>研究</td><td>被所有 30.0</td><td></td></tr>
<tr><td>株式会社テストシータ</td><td></td><td>10</td><td>研究</td><td>100.0</td><td></td></tr>
<tr><td>TEST GAMMA INC.</td><td>米国ニューヨーク州ニューヨーク市</td><td>10</td><td>販売</td><td>100.0</td><td></td></tr>
<tr><td>架空本体株式会社</td><td>東京都品川区</td><td>10</td><td>研究</td><td>100.0</td><td></td></tr>
<tr><td colspan="6">（持分法適用関連会社）</td></tr>
<tr><td>株式会社テストゼータ</td><td>愛知県名古屋市</td><td>20</td><td>物流</td><td>33.4</td><td></td></tr>
<tr><td colspan="6">（親会社）</td></tr>
<tr><td>株式会社テストカッパ</td><td>東京都中央区</td><td>20</td><td>物流</td><td>60.0</td><td></td></tr>`
	finder := &fakeNumberFinder{byKey: map[string]string{
		"架空持株会社株式会社|東京都千代田区": "2000000000010",
		"株式会社テストアルファ|東京都港区":  "2000000000011",
		// 株式会社テストベータ は法人番号が1件に決まらない
		"株式会社テストガンマ|東京都港区":   "2000000000013", // 仮の会社
		"株式会社テストデルタ|福岡県福岡市":  "2000000000014", // 自社の DB に無い
		"株式会社テストイオタ|東京都港区":   "2000000000016", // 停止中の会社
		"架空本体株式会社|東京都品川区":    "1000000000001", // 提出会社自身
		"株式会社テストゼータ|愛知県名古屋市": "2000000000015",
	}}
	fe := &fakeEDINET{
		docsByDate: map[string][]edinet.Document{day(-2): {annualXBRL("S1")}},
		xbrl:       map[string][]byte{"S1": affiliatesZip(t, rows)},
	}
	svc, cr, rel := newAffiliatesService(t, fe, finder,
		models.Company{ID: 10, CorporateNumber: "2000000000010", IsActive: true},
		models.Company{ID: 11, CorporateNumber: "2000000000011", IsActive: true},
		models.Company{ID: 13, CorporateNumber: "2000000000013", IsActive: true, IsProvisional: true},
		models.Company{ID: 16, CorporateNumber: "2000000000016", IsActive: false},
		models.Company{ID: 15, CorporateNumber: "2000000000015", IsActive: true},
	)

	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, []string{"S1"}, fe.xbrlFetched)
	assert.Equal(t, day(-1), cr.src.ProgressCursor)
	// 住所が市区町村まで無い行・空の行・海外の行・区分と被所有が食い違う行は、法人番号を引かない。
	assert.Equal(t, []string{
		"架空持株会社株式会社|東京都千代田区", "株式会社テストアルファ|東京都港区", "株式会社テストベータ|大阪府大阪市北区",
		"株式会社テストガンマ|東京都港区", "株式会社テストデルタ|福岡県福岡市", "株式会社テストイオタ|東京都港区",
		"架空本体株式会社|東京都品川区", "株式会社テストゼータ|愛知県名古屋市",
	}, finder.calls)

	keys := make([]string, 0, len(rel.saved))
	for k := range rel.saved {
		keys = append(keys, k)
	}
	assert.ElementsMatch(t, []string{
		relKey(10, 1, "capital_subsidiary"), // 親会社（被所有）は相手が親
		relKey(1, 11, "capital_subsidiary"),
		relKey(1, 15, "capital_affiliate"),
	}, keys)

	parent := rel.saved[relKey(10, 1, "capital_subsidiary")]
	require.NotNil(t, parent.Ratio)
	assert.InDelta(t, 52.3, *parent.Ratio, 1e-9)
	sub := rel.saved[relKey(1, 11, "capital_subsidiary")]
	require.NotNil(t, sub.Ratio)
	assert.InDelta(t, 100.0, *sub.Ratio, 1e-9)
	assert.Equal(t, "edinet", sub.SourceType)
	assert.Equal(t, "verified", sub.VerificationStatus)
	assert.Equal(t, "連結子会社", sub.Description)
	assert.Contains(t, sub.SourceURL, "S1")
	assert.Contains(t, sub.SourceTitle, "関係会社の状況")
	assert.Contains(t, sub.SourceLocator, "S1")
	assert.Contains(t, sub.SourceExcerpt, "株式会社テストアルファ")
	require.NotNil(t, sub.SourceAsOf)
	assert.Equal(t, "2025-03-31", sub.SourceAsOf.Format("2006-01-02"), "基準日は事業年度末")
	// DATE の列に入れる値は、DB 接続の loc（Local）の0時で作る（JST の0時だと UTC の環境で前日になる）。
	assert.Equal(t, time.Local, sub.SourceAsOf.Location())
	assert.Zero(t, sub.SourceAsOf.Hour())
	assert.NotNil(t, sub.SourceFetchedAt)

	// 同じ書類をもう一度流しても、同じ (親, 子, 種別) への保存になり行は増えない。
	cr.src.ProgressCursor = day(-3)
	_, err = svc.RunSource(9)
	require.NoError(t, err)
	assert.Len(t, rel.saved, 3)
	assert.Equal(t, 6, rel.calls)
}

// 1書類で法人番号を引く回数には上限がある（国税庁 API を1書類で使い切らない）。
func TestCrawlService_EDINETAffiliates_LookupLimit(t *testing.T) {
	var rows strings.Builder
	rows.WriteString(`<tr><td colspan="6">（連結子会社）</td></tr>`)
	for i := range 40 {
		fmt.Fprintf(&rows, `<tr><td>株式会社テスト%03d</td><td>東京都港区</td><td>1</td><td>開発</td><td>100.0</td><td></td></tr>`, i)
	}
	// 被所有（親会社）の行は表の最後にあっても先に引く（上限で落とさない）
	rows.WriteString(`<tr><td colspan="6">（親会社）</td></tr><tr><td>架空持株会社株式会社</td><td>東京都千代田区</td><td>1</td><td>持株</td><td>被所有 60.0</td><td></td></tr>`)
	finder := &fakeNumberFinder{}
	fe := &fakeEDINET{
		docsByDate: map[string][]edinet.Document{day(-2): {annualXBRL("S1")}},
		xbrl:       map[string][]byte{"S1": affiliatesZip(t, rows.String())},
	}
	svc, cr, _ := newAffiliatesService(t, fe, finder)
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Len(t, finder.calls, 30)
	assert.Equal(t, "架空持株会社株式会社|東京都千代田区", finder.calls[0], "被所有の行を先に引く")
	assert.Equal(t, day(-1), cr.src.ProgressCursor)
}

// 同じ実行の中では、同じ社名＋住所の法人番号の検索結果を使い回す（国税庁 API を同じ問い合わせで何度も呼ばない）。
func TestCrawlService_EDINETAffiliates_ReusesLookupInRun(t *testing.T) {
	rows := `<tr><td colspan="6">（連結子会社）</td></tr><tr><td>株式会社テストアルファ</td><td>東京都港区</td><td>1</td><td>開発</td><td>100.0</td><td></td></tr>`
	s1, s2 := annualXBRL("S1"), annualXBRL("S2")
	fe := &fakeEDINET{
		docsByDate: map[string][]edinet.Document{day(-2): {s1}, day(-1): {s2}},
		xbrl:       map[string][]byte{"S1": affiliatesZip(t, rows), "S2": affiliatesZip(t, rows)},
	}
	finder := &fakeNumberFinder{byKey: map[string]string{"株式会社テストアルファ|東京都港区": "2000000000011"}}
	svc, _, rel := newAffiliatesService(t, fe, finder, models.Company{ID: 11, CorporateNumber: "2000000000011", IsActive: true})
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, []string{"S1", "S2"}, fe.xbrlFetched)
	assert.Len(t, finder.calls, 1, "同じ社名＋住所は1回だけ引く")
	assert.Equal(t, 2, rel.calls, "結果を使い回しても、どちらの書類でも保存する")
}

// type=1 の取得・読み取り、法人番号の検索の失敗と、取り込まない書類の扱い。
func TestCrawlService_EDINETAffiliates_Failures(t *testing.T) {
	doc := func(mod func(*edinet.Document)) map[string][]edinet.Document {
		d := annualXBRL("S1")
		if mod != nil {
			mod(&d)
		}
		return map[string][]edinet.Document{day(-2): {d}}
	}
	tests := []struct {
		name        string
		fe          *fakeEDINET
		finder      *fakeNumberFinder
		wantCursor  string
		wantFetched bool
	}{
		{"429 は日を進めない", &fakeEDINET{docsByDate: doc(nil), xbrlErr: map[string]error{"S1": edinet.ErrRateLimited}}, &fakeNumberFinder{}, day(-3), true},
		{"通信の失敗は日を進めない", &fakeEDINET{docsByDate: doc(nil), xbrlErr: map[string]error{"S1": fmt.Errorf("%w: reset", edinet.ErrTransport)}}, &fakeNumberFinder{}, day(-3), true},
		{"404 などの失敗は飛ばして進める", &fakeEDINET{docsByDate: doc(nil), xbrlErr: map[string]error{"S1": errors.New("edinet: /documents/S1 がステータス 404 を返しました")}}, &fakeNumberFinder{}, day(-1), true},
		{"type=1 が読めなければ先へ進む", &fakeEDINET{docsByDate: doc(nil), xbrl: map[string][]byte{"S1": []byte("not a zip")}}, &fakeNumberFinder{}, day(-1), true},
		{"法人番号の API キーが無ければ type=1 を取らない", &fakeEDINET{docsByDate: doc(nil)}, &fakeNumberFinder{disabled: true}, day(-1), false},
		{"事業年度末の無い書類は基準日を付けられないので取らない", &fakeEDINET{docsByDate: doc(func(d *edinet.Document) { d.PeriodEnd = "" })}, &fakeNumberFinder{}, day(-1), false},
		{"XBRL の無い書類は type=1 を取らない", &fakeEDINET{docsByDate: doc(func(d *edinet.Document) { d.XBRLFlag = "0" })}, &fakeNumberFinder{}, day(-1), false},
		{"訂正有報は取らない", &fakeEDINET{docsByDate: doc(func(d *edinet.Document) { d.DocTypeCode = "130" })}, &fakeNumberFinder{}, day(-1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, cr, rel := newAffiliatesService(t, tt.fe, tt.finder)
			_, _ = svc.RunSource(9)
			assert.Equal(t, tt.wantCursor, cr.src.ProgressCursor)
			assert.Equal(t, tt.wantFetched, len(tt.fe.xbrlFetched) > 0)
			assert.Zero(t, rel.calls)
		})
	}
	t.Run("法人番号の検索に失敗したらその書類の関係会社は飛ばして進める", func(t *testing.T) {
		rows := `<tr><td colspan="6">（連結子会社）</td></tr><tr><td>株式会社テストアルファ</td><td>東京都港区</td><td>1</td><td>開発</td><td>100.0</td><td></td></tr><tr><td>株式会社テストベータ</td><td>東京都港区</td><td>1</td><td>開発</td><td>100.0</td><td></td></tr>`
		fe := &fakeEDINET{docsByDate: doc(nil), xbrl: map[string][]byte{"S1": affiliatesZip(t, rows)}}
		finder := &fakeNumberFinder{err: errors.New("houjinbangou: 500")}
		svc, cr, rel := newAffiliatesService(t, fe, finder)
		_, err := svc.RunSource(9)
		require.NoError(t, err)
		assert.Equal(t, day(-1), cr.src.ProgressCursor)
		assert.Len(t, finder.calls, 1)
		assert.Zero(t, rel.calls)
	})
}

// 文章・数字の基準日（as_of）も、DATE の列にそのまま入る Local の0時で作る（TZ が UTC の環境で前日にならない）。
func TestCrawlService_EDINETDaily_AsOfIsLocalDate(t *testing.T) {
	fe := &fakeEDINET{docsByDate: map[string][]edinet.Document{day(-2): {annual("S1", "1000000000001", "2025-03-31")}}}
	fr := &fakeResearch{}
	svc, _ := newEDINETService(t, day(-3), fe, fr)
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	require.NotEmpty(t, fr.docs)
	require.NotEmpty(t, fr.facts)
	for _, at := range []*time.Time{fr.docs[0].AsOf, fr.facts[0].AsOf} {
		require.NotNil(t, at)
		assert.Equal(t, "2025-03-31", at.Format("2006-01-02"))
		assert.Equal(t, time.Local, at.Location())
		assert.Zero(t, at.Hour())
	}
}

// 過去に1日前で保存された基準日（2025-03-30 のような値）が残っていても、新しい期を古い期で上書きしない判定は壊れない。
func TestCrawlService_EDINETDaily_ShiftedOldAsOf(t *testing.T) {
	shifted := func(y int, m time.Month, d int) *time.Time {
		v := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
		return &v
	}
	tests := []struct {
		name      string
		stored    *time.Time
		period    string
		wantFetch bool
	}{
		{"同じ期の1日前の値は、同じ期の書類で取り込み直す", shifted(2025, 3, 30), "2025-03-31", true},
		{"次の期の1日前の値があれば、前の期の書類では上書きしない", shifted(2026, 3, 30), "2025-03-31", false},
		{"前の期の1日前の値は、次の期の書類で上書きする", shifted(2024, 3, 30), "2025-03-31", true},
	}
	for _, tt := range tests {
		for _, kind := range []string{"文章", "数字"} {
			t.Run(tt.name+"（"+kind+"）", func(t *testing.T) {
				fr := &fakeResearch{}
				if kind == "文章" {
					fr.docs = []models.CompanyDocument{{CompanyID: 1, SourceType: "edinet", SourceRef: "annual_report:business", AsOf: tt.stored}}
				} else {
					fr.facts = []models.CompanyFact{{CompanyID: 1, Field: "employees_consolidated", SourceType: "edinet", AsOf: tt.stored}}
				}
				fe := &fakeEDINET{docsByDate: map[string][]edinet.Document{day(-1): {annual("S1", "1000000000001", tt.period)}}}
				svc, _ := newEDINETService(t, day(-2), fe, fr)
				_, err := svc.RunSource(9)
				require.NoError(t, err)
				assert.Equal(t, tt.wantFetch, len(fe.fetched) > 0)
			})
		}
	}
}
