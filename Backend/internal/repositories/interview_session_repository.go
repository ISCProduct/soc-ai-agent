package repositories

import (
	"Backend/internal/models"
	"context"
	"time"

	"gorm.io/gorm"
)

type InterviewSessionRepository struct {
	db *gorm.DB
}

func NewInterviewSessionRepository(db *gorm.DB) *InterviewSessionRepository {
	return &InterviewSessionRepository{db: db}
}

func (r *InterviewSessionRepository) Create(session *models.InterviewSession) error {
	if err := fillOrganizationID(r.db, session.UserID, &session.OrganizationID); err != nil {
		return err
	}
	return r.db.Create(session).Error
}

func (r *InterviewSessionRepository) FindByID(id uint) (*models.InterviewSession, error) {
	var session models.InterviewSession
	if err := r.db.First(&session, id).Error; err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *InterviewSessionRepository) Update(session *models.InterviewSession) error {
	return r.db.Save(session).Error
}

// ListStaleInProgress は startedBefore より前に始まったまま in_progress の面接を、古い順に最大 limit 件返す。
// 離脱・再接続で残った面接を定期処理で閉じるため（SOCAIAGENT-1061）。
func (r *InterviewSessionRepository) ListStaleInProgress(ctx context.Context, startedBefore time.Time, limit int) ([]models.InterviewSession, error) {
	var sessions []models.InterviewSession
	err := r.db.WithContext(ctx).Where("status = ? AND started_at < ? AND deleted_at IS NULL", "in_progress", startedBefore).
		Order("started_at ASC, id ASC").Limit(limit).Find(&sessions).Error
	return sessions, err
}

// MarkFinishedIfInProgress は in_progress のときだけ finished にする。更新できたら true。
// 複数タスクの定期処理や学生の終了と取り合っても、勝った1つだけが枠の返却とレポート投入を行う（SOCAIAGENT-1061）。
func (r *InterviewSessionRepository) MarkFinishedIfInProgress(ctx context.Context, id uint, endedAt time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.InterviewSession{}).
		Where("id = ? AND status = ? AND deleted_at IS NULL", id, "in_progress").
		Updates(map[string]any{"status": "finished", "ended_at": endedAt})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// MarkStartedIfNotFinished は finished でないときだけ in_progress にして開始時刻を入れる。更新できたら true。
// 開始の応答待ち中に終了が入っても、古い状態を保存して in_progress に戻さないため（SOCAIAGENT-1060）。
func (r *InterviewSessionRepository) MarkStartedIfNotFinished(ctx context.Context, id uint, startedAt time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.InterviewSession{}).
		Where("id = ? AND status <> ? AND deleted_at IS NULL", id, "finished").
		Updates(map[string]any{"status": "in_progress", "started_at": startedAt})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *InterviewSessionRepository) ListByUser(userID uint, limit int, offset int) ([]models.InterviewSession, error) {
	var sessions []models.InterviewSession
	query := r.db.Where("user_id = ?", userID).Order("created_at DESC, id DESC") // id で同じ時刻の並びを固定する（SOCAIAGENT-781）
	if limit > 0 {
		query = query.Limit(limit).Offset(offset)
	}
	if err := query.Find(&sessions).Error; err != nil {
		return nil, err
	}
	return sessions, nil
}

