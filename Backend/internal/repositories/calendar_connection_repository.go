package repositories

// 企業の面接官のカレンダー連携（SOCAIAGENT-923）。

import (
	"context"
	"errors"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CalendarConnectionRepository struct {
	db *gorm.DB
}

func NewCalendarConnectionRepository(db *gorm.DB) *CalendarConnectionRepository {
	return &CalendarConnectionRepository{db: db}
}

// CreateOAuthState は連携開始時の state を保存する。ついでに期限切れから1日たった行を消す。
func (r *CalendarConnectionRepository) CreateOAuthState(ctx context.Context, st *models.CalendarOAuthState) error {
	db := r.db.WithContext(ctx)
	if err := db.Where("expires_at < ?", st.CreatedAt.Add(-24*time.Hour)).Delete(&models.CalendarOAuthState{}).Error; err != nil {
		return err
	}
	return db.Create(st).Error
}

// ConsumeOAuthState は state を使い捨てで取り出し、認可コードと完了コードを置く。
// 未使用かつ期限内の行だけを条件付き UPDATE で使用済みにする。見つからない・使用済み・期限切れはどれも nil を返す
// （同時に2回来ても、取り出せるのは1回だけ）。拒否されたときは encryptedCode・completionHash を nil で渡す。
func (r *CalendarConnectionRepository) ConsumeOAuthState(ctx context.Context, stateHash string, encryptedCode, completionHash *string, now time.Time) (*models.CalendarOAuthState, error) {
	db := r.db.WithContext(ctx)
	res := db.Model(&models.CalendarOAuthState{}).
		Where("state_hash = ? AND consumed_at IS NULL AND expires_at > ?", stateHash, now).
		Updates(map[string]any{"consumed_at": now, "encrypted_code": encryptedCode, "completion_hash": completionHash})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	var st models.CalendarOAuthState
	if err := db.Where("state_hash = ?", stateHash).Take(&st).Error; err != nil {
		return nil, err
	}
	return &st, nil
}

// TakeCompletion は完了コードを使い捨てで取り出す。未完了かつ期限内の行だけ。無ければ nil。
func (r *CalendarConnectionRepository) TakeCompletion(ctx context.Context, completionHash string, now time.Time) (*models.CalendarOAuthState, error) {
	db := r.db.WithContext(ctx)
	res := db.Model(&models.CalendarOAuthState{}).
		Where("completion_hash = ? AND completed_at IS NULL AND expires_at > ?", completionHash, now).
		Update("completed_at", now)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	var st models.CalendarOAuthState
	if err := db.Where("completion_hash = ?", completionHash).Take(&st).Error; err != nil {
		return nil, err
	}
	return &st, nil
}

// SaveConnection は連携を保存する。解除済みの行があれば、新しい token で連携し直す。
func (r *CalendarConnectionRepository) SaveConnection(ctx context.Context, companyUserID uint, provider, encryptedRefreshToken, scopes string, now time.Time) error {
	row := models.CalendarConnection{
		CompanyUserID:         companyUserID,
		Provider:              provider,
		EncryptedRefreshToken: &encryptedRefreshToken,
		Scopes:                scopes,
		ConnectedAt:           &now,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		DoUpdates: clause.Assignments(map[string]any{
			"encrypted_refresh_token": encryptedRefreshToken,
			"scopes":                  scopes,
			"connected_at":            now,
			"revoked_at":              nil,
			"updated_at":              now,
		}),
	}).Create(&row).Error
}

// FindConnection は連携を返す。行が無ければ nil。
func (r *CalendarConnectionRepository) FindConnection(ctx context.Context, companyUserID uint, provider string) (*models.CalendarConnection, error) {
	var row models.CalendarConnection
	err := r.db.WithContext(ctx).Where("company_user_id = ? AND provider = ?", companyUserID, provider).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// RevokeConnection は token を消して解除済みにする。行が無ければ何もしない。
func (r *CalendarConnectionRepository) RevokeConnection(ctx context.Context, companyUserID uint, provider string, now time.Time) error {
	return r.db.WithContext(ctx).Model(&models.CalendarConnection{}).
		Where("company_user_id = ? AND provider = ?", companyUserID, provider).
		Updates(map[string]any{"encrypted_refresh_token": nil, "revoked_at": now, "updated_at": now}).Error
}
