package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
)

// ContactInquiryRepository はお問い合わせの永続化（SOCAIAGENT-895）。
type ContactInquiryRepository struct {
	db *gorm.DB
}

func NewContactInquiryRepository(db *gorm.DB) *ContactInquiryRepository {
	return &ContactInquiryRepository{db: db}
}

// Create は問い合わせを 1 行保存し、採番した ID を q に戻す。
// GORM の既定ロガーは失敗・遅延時に値を埋め込んだ SQL を出すので、値を伏せたロガーで書く
// （名前・メールアドレス・本文をログに残さない）。
func (r *ContactInquiryRepository) Create(ctx context.Context, q *models.ContactInquiry) error {
	return r.db.Session(&gorm.Session{Logger: paramsHiddenLogger{r.db.Logger}}).WithContext(ctx).Create(q).Error
}

// DeleteExpired は未ログイン（user_id が NULL）で cutoff より前に作られた問い合わせを、古い順に最大 limit 件だけ
// 物理削除し、件数を返す（日次の保持期間ジョブ用）。ログイン中の分は退会の物理削除で消える。
// ponytail: created_at に索引が無いので全件を走査する。問い合わせの件数が増えて遅くなったら索引を足す。
func (r *ContactInquiryRepository) DeleteExpired(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	// GORM は Limit(-1) を「上限なし」と解釈するので、0 以下はここで弾く。
	if limit <= 0 {
		return 0, fmt.Errorf("limit は 1 以上を指定してください: %d", limit)
	}
	res := r.db.WithContext(ctx).Where("user_id IS NULL AND created_at < ?", cutoff).
		Order("id").
		Limit(limit).
		Delete(&models.ContactInquiry{})
	return res.RowsAffected, res.Error
}

// paramsHiddenLogger は SQL の値を伏せて（? のまま）出す。出力先とレベルは元のロガーのまま。
// GORM はロガーが ParamsFilter を持てば、ログへ出す前にそれで値を絞る。
// LogMode は埋め込んだロガーのものを使うので、Create の Session で LogMode を呼ぶと伏せなくなる（呼ばないこと）。
type paramsHiddenLogger struct{ logger.Interface }

func (paramsHiddenLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}
