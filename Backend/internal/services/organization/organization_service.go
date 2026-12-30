package organization

import (
	"context"
	"slices"

	"Backend/domain/repository"
	"Backend/internal/entitlement"
	"Backend/internal/models"
	"Backend/internal/repositories"

	"errors"
	"fmt"
	"golang.org/x/net/idna"
	"log"
	"regexp"
	"strings"
	"time"
)

var (
	ErrOrganizationNotFound = errors.New("organization not found")
	ErrSchoolNotFound       = errors.New("school not found")
	ErrMembershipNotFound   = errors.New("membership not found")
	ErrCrossOrganization    = errors.New("cross-organization access denied")
	ErrInvalidOrgRole       = errors.New("invalid organization role")
	ErrInvalidOrgSlug       = errors.New("invalid organization slug")
	ErrOrgSlugTaken         = errors.New("organization slug already taken")
	ErrUserAlreadyInOrg     = errors.New("user already belongs to an organization")
	ErrNameRequired         = errors.New("name is required")
	ErrInvalidOrgStatus     = errors.New("status must be active or disabled")
	ErrOrganizationDisabled = errors.New("organization is disabled")
	ErrInvalidOrgPlan       = errors.New("plan must be free, standard, or pro")
	ErrInvalidContractDate  = errors.New("contract dates must be in YYYY-MM-DD format")
	ErrContractDateRange    = errors.New("contract_end_date must not be before contract_start_date")

	// 学園のメールのドメイン（SOCAIAGENT-987）。管理画面にそのまま見せる。
	ErrInvalidEmailDomain  = errors.New("メールのドメインの形が正しくありません（例: example.ac.jp）")
	ErrEmailDomainsTooLong = errors.New("メールのドメインが多すぎます（合わせて1000文字まで）")
	ErrEmailDomainTaken    = errors.New("このドメインは別の学園で使われています")
)

