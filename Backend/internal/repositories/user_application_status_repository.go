package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserApplicationStatusRepository struct {
	db *gorm.DB
}

func NewUserApplicationStatusRepository(db *gorm.DB) *UserApplicationStatusRepository {
	return &UserApplicationStatusRepository{db: db}
}

// Create 応募ステータスを新規作成
func (r *UserApplicationStatusRepository) Create(app *models.UserApplicationStatus) error {
	// Company/User は関連の書き込みを避けるため、保存対象から外す
	return r.db.Omit(clause.Associations).Create(app).Error
}

// FindByUserAndCompany ユーザーIDと企業IDで検索（重複チェック用）
func (r *UserApplicationStatusRepository) FindByUserAndCompany(userID, companyID uint) (*models.UserApplicationStatus, error) {
	var m models.UserApplicationStatus
	err := r.db.Where("user_id = ? AND company_id = ?", userID, companyID).
		Preload("Company").
		First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// FindByID IDで取得
func (r *UserApplicationStatusRepository) FindByID(id uint) (*models.UserApplicationStatus, error) {
	var m models.UserApplicationStatus
	err := r.db.Preload("Company").First(&m, id).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// FindByUserID ユーザーの全応募一覧を取得
func (r *UserApplicationStatusRepository) FindByUserID(userID uint) ([]*models.UserApplicationStatus, error) {
	var ms []*models.UserApplicationStatus
	err := r.db.Where("user_id = ?", userID).
		Preload("Company").
		Order("created_at DESC").
		Find(&ms).Error
	if err != nil {
		return nil, err
	}
	return ms, nil
}

// FindAll 条件を指定して応募一覧を limit/offset 分だけ取得し、条件に合う総件数も返す（管理者向け。§10.5）。
// userID/companyID が 0、status が空文字の場合はその条件で絞り込まない。
// 件数上限が無いと全件を企業情報付きで読むため、呼び出し側で上限を付けた limit を渡す（SOCAIAGENT-739）。
func (r *UserApplicationStatusRepository) FindAll(userID, companyID uint, status string, schoolID *uint, studentName string, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	q := r.db.Model(&models.UserApplicationStatus{})
	// 担当校の絞り込みと氏名検索はどちらも users を使うので、JOIN は1回だけにする。
	if schoolID != nil || studentName != "" {
		q = q.Joins("JOIN users ON users.id = user_application_statuses.user_id")
	}
	// 担当校を持つ管理者(先生)には自校の生徒の応募だけを返す(#1157)。
	// 呼び出し側の検証だけに頼らず、クエリ自体をスコープする。
	if schoolID != nil {
		// 学園一致も要求する。素の school_id で絞ると、学校名を他学園の校名に
		// 書き替えた学生の応募が他学園の職員の一覧に混ざる（#1675）。
		q = scopeUsersBySchool(q, schoolID)
	}
	q = scopeUsersByName(q, studentName)
	if userID != 0 {
		q = q.Where("user_id = ?", userID)
	}
	if companyID != 0 {
		q = q.Where("company_id = ?", companyID)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var ms []*models.UserApplicationStatus
	// 氏名は管理画面の表示用。User 全体（ハッシュ等）は読まず id・name・email だけ取る。
	if err := q.Preload("Company").Preload("User", func(db *gorm.DB) *gorm.DB { return db.Select("id", "name", "email") }).Order("user_application_statuses.created_at DESC, user_application_statuses.id DESC").
		Limit(limit).Offset(offset).Find(&ms).Error; err != nil {
		return nil, 0, err
	}
	return ms, total, nil
}

// FindOwnerSchoolID は応募データを所有するユーザーの学校ID(未所属ならnil)を返す。
// 管理者の担当校スコープ検証に使う(#1157)。応募が存在しない場合は gorm.ErrRecordNotFound。
func (r *UserApplicationStatusRepository) FindOwnerSchoolID(applicationID uint) (*uint, error) {
	var row struct {
		SchoolID *uint
	}
	// 学校は本人の学園に属するものだけ所属校として認める（#1675）。
	// 一覧と違いここは1件ごとの認可判定（応募詳細の閲覧・選考ステータス更新）なので、
	// 素の users.school_id を信じると、学校名を他学園の校名に書き替えた学生の応募を
	// その学校の職員が操作できる。学園が一致しなければ school_id は NULL になり、
	// 未所属（担当校ありの管理者には見せない）と同じ扱いに合流する。
	err := r.db.Model(&models.UserApplicationStatus{}).
		Select("s.id AS school_id").
		Joins("JOIN users ON users.id = user_application_statuses.user_id").
		Joins("LEFT JOIN schools s ON s.id = users.school_id AND s.organization_id = users.organization_id").
		Where("user_application_statuses.id = ?", applicationID).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return row.SchoolID, nil
}

// ErrStatusConflict は読んだ時点の状態から既に変わっていて更新できなかったとき。
// 確認と UPDATE の間に別の人が状態を変えた場合に返る（楽観ロック）。
var ErrStatusConflict = errors.New("status changed by another request")

// UpdateStatus 選考ステータスを更新する。notes が nil ならメモは変更しない（#1084）。
// expectedStatus は呼び出し側が読んだときの値。DB の値が違えば ErrStatusConflict を返す。
func (r *UserApplicationStatusRepository) UpdateStatus(id uint, expectedStatus, status string, notes *string) error {
	return r.UpdateStatusWith(context.Background(), id, expectedStatus, status, notes, nil)
}

// UpdateStatusWith は UpdateStatus に、同じ UPDATE で書く列（不採用の公開日時など）を足したもの。
func (r *UserApplicationStatusRepository) UpdateStatusWith(ctx context.Context, id uint, expectedStatus, status string, notes *string, extra map[string]any) error {
	now := time.Now()
	updates := map[string]any{
		"status":            status,
		"status_updated_at": now,
		"updated_at":        now,
	}
	for k, v := range extra {
		updates[k] = v
	}
	if notes != nil {
		updates["notes"] = *notes
	}
	res := r.db.WithContext(ctx).Model(&models.UserApplicationStatus{}).
		Where("id = ? AND status = ?", id, expectedStatus).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrStatusConflict
	}
	return nil
}

// GetCorrelationByCompany 企業ごとのマッチングスコア×選考通過率の相関データを取得
func (r *UserApplicationStatusRepository) GetCorrelationByCompany(companyID uint) ([]map[string]any, error) {
	type Row struct {
		MatchScore float64
		Status     string
	}
	var rows []Row
	err := r.db.Table("user_application_statuses uas").
		Select("ucm.match_score, uas.status").
		Joins("JOIN user_company_matches ucm ON ucm.id = uas.match_id").
		Where("uas.company_id = ?", companyID).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]map[string]any, len(rows))
	for i, row := range rows {
		result[i] = map[string]any{
			"match_score": row.MatchScore,
			"status":      row.Status,
		}
	}
	return result, nil
}

