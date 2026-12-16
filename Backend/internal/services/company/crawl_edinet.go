package company

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/edinet"
	"Backend/internal/services/houjinbangou"
)

// EDINET の有価証券報告書の取り込み（SOCAIAGENT-726）。設計は DesignDoc SOCAIAGENT-722 §3.6。
//
// 毎日、前回処理した日の翌日から昨日までの書類一覧を見て、一般企業の有価証券報告書のうち
// 法人番号が自社の企業と一致するものだけを取り込む。AI は使わない。
//   - 進み具合は crawl_sources.progress_cursor（最後に処理した日付）に持つ。本番は稼働日しか
//     起動しないため、たまった日をまとめて処理する（1回の上限は EDINET_DAYS_PER_RUN、既定31日）。
//   - 初回はさかのぼって過去 edinetBackfillDays 日分を処理する（有報は年1回なので、決算期がいつでも拾える）。
//   - 当日分は提出が続くので処理せず、昨日までで止める。
//   - 429 を受けたらその日の処理を打ち切り、次回その日から再開する。
//   - 同じ企業の新しい期の有報を既に持っていれば、古い期（遅れて出た訂正など）で上書きしない。
//   - 「関係会社の状況」の表（type=1 のインライン XBRL）から議決権の所有割合を読み、相手が自社の企業と
//     1社に決まる行だけを資本関係として出典つきで保存する（SOCAIAGENT-1001）。

const (
	edinetDailyTarget  = "edinet_daily"
	edinetBackfillDays = 456 // 約15か月
)

var jst = time.FixedZone("JST", 9*60*60)

// errEDINETPermanent は取り直しても直らない失敗（書類の中身が読めないなど）。この書類は飛ばして先へ進む。
var errEDINETPermanent = errors.New("edinet: 書類を読み取れません")

// edinetFetcher は edinet.Client が満たす。テストでは偽物に差し替える。
type edinetFetcher interface {
	Enabled() bool
	ListDocuments(ctx context.Context, date time.Time) ([]edinet.Document, error)
	FetchCSVZip(ctx context.Context, docID string) ([]byte, error)
	FetchXBRLZip(ctx context.Context, docID string) ([]byte, error)
}

// edinetRelationStore は関係会社の保存に使う。repositories.CompanyRelationRepository が満たす。
type edinetRelationStore interface {
	UpsertSourcedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) error
}

// edinetAffiliateLookupMax は1書類で法人番号を引く行数の上限。国税庁 API（1件/秒）を1書類で使い切らない。
const edinetAffiliateLookupMax = 30

// SetEDINETRelationStore は「関係会社の状況」の取り込みに使う保存先を注入する。未設定なら関係会社は取り込まない。
// 相手の会社は法人番号（SetCorporateNumberFinder の国税庁 API）で突き合わせるので、そちらが無効でも取り込まない。
func (s *CrawlService) SetEDINETRelationStore(r edinetRelationStore) {
	s.edinetRelations = r
}

// SetEDINETIngest は EDINET の取り込みに使うクライアントと保存先を注入する。
func (s *CrawlService) SetEDINETIngest(f edinetFetcher, research repository.CompanyResearchRepository) {
	s.edinet = f
	s.researchRepo = research
}

func edinetDaysPerRun() int {
	if v, err := strconv.Atoi(os.Getenv("EDINET_DAYS_PER_RUN")); err == nil && v > 0 {
		return v
	}
	return 31
}

func (s *CrawlService) edinetReady() bool {
	return s.edinet != nil && s.edinet.Enabled() && s.researchRepo != nil
}

