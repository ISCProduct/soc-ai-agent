package company

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/ragclient"
	"Backend/internal/usagectx"
)

// 企業研究AI: 材料不足時だけ安価 Search で数字を1回取り、facts/docs に保存してから再回答する。
// 毎回検索しない（会社×項目で冷却期間）。COMPANY_RESEARCH_ONDEMAND_FILL=true のときだけ動く。

const (
	onDemandCooldownDays    = 30
	onDemandSourceRefPrefix = "ondemand_fill:"
	featureOnDemandFill     = usagectx.FeatureCompanyResearchOnDemandFill
)

// ResearchFactKind は質問から推定する数字の種類（allowlist）。
type ResearchFactKind string

const (
	ResearchKindEmployees     ResearchFactKind = "employees"
	ResearchKindAverageAge    ResearchFactKind = "average_age"
	ResearchKindAverageSalary ResearchFactKind = "average_salary"
	ResearchKindNetSales      ResearchFactKind = "net_sales"
)

var kindFactFields = map[ResearchFactKind][]string{
	ResearchKindEmployees:     {"employees_consolidated", "employees_single"},
	ResearchKindAverageAge:    {"average_age_single"},
	ResearchKindAverageSalary: {"average_salary_single"},
	ResearchKindNetSales:      {"net_sales_consolidated", "net_sales_single"},
}

var kindKeywords = []struct {
	kind  ResearchFactKind
	words []string
}{
	{ResearchKindEmployees, []string{"従業員", "社員数", "従業員数", "人数"}},
	{ResearchKindAverageAge, []string{"平均年齢", "年齢層"}},
	{ResearchKindAverageSalary, []string{"平均年収", "平均給与", "平均年間給与", "年収"}},
	{ResearchKindNetSales, []string{"売上高", "売上", "営業収益"}},
}

func researchOnDemandFillEnabled() bool {
	return os.Getenv("COMPANY_RESEARCH_ONDEMAND_FILL") == "true"
}

// DetectResearchFactKinds は日本語の質問から allowlist の種類を拾う（LLM なし）。
func DetectResearchFactKinds(question string) []ResearchFactKind {
	q := strings.TrimSpace(question)
	if q == "" {
		return nil
	}
	seen := map[ResearchFactKind]bool{}
	var out []ResearchFactKind
	for _, row := range kindKeywords {
		for _, w := range row.words {
			if strings.Contains(q, w) {
				if !seen[row.kind] {
					seen[row.kind] = true
					out = append(out, row.kind)
				}
				break
			}
		}
	}
	return out
}

func companyHasResearchKind(c *models.Company, facts []models.CompanyFact, kind ResearchFactKind) bool {
	if c == nil {
		return false
	}
	switch kind {
	case ResearchKindEmployees:
		if c.EmployeeCount > 0 {
			return true
		}
	case ResearchKindAverageAge:
		if c.AverageAge > 0 {
			return true
		}
	}
	fields := kindFactFields[kind]
	for _, f := range facts {
		for _, field := range fields {
			if f.Field == field && strings.TrimSpace(f.Value) != "" {
				return true
			}
		}
	}
	return false
}

// ResearchOnDemandSearcher は SearchLiteThenParse 相当。テストで差し替える。
type ResearchOnDemandSearcher interface {
	SearchLiteThenParse(ctx context.Context, searchPrompt, parseSystem, parseUserPrefix string, parseMaxTokens int) (jsonText string, modelsUsed string, err error)
}

type researchOnDemandIndexer interface {
	Enabled() bool
	Index(ctx context.Context, companyID uint, docs []ragclient.ResearchDocument) (ragclient.Usage, error)
}

type researchOnDemandUsage interface {
	ReportProxyUsage(ctx context.Context, u openai.ProxyUsage)
}

// ResearchOnDemandFillService は不足 kind を1回だけ検索して保存する。
type ResearchOnDemandFillService struct {
	research repository.CompanyResearchRepository
	search   ResearchOnDemandSearcher
	indexer  researchOnDemandIndexer
	usage    researchOnDemandUsage
	now      func() time.Time
}

func NewResearchOnDemandFillService(research repository.CompanyResearchRepository, llm *companyfetch.LLM, indexer researchOnDemandIndexer, usage researchOnDemandUsage) *ResearchOnDemandFillService {
	return &ResearchOnDemandFillService{
		research: research,
		search:   llm,
		indexer:  indexer,
		usage:    usage,
		now:      time.Now,
	}
}

// NewTestResearchOnDemandFillService は単体テスト用。
func NewTestResearchOnDemandFillService(research repository.CompanyResearchRepository, search ResearchOnDemandSearcher) *ResearchOnDemandFillService {
	return &ResearchOnDemandFillService{research: research, search: search, now: time.Now}
}

