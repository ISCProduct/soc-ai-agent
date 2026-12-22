package repositories

// 面接の日程調整（SOCAIAGENT-923）。

import (
	"context"
	"encoding/json"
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

// CreateRequest は依頼と候補を保存する。同じ応募の回答待ちの依頼は取り消す（古いリンクから確定させない）。
// 確定の処理中（confirming）の依頼は取り消さない（Google に予定を作っている途中なので、そのまま確定させる）。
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

var (
	// ErrSchedulingSlotBooked は同じ面接官の確定（処理中を含む）と時間が重なる。
	ErrSchedulingSlotBooked = errors.New("同じ面接官の確定済みの面接と時間が重なります")
	// ErrSchedulingNotOpen は依頼が回答待ちでない（確定済み・処理中・取り消し）。
	ErrSchedulingNotOpen = errors.New("日程調整が回答待ちではありません")
)

// ClaimSlot は学生が選んだ枠を押さえ、依頼を確定の処理中（confirming）にする。
//
// 面接官の連携の行を id 順に FOR UPDATE で押さえたうえで、同じ面接官を含む確定済み・処理中の枠と
// 重ならないことを確かめる（Google の招待の反映を待たずに、二重予約を DB で防ぐ）。
// トランザクションは DB の読み書きだけで閉じる。Google の API はこの後、押さえを持たずに呼ぶ。
// staleBefore より前に処理中になったまま残った依頼（途中でプロセスが止まった）は、押さえていないものとして扱う。
func (r *SchedulingRepository) ClaimSlot(ctx context.Context, requestID uint, interviewerIDs []uint, slot models.SchedulingSlot, now, staleBefore time.Time) error {
	ids, err := json.Marshal(interviewerIDs)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []uint
		if err := tx.Model(&models.CalendarConnection{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("company_user_id IN ?", interviewerIDs).
			Order("id").Pluck("id", &locked).Error; err != nil {
			return err
		}
		// 先に依頼を押さえる（回答待ちでなければここで止める）。重なっていたらトランザクションごと戻す。
		res := tx.Model(&models.SchedulingRequest{}).
			Where("id = ? AND (status = ? OR (status = ? AND updated_at < ?))",
				requestID, models.SchedulingStatusOpen, models.SchedulingStatusConfirming, staleBefore).
			Updates(map[string]any{"status": models.SchedulingStatusConfirming, "confirmed_slot_id": slot.ID, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrSchedulingNotOpen
		}
		var n int64
		if err := tx.Table("scheduling_requests AS r").
			Joins("JOIN scheduling_slots AS s ON s.id = r.confirmed_slot_id").
			Where("r.id <> ?", requestID).
			Where("r.status = ? OR (r.status = ? AND r.updated_at >= ?)",
				models.SchedulingStatusConfirmed, models.SchedulingStatusConfirming, staleBefore).
			Where("JSON_OVERLAPS(r.interviewer_ids, CAST(? AS JSON))", string(ids)).
			Where("s.start_at < ? AND s.end_at > ?", slot.EndAt, slot.StartAt).
			Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrSchedulingSlotBooked
		}
		return nil
	})
}

// ReleaseClaim は確定の途中で失敗した依頼を回答待ちに戻す。
func (r *SchedulingRepository) ReleaseClaim(ctx context.Context, requestID uint, now time.Time) error {
	return r.db.WithContext(ctx).Model(&models.SchedulingRequest{}).
		Where("id = ? AND status = ?", requestID, models.SchedulingStatusConfirming).
		Updates(map[string]any{"status": models.SchedulingStatusOpen, "confirmed_slot_id": nil, "updated_at": now}).Error
}

// FinishConfirm は処理中の依頼を確定にする。処理中でなければ false（押さえが期限切れで他に取られた）。
func (r *SchedulingRepository) FinishConfirm(ctx context.Context, requestID, interviewID uint, eventID string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.SchedulingRequest{}).
		Where("id = ? AND status = ?", requestID, models.SchedulingStatusConfirming).
		Updates(map[string]any{
			"status":                 models.SchedulingStatusConfirmed,
			"selection_interview_id": interviewID,
			"calendar_event_id":      eventID,
			"confirmed_at":           now,
			"updated_at":             now,
		})
	return res.RowsAffected == 1, res.Error
}
