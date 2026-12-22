package repositories

// 面接の日程調整（SOCAIAGENT-923）。

import (
	"context"
	"errors"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SchedulingRepository struct {
	db *gorm.DB
}

func NewSchedulingRepository(db *gorm.DB) *SchedulingRepository {
	return &SchedulingRepository{db: db}
}

// Settings は企業の面接を入れてよい時間帯を返す。行が無ければ nil（既定値を使う）。
func (r *SchedulingRepository) Settings(ctx context.Context, companyID uint) (*models.CompanySchedulingSetting, error) {
	var s models.CompanySchedulingSetting
	err := r.db.WithContext(ctx).Where("company_id = ?", companyID).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveSettings は時間帯を保存する（あれば上書き）。
func (r *SchedulingRepository) SaveSettings(ctx context.Context, s *models.CompanySchedulingSetting) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		DoUpdates: clause.AssignmentColumns([]string{"weekdays", "start_minute", "end_minute", "time_zone", "updated_at"}),
	}).Create(s).Error
}

// CreateRequest は依頼と候補を保存する。同じ応募のまだ確定していない依頼は取り消す（古いリンクから確定させない）。
func (r *SchedulingRepository) CreateRequest(ctx context.Context, req *models.SchedulingRequest, slots []models.SchedulingSlot) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.SchedulingRequest{}).
			Where("application_id = ? AND status = ?", req.ApplicationID, models.SchedulingStatusOpen).
			Updates(map[string]any{"status": models.SchedulingStatusCancelled, "updated_at": req.CreatedAt}).Error; err != nil {
			return err
		}
		if err := tx.Create(req).Error; err != nil {
			return err
		}
		for i := range slots {
			slots[i].RequestID = req.ID
		}
		return tx.Create(&slots).Error
	})
}

// FindRequestByTokenHash はリンクのトークンから依頼を返す。無ければ nil。
func (r *SchedulingRepository) FindRequestByTokenHash(ctx context.Context, tokenHash string) (*models.SchedulingRequest, error) {
	var req models.SchedulingRequest
	err := r.db.WithContext(ctx).Where("token_hash = ?", tokenHash).Take(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// FindRequest は依頼を返す。無ければ nil。
func (r *SchedulingRepository) FindRequest(ctx context.Context, id uint) (*models.SchedulingRequest, error) {
	var req models.SchedulingRequest
	err := r.db.WithContext(ctx).Where("id = ?", id).Take(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// ListSlots は候補を日時順に返す。
func (r *SchedulingRepository) ListSlots(ctx context.Context, requestID uint) ([]models.SchedulingSlot, error) {
	var slots []models.SchedulingSlot
	err := r.db.WithContext(ctx).Where("request_id = ?", requestID).Order("start_at, id").Find(&slots).Error
	return slots, err
}

// LatestRequest は応募の最新の依頼を返す。無ければ nil。
func (r *SchedulingRepository) LatestRequest(ctx context.Context, applicationID uint) (*models.SchedulingRequest, error) {
	var req models.SchedulingRequest
	err := r.db.WithContext(ctx).Where("application_id = ?", applicationID).Order("id DESC").Take(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// WithInterviewerLock は面接官の連携の行を FOR UPDATE で押さえたまま fn を実行する。
// 同じ面接官を含む確定を1件ずつにして、空きの確認と予定の作成の間に別の確定が割り込まないようにする。
// id の昇順で押さえるので、面接官の組み合わせが違う確定どうしでもデッドロックしない。
//
// ponytail: 押さえている間に Google API を呼ぶ（1件あたり数秒）。面接官ごとの確定が多い規模になったら、
// 枠の予約テーブル（面接官×時間の UNIQUE）に替える。
func (r *SchedulingRepository) WithInterviewerLock(ctx context.Context, companyUserIDs []uint, fn func() error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []uint
		if err := tx.Model(&models.CalendarConnection{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("company_user_id IN ?", companyUserIDs).
			Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		return fn()
	})
}

// MarkConfirmed はまだ確定していない依頼を確定にする。他で先に確定・取り消しされていたら false。
func (r *SchedulingRepository) MarkConfirmed(ctx context.Context, requestID, slotID, interviewID uint, eventID string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.SchedulingRequest{}).
		Where("id = ? AND status = ?", requestID, models.SchedulingStatusOpen).
		Updates(map[string]any{
			"status":                 models.SchedulingStatusConfirmed,
			"confirmed_slot_id":      slotID,
			"selection_interview_id": interviewID,
			"calendar_event_id":      eventID,
			"confirmed_at":           now,
			"updated_at":             now,
		})
	return res.RowsAffected == 1, res.Error
}
