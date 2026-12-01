package company

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/houjinbangou"
)

// 登記照合（SOCAIAGENT-617 の第1段）。
//
// 学生に見せる企業を、国税庁の法人番号（登記）と照合できたものに絞るため、企業ごとに照合の状態
// （companies.registry_status）を持たせる。絞り込み自体は COMPANY_REGISTRY_GATE を有効にするまで効かない。
//
//   - 対象は有効・ゲスト投稿でない企業。法人番号の無い企業は国税庁に問い合わせず unverified にする
//     （法人番号は fill_corporate_numbers が、商号と所在地で一意に決まったときだけ埋める）
//   - 法人番号がある企業は FindByNumber で登記を引き、ClassifyRegistry で状態を決める。
//     商号が一致したときは、法人種別・閉鎖日・確認日時も保存する（cmd/update-registry-status と同じ3列）
//   - 国税庁 API が失敗したときは状態を変えない（障害で全社を非表示にしない）
//   - 1回の上限は REGISTRY_VERIFY_DAILY_LIMIT（既定300）。前回どこまで見たかを ProgressCursor に持ち、続きから再開する

const registryVerifyTarget = "verify_registry"

// corporateKindForeign は外国会社等の法人種別コード。
const corporateKindForeign = "401"

// registryFinder は houjinbangou.Client が満たす。テストでは偽物に差し替える。
type registryFinder interface {
	Enabled() bool
	FindByNumber(ctx context.Context, corporateNumber string) (*houjinbangou.Corporation, error)
}

// registryWriter は repositories.CompanyRepository が満たす。照合の列だけを書き込む。
type registryWriter interface {
	SaveRegistryCheck(ctx context.Context, id uint, corporateNumber, status, kind string, closedOn, checkedAt *time.Time) (bool, error)
	ResetRegistryStatus(ctx context.Context, id uint) error
}

// SetRegistryFinder は登記照合に使う国税庁APIのクライアントを注入する。
func (s *CrawlService) SetRegistryFinder(f registryFinder) { s.registryFinder = f }

// ClassifyRegistry は、法人番号で引いた登記（corp）から照合の状態を決める。corp が nil なら見つからなかった。
//   - 見つからない・商号が一致しない（法人番号の入力誤りの可能性）・登記が閉鎖されている → unverified
//   - 外国会社等（法人種別 401）→ foreign（裏の取り方が決まるまで verified にしない。PRD の未決事項）
//   - それ以外 → verified
func ClassifyRegistry(companyName string, corp *houjinbangou.Corporation) string {
	switch {
	case corp == nil:
		return models.RegistryStatusUnverified
	case houjinbangou.NormalizeCompanyName(corp.Name) != houjinbangou.NormalizeCompanyName(companyName):
		return models.RegistryStatusUnverified
	case corp.IsClosed():
		return models.RegistryStatusUnverified
	case corp.Kind == corporateKindForeign:
		return models.RegistryStatusForeign
	default:
		return models.RegistryStatusVerified
	}
}

// registryVerifyStats は1回の照合の件数。照合率とあわせてログに残す。
type registryVerifyStats struct {
	tried, verified, foreign, unverified, mismatch, missing, closed, failed, reset int
}

func (st registryVerifyStats) rate() float64 {
	if st.tried == 0 {
		return 0
	}
	return float64(st.verified) / float64(st.tried)
}

