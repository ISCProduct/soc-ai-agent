package company

import (
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"Backend/internal/safego"
)

var companyValidationCacheTTL = 30 * time.Minute

const companyValidationMaxTok = 200
const (
	companyNameValidateLimit = 20
	companyNameSuggestLimit  = 50
)

// 失敗を「存在しない」として30分キャッシュすると、実在企業を不存在に見せる（#1447）。
// 失敗そのものは短時間だけ覚え、同じクエリの web_search を連打しない。
const companyValidationFailureCooldown = 90 * time.Second

func init() {
	companyValidationCacheTTL = time.Duration(config.ValidationCacheTTLMinutes()) * time.Minute
}

// companyLookup は企業実在確認に必要な最小の参照インターフェース。
type companyLookup interface {
	FindByName(name string) (*models.Company, error)
	FindAllActiveNames(q string, limit int) ([]models.CompanyName, error)
}

// CompanyValidationResult は企業実在確認の結果。
type CompanyValidationResult struct {
	Exists         bool     `json:"exists"`
	CanonicalName  string   `json:"canonical_name"`
	CompanyID      *uint    `json:"company_id,omitempty"`
	EvidenceURLs   []string `json:"evidence_urls"`
	Source         string   `json:"source"` // db | web_search | cache
	Confidence     string   `json:"confidence"`
	Description    string   `json:"description,omitempty"`
	Query          string   `json:"query"`
	FromCache      bool     `json:"from_cache"`
	TokensEstimate int      `json:"tokens_estimate,omitempty"`
}

type companyValidationCacheEntry struct {
	result    CompanyValidationResult
	expiresAt time.Time
}

type companyValidationFailureEntry struct {
	err       error
	expiresAt time.Time
}

// CompanyValidationService は DB 優先・必要時のみ軽量 WebSearch で企業の実在を確認する。
type CompanyValidationService struct {
	companyRepo  companyLookup
	openaiClient *openai.Client
	budget       companyfetch.SearchBudget
	flight       *CompanySearchFlight
	mu           sync.RWMutex
	cache        map[string]companyValidationCacheEntry
	failures     map[string]companyValidationFailureEntry
}

func NewCompanyValidationService(companyRepo companyLookup, client *openai.Client) *CompanyValidationService {
	s := &CompanyValidationService{
		companyRepo:  companyRepo,
		openaiClient: client,
		cache:        make(map[string]companyValidationCacheEntry),
		failures:     make(map[string]companyValidationFailureEntry),
	}
	// キャッシュ掃除ループが panic するとプロセスごと落ちる(#1446)。
	safego.Go(s.purgeLoop)
	return s
}

// SetSearchBudget は月次 Search 予算ガードを注入する。
func (s *CompanyValidationService) SetSearchBudget(budget companyfetch.SearchBudget) {
	if s != nil {
		s.budget = budget
	}
}

// SetSearchFlight は企業キー単位の singleflight を注入する。
func (s *CompanyValidationService) SetSearchFlight(flight *CompanySearchFlight) {
	if s != nil {
		s.flight = flight
	}
}

// Validate は企業名の実在を確認する。
// 優先順: メモリキャッシュ → DB 完全一致/部分一致 → OpenAI WebSearch（1クエリ・短文）。
func (s *CompanyValidationService) Validate(ctx context.Context, query string) (*CompanyValidationResult, error) {
	result, err := s.ValidateFromDB(query)
	if err != nil {
		return nil, err
	}
	if result != nil {
		return result, nil
	}

	q := strings.TrimSpace(query)
	searched, err := s.validateWithWebSearch(ctx, q)
	if err != nil {
		return nil, err
	}
	s.putCache(normalizeCompanyKey(q), *searched)
	return searched, nil
}

