package school

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/util"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

var (
	ErrSchoolNotFound = errors.New("school not found")
	// 担当校は学園をまたげない（#1675）。
	ErrMemberOrganizationMismatch = errors.New("member belongs to another organization")
	ErrMemberNotFound             = errors.New("member not found")
	// ErrUserReaderNotConfigured は学園一致チェック用のユーザー参照が注入されていない状態。
	// errors.Is で判定できるようにして、テストが「別の理由のエラー」で緑にならないようにする。
	ErrUserReaderNotConfigured = errors.New("school service is not configured with a user reader")
	ErrSchoolNameRequired      = errors.New("学校名を入力してください")
	ErrSchoolNameTooLong       = errors.New("学校名は255文字以内で入力してください")
	// ErrSchoolNameDuplicate は idx_schools_org_name（学園内で名前が一意）の違反（SOCAIAGENT-984）。
	ErrSchoolNameDuplicate = errors.New("この学園には同じ名前の学校がすでにあります")
	// ErrOrganizationNotFound は存在しない学園への登録（学園の行が無い、または fk_schools_organization の違反）。
	ErrOrganizationNotFound   = repository.ErrOrganizationNotFound
	ErrSchoolOrgRequired      = errors.New("学園を指定してください")
	ErrSchoolAlreadyAssigned  = errors.New("admin already assigned to this school")
	ErrCompanyAlreadyApproved = errors.New("company already approved for this school")
	// ErrInvalidVideoRetention は 30/90/180/期限なし 以外を拒否する。
	ErrInvalidVideoRetention = errors.New("interview video retention must be 30, 90, 180, or unlimited")
)

// UserReader は担当校割当の学園一致チェックに使う最小のユーザー参照（#1675）。
type UserReader interface {
	GetUserByID(id uint) (*models.User, error)
}

// SchoolService は学園(Organization)配下の個別校・担当管理者・企業掲載承認リストを管理する。
type SchoolService struct {
	repo  repository.SchoolRepository
	users UserReader
}

// NewSchoolService は学校サービスを作る。
//
// users は担当校割当（AddMember）の学園一致チェックに使う。AddMember を使わない呼び出し元は
// nil を明示的に渡す（nil のときは AddMember がエラーで止まる = fail-close）。
// 可変長にして省略できるようにすると渡し忘れをコンパイラが拾えないため、位置引数で必須にする。
// 検査を飛ばして割当が通る方が危険なので、未注入を黙って許さない。
func NewSchoolService(repo repository.SchoolRepository, users UserReader) *SchoolService {
	return &SchoolService{repo: repo, users: users}
}

type CreateSchoolInput struct {
	OrganizationID uint
	Name           string
}

// normalizeSchoolName は前後の空白を除き、必須と長さ（DB の size:255）を検証する。
func normalizeSchoolName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", ErrSchoolNameRequired
	}
	if utf8.RuneCountInString(name) > 255 {
		return "", ErrSchoolNameTooLong
	}
	return name, nil
}

// mapSchoolWriteErr は schools への書き込みの制約違反を業務エラーに変える。
// 事前の SELECT ではなく DB の制約で判定するので、同時登録でも 500 にならない。
func mapSchoolWriteErr(err error) error {
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) {
		return err
	}
	switch mysqlErr.Number {
	case 1062:
		return ErrSchoolNameDuplicate
	case 1452:
		return ErrOrganizationNotFound
	}
	return err
}

// ensureNameAvailable は、同じ学園に正規化（util.NormalizeSchoolName）して同じ名前の学校が
// あれば ErrSchoolNameDuplicate を返す。exceptID は名前変更で自分自身を除くため（登録は 0）。
// DB の一意制約は完全一致しか見ないので、空白や「学校法人」の有無だけ違う同名校をここで止める。
// repo は WithOrganizationLock の中のもの（学園の行をロックしたトランザクション）を渡すこと。
// ロックの外で確かめると、同時の登録・名前変更が両方通る。
func ensureNameAvailable(ctx context.Context, repo repository.SchoolRepository, organizationID uint, name string, exceptID uint) error {
	schools, err := repo.ListNamesByOrganization(ctx, organizationID)
	if err != nil {
		return err
	}
	normalized := util.NormalizeSchoolName(name)
	for _, sc := range schools {
		if sc.ID != exceptID && util.NormalizeSchoolName(sc.Name) == normalized {
			return ErrSchoolNameDuplicate
		}
	}
	return nil
}

