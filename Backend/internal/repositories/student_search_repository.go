package repositories

import (
	"Backend/internal/models"
	"strings"
	"time"

	"gorm.io/gorm"
)

// StudentSearchFilters は企業向け学生検索の絞り込み条件（#1094）。
// ゼロ値のフィールドは条件に含めない（AND結合）。
type StudentSearchFilters struct {
	IndustryID uint   // 希望業界。親業界を指定した場合は直下の子業界も含める
	Location   string // 希望勤務地（部分一致）
	Skill      string // 取得資格・勉強中の資格（部分一致）
	Tag        string // 自社タグ（完全一致）
	UserIDs    []uint // セマンティック検索の結果で絞る場合のみ指定
	Limit      int
	Offset     int
}

// StudentSearchRow は学生一覧の1行。企業に公開してよい項目のみを持つ（メールアドレス等は含めない）。
type StudentSearchRow struct {
	UserID                   uint   `gorm:"column:user_id" json:"user_id"`
	Name                     string `gorm:"column:name" json:"name"`
	SchoolName               string `gorm:"column:school_name" json:"school_name"`
	TargetLevel              string `gorm:"column:target_level" json:"target_level"`
	AvatarURL                string `gorm:"column:avatar_url" json:"avatar_url"`
	CertificationsAcquired   string `gorm:"column:certifications_acquired" json:"certifications_acquired"`
	CertificationsInProgress string `gorm:"column:certifications_in_progress" json:"certifications_in_progress"`
	DesiredLocation          string `gorm:"column:desired_location" json:"desired_location"`
	DesiredIndustryID        *uint  `gorm:"column:desired_industry_id" json:"desired_industry_id,omitempty"`
	DesiredIndustryName      string `gorm:"column:desired_industry_name" json:"desired_industry_name"`
}

type StudentSearchRepository struct {
	db *gorm.DB
}

func NewStudentSearchRepository(db *gorm.DB) *StudentSearchRepository {
	return &StudentSearchRepository{db: db}
}

const defaultStudentSearchLimit = 30
const maxStudentSearchLimit = 100

// scoutVisibleStudentScope は企業への学生情報の公開条件をまとめる（users の別名は u）。
func scoutVisibleStudentScope(q *gorm.DB) *gorm.DB {
	return q.Where("u.allow_scout_visibility = ?", true).
		Where("u.withdrawn_at IS NULL").
		Where("u.role = ?", "student").
		Where("u.is_guest = ?", false)
}

// visibleStudents は「企業に公開してよい学生」の基本条件を組み立てる。
// スカウト公開に同意済み・未退会・学生ロール・非ゲストのみを対象とし、
// 全ての検索経路（一覧/セマンティック検索/詳細）がこの条件を通る。
func (r *StudentSearchRepository) visibleStudents(companyID uint, f StudentSearchFilters) *gorm.DB {
	q := scoutVisibleStudentScope(r.db.Table("users AS u").
		Joins("LEFT JOIN user_preferences AS up ON up.user_id = u.id").
		Joins("LEFT JOIN industries AS i ON i.id = up.desired_industry_id"))

	if f.IndustryID > 0 {
		// 親業界が指定された場合は直下の子業界の希望者も拾う。
		q = q.Where("up.desired_industry_id IN (?)",
			r.db.Table("industries").Select("id").
				Where("id = ? OR parent_id = ?", f.IndustryID, f.IndustryID))
	}
	if s := strings.TrimSpace(f.Location); s != "" {
		q = q.Where("up.desired_location LIKE ?", "%"+escapeLike(s)+"%")
	}
	if s := strings.TrimSpace(f.Skill); s != "" {
		like := "%" + escapeLike(s) + "%"
		q = q.Where("(u.certifications_acquired LIKE ? OR u.certifications_in_progress LIKE ?)", like, like)
	}
	if s := strings.TrimSpace(f.Tag); s != "" {
		// タグは必ず自社(company_id)に限定する。他社のタグ付けは条件に一致しない。
		q = q.Where("EXISTS (?)",
			r.db.Table("company_student_tags AS t").Select("1").
				Where("t.user_id = u.id AND t.company_id = ? AND t.tag_name = ?", companyID, s))
	}
	if f.UserIDs != nil {
		// セマンティック検索の結果が0件のときは空スライスが渡る。
		// その場合 IN () は不正なので、確実に0件になる条件へ落とす。
		if len(f.UserIDs) == 0 {
			return q.Where("1 = 0")
		}
		q = q.Where("u.id IN ?", f.UserIDs)
	}
	return q
}