// GetGlobalCorrelation 全企業横断のマッチングスコア×選考結果相関データ
func (r *UserApplicationStatusRepository) GetGlobalCorrelation() ([]map[string]any, error) {
	type Row struct {
		CompanyID  uint
		MatchScore float64
		Status     string
	}
	var rows []Row
	err := r.db.Table("user_application_statuses uas").
		Select("uas.company_id, ucm.match_score, uas.status").
		Joins("JOIN user_company_matches ucm ON ucm.id = uas.match_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]map[string]any, len(rows))
	for i, row := range rows {
		result[i] = map[string]any{
			"company_id":  row.CompanyID,
			"match_score": row.MatchScore,
			"status":      row.Status,
		}
	}
	return result, nil
}

// LowMatchApplication は「マッチ度が低いのに応募中」の1件（#1028）。
type LowMatchApplication struct {
	UserID      uint    `json:"-"`
	CompanyName string  `json:"company_name"`
	MatchScore  float64 `json:"match_score"`
	Status      string  `json:"status"`
}

// 進行中とみなさない応募ステータス。
// 終了済みの応募まで拾うと「今フォローすべき生徒」が埋もれる。
var terminalApplicationStatuses = []string{"withdrawn", "rejected", "not_applied"}

// FindLowMatchApplicationsByUsers は複数生徒の「低マッチのまま進行中の応募」を1クエリで返す（#1028）。
//
// 教員向け一覧は担当生徒ぶん繰り返し引くため、生徒ごとに問い合わせると
// 即 N+1 になる（FindLatestScoresByUsers と同じ理由）。
//
// threshold 未満のみを対象とし、境界値ちょうどは含めない
// （学生側の needsLowMatchConfirm と揃える。片方だけ <= にすると
// 「学生には確認が出ないのに教員一覧には出る」という食い違いが起きる）。
func (r *UserApplicationStatusRepository) FindLowMatchApplicationsByUsers(
	userIDs []uint, threshold float64, minMatchedAxes int,
) (map[uint][]LowMatchApplication, error) {
	result := map[uint][]LowMatchApplication{}
	if len(userIDs) == 0 {
		return result, nil
	}

	var rows []LowMatchApplication
	err := r.db.Table("user_application_statuses AS a").
		Select("a.user_id AS user_id, c.name AS company_name, m.match_score AS match_score, a.status AS status").
		Joins("JOIN user_company_matches m ON m.id = a.match_id").
		Joins("JOIN companies c ON c.id = a.company_id").
		Where("a.user_id IN ?", userIDs).
		Where("a.status NOT IN ?", terminalApplicationStatuses).
		Where("m.match_score < ?", threshold).
		// 算出軸が少ない行は「低マッチ」ではなく「計測不足」（#1124）。
		// 再計算前の行は matched_axis_count = 0 なので、ここで一緒に除外される。
		Where("m.matched_axis_count >= ?", minMatchedAxes).
		// プロファイルを失った企業のマッチ行は古いスコアのまま残る（#1380）。
		// 学生側の推薦から消えた企業が教員の「低マッチ」一覧にだけ残ると、
		// 学生と教員で見えている数字が食い違う。
		Where(CompanyHasWeightProfileSQL("m.company_id")).
		Order("m.match_score ASC, a.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.UserID] = append(result[row.UserID], row)
	}
	return result, nil
}

// --- 企業ポータル向け（#1320） ---

// FindByCompanyPaged は企業ポータルの応募者一覧。
//
// company_id は呼び出し側がJWTから解決した値のみを渡す。
// クエリパラメータ由来の値を渡してはいけない（他社の応募が見える）。
// 0 を渡すと全社分になってしまうため、ここで明示的に弾く。
//
// 学生名の表示に User を使うので Preload する。
func (r *UserApplicationStatusRepository) FindByCompanyPaged(
	companyID uint, status string, limit, offset int,
) ([]*models.UserApplicationStatus, int64, error) {
	if companyID == 0 {
		return nil, 0, gorm.ErrInvalidValue
	}

	q := r.db.Model(&models.UserApplicationStatus{}).Where("company_id = ?", companyID)
	if status != "" {
		q = q.Where("status = ?", status)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var ms []*models.UserApplicationStatus
	rows := q.Session(&gorm.Session{}).Preload("User").Preload("Company").
		Order("user_application_statuses.created_at DESC, user_application_statuses.id DESC") // SOCAIAGENT-781
	if limit > 0 {
		rows = rows.Limit(limit)
	}
	if offset > 0 {
		rows = rows.Offset(offset)
	}
	if err := rows.Find(&ms).Error; err != nil {
		return nil, 0, err
	}

	return ms, total, nil
}

// CountByCompanyAndStatuses は企業の応募をステータスで数える。
// statuses が空なら全件。ダッシュボードの「未対応」件数に使う。
func (r *UserApplicationStatusRepository) CountByCompanyAndStatuses(
	companyID uint, statuses []string,
) (int64, error) {
	if companyID == 0 {
		return 0, gorm.ErrInvalidValue
	}
	q := r.db.Model(&models.UserApplicationStatus{}).Where("company_id = ?", companyID)
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// CountGroupedByStatus は企業の応募をステータスごとに数える。
// ポータルのパイプライン帯が、一覧を全件読まずに段階別の滞留を出すために使う。
func (r *UserApplicationStatusRepository) CountGroupedByStatus(companyID uint) (map[string]int64, error) {
	if companyID == 0 {
		return nil, gorm.ErrInvalidValue
	}
	type row struct {
		Status string
		Count  int64
	}
	var rows []row
	err := r.db.Model(&models.UserApplicationStatus{}).
		Select("status, COUNT(*) AS count").
		Where("company_id = ?", companyID).
		Group("status").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.Status] = row.Count
	}
	return out, nil
}

// CreateActive は、進行中の応募が無いときだけ応募(status=applied)を作り、
// 紐づくマッチの is_applied を立てる。1トランザクションで行い、片方が失敗したら両方を巻き戻す。
//
// 進行中とは、terminalStatuses 以外のステータス。既にあれば ErrDuplicateActiveApplication。
// 並行リクエストによる競合は、DB の一意制約(active_dedup_key)が最終防御になり、
// その違反も ErrDuplicateActiveApplication で返す。
func (r *UserApplicationStatusRepository) CreateActive(userID, companyID, matchID uint, terminalStatuses []string, scoreSnapshot string) (*models.UserApplicationStatus, error) {
	var created *models.UserApplicationStatus
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 進行中（終了状態でない）の応募が既にあるか確認
		var existing models.UserApplicationStatus
		// 公開日時前の不採用も進行中として数える。学生には進行中に見えているので、
		// 新しい応募ができると不採用が漏れる（SOCAIAGENT-911）。
		findErr := tx.Where("user_id = ? AND company_id = ? AND (status NOT IN ? OR (status = ? AND result_disclose_at > ?))",
			userID, companyID, terminalStatuses, "rejected", time.Now()).
			First(&existing).Error
		switch {
		case findErr == nil:
			return repository.ErrDuplicateActiveApplication
		case errors.Is(findErr, repository.ErrNotFound):
			// 進行中の応募なし。続行
		default:
			return fmt.Errorf("重複チェックエラー: %w", findErr)
		}

		now := time.Now()
		m := &models.UserApplicationStatus{
			UserID:    userID,
			CompanyID: companyID,
			MatchID:   matchID,
			Status:    "applied",
			AppliedAt: &now,

			ScoreSnapshot: scoreSnapshot, // 応募時点のカテゴリ別スコア JSON（#203）
		}
		if createErr := tx.Create(m).Error; createErr != nil {
			if isDuplicateEntryErr(createErr) {
				return repository.ErrDuplicateActiveApplication
			}
			return fmt.Errorf("応募登録エラー: %w", createErr)
		}

		// UserCompanyMatch の IsApplied フラグも更新。失敗時は Create ごとロールバックする
		if markErr := tx.Model(&models.UserCompanyMatch{}).Where("id = ?", matchID).Update("is_applied", true).Error; markErr != nil {
			return fmt.Errorf("マッチのis_applied更新エラー: %w", markErr)
		}

		created = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// RecordStatusEvent は遷移履歴を1行足す。応募本体の成否とは別トランザクション。
func (r *UserApplicationStatusRepository) RecordStatusEvent(ctx context.Context, ev *models.ApplicationStatusEvent) error {
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now()
	}
	return r.db.WithContext(ctx).Create(ev).Error
}

// isDuplicateEntryErr はMySQLの一意制約違反(Error 1062)かどうかを判定する。
func isDuplicateEntryErr(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

// ReplaceHiddenRejection は公開日時前の不採用を、学生の操作（辞退）で置き換える（SOCAIAGENT-911）。
// 公開済み・通知済みになっていたら置き換えない（ErrStatusConflict）。通知の後に辞退で上書きしないため。
func (r *UserApplicationStatusRepository) ReplaceHiddenRejection(ctx context.Context, id uint, status string, now time.Time) error {
	res := r.db.WithContext(ctx).Model(&models.UserApplicationStatus{}).
		Where("id = ? AND status = ? AND status_before_result IS NOT NULL AND result_disclose_at > ?", id, "rejected", now).
		Updates(map[string]any{
			"status":                          status,
			"status_updated_at":               now,
			"updated_at":                      now,
			"status_before_result":            nil,
			"status_updated_at_before_result": nil,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrStatusConflict
	}
	return nil
}

// ClaimDisclosedRejections は公開日時を過ぎた不採用のうち、まだ学生へ通知していないものを取り、
// 不合格前の状態を消して通知済みにする（SOCAIAGENT-911）。
// 条件付き UPDATE で取るので、複数のタスクで同時に走っても1件は1回だけ返す。
func (r *UserApplicationStatusRepository) ClaimDisclosedRejections(ctx context.Context, now time.Time, limit int) ([]*models.UserApplicationStatus, error) {
	var candidates []*models.UserApplicationStatus
	err := r.db.WithContext(ctx).Preload("Company").
		Where("status = ? AND result_disclose_at <= ? AND status_before_result IS NOT NULL", "rejected", now).
		Order("id").Limit(limit).
		Find(&candidates).Error
	if err != nil {
		return nil, err
	}
	claimed := make([]*models.UserApplicationStatus, 0, len(candidates))
	for _, a := range candidates {
		res := r.db.WithContext(ctx).Model(&models.UserApplicationStatus{}).
			Where("id = ? AND status = ? AND status_before_result IS NOT NULL", a.ID, "rejected").
			Updates(map[string]any{"status_before_result": nil, "status_updated_at_before_result": nil})
		if res.Error != nil {
			return claimed, res.Error
		}
		if res.RowsAffected == 1 {
			claimed = append(claimed, a)
		}
	}
	return claimed, nil
}
