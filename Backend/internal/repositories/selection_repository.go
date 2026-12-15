package repositories

// 本選考の選考ステップと面接の予定（SOCAIAGENT-911）。

import (
	"context"
	"errors"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// ErrStageConflict は選考ステップを読んだ後に他の更新が先に入ったことを示す。
var ErrStageConflict = errors.New("選考ステップが他の更新と競合しました")

type SelectionRepository struct {
	db *gorm.DB
}

func NewSelectionRepository(db *gorm.DB) *SelectionRepository {
	return &SelectionRepository{db: db}
}

// ListStages は応募ごとの明細を id 昇順で返す。
func (r *SelectionRepository) ListStages(ctx context.Context, applicationIDs []uint) ([]models.ApplicationStage, error) {
	if len(applicationIDs) == 0 {
		return nil, nil
	}
	var rows []models.ApplicationStage
	err := r.db.WithContext(ctx).Where("application_id IN ?", applicationIDs).Order("id").Find(&rows).Error
	return rows, err
}

// SaveStageMove は今の行の結果を確定し、次の段階の行を足す。
//
// 今の行は「まだ pending のまま」を条件に閉じる。同じ段階の二重登録は UNIQUE で弾く。
// どちらも、読んだ後に他の更新が先に入った場合なので ErrStageConflict を返す。
func (r *SelectionRepository) SaveStageMove(ctx context.Context, applicationID, closeID uint, closeResult string, inserts []models.ApplicationStage, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if closeID != 0 {
			res := tx.Model(&models.ApplicationStage{}).
				Where("id = ? AND application_id = ? AND result = ?", closeID, applicationID, "pending").
				Updates(map[string]any{"result": closeResult, "decided_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return ErrStageConflict
			}
		}
		if len(inserts) == 0 {
			return nil
		}
		if err := tx.Create(&inserts).Error; err != nil {
			if isDuplicateEntryErr(err) {
				return ErrStageConflict
			}
			return err
		}
		return nil
	})
}

// CreateInterview は面接を保存する。学生の所属学園をその時点の値で写す。
func (r *SelectionRepository) CreateInterview(ctx context.Context, iv *models.SelectionInterview, studentUserID uint) error {
	var orgID uint
	db := r.db.WithContext(ctx)
	if err := db.Model(&models.User{}).Select("organization_id").Where("id = ?", studentUserID).Scan(&orgID).Error; err != nil {
		return err
	}
	if orgID == 0 {
		// 所属が分からないまま保存すると、教員の閲覧範囲（後続 PR）で越境しうるため止める。
		return errors.New("学生の所属学園を解決できません")
	}
	iv.OrganizationID = orgID
	return db.Create(iv).Error
}

// ListInterviews は応募ごとの面接を日時順に返す。
func (r *SelectionRepository) ListInterviews(ctx context.Context, applicationIDs []uint) ([]models.SelectionInterview, error) {
	if len(applicationIDs) == 0 {
		return nil, nil
	}
	var rows []models.SelectionInterview
	err := r.db.WithContext(ctx).Where("application_id IN ?", applicationIDs).Order("scheduled_at, id").Find(&rows).Error
	return rows, err
}