// emailDomainPattern はメールのドメイン（小文字）。ラベルを1つ以上の「.」でつなぐ。
var emailDomainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,98}[a-z0-9])?$`)

// OrganizationService はテナント（組織）とメンバーシップを管理する。
type OrganizationService struct {
	repo repository.OrganizationRepository
}

func NewOrganizationService(repo repository.OrganizationRepository) *OrganizationService {
	return &OrganizationService{repo: repo}
}

type CreateOrganizationInput struct {
	Name              string
	Slug              string
	Plan              string
	ContractStartDate string
	ContractEndDate   string
}

type UpdateOrganizationInput struct {
	Name              *string
	Status            *string
	Plan              *string
	ContractStartDate *string
	ContractEndDate   *string
	// EmailDomains は学園のメールのドメイン（SOCAIAGENT-987）。nil は変えない。空の配列で消す。
	EmailDomains *[]string
}

type AddMemberInput struct {
	OrganizationID uint
	UserID         uint
	Role           string
}

func (s *OrganizationService) Create(input CreateOrganizationInput) (*models.Organization, error) {
	name := strings.TrimSpace(input.Name)
	slug := repositories.NormalizeOrgSlug(input.Slug)
	if name == "" {
		return nil, ErrNameRequired
	}
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidOrgSlug
	}
	plan := strings.TrimSpace(input.Plan)
	if plan == "" {
		plan = models.OrgPlanFree
	}
	if !validOrgPlan(plan) {
		return nil, ErrInvalidOrgPlan
	}
	startDate, err := parseContractDate(input.ContractStartDate)
	if err != nil {
		return nil, err
	}
	endDate, err := parseContractDate(input.ContractEndDate)
	if err != nil {
		return nil, err
	}
	if err := validateContractDateRange(startDate, endDate); err != nil {
		return nil, err
	}
	existing, err := s.repo.FindBySlug(slug)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrOrgSlugTaken
	}
	org := &models.Organization{
		Name:              name,
		Slug:              slug,
		Status:            models.OrgStatusActive,
		Plan:              plan,
		ContractStartDate: startDate,
		ContractEndDate:   endDate,
	}
	if err := s.repo.Create(org); err != nil {
		return nil, err
	}
	return org, nil
}

func (s *OrganizationService) Update(ctx context.Context, id uint, input UpdateOrganizationInput) (*models.Organization, error) {
	// ドメインの形はロックの前に確かめる（誤りなら DB に触れない）
	var domains *string
	if input.EmailDomains != nil {
		d, err := normalizeEmailDomains(*input.EmailDomains)
		if err != nil {
			return nil, err
		}
		domains = &d
	}
	// 値の確認・重複の確認・保存は、ロックを取って読み直した最新の行に対して1つのトランザクションで行う。
	// ドメインを含まない更新も同じ道を通す（先に読んだ古い行で保存すると、間に入った別の保存を消すため）
	org, err := s.repo.UpdateLocked(ctx, id, func(org *models.Organization, orgsWithDomains []models.Organization, schoolsWithDomains []models.School) error {
		if err := applyOrganizationUpdate(org, input); err != nil {
			return err
		}
		if domains == nil {
			return nil
		}
		org.EmailDomains = *domains
		return checkEmailDomainConflicts(org.ID, org.EmailDomainList(), orgsWithDomains, schoolsWithDomains)
	})
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	return org, nil
}

// applyOrganizationUpdate は名前・状態・プラン・契約日を確かめて org に入れる。
func applyOrganizationUpdate(org *models.Organization, input UpdateOrganizationInput) error {
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return ErrNameRequired
		}
		org.Name = name
	}
	if input.Status != nil {
		status := strings.TrimSpace(*input.Status)
		if status != models.OrgStatusActive && status != models.OrgStatusDisabled {
			return ErrInvalidOrgStatus
		}
		org.Status = status
	}
	if input.Plan != nil {
		plan := strings.TrimSpace(*input.Plan)
		if !validOrgPlan(plan) {
			return ErrInvalidOrgPlan
		}
		org.Plan = plan
	}
	startDate, endDate, err := resolveContractDates(org.ContractStartDate, org.ContractEndDate, input.ContractStartDate, input.ContractEndDate)
	if err != nil {
		return err
	}
	org.ContractStartDate = startDate
	org.ContractEndDate = endDate
	return nil
}

// resolveContractDates は契約日の更新を確かめる。入力が nil の側は今の値のまま。空文字は未設定（クリア）。
// 学園と学校で同じ規則（形式・開始日≦終了日）にそろえる。
func resolveContractDates(curStart, curEnd *time.Time, inStart, inEnd *string) (start, end *time.Time, err error) {
	start, end = curStart, curEnd
	if inStart != nil {
		if start, err = parseContractDate(*inStart); err != nil {
			return nil, nil, err
		}
	}
	if inEnd != nil {
		if end, err = parseContractDate(*inEnd); err != nil {
			return nil, nil, err
		}
	}
	if err := validateContractDateRange(start, end); err != nil {
		return nil, nil, err
	}
	return start, end, nil
}

// normalizeEmailDomain は1つのドメインを保存・照合の形にそろえる。前後の空白と末尾のドットを除き、
// 日本語ドメイン（IDN）は Punycode に、英字は小文字（全角は半角）にする。形が正しくなければ ErrInvalidEmailDomain。
func normalizeEmailDomain(raw string) (string, error) {
	v := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	ascii, err := idna.Lookup.ToASCII(v)
	if err != nil || !emailDomainPattern.MatchString(ascii) {
		return "", fmt.Errorf("%w: %s", ErrInvalidEmailDomain, strings.TrimSpace(raw))
	}
	return ascii, nil
}

// normalizeEmailDomains はドメインをそろえて重複を除き、形と長さを確かめてカンマ区切りにする。空の要素は捨てる。
func normalizeEmailDomains(in []string) (string, error) {
	domains := []string{}
	for _, raw := range strings.Split(strings.Join(in, ","), ",") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		d, err := normalizeEmailDomain(raw)
		if err != nil {
			return "", err
		}
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	joined := strings.Join(domains, ",")
	if len(joined) > 1000 {
		return "", ErrEmailDomainsTooLong
	}
	return joined, nil
}

// checkEmailDomainConflicts は、1つのドメインが1つの学園にだけ属することを確かめる（SOCAIAGENT-989）。
// orgID の学園（またはその学校）の domains が、別の学園の学園・学校のドメインと重なれば 409。
// 同じ学園の中の学園・学校どうしは重なってよい。
func checkEmailDomainConflicts(orgID uint, domains []string, orgs []models.Organization, schools []models.School) error {
	for _, d := range domains {
		for i := range orgs {
			if orgs[i].ID != orgID && slices.Contains(orgs[i].EmailDomainList(), d) {
				return fmt.Errorf("%w: %s", ErrEmailDomainTaken, d)
			}
		}
		for i := range schools {
			if schools[i].OrganizationID != orgID && slices.Contains(schools[i].EmailDomainList(), d) {
				return fmt.Errorf("%w: %s", ErrEmailDomainTaken, d)
			}
		}
	}
	return nil
}

// UpdateSchoolInput は学校のメールのドメインと契約の更新（SOCAIAGENT-989）。nil の項目は変えない。
type UpdateSchoolInput struct {
	EmailDomains *[]string
	// Plan の空文字は未設定（学園の契約を引き継ぐ）に戻す。
	Plan              *string
	ContractStartDate *string
	ContractEndDate   *string
}

// UpdateSchool は学校のメールのドメインと契約を保存する。学園の保存と同じロックの中で、
// 最新の学校の行に値を入れ、ドメインが別の学園と重ならないことを確かめてから保存する。学校が無ければ ErrSchoolNotFound。
func (s *OrganizationService) UpdateSchool(ctx context.Context, id uint, input UpdateSchoolInput) (*models.School, error) {
	var domains *string
	if input.EmailDomains != nil {
		d, err := normalizeEmailDomains(*input.EmailDomains)
		if err != nil {
			return nil, err
		}
		domains = &d
	}
	school, err := s.repo.UpdateSchoolLocked(ctx, id, func(sc *models.School, orgs []models.Organization, schools []models.School) error {
		if input.Plan != nil {
			plan := strings.TrimSpace(*input.Plan)
			switch {
			case plan == "":
				sc.Plan = nil
			case validOrgPlan(plan):
				sc.Plan = &plan
			default:
				return ErrInvalidOrgPlan
			}
		}
		start, end, err := resolveContractDates(sc.ContractStartDate, sc.ContractEndDate, input.ContractStartDate, input.ContractEndDate)
		if err != nil {
			return err
		}
		sc.ContractStartDate, sc.ContractEndDate = start, end
		if domains == nil {
			return nil
		}
		sc.EmailDomains = *domains
		return checkEmailDomainConflicts(sc.OrganizationID, sc.EmailDomainList(), orgs, schools)
	})
	if err != nil {
		return nil, err
	}
	if school == nil {
		return nil, ErrSchoolNotFound
	}
	return school, nil
}

// FindByEmailDomain はメールのドメインを email_domains に持つ学園を返す。無ければ nil（SOCAIAGENT-987）。
// 学園の状態（disabled）は見ないので、呼び出し側で確かめる。
// メールから取り出したドメインも保存と同じ形（末尾のドットなし・Punycode・小文字）にそろえてから照合する。
func (s *OrganizationService) FindByEmailDomain(ctx context.Context, domain string) (*models.Organization, error) {
	domain, err := normalizeEmailDomain(domain)
	if err != nil {
		return nil, nil // ドメインの形でなければ、どの学園にも一致しない
	}
	orgs, err := s.repo.ListWithEmailDomains(ctx)
	if err != nil {
		return nil, err
	}
	for i := range orgs {
		if slices.Contains(orgs[i].EmailDomainList(), domain) {
			return &orgs[i], nil
		}
	}
	return nil, nil
}

func (s *OrganizationService) Get(id uint) (*models.Organization, error) {
	org, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	return org, nil
}

func (s *OrganizationService) List(limit, offset int) ([]models.Organization, int64, error) {
	return s.repo.List(limit, offset)
}

func (s *OrganizationService) ListMembers(organizationID uint) ([]models.OrganizationMembership, error) {
	org, err := s.repo.FindByID(organizationID)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	return s.repo.ListMembers(organizationID)
}

func (s *OrganizationService) AddMember(input AddMemberInput) (*models.OrganizationMembership, error) {
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = models.OrgRoleMember
	}
	if !validOrgRole(role) {
		return nil, ErrInvalidOrgRole
	}
	org, err := s.repo.FindByID(input.OrganizationID)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	existing, err := s.repo.FindMembershipByUserID(input.UserID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrUserAlreadyInOrg
	}
	m := &models.OrganizationMembership{
		OrganizationID: input.OrganizationID,
		UserID:         input.UserID,
		Role:           role,
	}
	if err := s.repo.AddMemberTransactional(m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *OrganizationService) UpdateMemberRole(organizationID, userID uint, role string) (*models.OrganizationMembership, error) {
	role = strings.TrimSpace(role)
	if !validOrgRole(role) {
		return nil, ErrInvalidOrgRole
	}
	m, err := s.repo.FindMembership(organizationID, userID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrMembershipNotFound
	}
	m.Role = role
	if err := s.repo.UpdateMembership(m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *OrganizationService) RemoveMember(organizationID, userID uint) error {
	m, err := s.repo.FindMembership(organizationID, userID)
	if err != nil {
		return err
	}
	if m == nil {
		return ErrMembershipNotFound
	}
	if err := s.repo.RemoveMemberTransactional(organizationID, userID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrMembershipNotFound
		}
		return err
	}
	return nil
}

// ResolveOrganizationID はユーザーの所属組織IDを返す。無効組織は拒否する。
func (s *OrganizationService) ResolveOrganizationID(userID uint) (uint, error) {
	var orgID uint
	m, err := s.repo.FindMembershipByUserID(userID)
	if err != nil {
		return 0, err
	}
	if m != nil {
		orgID = m.OrganizationID
	} else {
		orgID, err = s.repo.GetUserOrganizationID(userID)
		if err != nil {
			return 0, err
		}
	}
	if orgID == 0 {
		return 0, ErrOrganizationNotFound
	}
	org, err := s.repo.FindByID(orgID)
	if err != nil {
		return 0, err
	}
	if org == nil {
		return 0, ErrOrganizationNotFound
	}
	if org.Status == models.OrgStatusDisabled {
		return 0, ErrOrganizationDisabled
	}
	return orgID, nil
}

// IsUserAdmin はプラットフォーム管理者(users.is_admin)かどうかを返す。
// 管理者は学園サブドメインをまたいだテナント制約チェックを免除される。
func (s *OrganizationService) IsUserAdmin(userID uint) (bool, error) {
	return s.repo.IsUserAdmin(userID)
}

// ResolveBySlug はサブドメインラベル(slug)から組織を解決する。無効組織は拒否する。
func (s *OrganizationService) ResolveBySlug(slug string) (*models.Organization, error) {
	org, err := s.repo.FindBySlug(repositories.NormalizeOrgSlug(slug))
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	if org.Status == models.OrgStatusDisabled {
		return nil, ErrOrganizationDisabled
	}
	return org, nil
}

// EnsureSameOrganization は actor と resource の組織が一致することを検証する。
func (s *OrganizationService) EnsureSameOrganization(actorOrgID, resourceOrgID uint) error {
	if actorOrgID == 0 || resourceOrgID == 0 {
		return ErrCrossOrganization
	}
	if actorOrgID != resourceOrgID {
		return ErrCrossOrganization
	}
	return nil
}

// AssertUserInOrganization は指定ユーザーが組織に属することを検証する。
func (s *OrganizationService) AssertUserInOrganization(organizationID, userID uint) error {
	user, err := s.repo.FindUserInOrganization(organizationID, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrCrossOrganization
	}
	return nil
}

// GetChatMessageForOrganization は別組織のチャットにアクセスできないことを保証する。
func (s *OrganizationService) GetChatMessageForOrganization(organizationID, messageID uint) (*models.ChatMessage, error) {
	msg, err := s.repo.FindChatMessageInOrganization(organizationID, messageID)
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, ErrCrossOrganization
	}
	return msg, nil
}

// GetInterviewSessionForOrganization は別組織の面接セッションにアクセスできないことを保証する。
func (s *OrganizationService) GetInterviewSessionForOrganization(organizationID, sessionID uint) (*models.InterviewSession, error) {
	session, err := s.repo.FindInterviewSessionInOrganization(organizationID, sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrCrossOrganization
	}
	return session, nil
}

// GetResumeDocumentForOrganization は別組織の履歴書にアクセスできないことを保証する。
func (s *OrganizationService) GetResumeDocumentForOrganization(organizationID, documentID uint) (*models.ResumeDocument, error) {
	doc, err := s.repo.FindResumeDocumentInOrganization(organizationID, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrCrossOrganization
	}
	return doc, nil
}

// AssignUserToDefaultOrganization は新規ユーザーをデフォルト組織へ所属させる。
func (s *OrganizationService) AssignUserToDefaultOrganization(userID uint, asAdmin bool) error {
	role := models.OrgRoleMember
	if asAdmin {
		role = models.OrgRoleOwner
	}
	_, err := s.AddMember(AddMemberInput{
		OrganizationID: models.DefaultOrganizationID,
		UserID:         userID,
		Role:           role,
	})
	if errors.Is(err, ErrUserAlreadyInOrg) {
		return nil
	}
	return err
}

// ResolveByEmail はメールアドレスのドメインから学園と学校を返す（SOCAIAGENT-988・989）。
//   - 学校のドメインに1校だけ一致したら、その学校と学園
//   - 複数校に一致したら学園だけ（学校は決められない）
//   - 学校に一致が無ければ、学園のドメインに一致した学園
//
// 無効（disabled）な学校・学園は一致扱いにしない。一致が無ければ nil, nil, nil。
func (s *OrganizationService) ResolveByEmail(ctx context.Context, email string) (*models.Organization, *models.School, error) {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return nil, nil, nil
	}
	domain, err := normalizeEmailDomain(email[at+1:])
	if err != nil {
		return nil, nil, nil // ドメインの形でなければ、どの学園にも一致しない
	}
	schools, err := s.repo.ListSchoolsWithEmailDomains(ctx)
	if err != nil {
		return nil, nil, err
	}
	var matched []models.School
	for _, sc := range schools {
		if sc.Status != models.SchoolStatusDisabled && slices.Contains(sc.EmailDomainList(), domain) {
			matched = append(matched, sc)
		}
	}
	if len(matched) > 0 {
		org, err := s.repo.FindByID(matched[0].OrganizationID)
		if err != nil {
			return nil, nil, err
		}
		// 学校のドメインは学園をまたいで重ならない（保存時に検査）。万一またいでいたら、決められないので一致なしにする
		sameOrg := !slices.ContainsFunc(matched, func(sc models.School) bool { return sc.OrganizationID != matched[0].OrganizationID })
		if org != nil && org.Status != models.OrgStatusDisabled && sameOrg {
			if len(matched) == 1 {
				return org, &matched[0], nil
			}
			return org, nil, nil
		}
		if !sameOrg {
			return nil, nil, nil
		}
	}
	org, err := s.FindByEmailDomain(ctx, domain)
	if err != nil || org == nil || org.Status == models.OrgStatusDisabled {
		return nil, nil, err
	}
	return org, nil, nil
}

// EffectivePlan は学校の契約を優先し、無い・使えない（未設定・不正・期限切れ）ときは学園の契約で決める（SOCAIAGENT-989）。
// school が nil（学校が未確定）なら学園の契約。契約の機能行列（entitlement の matrix）は変えない。
func EffectivePlan(school *models.School, org *models.Organization) entitlement.PlanID {
	if school == nil {
		return entitlement.PlanForContract(org.Plan, org.ContractEndDate)
	}
	return entitlement.EffectivePlan(school.Plan, school.ContractEndDate, org.Plan, org.ContractEndDate)
}

// UserPlan は利用者の有効なプランを返す。学校が決まっていれば学校の契約を優先し、学校が取れない・失敗したときは
// 学園の契約にする。学園が取れなければエラー（呼び出し側は fail-closed の free にする）。
func (s *OrganizationService) UserPlan(ctx context.Context, orgID, userID uint) (entitlement.PlanID, error) {
	org, err := s.repo.FindByID(orgID)
	if err != nil {
		return entitlement.PlanFree, err
	}
	if org == nil {
		return entitlement.PlanFree, ErrOrganizationNotFound
	}
	var school *models.School
	if userID != 0 {
		if school, err = s.repo.FindUserSchool(ctx, userID); err != nil {
			// 学校の契約が free で学園が上位のとき、取得失敗で上位プランを返さないよう fail-closed にする
			log.Printf("[Entitlement] 学校の取得に失敗したので free にします: user_id=%d err=%v", userID, err)
			return entitlement.PlanFree, err
		}
	}
	// 学園をまたいだ school_id は使わない（自己申告から解決される school_id を信用しすぎない, #1675）
	if school != nil && school.OrganizationID != orgID {
		school = nil
	}
	return EffectivePlan(school, org), nil
}

// MoveUserFromDefault は既定組織にいる利用者を学園へ移す（SOCAIAGENT-988）。移さなかったら false。
func (s *OrganizationService) MoveUserFromDefault(ctx context.Context, userID, organizationID uint, schoolID *uint) (bool, error) {
	return s.repo.MoveUserFromDefault(ctx, userID, organizationID, schoolID)
}

// ListBindableDefaultUsers は既定組織にいる、メール確認済みの利用者を返す（一括の移し替えの候補）。
func (s *OrganizationService) ListBindableDefaultUsers(ctx context.Context) ([]models.User, error) {
	return s.repo.ListBindableDefaultUsers(ctx)
}

// CountUserScopedRows は移し替えで付け替える行の件数を表ごとに返す（一括の移し替えの dry-run で出す）。
func (s *OrganizationService) CountUserScopedRows(ctx context.Context, userID uint) (map[string]int64, error) {
	return s.repo.CountUserScopedRows(ctx, userID)
}

func validOrgPlan(plan string) bool {
	switch plan {
	case models.OrgPlanFree, models.OrgPlanStandard, models.OrgPlanPro:
		return true
	default:
		return false
	}
}

// parseContractDate は "YYYY-MM-DD" 文字列を *time.Time に変換する。空文字はnil(未設定/クリア)。
func parseContractDate(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return nil, ErrInvalidContractDate
	}
	return &t, nil
}

func validateContractDateRange(start, end *time.Time) error {
	if start != nil && end != nil && end.Before(*start) {
		return ErrContractDateRange
	}
	return nil
}

func validOrgRole(role string) bool {
	switch role {
	case models.OrgRoleOwner, models.OrgRoleAdmin, models.OrgRoleMember:
		return true
	default:
		return false
	}
}

// FormatOrgError は API 用のエラーメッセージを返す。
func FormatOrgError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%v", err)
}

// HostHasEmailDomains は学園、または配下の有効な学校にメールのドメインが設定されているか（J6の判定用）。
func (s *OrganizationService) HostHasEmailDomains(ctx context.Context, org *models.Organization) (bool, error) {
	if len(org.EmailDomainList()) > 0 {
		return true, nil
	}
	schools, err := s.repo.ListSchoolsWithEmailDomains(ctx)
	if err != nil {
		return false, err
	}
	for _, sc := range schools {
		if sc.OrganizationID == org.ID && sc.Status != models.SchoolStatusDisabled {
			return true, nil
		}
	}
	return false, nil
}

// AdminPlan は管理者・職員の担当校のうち最も高い有効なプランを返す（SOCAIAGENT-989）。
// 担当校の有効プラン = 学校の有効な契約 → 学園 → free。担当校が0件（システム管理者）は学園の契約。
// 担当校は学園をまたげない（#1675）ので、org と学園が違う学校は数えない（またいでいたら学園の契約では判定せず free 扱い）。
func AdminPlan(org *models.Organization, schools []models.School) entitlement.PlanID {
	if len(schools) == 0 {
		return EffectivePlan(nil, org)
	}
	best := entitlement.PlanFree
	for i := range schools {
		if schools[i].OrganizationID != org.ID {
			continue
		}
		best = entitlement.HigherPlan(best, EffectivePlan(&schools[i], org))
	}
	return best
}