// executeEDINETDaily は書類一覧を日付順に処理し、source.ProgressCursor を進める（保存は runSource が行う）。
func (s *CrawlService) executeEDINETDaily(source *models.CrawlSource) error {
	if !s.edinetReady() {
		return fmt.Errorf("EDINET の取り込みが設定されていません（EDINET_API_KEY）")
	}
	ctx := context.Background()
	now := time.Now().In(jst)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jst)
	yesterday := today.AddDate(0, 0, -1)

	start := today.AddDate(0, 0, -edinetBackfillDays)
	if source.ProgressCursor != "" {
		last, err := time.ParseInLocation("2006-01-02", source.ProgressCursor, jst)
		if err != nil {
			return fmt.Errorf("progress_cursor が日付ではありません: %q", source.ProgressCursor)
		}
		start = last.AddDate(0, 0, 1)
	}

	maxDays := edinetDaysPerRun()
	// 関係会社の法人番号の検索結果（社名|住所 → 法人。決まらなければ nil）。同じ実行の中で使い回す。
	lookups := map[string]*houjinbangou.Corporation{}
	var days, matched, ingested, failed int
	for d := start; !d.After(yesterday) && days < maxDays; d = d.AddDate(0, 0, 1) {
		docs, err := s.edinet.ListDocuments(ctx, d)
		if errors.Is(err, edinet.ErrRateLimited) {
			log.Printf("%s: 429 のため %s で打ち切り、次回再開します", edinetDailyTarget, d.Format("2006-01-02"))
			break
		}
		if err != nil {
			return fmt.Errorf("%s の書類一覧: %w", d.Format("2006-01-02"), err)
		}
		stopped := false
		for _, doc := range docs {
			if !doc.IsAnnualReport() {
				continue
			}
			c, err := s.companyRepo.FindByCorporateNumber(doc.JCN)
			if err != nil && !errors.Is(err, repository.ErrNotFound) {
				// DB の一時的な障害を「自社に無い会社」として読み飛ばすと、この書類を二度と拾えない。
				log.Printf("%s: 法人番号での検索に失敗: %v", edinetDailyTarget, err)
				stopped = true
				break
			}
			if c == nil || !c.IsActive {
				continue
			}
			matched++
			switch err := s.ingestEDINETDocument(ctx, c, doc, lookups); {
			case err == nil:
				ingested++
			case errors.Is(err, errEDINETPermanent):
				// 書類の中身が読めないなど、取り直しても直らない失敗は飛ばして先へ進む。
				failed++
				log.Printf("%s: company=%d doc=%s: %v", edinetDailyTarget, c.ID, doc.DocID, err)
			default:
				// 429・通信・DB など、取り直せば直り得る失敗はこの日を進めずに打ち切る。
				failed++
				log.Printf("%s: company=%d doc=%s: %v", edinetDailyTarget, c.ID, doc.DocID, err)
				stopped = true
			}
			if stopped {
				break
			}
		}
		if stopped {
			// この日は途中までなので進めない（次回この日を最初から処理する。取り込み済みは本文が同じなら書かない）。
			log.Printf("%s: %s の途中で打ち切り、次回この日から再開します", edinetDailyTarget, d.Format("2006-01-02"))
			break
		}
		source.ProgressCursor = d.Format("2006-01-02")
		days++
	}
	log.Printf("%s: days=%d matched=%d ingested=%d failed=%d cursor=%s", edinetDailyTarget, days, matched, ingested, failed, source.ProgressCursor)
	if matched > 0 && failed == matched {
		return fmt.Errorf("%s: 対象 %d 件すべての取り込みに失敗しました", edinetDailyTarget, matched)
	}
	return nil
}

