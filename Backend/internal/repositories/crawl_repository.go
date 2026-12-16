package repositories

import (
	"Backend/internal/models"
	"context"
	"time"

	"gorm.io/gorm"
)

type CrawlRepository struct {
	db *gorm.DB
}

func NewCrawlRepository(db *gorm.DB) *CrawlRepository {
	return &CrawlRepository{db: db}
}

func (r *CrawlRepository) ListSources() ([]models.CrawlSource, error) {
	var sources []models.CrawlSource
	err := r.db.Order("created_at desc").Find(&sources).Error
	return sources, err
}

func (r *CrawlRepository) GetSource(id uint) (*models.CrawlSource, error) {
	var source models.CrawlSource
	if err := r.db.First(&source, id).Error; err != nil {
		return nil, err
	}
	return &source, nil
}

// CreateSource はクロール対象を作る。モデルの gorm:"default:..." のある列（is_active・schedule_day）は、gorm が作成時に
// ゼロ値（false・0）を既定値（true・1）に置き換える（Select("*") でも同じ）。止めたまま作ったつもりの取り込みが自動実行され
// AI の費用がかかるので、同じトランザクションで指定した値に書き直す（SOCAIAGENT-1002）。
func (r *CrawlRepository) CreateSource(source *models.CrawlSource) error {
	isActive, scheduleDay := source.IsActive, source.ScheduleDay
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(source).Error; err != nil {
			return err
		}
		if isActive && scheduleDay != 0 {
			return nil
		}
		return tx.Model(source).UpdateColumns(map[string]any{"is_active": isActive, "schedule_day": scheduleDay}).Error
	})
}

func (r *CrawlRepository) UpdateSource(source *models.CrawlSource) error {
	return r.db.Save(source).Error
}

func (r *CrawlRepository) ListDueSources(now time.Time) ([]models.CrawlSource, error) {
	var sources []models.CrawlSource
	err := r.db.
		Where("is_active = ?", true).
		Where("next_run_at IS NOT NULL AND next_run_at <= ?", now).
		Order("next_run_at asc").
		Find(&sources).Error
	return sources, err
}

// ClaimSource は条件付き UPDATE でソースを確保し、next_run_at を now+lease へ先送りする。
// 定期実行（onlyIfDue）は期限到来分だけを確保する。手動実行は next_run_at が (now, now+lease] に
// あるものを他の実行体が確保中とみなし、それ以外を確保する。
// ponytail: 手動実行では、先送り時間内に予定された定期実行も「確保中」と区別できない（409 になる）。区別が要るなら claimed_until 列を足す。
func (r *CrawlRepository) ClaimSource(ctx context.Context, id uint, now time.Time, lease time.Duration, onlyIfDue bool) (bool, error) {
	until := now.Add(lease)
	q := r.db.WithContext(ctx).Model(&models.CrawlSource{})
	if onlyIfDue {
		q = q.Where("id = ? AND next_run_at <= ?", id, now)
	} else {
		q = q.Where("id = ? AND (next_run_at IS NULL OR next_run_at <= ? OR next_run_at > ?)", id, now, until)
	}
	res := q.Update("next_run_at", until)
	return res.RowsAffected == 1, res.Error
}

// ExtendClaim は next_run_at が current（確保・前回延長で自分が書いた値）のままのときだけ until へ延ばす。
// 値が変わっていれば期限切れ後に他の実行体が確保し直したので false を返す。
func (r *CrawlRepository) ExtendClaim(ctx context.Context, id uint, current, until time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.CrawlSource{}).
		Where("id = ? AND next_run_at = ?", id, current).
		Update("next_run_at", until)
	return res.RowsAffected == 1, res.Error
}

func (r *CrawlRepository) CreateRun(run *models.CrawlRun) error {
	return r.db.Create(run).Error
}

func (r *CrawlRepository) UpdateRun(run *models.CrawlRun) error {
	return r.db.Save(run).Error
}

func (r *CrawlRepository) ListRuns(sourceID uint, limit int) ([]models.CrawlRun, error) {
	var runs []models.CrawlRun
	query := r.db.Order("started_at desc")
	if sourceID > 0 {
		query = query.Where("source_id = ?", sourceID)
	}
	if limit > 0 {
		query = query.Limit(limit)
	}
	err := query.Find(&runs).Error
	return runs, err
}

// crawlRunLockName は定期取得の実行権の名前。DB 全体で1つ。
const crawlRunLockName = "crawl_run_due_sources"

// WithRunLock は定期取得を全タスクで1本に絞って fn を実行する（SOCAIAGENT-723）。
//
// 定期取得はバックエンドのプロセス内タイマーで動くため、タスクが2つ起動すると
// 同じソースを二重に実行し、外部APIの呼び出しと費用が倍になる。プロセス内の mutex
// では防げないので MySQL の GET_LOCK で排他する。待たずに諦め、次の周期に回す。
// 解放に失敗しても接続が閉じれば外れる。
func (r *CrawlRepository) WithRunLock(ctx context.Context, fn func()) (bool, error) {
	acquired := false
	err := r.db.WithContext(ctx).Connection(func(tx *gorm.DB) error {
		var got *int
		if err := tx.Raw("SELECT GET_LOCK(?, 0)", crawlRunLockName).Scan(&got).Error; err != nil {
			return err
		}
		if got == nil || *got != 1 {
			return nil
		}
		acquired = true
		defer tx.Exec("SELECT RELEASE_LOCK(?)", crawlRunLockName)
		fn()
		return nil
	})
	return acquired, err
}