// Create は学校を登録する。同じ学園への登録・名前変更は学園の行のロックで直列にし、
// その中で正規化した重複を確かめてから書く。学園が無ければ ErrOrganizationNotFound。
func (s *SchoolService) Create(ctx context.Context, input CreateSchoolInput) (*models.School, error) {
	name, err := normalizeSchoolName(input.Name)
	if err != nil {
		return nil, err
	}
	if input.OrganizationID == 0 {
		return nil, ErrSchoolOrgRequired
	}
	days := models.DefaultInterviewVideoRetentionDays
	school := &models.School{
		OrganizationID:              input.OrganizationID,
		Name:                        name,
		Status:                      models.SchoolStatusActive,
		InterviewVideoRetentionDays: &days,
	}
	err = s.repo.WithOrganizationLock(ctx, input.OrganizationID, func(tx repository.SchoolRepository) error {
		if err := ensureNameAvailable(ctx, tx, input.OrganizationID, name, 0); err != nil {
			return err
		}
		return tx.Create(school)
	})
	if err != nil {
		// 完全一致の同名（1062）・学園の外部キー違反（1452）も 4xx にする
		return nil, mapSchoolWriteErr(err)
	}
	return school, nil
}

// CheckName は名前の変更が通るか（形・同じ学園での重複）を、保存せずに確かめる。
// 名前と契約を同時に変えるとき、契約を保存したあとで名前が失敗する部分更新を避けるため、先に呼ぶ。
// ロックの外の確認なので、確認から保存までの間に割り込まれると保存側の確認で弾かれる（そのときは契約だけ保存済みになる）。
func (s *SchoolService) CheckName(ctx context.Context, id uint, rawName string) error {
	name, err := normalizeSchoolName(rawName)
	if err != nil {
		return err
	}
	found, err := s.Get(id)
	if err != nil {
		return err
	}
	return ensureNameAvailable(ctx, s.repo, found.OrganizationID, name, id)
}

// UpdateName は学校の名前だけを変える。学園・状態は変えない（学園をまたぐ付け替えを防ぐ）。
func (s *SchoolService) UpdateName(ctx context.Context, id uint, rawName string) (*models.School, error) {
	name, err := normalizeSchoolName(rawName)
	if err != nil {
		return nil, err
	}
	found, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	var updated *models.School
	err = s.repo.WithOrganizationLock(ctx, found.OrganizationID, func(tx repository.SchoolRepository) error {
		// ロックを取ってから読み直す。ロック前に読んだ値で保存すると、その間の変更を上書きする
		current, err := tx.FindByID(id)
		if err != nil {
			return err
		}
		if current == nil {
			return ErrSchoolNotFound
		}
		if err := ensureNameAvailable(ctx, tx, current.OrganizationID, name, current.ID); err != nil {
			return err
		}
		current.Name = name
		if err := tx.Update(current); err != nil {
			return err
		}
		updated = current
		return nil
	})
	if err != nil {
		return nil, mapSchoolWriteErr(err)
	}
	return updated, nil
}

func (s *SchoolService) Get(id uint) (*models.School, error) {
	school, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if school == nil {
		return nil, ErrSchoolNotFound
	}
	return school, nil
}

// AllowedInterviewVideoRetention は 30/90/180 と、nil（期限なし）だけを認める。
func AllowedInterviewVideoRetention(days *int) bool {
	if days == nil {
		return true
	}
	switch *days {
	case 30, 90, 180:
		return true
	default:
		return false
	}
}