// ingestEDINETDocument は1通の有価証券報告書を取得し、数字と文章を保存する。
func (s *CrawlService) ingestEDINETDocument(ctx context.Context, c *models.Company, doc edinet.Document, lookups map[string]*houjinbangou.Corporation) error {
	// 基準日は DATE の列にそのまま入る Local の0時で作る（edinetDate。関係会社の基準日と同じ）。
	asOf := edinetDate(doc.PeriodEnd)
	if newer, err := s.hasNewerEDINETReport(ctx, c.ID, asOf); err != nil {
		return err
	} else if newer {
		return nil
	}

	zipBytes, err := s.edinet.FetchCSVZip(ctx, doc.DocID)
	if err != nil {
		return err
	}
	rep, err := edinet.ParseAnnualReportZip(zipBytes)
	if err != nil {
		return fmt.Errorf("%w: %v", errEDINETPermanent, err)
	}

	now := time.Now()
	label := "有価証券報告書"
	if asOf != nil {
		label = fmt.Sprintf("有価証券報告書（%d年%d月期）", asOf.Year(), asOf.Month())
	}
	for _, sec := range rep.Sections {
		sum := sha256.Sum256([]byte(sec.Body))
		if _, err := s.researchRepo.UpsertDocument(ctx, &models.CompanyDocument{
			CompanyID:   c.ID,
			SourceType:  models.ResearchSourceEDINET,
			SourceRef:   "annual_report:" + sec.Key, // 企業ごとに最新の1通だけを持つ
			Title:       label + " " + sec.Title,
			URL:         doc.ViewerURL(),
			AsOf:        asOf,
			FetchedAt:   now,
			ContentHash: hex.EncodeToString(sum[:]),
			Body:        sec.Body,
		}); err != nil {
			return err
		}
	}
	facts := make([]models.CompanyFact, 0, len(rep.Facts))
	for _, f := range rep.Facts {
		facts = append(facts, models.CompanyFact{
			CompanyID:  c.ID,
			Field:      f.Field,
			Value:      f.Value,
			Unit:       f.Unit,
			SourceType: models.ResearchSourceEDINET,
			SourceURL:  doc.ViewerURL(),
			AsOf:       asOf,
			FetchedAt:  now,
		})
	}
	if err := s.researchRepo.UpsertFacts(ctx, facts); err != nil {
		return err
	}
	return s.ingestEDINETAffiliates(ctx, c, doc, label, now, lookups)
}