// Search はフィルタ条件に一致する学生一覧と総件数を返す。
func (r *StudentSearchRepository) Search(companyID uint, f StudentSearchFilters) ([]StudentSearchRow, int64, error) {
	var total int64
	if err := r.visibleStudents(companyID, f).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = defaultStudentSearchLimit
	}
	if limit > maxStudentSearchLimit {
		limit = maxStudentSearchLimit
	}
	offset := max(f.Offset, 0)

	rows := []StudentSearchRow{}
	err := r.identityRedactedSelect(companyID, f).
		Order("u.id DESC").
		Limit(limit).Offset(offset).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// identityRedactedSelect は一覧のSELECT。
// 氏名・学校・写真は、その学生が自社スカウトを承諾した後だけ返す（SOCAIAGENT-474）。
// 承諾前は空文字。応募者一覧の氏名は VisibleStudentNames のまま。
func (r *StudentSearchRepository) identityRedactedSelect(companyID uint, f StudentSearchFilters) *gorm.DB {
	revealed := `EXISTS (
		SELECT 1 FROM scouts AS sc
		WHERE sc.company_id = ? AND sc.user_id = u.id AND sc.status = ?
	)`
	return r.visibleStudents(companyID, f).
		Select(`u.id AS user_id,
			CASE WHEN `+revealed+` THEN u.name ELSE '' END AS name,
			CASE WHEN `+revealed+` THEN u.school_name ELSE '' END AS school_name,
			u.target_level,
			CASE WHEN `+revealed+` THEN u.avatar_url ELSE '' END AS avatar_url,
			u.certifications_acquired, u.certifications_in_progress,
			COALESCE(up.desired_location, '') AS desired_location,
			up.desired_industry_id,
			COALESCE(i.name, '') AS desired_industry_name`,
			companyID, models.ScoutStatusAccepted,
			companyID, models.ScoutStatusAccepted,
			companyID, models.ScoutStatusAccepted,
		)
}

// IsVisible は対象学生が企業に公開されているかを返す（詳細画面の認可に使う）。
func (r *StudentSearchRepository) IsVisible(userID uint) (bool, error) {
	var count int64
	err := r.db.Model(&models.User{}).
		Where("id = ? AND allow_scout_visibility = ? AND withdrawn_at IS NULL AND role = ? AND is_guest = ?",
			userID, true, "student", false).
		Count(&count).Error
	return count > 0, err
}

// IdentityRevealed は、その学生が自社スカウトを承諾済みか。
// 詳細APIの氏名を出すかどうかの判定に使う。
func (r *StudentSearchRepository) IdentityRevealed(companyID, userID uint) (bool, error) {
	var n int64
	err := r.db.Model(&models.Scout{}).
		Where("company_id = ? AND user_id = ? AND status = ?", companyID, userID, models.ScoutStatusAccepted).
		Count(&n).Error
	return n > 0, err
}

// escapeLike は LIKE のワイルドカードをエスケープし、利用者入力で全件一致するのを防ぐ。
func escapeLike(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return r.Replace(s)
}

// CountNewStudents は直近 since 日以内に登録された、自社から見える学生数を返す（#1320）。
//
// 可視性の判定は visibleStudents を必ず通す。ここで条件を書き直すと、
// スカウト可視性に同意していない学生を数えてしまう経路が増える。
func (r *StudentSearchRepository) CountNewStudents(companyID uint, since time.Time) (int64, error) {
	var n int64
	err := r.visibleStudents(companyID, StudentSearchFilters{}).
		Where("u.created_at >= ?", since).
		Count(&n).Error
	return n, err
}

// VisibleStudentNames は指定したユーザーIDのうち、自社から見える学生の氏名を返す（#1320）。
//
// 応募者一覧に氏名を出すために使う。可視性の判定は visibleStudents を通す。
// スカウト公開に同意していない学生はここに現れないため、呼び出し側は
// 「取れなかった＝表示してはいけない」として扱うこと。
//
// 「自社に応募した学生を同意の有無に関わらず見せるか」は #1319 で未決定。
// 決まるまでは既存の同意ルールをそのまま適用する。
func (r *StudentSearchRepository) VisibleStudentNames(companyID uint, userIDs []uint) (map[uint]string, error) {
	if len(userIDs) == 0 {
		return map[uint]string{}, nil
	}
	type row struct {
		UserID uint
		Name   string
	}
	var rows []row
	err := r.visibleStudents(companyID, StudentSearchFilters{}).
		Select("u.id AS user_id, u.name AS name").
		Where("u.id IN ?", userIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[uint]string, len(rows))
	for _, x := range rows {
		out[x.UserID] = x.Name
	}
	return out, nil
}