// ValidateFromDB はメモリキャッシュと DB だけで実在を確認する（Web検索しない）。
//
// 判定できなかった場合は (nil, nil) を返す。呼び出し側は Web検索に進むか、
// 「企業を検索して選択してください」と案内するかを選べる。
//
// 履歴書レビューのようにコストを払いたくない経路から使う（#1124）。
// Web検索での実在確認は1コールあたり約3万入力トークンかかる一方、
// 得られるのは真偽値だけで結果を DB に保存もしないため、
// その後の企業brief取得（完全一致の FindByName）にも当たらず、
// 「一番高い経路が一番中身の薄いレビューを返す」状態になっていた。
func (s *CompanyValidationService) ValidateFromDB(query string) (*CompanyValidationResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &shared.ValidationError{Message: "企業名を入力してください"}
	}
	key := normalizeCompanyKey(q)

	if cached, ok := s.getCache(key); ok {
		cached.FromCache = true
		cached.Source = "cache"
		cached.Query = q
		return &cached, nil
	}

	if s.companyRepo != nil {
		if company, err := s.companyRepo.FindByName(q); err == nil && company != nil {
			id := company.ID
			result := CompanyValidationResult{
				Exists:        true,
				CanonicalName: company.Name,
				CompanyID:     &id,
				EvidenceURLs:  nonEmptyURLs(company.WebsiteURL),
				Source:        "db",
				Confidence:    "high",
				Description:   truncateRunes(models.PublicView(*company).Description, 80), // SOCAIAGENT-827
				Query:         q,
			}
			s.putCache(key, result)
			return &result, nil
		}

		if names, ok := s.activeNames(q, companyNameValidateLimit); ok {
			for _, n := range names {
				if normalizeCompanyKey(n.Name) == key {
					id := n.ID
					result := CompanyValidationResult{
						Exists:        true,
						CanonicalName: n.Name,
						CompanyID:     &id,
						Source:        "db",
						Confidence:    "high",
						Query:         q,
					}
					s.putCache(key, result)
					return &result, nil
				}
			}
			// 部分一致が1件だけなら DB 確定（トークン 0）
			if len(names) == 1 {
				id := names[0].ID
				result := CompanyValidationResult{
					Exists:        true,
					CanonicalName: names[0].Name,
					CompanyID:     &id,
					Source:        "db",
					Confidence:    "medium",
					Query:         q,
				}
				s.putCache(key, result)
				return &result, nil
			}
		}
	}

	// DB では判定できなかった
	return nil, nil
}

// activeNames は DB の企業名を部分一致で引く。失敗しても呼び出し側は Web 確認へ進むが、
// 黙って「DB に無い」扱いになると壊れていても気づけない（SOCAIAGENT-849）ためログに残す。
// 入力の企業名はログに出さない。
func (s *CompanyValidationService) activeNames(q string, limit int) ([]models.CompanyName, bool) {
	names, err := s.companyRepo.FindAllActiveNames(q, limit)
	if err != nil {
		log.Printf("[CompanyValidation] db name search failed err=%v", err)
		return nil, false
	}
	return names, true
}

// SearchCandidates は DB 候補を返し、必要なら WebSearch で実在候補を補完する。
func (s *CompanyValidationService) SearchCandidates(ctx context.Context, query string, includeWebSearch bool) ([]CompanyValidationResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &shared.ValidationError{Message: "検索キーワードを入力してください"}
	}

	var out []CompanyValidationResult
	seen := map[string]struct{}{}

	if s.companyRepo != nil {
		if names, ok := s.activeNames(q, companyNameSuggestLimit); ok {
			limit := 5
			if len(names) < limit {
				limit = len(names)
			}
			for i := 0; i < limit; i++ {
				n := names[i]
				id := n.ID
				key := normalizeCompanyKey(n.Name)
				seen[key] = struct{}{}
				out = append(out, CompanyValidationResult{
					Exists:        true,
					CanonicalName: n.Name,
					CompanyID:     &id,
					Source:        "db",
					Confidence:    "high",
					Query:         q,
				})
			}
		}
	}

	if !includeWebSearch || len(out) > 0 {
		return out, nil
	}

	validated, err := s.Validate(ctx, q)
	if errors.Is(err, usagectx.ErrAIBudgetExceeded) || errors.Is(err, usagectx.ErrAIBudgetUnavailable) {
		// 上限で止めたことを利用者へ伝える。空の結果にすると該当企業なしに見える。
		return out, err
	}
	if err != nil {
		// 失敗を空配列にすると、UI は「検索結果が見つかりません」と出す（#1447）。
		return nil, err
	}
	if validated.Exists {
		key := normalizeCompanyKey(validated.CanonicalName)
		if _, ok := seen[key]; !ok {
			out = append(out, *validated)
		}
	}
	return out, nil
}