// ingestEDINETAffiliates は「関係会社の状況」の行のうち、相手が自社の企業と1社に決まるものを資本関係として保存する。
// 比率は議決権の所有（被所有）割合。親会社・その他の関係会社（被所有）の行は、相手を親として保存する。
// 基準日（source_as_of）は事業年度末。新しい期の値を古い期で上書きしない判定にも使う。
// 次の書類は取り込まない: 基準日を付けられない（事業年度末が無い）、XBRL が無い、訂正有報（訂正前後の表が混ざり得る）、
// 法人番号の API が使えない（相手を確かめられない）。
func (s *CrawlService) ingestEDINETAffiliates(ctx context.Context, c *models.Company, doc edinet.Document, label string, now time.Time, lookups map[string]*houjinbangou.Corporation) error {
	asOf := edinetDate(doc.PeriodEnd)
	if s.edinetRelations == nil || doc.XBRLFlag != "1" || doc.DocTypeCode != "120" || asOf == nil {
		return nil
	}
	if s.numberFinder == nil || !s.numberFinder.Enabled() {
		log.Printf("%s: doc=%s: 法人番号の API キーが無いため関係会社の状況は取り込みません", edinetDailyTarget, doc.DocID)
		return nil
	}
	zipBytes, err := s.edinet.FetchXBRLZip(ctx, doc.DocID)
	if errors.Is(err, edinet.ErrRateLimited) || errors.Is(err, edinet.ErrTransport) {
		// 429・通信の失敗・5xx は取り直せば直り得るので、この日を進めない（文章・数字は本文が同じなら書き直さない）。
		return err
	}
	if err != nil {
		// 404・サイズ超過など、取り直しても直らない失敗は、保存済みの文章・数字を活かして先へ進む。
		log.Printf("%s: doc=%s: 関係会社の状況（type=1）を取得できないため飛ばします", edinetDailyTarget, doc.DocID)
		return nil
	}
	affiliates, dropped, err := edinet.ParseAffiliatesZip(zipBytes)
	if err != nil {
		// 表が読めないだけなら、保存済みの文章・数字を活かして先へ進む。
		log.Printf("%s: doc=%s: 関係会社の状況を読めないため飛ばします", edinetDailyTarget, doc.DocID)
		return nil
	}
	// 被所有の行（親会社・その他の関係会社）は1〜2行しかなく、図の要なので、検索の上限で落とさないよう先に引く。
	slices.SortStableFunc(affiliates, func(x, y edinet.Affiliate) int {
		switch {
		case x.Owned == y.Owned:
			return 0
		case x.Owned:
			return -1
		}
		return 1
	})
	var saved, unmatched, skipped, called int
	for _, a := range affiliates {
		relType, owned, ok := edinetRelationType(a)
		if !ok || !domesticCityAddress(a.Address) {
			skipped++
			continue
		}
		key := a.Name + "|" + a.Address
		corp, cached := lookups[key]
		if !cached {
			if called >= edinetAffiliateLookupMax {
				skipped++
				continue
			}
			called++
			var err error
			if corp, err = s.numberFinder.ResolveCorporateNumber(ctx, a.Name, a.Address); err != nil {
				// 法人番号の API の不調でこの書類を止め続けないよう、残りの行は飛ばして先へ進む。
				log.Printf("%s: doc=%s: 法人番号の検索に失敗したため残りの関係会社を飛ばします", edinetDailyTarget, doc.DocID)
				break
			}
			lookups[key] = corp
		}
		other, err := s.edinetAffiliateCompany(c, corp)
		if err != nil {
			return err
		}
		if other == nil {
			unmatched++
			continue
		}
		parentID, childID := c.ID, other.ID
		if owned {
			parentID, childID = other.ID, c.ID
		}
		ratio := a.Ratio
		if err := s.edinetRelations.UpsertSourcedCapitalRelation(ctx, &models.CompanyRelation{
			ParentID:           &parentID,
			ChildID:            &childID,
			RelationType:       relType,
			Ratio:              &ratio,
			Description:        a.Category,
			SourceType:         models.ResearchSourceEDINET,
			SourceURL:          doc.ViewerURL(),
			SourceTitle:        label + " 関係会社の状況",
			SourceLocator:      "edinet:" + doc.DocID + ":関係会社の状況",
			SourceExcerpt:      a.Excerpt,
			SourceAsOf:         asOf,
			SourceFetchedAt:    &now,
			VerificationStatus: "verified",
			IsActive:           true,
		}); err != nil {
			return err
		}
		saved++
	}
	// 件数と書類 ID だけを出す（社名・比率はログに出さない）。
	log.Printf("%s: company=%d doc=%s affiliates=%d dropped_rows=%d skipped=%d unmatched=%d saved=%d",
		edinetDailyTarget, c.ID, doc.DocID, len(affiliates), dropped, skipped, unmatched, saved)
	return nil
}

// edinetDate は書類一覧の日付（YYYY-MM-DD）を、DATE の列にそのまま入る値にする。
// DB 接続は loc=Local なので、Local の0時で作る（JST の0時で作ると、TZ が UTC の環境では前日として保存される。
// 過去にそうして入った文章・数字の基準日は、マイグレーション 20261216100200 で1日進めて直す）。
func edinetDate(s string) *time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return nil
	}
	return &t
}

// edinetRelationType は表の区分から資本関係の種別と向きを決める。owned なら相手が親。
// 区分と欄の「被所有」が食い違う行・知らない区分の行は保存しない。
func edinetRelationType(a edinet.Affiliate) (relType string, owned, ok bool) {
	switch {
	case strings.HasSuffix(a.Category, "その他の関係会社"):
		return "capital_affiliate", true, a.Owned
	case strings.HasSuffix(a.Category, "親会社"):
		return "capital_subsidiary", true, a.Owned
	case strings.HasSuffix(a.Category, "子会社"):
		return "capital_subsidiary", false, !a.Owned
	case strings.HasSuffix(a.Category, "関連会社"):
		return "capital_affiliate", false, !a.Owned
	}
	return "", false, false
}