// SetNowForTest は冷却判定の時刻を固定する。
func (s *ResearchOnDemandFillService) SetNowForTest(now func() time.Time) {
	if s != nil && now != nil {
		s.now = now
	}
}

func (s *ResearchOnDemandFillService) SetSearchBudget(budget companyfetch.SearchBudget) {
	if s == nil {
		return
	}
	if llm, ok := s.search.(*companyfetch.LLM); ok && llm != nil {
		llm.Budget = budget
	}
}

// FillMissing は不足 kind だけ検索して保存する。何か保存できたら true。
func (s *ResearchOnDemandFillService) FillMissing(ctx context.Context, company *models.Company, kinds []ResearchFactKind) (bool, error) {
	if s == nil || s.research == nil || s.search == nil || company == nil || len(kinds) == 0 {
		return false, nil
	}
	facts, err := s.research.ListFacts(ctx, company.ID)
	if err != nil {
		return false, err
	}
	docs, err := s.research.ListDocuments(ctx, company.ID)
	if err != nil {
		return false, err
	}
	now := s.now()
	var need []ResearchFactKind
	for _, k := range kinds {
		if companyHasResearchKind(company, facts, k) {
			continue
		}
		if onDemandCooldownActive(docs, k, now) {
			continue
		}
		need = append(need, k)
	}
	if len(need) == 0 {
		return false, nil
	}

	ctx = usagectx.WithFeature(ctx, featureOnDemandFill)
	raw, _, err := s.search.SearchLiteThenParse(ctx,
		onDemandSearchPrompt(company.Name, need),
		onDemandParseSystem,
		onDemandParseUserPrefix(company.Name, need),
		400,
	)
	if err != nil {
		// 失敗でも冷却マーカーを書いて同じ質問で連打課金しない。
		_ = s.markAttempts(ctx, company.ID, need, now)
		log.Printf("[research-ondemand] company=%d search failed: %v", company.ID, err)
		return false, nil
	}

	var parsed struct {
		Facts []struct {
			Field     string `json:"field"`
			Value     string `json:"value"`
			Unit      string `json:"unit"`
			AsOf      string `json:"as_of"`
			SourceURL string `json:"source_url"`
		} `json:"facts"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		obj, extractErr := companyfetch.ExtractJSONObject(raw)
		if extractErr != nil || json.Unmarshal([]byte(obj), &parsed) != nil {
			_ = s.markAttempts(ctx, company.ID, need, now)
			log.Printf("[research-ondemand] company=%d bad json: %v", company.ID, err)
			return false, nil
		}
	}

	allowed := map[string]ResearchFactKind{}
	for _, k := range need {
		for _, f := range kindFactFields[k] {
			allowed[f] = k
		}
	}
	var saved []models.CompanyFact
	var indexedDocs []models.CompanyDocument
	filledKinds := map[ResearchFactKind]bool{}
	for _, row := range parsed.Facts {
		field := strings.TrimSpace(row.Field)
		value := strings.TrimSpace(row.Value)
		if value == "" || value == "0" {
			continue
		}
		kind, ok := allowed[field]
		if !ok {
			continue
		}
		unit := strings.TrimSpace(row.Unit)
		if unit == "" {
			unit = defaultUnitForField(field)
		}
		var asOf *time.Time
		if t, ok := parseOnDemandAsOf(row.AsOf); ok {
			asOf = &t
		}
		fact := models.CompanyFact{
			CompanyID:  company.ID,
			Field:      field,
			Value:      value,
			Unit:       unit,
			SourceType: models.ResearchSourceWebSearch,
			SourceURL:  strings.TrimSpace(row.SourceURL),
			AsOf:       asOf,
			FetchedAt:  now,
		}
		saved = append(saved, fact)
		filledKinds[kind] = true

		body := factLabel(fact)
		sum := sha256.Sum256([]byte(body))
		title := factLabels[field]
		if title == "" {
			title = field
		}
		doc := &models.CompanyDocument{
			CompanyID:   company.ID,
			SourceType:  models.ResearchSourceWebSearch,
			SourceRef:   onDemandSourceRefPrefix + string(kind),
			Title:       company.Name + " " + title,
			URL:         fact.SourceURL,
			AsOf:        asOf,
			FetchedAt:   now,
			ContentHash: hex.EncodeToString(sum[:]),
			Body:        body,
		}
		changed, upsertErr := s.research.UpsertDocument(ctx, doc)
		if upsertErr != nil {
			return false, upsertErr
		}
		if changed && doc.ID != 0 {
			indexedDocs = append(indexedDocs, *doc)
		}
	}
	if len(saved) == 0 {
		_ = s.markAttempts(ctx, company.ID, need, now)
		return false, nil
	}
	if err := s.research.UpsertFacts(ctx, saved); err != nil {
		return false, err
	}
	// 取れなかった kind だけ冷却（取れた kind は本文ドキュメントの FetchedAt で冷却）。
	var missed []ResearchFactKind
	for _, k := range need {
		if !filledKinds[k] {
			missed = append(missed, k)
		}
	}
	if len(missed) > 0 {
		_ = s.markAttempts(ctx, company.ID, missed, now)
	}
	s.indexDocs(ctx, company.ID, indexedDocs)
	return true, nil
}

func (s *ResearchOnDemandFillService) markAttempts(ctx context.Context, companyID uint, kinds []ResearchFactKind, now time.Time) error {
	for _, k := range kinds {
		body := fmt.Sprintf("ondemand_fill_attempt kind=%s at=%s", k, now.UTC().Format(time.RFC3339Nano))
		sum := sha256.Sum256([]byte(body))
		_, err := s.research.UpsertDocument(ctx, &models.CompanyDocument{
			CompanyID:   companyID,
			SourceType:  models.ResearchSourceWebSearch,
			SourceRef:   onDemandSourceRefPrefix + string(k),
			Title:       "企業研究AI オンデマンド取得",
			FetchedAt:   now,
			ContentHash: hex.EncodeToString(sum[:]),
			Body:        body,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *ResearchOnDemandFillService) indexDocs(ctx context.Context, companyID uint, docs []models.CompanyDocument) {
	if s.indexer == nil || !s.indexer.Enabled() || len(docs) == 0 {
		return
	}
	payload := make([]ragclient.ResearchDocument, 0, len(docs))
	for _, d := range docs {
		if d.ID == 0 || strings.HasPrefix(d.Body, "ondemand_fill_attempt") {
			continue
		}
		payload = append(payload, toResearchDocument(d))
	}
	if len(payload) == 0 {
		return
	}
	began := time.Now()
	usage, err := s.indexer.Index(ctx, companyID, payload)
	if err != nil {
		log.Printf("[research-ondemand] index company=%d: %v", companyID, err)
		return
	}
	if s.usage != nil && usage.Calls > 0 {
		s.usage.ReportProxyUsage(usagectx.WithFeature(ctx, featureResearchIndex), openai.ProxyUsage{
			Model: usage.Model, PromptTokens: usage.PromptTokens, Latency: time.Since(began),
		})
	}
	if err := s.research.MarkIndexed(ctx, docs, time.Now()); err != nil {
		log.Printf("[research-ondemand] mark indexed company=%d: %v", companyID, err)
	}
}

func onDemandCooldownActive(docs []models.CompanyDocument, kind ResearchFactKind, now time.Time) bool {
	ref := onDemandSourceRefPrefix + string(kind)
	cutoff := now.Add(-time.Duration(onDemandCooldownDays) * 24 * time.Hour)
	for _, d := range docs {
		if d.SourceType == models.ResearchSourceWebSearch && d.SourceRef == ref && d.FetchedAt.After(cutoff) {
			return true
		}
	}
	return false
}

func defaultUnitForField(field string) string {
	switch field {
	case "employees_consolidated", "employees_single":
		return "人"
	case "average_age_single":
		return "歳"
	case "average_salary_single":
		return "円"
	case "net_sales_consolidated", "net_sales_single":
		return "円"
	}
	return ""
}

func parseOnDemandAsOf(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006年1月2日", "2006年01月02日"} {
		if t, err := time.ParseInLocation(layout, s, jst); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func onDemandSearchPrompt(companyName string, kinds []ResearchFactKind) string {
	labels := make([]string, 0, len(kinds))
	for _, k := range kinds {
		switch k {
		case ResearchKindEmployees:
			labels = append(labels, "従業員数（連結または単体）")
		case ResearchKindAverageAge:
			labels = append(labels, "平均年齢")
		case ResearchKindAverageSalary:
			labels = append(labels, "平均年間給与")
		case ResearchKindNetSales:
			labels = append(labels, "売上高")
		}
	}
	return fmt.Sprintf("%s の %s 有価証券報告書 OR 公式発表", companyName, strings.Join(labels, "・"))
}

const onDemandParseSystem = `あなたは就職向け企業データの抽出器です。検索結果に明示された数字だけを JSON で返してください。
推測や一般知識で埋めないでください。見つからなければ facts は空配列にしてください。
field は次のいずれかだけ: employees_consolidated, employees_single, average_age_single, average_salary_single, net_sales_consolidated, net_sales_single。
出力は JSON のみ: {"facts":[{"field":"...","value":"数字だけ","unit":"人|歳|円","as_of":"YYYY-MM-DD","source_url":"https://..."}]}`

func onDemandParseUserPrefix(companyName string, kinds []ResearchFactKind) string {
	return fmt.Sprintf("%s について、次の項目があれば抽出してください: %v", companyName, kinds)
}