func (s *CompanyValidationService) validateWithWebSearch(ctx context.Context, query string) (*CompanyValidationResult, error) {
	key := normalizeCompanyKey(query)
	if err, ok := s.cachedFailure(key); ok {
		return nil, err
	}

	// singleflight の外で利用者ごとに判定する。中で判定すると、待機側の利用者が
	// リーダーの判定結果を共有し、別の学校の上限で止められたりすり抜けたりする。
	if err := usagectx.CheckAIBudget(ctx); err != nil {
		return nil, err
	}
	// 実在確認の Web 検索も企業検索の原価として company_search で記録する。呼び出し元の機能名は保つ（SOCAIAGENT-894）。
	// companyfetch と同じく入口で付ける（#3063 のレビュー）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanySearch)

	run := func() (*CompanyValidationResult, error) {
		if s.budget != nil {
			if err := s.budget.AllowSearch(); err != nil {
				return nil, err
			}
		}

		// 検索キーワードは学生・ゲストの入力。検索クエリになるので囲まずに整える（#1970 のレビュー）
		prompt := fmt.Sprintf(`日本の実在企業かどうかだけを判定してください。推測で企業を作らないでください。
検索対象: 「%s」

次のJSONオブジェクトのみを返してください（説明文不要）:
{"exists":true/false,"canonical_name":"正式な企業名（存在する場合）","evidence_urls":["公式サイト等のURL"],"confidence":"high|medium|low","description":"事業の1行説明"}

exists=false の場合は canonical_name を空文字、evidence_urls を空配列にしてください。`, shared.InlinePromptName(query))

		text, err := s.openaiClient.WebSearchJSON(ctx, prompt, companyValidationMaxTok) // ai-usage: feature set by validateWithWebSearch（この関数の先頭で付けている）
		if err != nil {
			log.Printf("[CompanyValidation] web search failed query=%q err=%s", query, truncateRunes(err.Error(), 300))
			return nil, err
		}

		parsed, parseErr := parseValidationJSON(text)
		if parseErr != nil {
			log.Printf("[CompanyValidation] parse failed query=%q raw=%q err=%v", query, truncateRunes(text, 200), parseErr) // logpolicy:ok 企業情報の検索結果（LLM の出力）で、学生の入力を含まない
			return nil, fmt.Errorf("企業検索の結果を読み取れませんでした")
		}

		parsed.Source = "web_search"
		parsed.Query = query
		parsed.TokensEstimate = companyValidationMaxTok
		if parsed.Exists && strings.TrimSpace(parsed.CanonicalName) == "" {
			parsed.CanonicalName = query
		}
		if parsed.EvidenceURLs == nil {
			parsed.EvidenceURLs = []string{}
		}
		log.Printf("[CompanyValidation] web_search query=%q exists=%v canonical=%q confidence=%s",
			query, parsed.Exists, parsed.CanonicalName, parsed.Confidence)
		return parsed, nil
	}

	finish := func(result *CompanyValidationResult, err error) (*CompanyValidationResult, error) {
		if err != nil {
			s.rememberFailure(key, err)
			return nil, err
		}
		return result, nil
	}

	if s.flight == nil {
		return finish(run())
	}
	v, err := s.flight.Do("validate", key, func() (any, error) {
		return run()
	})
	if err != nil {
		return finish(nil, err)
	}
	if v == nil {
		return &CompanyValidationResult{Exists: false, Source: "web_search", Confidence: "low", Query: query}, nil
	}
	result, _ := v.(*CompanyValidationResult)
	return result, nil
}

func parseValidationJSON(text string) (*CompanyValidationResult, error) {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || end <= start {
		return nil, fmt.Errorf("no json object")
	}
	var parsed CompanyValidationResult
	if err := json.Unmarshal([]byte(text[start:end+1]), &parsed); err != nil {
		return nil, err
	}
	return &parsed, nil
}

func (s *CompanyValidationService) getCache(key string) (CompanyValidationResult, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.cache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return CompanyValidationResult{}, false
	}
	return entry.result, true
}

func (s *CompanyValidationService) purgeLoop() {
	ticker := time.NewTicker(companyValidationCacheTTL)
	defer ticker.Stop()
	for range ticker.C {
		s.purgeExpired()
	}
}

func (s *CompanyValidationService) purgeExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.cache {
		if now.After(v.expiresAt) {
			delete(s.cache, k)
		}
	}
	for k, v := range s.failures {
		if now.After(v.expiresAt) {
			delete(s.failures, k)
		}
	}
}

func (s *CompanyValidationService) cachedFailure(key string) (error, bool) {
	if key == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.failures[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.err, true
}

func (s *CompanyValidationService) rememberFailure(key string, err error) {
	if key == "" || err == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[key] = companyValidationFailureEntry{
		err:       err,
		expiresAt: time.Now().Add(companyValidationFailureCooldown),
	}
}

func (s *CompanyValidationService) putCache(key string, result CompanyValidationResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := result
	cp.FromCache = false
	s.cache[key] = companyValidationCacheEntry{
		result:    cp,
		expiresAt: time.Now().Add(companyValidationCacheTTL),
	}
}

func normalizeCompanyKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsSpace(r) || r == '　' {
			continue
		}
		b.WriteRune(r)
	}
	s := b.String()
	s = strings.ReplaceAll(s, "株式会社", "")
	s = strings.ReplaceAll(s, "(株)", "")
	s = strings.ReplaceAll(s, "（株）", "")
	return s
}

func nonEmptyURLs(url string) []string {
	url = strings.TrimSpace(url)
	if url == "" {
		return []string{}
	}
	return []string{url}
}

func truncateRunes(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "…"
}
