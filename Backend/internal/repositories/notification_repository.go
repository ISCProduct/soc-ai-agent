package repositories

import (
	"context"
	"errors"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NotificationRepository はアプリ内通知（#2033）の永続化。
// どの操作も user_id で絞り、他人の通知を読んだり既読にしたりできないようにする。
type NotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// Create は通知を1件保存し、新しく作れたら true を返す。同じ (user_id, dedupe_key) がすでにあれば
// 何もせず false を返す（二重通知を防ぐ）。予定の通知のメールは、新しく作れたときだけ送る（SOCAIAGENT-603）。
// 一意制約以外のエラーまで握り潰す INSERT IGNORE は使わない（interview_utterance_repository と同じ方針）。
// MySQL の ON DUPLICATE KEY UPDATE id=id は、値が変わらないので影響行数が 0 になる（ドライバの既定は clientFoundRows=false）。
func (r *NotificationRepository) Create(n *models.Notification) (bool, error) {
	if n.DedupeKey == nil {
		res := r.db.Create(n)
		return res.Error == nil, res.Error
	}
	res := r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "dedupe_key"}},
		DoUpdates: clause.Assignments(map[string]any{"id": gorm.Expr("id")}),
	}).Create(n)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ListForUser は新しい順に最大 limit 件を返す。beforeID が0より大きければ、それより古いものだけ（続きの読み込み）。
func (r *NotificationRepository) ListForUser(userID uint, limit int, beforeID uint) ([]models.Notification, error) {
	return r.list(r.db.Where("user_id = ?", userID), limit, beforeID)
}

// ListUnreadForUser は未読だけを新しい順に最大 limit 件返す。excludeKinds の種類は除く（ホームのお知らせ用）。
func (r *NotificationRepository) ListUnreadForUser(userID uint, limit int, excludeKinds []string) ([]models.Notification, error) {
	q := r.db.Where("user_id = ? AND read_at IS NULL", userID)
	if len(excludeKinds) > 0 {
		q = q.Where("kind NOT IN ?", excludeKinds)
	}
	return r.list(q, limit, 0)
}

func (r *NotificationRepository) list(q *gorm.DB, limit int, beforeID uint) ([]models.Notification, error) {
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var out []models.Notification
	err := q.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// UnreadCount は未読の件数を返す。
func (r *NotificationRepository) UnreadCount(userID uint) (int64, error) {
	var n int64
	err := r.db.Model(&models.Notification{}).Where("user_id = ? AND read_at IS NULL", userID).Count(&n).Error
	return n, err
}

// MarkRead は本人の通知1件を既読にする。本人の通知でなければ（存在しなくても）0件を返す。
func (r *NotificationRepository) MarkRead(userID, id uint, at time.Time) (int64, error) {
	res := r.db.Model(&models.Notification{}).
		Where("id = ? AND user_id = ? AND read_at IS NULL", id, userID).
		Update("read_at", at)
	return res.RowsAffected, res.Error
}

// MarkAllRead は本人の未読をすべて既読にする。
func (r *NotificationRepository) MarkAllRead(userID uint, at time.Time) error {
	return r.db.Model(&models.Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Update("read_at", at).Error
}

// ScheduleEventsBetween は from 以上 to 未満に予定がある予定（締切・面接など）を返す（前日・当日の通知用）。
// 退会手続き中（論理退会済みで、物理削除を待っている）の学生の予定は除く（SOCAIAGENT-603）。
func (r *NotificationRepository) ScheduleEventsBetween(from, to time.Time) ([]models.ScheduleEvent, error) {
	var out []models.ScheduleEvent
	err := r.db.Where("scheduled_at >= ? AND scheduled_at < ?", from, to).
		Where("user_id IN (?)", r.db.Model(&models.User{}).Select("id").Where("withdrawn_at IS NULL")).
		Find(&out).Error
	return out, err
}

// NotificationSettings は学生の予定の通知の設定を返す。行が無ければ初期値（SOCAIAGENT-603）。
func (r *NotificationRepository) NotificationSettings(ctx context.Context, userID uint) (models.NotificationSetting, error) {
	var s models.NotificationSetting
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.DefaultNotificationSetting(userID), nil
	}
	if err != nil {
		return models.NotificationSetting{}, err
	}
	return s, nil
}

// SaveNotificationSettings は学生の予定の通知の設定を保存する（無ければ作り、あれば上書き）。
func (r *NotificationRepository) SaveNotificationSettings(ctx context.Context, s *models.NotificationSetting) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"schedule_day_before", "schedule_same_day", "schedule_email", "updated_at"}),
	}).Create(s).Error
}

// ReminderEmail は予定の通知のメールの宛先と、メール認証が済んでいるかを返す。
// 学生がいない・退会済みなら空文字と false を返す（メールは送らない）。
func (r *NotificationRepository) ReminderEmail(ctx context.Context, userID uint) (string, bool, error) {
	var u models.User
	err := r.db.WithContext(ctx).Select("id", "email", "email_verified_at", "withdrawn_at").Where("id = ?", userID).Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if u.IsWithdrawn() {
		return "", false, nil
	}
	return u.Email, u.EmailVerifiedAt != nil, nil
}