// UpdateInterviewVideoRetention は学校管理者の設定を保存する。nil は期限なし。
// 契約・ドメインの保存（学園の行をロックして保存する）と同時に走っても、古い行で上書きしないよう、
// 名前の変更と同じく学園の行のロックを取り、読み直した最新の行に対して保存する。
func (s *SchoolService) UpdateInterviewVideoRetention(id uint, days *int) (*models.School, error) {
	if !AllowedInterviewVideoRetention(days) {
		return nil, ErrInvalidVideoRetention
	}
	found, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	var updated *models.School
	err = s.repo.WithOrganizationLock(context.Background(), found.OrganizationID, func(tx repository.SchoolRepository) error {
		current, err := tx.FindByID(id)
		if err != nil {
			return err
		}
		if current == nil {
			return ErrSchoolNotFound
		}
		current.InterviewVideoRetentionDays = days
		if err := tx.Update(current); err != nil {
			return err
		}
		updated = current
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// List は学校の一覧。organizationID が nil なら全学園。
func (s *SchoolService) List(organizationID *uint, limit, offset int) ([]models.School, int64, error) {
	return s.repo.List(organizationID, limit, offset)
}

// AddMember は管理者(先生)を学校の担当として割り当てる。
func (s *SchoolService) AddMember(userID, schoolID uint) error {
	school, err := s.repo.FindByID(schoolID)
	if err != nil {
		return err
	}
	if school == nil {
		return ErrSchoolNotFound
	}
	// 担当校は学園をまたげない。またげると、他学園の職員に担当校を割り当てるだけで
	// その学校の学生データへ到達させられる（#1675）。
	if s.users == nil {
		// 未注入のまま割当を通すと学園一致を検査できない。止める方を選ぶ。
		return ErrUserReaderNotConfigured
	}
	member, err := s.users.GetUserByID(userID)
	if err != nil {
		return err
	}
	if member == nil {
		return ErrMemberNotFound
	}
	if member.OrganizationID != school.OrganizationID {
		return ErrMemberOrganizationMismatch
	}
	if err := s.repo.AddMember(&models.AdminSchoolMembership{UserID: userID, SchoolID: schoolID}); err != nil {
		if isDuplicateEntryErr(err) {
			return ErrSchoolAlreadyAssigned
		}
		return err
	}
	return nil
}

// EffectiveSchoolID は、学校が本人の学園に属しているときだけ school_id を返す（#1675）。
//
// users.school_id はプロフィールの学校名（本人の自己申告）から解決される。解決側は
// organization_id で絞り、過去の越境行も migration 000051 で外したが、1件ごとの認可判定を
// データの綺麗さに依存させない。学園が一致しなければ nil =未所属として扱い、担当校ありの
// 管理者・職員には見せない（fail-close）。
func (s *SchoolService) EffectiveSchoolID(organizationID uint, schoolID *uint) (*uint, error) {
	if schoolID == nil {
		return nil, nil
	}
	school, err := s.repo.FindByID(*schoolID)
	if err != nil {
		return nil, err
	}
	if school == nil || school.OrganizationID != organizationID {
		return nil, nil
	}
	return schoolID, nil
}

func (s *SchoolService) RemoveMember(userID, schoolID uint) error {
	return s.repo.RemoveMember(userID, schoolID)
}

// ListAdminSchools は管理者・職員の担当校を返す（担当校が0件なら空）。契約プランの判定に使う（SOCAIAGENT-989）。
func (s *SchoolService) ListAdminSchools(userID uint) ([]models.School, error) {
	return s.repo.ListSchoolsForAdmin(userID)
}

// ResolveAdminAccess はユーザーの担当校一覧（membership）だけを返す。is_admin は見ない。
// 対象ユーザーの担当状況を調べる用途（メンバー管理の相手側確認など）に使う。
// リクエスト主体のスコープ判定には ResolveAccess を使うこと（is_admin を考慮する）。
func (s *SchoolService) ResolveAdminAccess(userID uint) (restricted bool, schoolIDs []uint, err error) {
	schools, err := s.repo.ListSchoolsForAdmin(userID)
	if err != nil {
		return false, nil, err
	}
	if len(schools) == 0 {
		return false, nil, nil
	}
	ids := make([]uint, len(schools))
	for i, sc := range schools {
		ids[i] = sc.ID
	}
	return true, ids, nil
}

// ResolveAccess はリクエスト主体の実効スコープを返す。
//
// 「無制限（restricted=false, 全校閲覧）」は is_admin のときだけ成立する。
// 職員（is_admin=false）は担当校0件でも restricted=true（＝allowedが空＝何も見えない）。
// これを守らないと、担当校未設定の職員が全校の学生PIIを閲覧できてしまう。
func (s *SchoolService) ResolveAccess(isAdmin bool, userID uint) (restricted bool, schoolIDs []uint, err error) {
	schools, err := s.repo.ListSchoolsForAdmin(userID)
	if err != nil {
		return false, nil, err
	}
	if isAdmin && len(schools) == 0 {
		return false, nil, nil // 無制限のプラットフォーム管理者
	}
	ids := make([]uint, len(schools))
	for i, sc := range schools {
		ids[i] = sc.ID
	}
	return true, ids, nil
}

// CanAdminAccessSchool は、対象リソースの学校ID(未割当ならnil)に対してリクエスト主体が
// アクセスしてよいかを判定する。無制限admin(is_admin かつ担当校未割当)は常にtrue。
// それ以外（担当校ありの制限admin・職員）は、targetSchoolIDがnilの場合および担当校一覧に
// 含まれない場合はfalseを返す(fail-closed)。パスパラメータで単一リソースを直接指定する
// エンドポイントで、対象リソースをロードした後に呼び出すことを想定する(#980/#981/#982/#984)。
func (s *SchoolService) CanAdminAccessSchool(isAdmin bool, adminUserID uint, targetSchoolID *uint) (bool, error) {
	restricted, allowedSchoolIDs, err := s.ResolveAccess(isAdmin, adminUserID)
	if err != nil {
		return false, err
	}
	if !restricted {
		return true, nil
	}
	if targetSchoolID == nil {
		return false, nil
	}
	for _, id := range allowedSchoolIDs {
		if id == *targetSchoolID {
			return true, nil
		}
	}
	return false, nil
}

// CanAdminAccessUser は「対象ユーザー」に対する担当校スコープ判定（#1675）。
//
// users.school_id は自己申告の学校名から解決されるため、担当校に含まれていても
// その学校が対象ユーザーの学園のものでなければ通さない（fail-close）。
// 無制限の管理者は学校で絞らないため、学校の引き直しもしない。
// httpapi.EnsureAdminSchoolAccessForUser と面接サービスの所有者判定（SOCAIAGENT-687）が共有する。
func (s *SchoolService) CanAdminAccessUser(isAdmin bool, actorID, targetOrganizationID uint, targetSchoolID *uint) (bool, error) {
	restricted, allowedSchoolIDs, err := s.ResolveAccess(isAdmin, actorID)
	if err != nil {
		return false, err
	}
	if !restricted {
		return true, nil
	}
	// 拒否が確定している場合は学校を引かない。
	if targetSchoolID == nil || !slices.Contains(allowedSchoolIDs, *targetSchoolID) {
		return false, nil
	}
	effective, err := s.EffectiveSchoolID(targetOrganizationID, targetSchoolID)
	if err != nil {
		return false, err
	}
	return effective != nil, nil
}

// ListAccessibleSchools は主体がフィルタUIで選べる学校一覧を返す。
// 担当校がある主体にはその学校群を、無制限(is_admin かつ未割当)管理者には全学校を返す。
// 職員で担当校0件なら空（何も選べない）。
func (s *SchoolService) ListAccessibleSchools(isAdmin bool, userID uint) (restricted bool, schools []models.School, err error) {
	assigned, err := s.repo.ListSchoolsForAdmin(userID)
	if err != nil {
		return false, nil, err
	}
	if len(assigned) > 0 {
		return true, assigned, nil
	}
	if !isAdmin {
		return true, []models.School{}, nil // 職員で担当校なし＝何も見えない
	}
	all, _, err := s.repo.List(nil, 1000, 0)
	if err != nil {
		return false, nil, err
	}
	return false, all, nil
}

func (s *SchoolService) AddCompanyApproval(schoolID, companyID uint) error {
	school, err := s.repo.FindByID(schoolID)
	if err != nil {
		return err
	}
	if school == nil {
		return ErrSchoolNotFound
	}
	if err := s.repo.AddCompanyApproval(&models.SchoolCompanyApproval{SchoolID: schoolID, CompanyID: companyID}); err != nil {
		if isDuplicateEntryErr(err) {
			return ErrCompanyAlreadyApproved
		}
		return err
	}
	return nil
}

func (s *SchoolService) RemoveCompanyApproval(schoolID, companyID uint) error {
	return s.repo.RemoveCompanyApproval(schoolID, companyID)
}

func (s *SchoolService) ListApprovedCompanyIDs(schoolID uint) ([]uint, error) {
	return s.repo.ListApprovedCompanyIDs(schoolID)
}

// isDuplicateEntryErr はMySQLの一意制約違反(Error 1062)かどうかを判定する。
func isDuplicateEntryErr(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