// executeVerifyRegistry は企業の登記を上限まで照合し、照合の状態を更新する。
func (s *CrawlService) executeVerifyRegistry(source *models.CrawlSource) error {
	if s.registryFinder == nil || !s.registryFinder.Enabled() {
		return fmt.Errorf("法人番号APIが設定されていません（HOUJIN_BANGOU_APP_ID）")
	}
	writer, ok := s.companyRepo.(registryWriter)
	if !ok {
		return fmt.Errorf("企業リポジトリが登記照合の書き込みに対応していません")
	}
	var after uint64 // 0 なら先頭から
	if source.ProgressCursor != "" {
		after, _ = strconv.ParseUint(source.ProgressCursor, 10, 64)
	}
	limit := config.RegistryVerifyDailyLimit()
	var st registryVerifyStats
	var lastTried uint
	// SOCAIAGENT-656: forEachActiveCompanyPage は企業ごとに期限付き ctx を渡す
	err := s.forEachActiveCompanyPage(200, func(ctx context.Context, c models.Company) error {
		if c.IsGuestEntry || (after != 0 && uint64(c.ID) >= after) {
			return nil
		}
		number := strings.TrimSpace(c.CorporateNumber)
		if !houjinbangou.ValidateNumber(number) {
			// 国税庁に問い合わせない（上限に数えない）。照合済みのまま法人番号が消えた・壊れた企業を戻す
			if c.RegistryStatus == "" || c.RegistryStatus == models.RegistryStatusUnverified {
				return nil // 列の既定値は unverified（空は読み込みの都合で値が入っていないだけ）
			}
			var err error
			if number == "" {
				err = writer.ResetRegistryStatus(ctx, c.ID)
			} else {
				_, err = writer.SaveRegistryCheck(ctx, c.ID, c.CorporateNumber, models.RegistryStatusUnverified, "", nil, nil)
			}
			if err != nil {
				return err
			}
			st.reset++
			return nil
		}
		if st.tried >= limit {
			return nil
		}
		st.tried++
		lastTried = c.ID
		corp, err := s.registryFinder.FindByNumber(ctx, number)
		if err != nil {
			st.failed++ // 状態は変えない
			return err
		}
		status := ClassifyRegistry(c.Name, corp)
		var kind string
		var closedOn, checkedAt *time.Time
		switch {
		case corp == nil:
			st.missing++
		case houjinbangou.NormalizeCompanyName(corp.Name) != houjinbangou.NormalizeCompanyName(c.Name):
			st.mismatch++ // 商号が一致しない。法人番号の誤りかもしれないので、登記の事実は書かない
		default:
			now := time.Now()
			kind, checkedAt = corp.Kind, &now
			if corp.IsClosed() {
				st.closed++
				if d, perr := time.Parse("2006-01-02", strings.TrimSpace(corp.CloseDate)); perr == nil {
					closedOn = &d
				}
			}
		}
		switch status {
		case models.RegistryStatusVerified:
			st.verified++
		case models.RegistryStatusForeign:
			st.foreign++
		default:
			st.unverified++
		}
		if _, err := writer.SaveRegistryCheck(ctx, c.ID, number, status, kind, closedOn, checkedAt); err != nil {
			st.failed++
			return err
		}
		return nil
	}, registryVerifyTarget)
	if st.tried >= limit {
		source.ProgressCursor = strconv.FormatUint(uint64(lastTried), 10)
	} else {
		source.ProgressCursor = "" // 最後まで見たので、次回は先頭（新しく登録された企業）から
	}
	log.Printf("%s: tried=%d verified=%d foreign=%d unverified=%d (mismatch=%d missing=%d closed=%d) failed=%d reset=%d rate=%.3f limit=%d cursor=%q",
		registryVerifyTarget, st.tried, st.verified, st.foreign, st.unverified, st.mismatch, st.missing, st.closed, st.failed, st.reset,
		st.rate(), limit, source.ProgressCursor)
	return err
}

// EnsureRegistryVerifyCrawlSource は登記照合の日次ジョブが無ければ作成する。法人番号APIが設定されていない環境では作らない。
func (s *CrawlService) EnsureRegistryVerifyCrawlSource() {
	if s.registryFinder == nil || !s.registryFinder.Enabled() {
		return
	}
	sources, err := s.repo.ListSources()
	if err != nil {
		log.Printf("ensure %s: list failed: %v", registryVerifyTarget, err)
		return
	}
	for _, src := range sources {
		if src.TargetType == registryVerifyTarget {
			return
		}
	}
	source := &models.CrawlSource{
		Name:         "登記照合の日次更新",
		TargetType:   registryVerifyTarget,
		SourceType:   "manual",
		ScheduleType: "daily",
		ScheduleTime: "04:30", // 法人番号の補完（04:00）で埋まった企業を、同じ日のうちに照合する
		IsActive:     true,
	}
	if err := s.repo.CreateSource(source); err != nil {
		log.Printf("ensure %s: create failed: %v", registryVerifyTarget, err)
	}
}
