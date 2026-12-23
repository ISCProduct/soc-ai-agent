package repositories

import (
	"context"
	"errors"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ScoutRepository はスカウト送信・テンプレート・ブロックを扱う（#1095）。
// 企業向け操作は company_id、学生向け操作は user_id でスコープする。
type ScoutRepository struct {
	db *gorm.DB
}

func NewScoutRepository(db *gorm.DB) *ScoutRepository {
	return &ScoutRepository{db: db}
}

func (r *ScoutRepository) CreateTemplate(t *models.ScoutTemplate) error {
	return r.db.Create(t).Error
}

func (r *ScoutRepository) UpdateTemplate(companyID, id uint, title, body string) error {
	res := r.db.Model(&models.ScoutTemplate{}).
		Where("id = ? AND company_id = ?", id, companyID).
		Updates(map[string]any{"title": title, "body": body})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *ScoutRepository) DeleteTemplate(companyID, id uint) error {
	res := r.db.Where("id = ? AND company_id = ?", id, companyID).
		Delete(&models.ScoutTemplate{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *ScoutRepository) ListTemplates(companyID uint) ([]models.ScoutTemplate, error) {
	items := []models.ScoutTemplate{}
	err := r.db.Where("company_id = ?", companyID).
		Order("id DESC").Find(&items).Error
	return items, err
}

func (r *ScoutRepository) FindTemplate(companyID, id uint) (*models.ScoutTemplate, error) {
	var t models.ScoutTemplate
	err := r.db.Where("id = ? AND company_id = ?", id, companyID).First(&t).Error
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// CreateScoutWithinCooldown は、同一企業から同一学生への直近送信が cooldown 未満なら
// スカウトを作らず残り時間を返す。判定と INSERT は1トランザクションで、
// (company_id, user_id) のロック行を排他ロックしてから行う。
// ロックなしの「読んでから書く」だと、二つのタブからの同時送信が両方履歴なしと見て保存され、
// 24時間クールダウンと重複メールをすり抜ける。
//
// quotas は企業ごとの送信上限（SOCAIAGENT-694）。同じトランザクションで companies の行を
// 先に排他ロックしてから数えるので、同じ企業から別々の学生へ同時に送っても上限を超えない。
// 超えるときは保存せず repository.ErrScoutQuotaExceeded を返す。
// ロック順は companies → scout_send_locks → scouts で固定（逆順で取る処理は無い）。
func (r *ScoutRepository) CreateScoutWithinCooldown(ctx context.Context, s *models.Scout, cooldown time.Duration, now time.Time, quotas []repository.ScoutQuota) (time.Duration, error) {
	if now.IsZero() {
		now = time.Now()
	}
	var remaining time.Duration
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var companyID uint
		if err := tx.Raw("SELECT id FROM companies WHERE id = ? FOR UPDATE", s.CompanyID).Scan(&companyID).Error; err != nil {
			return err
		}
		if companyID == 0 {
			return gorm.ErrRecordNotFound
		}
		// 件数はロック取得後の通常の読み取り。InnoDB の読み取りビューは最初の非ロック読み取りで作られるため、
		// 先にロックを待っていた送信の保存（コミット済み）も数えられる。
		for _, q := range quotas {
			var n int64
			if err := tx.Model(&models.Scout{}).
				Where("company_id = ? AND created_at >= ?", s.CompanyID, q.Since).
				Count(&n).Error; err != nil {
				return err
			}
			if n >= int64(q.Limit) {
				return repository.ErrScoutQuotaExceeded
			}
		}

		lock := models.ScoutSendLock{CompanyID: s.CompanyID, UserID: s.UserID}
		// 行が無い組でも待たせるため、先にロック行を作る（既存なら同じ行を掴む）。
		if err := tx.Clauses(clause.OnConflict{
			DoUpdates: clause.Assignments(map[string]any{
				"company_id": lock.CompanyID,
			}),
		}).Create(&lock).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("company_id = ? AND user_id = ?", s.CompanyID, s.UserID).
			Take(&lock).Error; err != nil {
			return err
		}

		var last models.Scout
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("company_id = ? AND user_id = ?", s.CompanyID, s.UserID).
			Order("created_at DESC, id DESC").
			First(&last).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil {
			elapsed := now.Sub(last.CreatedAt)
			if elapsed < cooldown {
				remaining = cooldown - elapsed
				return nil
			}
		}
		s.CreatedAt = now
		return tx.Create(s).Error
	})
	if err != nil {
		return 0, err
	}
	return remaining, nil
}

func (r *ScoutRepository) ListByCompany(companyID uint, limit, offset int) ([]models.Scout, int64, error) {
	var total int64
	q := r.db.Model(&models.Scout{}).Where("company_id = ?", companyID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []models.Scout{}
	err := q.Preload("JobPosition").Order("id DESC").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (r *ScoutRepository) ListByUser(userID uint, limit, offset int) ([]models.Scout, int64, error) {
	var total int64
	q := r.db.Model(&models.Scout{}).Where("user_id = ?", userID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []models.Scout{}
	err := q.Preload("JobPosition").Order("id DESC").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (r *ScoutRepository) FindByIDForUser(userID, id uint) (*models.Scout, error) {
	var s models.Scout
	err := r.db.Where("id = ? AND user_id = ?", id, userID).First(&s).Error
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *ScoutRepository) UpdateStatusForUser(userID, id uint, fromStatuses []string, toStatus string) error {
	res := r.db.Model(&models.Scout{}).
		Where("id = ? AND user_id = ? AND status IN ?", id, userID, fromStatuses).
		Update("status", toStatus)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// AcceptForUser は学生本人のスカウトを承諾にする。contactSharedAt を渡したときは、
// メール開示の同意日時も同じ UPDATE で残す（承諾だけ通って同意が落ちる状態を作らない）（SOCAIAGENT-897）。
func (r *ScoutRepository) AcceptForUser(ctx context.Context, userID, id uint, fromStatuses []string, contactSharedAt *time.Time) error {
	updates := map[string]any{"status": models.ScoutStatusAccepted}
	if contactSharedAt != nil {
		updates["contact_shared_at"] = *contactSharedAt
	}
	res := r.db.WithContext(ctx).Model(&models.Scout{}).
		Where("id = ? AND user_id = ? AND status IN ?", id, userID, fromStatuses).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SharedContactEmails は自社のスカウトのうち、学生がメール開示に同意したものだけ
// scout_id → メールアドレスを返す（SOCAIAGENT-897）。
// 開示の条件はここで強制する。呼び出し側で消す方式にすると、経路が増えたときに漏れる。
// 条件: 自社のスカウト・承諾済み（辞退に変わったら出さない）・同意あり・ゲストでない・退会していない・
// スカウト公開がオン（氏名の判定 IsVisible / visibleStudents と同じ）・学生ロール・その企業をブロックしていない。
// 公開オフやブロックで企業に出なくなるのは、見せない側に倒すため（同意の記録自体は残る）。
func (r *ScoutRepository) SharedContactEmails(ctx context.Context, companyID uint, scoutIDs []uint) (map[uint]string, error) {
	out := map[uint]string{}
	if companyID == 0 || len(scoutIDs) == 0 {
		return out, nil
	}
	type row struct {
		ScoutID uint
		Email   string
	}
	var rows []row
	err := r.db.WithContext(ctx).Table("scouts AS s").
		Select("s.id AS scout_id, u.email AS email").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.company_id = ? AND s.id IN ? AND s.status = ? AND s.contact_shared_at IS NOT NULL",
			companyID, scoutIDs, models.ScoutStatusAccepted).
		Where("u.withdrawn_at IS NULL AND u.is_guest = ? AND u.allow_scout_visibility = ? AND u.role = ?", false, true, "student").
		Where("NOT EXISTS (SELECT 1 FROM scout_company_blocks b WHERE b.user_id = s.user_id AND b.company_id = s.company_id)").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		if x.Email != "" {
			out[x.ScoutID] = x.Email
		}
	}
	return out, nil
}

// LatestBetween は同一企業→同一学生の直近スカウトを返す（クールダウン判定用）。
func (r *ScoutRepository) LatestBetween(companyID, userID uint) (*models.Scout, error) {
	var s models.Scout
	err := r.db.Where("company_id = ? AND user_id = ?", companyID, userID).
		Order("created_at DESC").First(&s).Error
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// LatestStatusByUsers は自社から指定学生への直近スカウト状態を一括で返す（SOCAIAGENT-918）。
// 未送信の学生はマップに含めない。userIDs が空なら空マップを返す。
func (r *ScoutRepository) LatestStatusByUsers(ctx context.Context, companyID uint, userIDs []uint) (map[uint]string, error) {
	out := map[uint]string{}
	if len(userIDs) == 0 {
		return out, nil
	}
	type row struct {
		UserID uint   `gorm:"column:user_id"`
		Status string `gorm:"column:status"`
	}
	var rows []row
	err := r.db.WithContext(ctx).Raw(`
		SELECT s.user_id, s.status
		FROM scouts AS s
		INNER JOIN (
			SELECT user_id, MAX(id) AS max_id
			FROM scouts
			WHERE company_id = ? AND user_id IN ?
			GROUP BY user_id
		) AS latest ON s.id = latest.max_id
	`, companyID, userIDs).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UserID] = row.Status
	}
	return out, nil
}

func (r *ScoutRepository) IsBlocked(userID, companyID uint) (bool, error) {
	var n int64
	err := r.db.Model(&models.ScoutCompanyBlock{}).
		Where("user_id = ? AND company_id = ?", userID, companyID).
		Count(&n).Error
	return n > 0, err
}

func (r *ScoutRepository) BlockCompany(userID, companyID uint) error {
	b := models.ScoutCompanyBlock{
		UserID:    userID,
		CompanyID: companyID,
		CreatedAt: time.Now(),
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&b).Error
}

// ListBlockedCompanies は学生本人のブロックを、企業名つきでブロックした順に返す（SOCAIAGENT-1019）。
// 企業の列は名前だけを読む。企業の行が無いブロックも落とさず、名前を空で返す。
func (r *ScoutRepository) ListBlockedCompanies(ctx context.Context, userID uint) ([]repository.BlockedCompany, error) {
	var rows []struct {
		CompanyID uint
		Name      *string
	}
	err := r.db.WithContext(ctx).
		Table("scout_company_blocks AS b").
		Select("b.company_id AS company_id, c.name AS name").
		// 論理削除した企業も、行が無いときと同じく名前を空にする（画面では「退会した企業」。SOCAIAGENT-1019 のレビュー）。
		// Table と生の JOIN なので、GORM の論理削除の条件は自動では付かない
		Joins("LEFT JOIN companies AS c ON c.id = b.company_id AND c.deleted_at IS NULL").
		Where("b.user_id = ?", userID).
		Order("b.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]repository.BlockedCompany, 0, len(rows))
	for _, row := range rows {
		name := ""
		if row.Name != nil {
			name = *row.Name
		}
		out = append(out, repository.BlockedCompany{ID: row.CompanyID, Name: name})
	}
	return out, nil
}