// ListAll は全ユーザーの面接セッションを返す(管理画面用)。
// schoolID が非nilの場合は usersとJOINして個別校で絞り込む。
// companyID が非nilの場合は interview_sessions.company_id で絞り込む。
// studentName が空でない場合は学生の氏名の部分一致で絞り込む。
// 返す各行の StudentName には学生の氏名を入れる（出すかどうかは呼び出し側で決める）。
func (r *InterviewSessionRepository) ListAll(limit int, offset int, schoolID *uint, companyID *uint, studentName string) ([]models.InterviewSession, error) {
	var sessions []models.InterviewSession
	// 担当校で絞るときは users を JOIN するので、id はテーブル名で修飾する（SOCAIAGENT-781）
	query := applyInterviewSessionFilters(r.db.Order("interview_sessions.created_at DESC, interview_sessions.id DESC"), schoolID, companyID, studentName)
	if limit > 0 {
		query = query.Limit(limit).Offset(offset)
	}
	if err := query.Find(&sessions).Error; err != nil {
		return nil, err
	}
	if err := fillSessionStudentNames(r.db, sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

// fillSessionStudentNames は sessions の StudentName を、users から1回の問い合わせでまとめて入れる。
func fillSessionStudentNames(db *gorm.DB, sessions []models.InterviewSession) error {
	if len(sessions) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(sessions))
	for i := range sessions {
		ids = append(ids, sessions[i].UserID)
	}
	var users []models.User
	if err := db.Select("id", "name", "email").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return err
	}
	byID := make(map[uint]models.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	for i := range sessions {
		sessions[i].StudentName = byID[sessions[i].UserID].Name
		sessions[i].StudentEmail = byID[sessions[i].UserID].Email
	}
	return nil
}

func (r *InterviewSessionRepository) CountByUser(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&models.InterviewSession{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

// CountSince は指定時刻以降に開始された面接の総数を返す（費用監視用）。
//
// 面接1回ごとに STT / LLM / TTS を叩くため、セッション数がそのまま費用に効く。
func (r *InterviewSessionRepository) CountSince(since time.Time) (int64, error) {
	var count int64
	err := r.db.Model(&models.InterviewSession{}).
		Where("created_at >= ?", since).
		Count(&count).Error
	return count, err
}

func (r *InterviewSessionRepository) CountAll(schoolID *uint, companyID *uint, studentName string) (int64, error) {
	var count int64
	query := applyInterviewSessionFilters(r.db.Model(&models.InterviewSession{}), schoolID, companyID, studentName)
	err := query.Count(&count).Error
	return count, err
}

func applyInterviewSessionFilters(query *gorm.DB, schoolID, companyID *uint, studentName string) *gorm.DB {
	if schoolID != nil || studentName != "" {
		query = query.Joins("JOIN users ON users.id = interview_sessions.user_id")
	}
	if schoolID != nil {
		// 学園一致も要求する（#1675）。素の school_id で絞ると他学園の学生が集計に混ざる。
		query = scopeUsersBySchool(query, schoolID)
	}
	query = scopeUsersByName(query, studentName)
	if companyID != nil {
		query = query.Where("interview_sessions.company_id = ?", *companyID)
	}
	return query
}

func (r *InterviewSessionRepository) ListFinishedByUser(userID uint, limit int) ([]models.InterviewSession, error) {
	var sessions []models.InterviewSession
	query := r.db.Where("user_id = ? AND status = ?", userID, "finished").Order("created_at DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if err := query.Find(&sessions).Error; err != nil {
		return nil, err
	}
	return sessions, nil
}

// UserSessionStat はユーザー単位の集計統計
type UserSessionStat struct {
	UserID        uint
	SessionCount  int64
	LastSessionAt *time.Time
}

// GetUserStatsBatch は指定ユーザーIDリストの終了済みセッション統計を一括取得する
func (r *InterviewSessionRepository) GetUserStatsBatch(userIDs []uint) (map[uint]UserSessionStat, error) {
	type row struct {
		UserID        uint
		SessionCount  int64
		LastSessionAt *time.Time
	}
	var rows []row
	err := r.db.Model(&models.InterviewSession{}).
		Select("user_id, COUNT(*) as session_count, MAX(ended_at) as last_session_at").
		Where("user_id IN ? AND status = ? AND deleted_at IS NULL", userIDs, "finished").
		Group("user_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[uint]UserSessionStat, len(rows))
	for _, r := range rows {
		result[r.UserID] = UserSessionStat(r)
	}
	return result, nil
}

// ListFinishedSessionIDsByUser は指定ユーザーの終了済みセッションIDを返す
func (r *InterviewSessionRepository) ListFinishedSessionIDsByUser(userID uint) ([]uint, error) {
	var sessions []models.InterviewSession
	if err := r.db.Select("id").Where("user_id = ? AND status = ? AND deleted_at IS NULL", userID, "finished").Find(&sessions).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(sessions))
	for i, s := range sessions {
		ids[i] = s.ID
	}
	return ids, nil
}

// ListFinishedSessionIDsByUsers は複数ユーザーの終了済みセッションIDをユーザーIDごとに一括取得する
func (r *InterviewSessionRepository) ListFinishedSessionIDsByUsers(ctx context.Context, userIDs []uint) (map[uint][]uint, error) {
	result := make(map[uint][]uint, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		ID     uint
		UserID uint
	}
	if err := r.db.WithContext(ctx).Model(&models.InterviewSession{}).Select("id, user_id").
		Where("user_id IN ? AND status = ? AND deleted_at IS NULL", userIDs, "finished").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.UserID] = append(result[row.UserID], row.ID)
	}
	return result, nil
}