// prefecturePrefix は住所の先頭の都道府県。jobpref の一覧は、jobpref のテストがこのパッケージを読むため循環して使えない。
var prefecturePrefix = regexp.MustCompile(`^(北海道|東京都|京都府|大阪府|[^都道府県]{2,3}県)`)

// domesticCityAddress は住所欄が国内の市区町村まで書かれているかを返す。海外・都道府県だけの行は突き合わせない。
func domesticCityAddress(addr string) bool {
	pref := prefecturePrefix.FindString(addr)
	return pref != "" && strings.ContainsAny(addr[len(pref):], "市区町村郡")
}

// edinetAffiliateCompany は法人番号 API で決まった法人（corp）の法人番号を持つ、有効で仮でない企業（提出会社自身を除く）を返す。
// 表に法人番号は載らないので、社名＋住所から法人番号が1件に決まったときだけ corp が非 nil になる。決められなければ nil。
func (s *CrawlService) edinetAffiliateCompany(self *models.Company, corp *houjinbangou.Corporation) (*models.Company, error) {
	if corp == nil {
		return nil, nil
	}
	other, err := s.companyRepo.FindByCorporateNumber(corp.CorporateNumber)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if other == nil || other.ID == self.ID || !other.IsActive || other.IsProvisional {
		return nil, nil
	}
	return other, nil
}

// hasNewerEDINETReport は、この企業について asOf より新しい期の有報を既に持っているかを返す。
func (s *CrawlService) hasNewerEDINETReport(ctx context.Context, companyID uint, asOf *time.Time) (bool, error) {
	if asOf == nil {
		return false, nil
	}
	// 文章は本文が同じだと対象年度（as_of）を更新しないので、毎回書き直す数字の対象年度も見る。
	docs, err := s.researchRepo.ListDocuments(ctx, companyID)
	if err != nil {
		return false, err
	}
	for _, d := range docs {
		if d.SourceType == models.ResearchSourceEDINET && d.AsOf != nil && d.AsOf.After(*asOf) {
			return true, nil
		}
	}
	facts, err := s.researchRepo.ListFacts(ctx, companyID)
	if err != nil {
		return false, err
	}
	for _, f := range facts {
		if f.SourceType == models.ResearchSourceEDINET && f.AsOf != nil && f.AsOf.After(*asOf) {
			return true, nil
		}
	}
	return false, nil
}

// EnsureEDINETDailyCrawlSource は EDINET の日次取り込みジョブが無ければ作成する。
// キーが設定されていない環境では作らない。
func (s *CrawlService) EnsureEDINETDailyCrawlSource() {
	if !s.edinetReady() {
		return
	}
	sources, err := s.repo.ListSources()
	if err != nil {
		log.Printf("ensure %s: list failed: %v", edinetDailyTarget, err)
		return
	}
	for _, src := range sources {
		if src.TargetType == edinetDailyTarget {
			return
		}
	}
	source := &models.CrawlSource{
		Name:         "EDINET 有価証券報告書の日次取り込み",
		TargetType:   edinetDailyTarget,
		SourceType:   "official",
		ScheduleType: "daily",
		ScheduleTime: "05:00", // 法人番号の補完（04:00）の後
		IsActive:     true,
	}
	if err := validateCrawlSource(source); err != nil {
		log.Printf("ensure %s: invalid: %v", edinetDailyTarget, err)
		return
	}
	source.NextRunAt = computeNextRun(time.Now(), source)
	if err := s.repo.CreateSource(source); err != nil {
		log.Printf("ensure %s: create failed: %v", edinetDailyTarget, err)
		return
	}
	log.Printf("ensure %s: created id=%d next_run_at=%v", edinetDailyTarget, source.ID, source.NextRunAt)
}
