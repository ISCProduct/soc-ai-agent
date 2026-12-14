package organization

import (
	"context"
	"slices"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrOrganizationNotFound = errors.New("organization not found")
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

	// 学園のログインの設定（SOCAIAGENT-985）。管理画面にそのまま見せる。
	ErrInvalidLoginMethod       = errors.New("ログイン方式は none・microsoft・saml のどれかにしてください")
	ErrInvalidEmailDomain       = errors.New("メールのドメインの形が正しくありません（例: example.ac.jp）")
	ErrEmailDomainsTooLong      = errors.New("メールのドメインが多すぎます（合わせて1000文字まで）")
	ErrInvalidEntraTenantID     = errors.New("Entra のテナント ID は GUID（例: 00000000-0000-0000-0000-000000000000）で入れてください")
	ErrMicrosoftLoginIncomplete = errors.New("ログイン方式を Microsoft にするときは、メールのドメインとテナント ID を入れてください")
	ErrEmailDomainTaken         = errors.New("このドメインは別の学園（または学校の SAML）で使われています")
	ErrEntraTenantTaken         = errors.New("このテナント ID は別の学園で使われています")
)

// emailDomainPattern はメールのドメイン（小文字）。ラベルを1つ以上の「.」でつなぐ。
var emailDomainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

// SAMLDomainLister は学校の SAML の設定のうち、許すメールのドメインがあるものを返す
// （repositories.SchoolSAMLConfigRepository.ListWithDomains）。
type SAMLDomainLister interface {
	ListWithDomains(ctx context.Context) ([]models.SchoolSAMLConfig, error)
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,98}[a-z0-9])?$`)

// OrganizationService はテナント（組織）とメンバーシップを管理する。
type OrganizationService struct {
	repo repository.OrganizationRepository
	saml SAMLDomainLister
}

// SetSAMLConfigs は学校の SAML のドメインとの重複を確かめるために注入する。
// 未注入なら、ログイン方式を Microsoft にする保存は通さない（fail-closed）。
func (s *OrganizationService) SetSAMLConfigs(l SAMLDomainLister) {
	s.saml = l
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
	// ログインの設定（SOCAIAGENT-985）。nil は変えない。
	LoginMethod   *string
	EmailDomains  *[]string
	EntraTenantID *string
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
	org, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, ErrOrganizationNotFound
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, ErrNameRequired
		}
		org.Name = name
	}
	if input.Status != nil {
		status := strings.TrimSpace(*input.Status)
		if status != models.OrgStatusActive && status != models.OrgStatusDisabled {
			return nil, ErrInvalidOrgStatus
		}
		org.Status = status
	}
	if input.Plan != nil {
		plan := strings.TrimSpace(*input.Plan)
		if !validOrgPlan(plan) {
			return nil, ErrInvalidOrgPlan
		}
		org.Plan = plan
	}
	startDate := org.ContractStartDate
	if input.ContractStartDate != nil {
		d, err := parseContractDate(*input.ContractStartDate)
		if err != nil {
			return nil, err
		}
		startDate = d
	}
	endDate := org.ContractEndDate
	if input.ContractEndDate != nil {
		d, err := parseContractDate(*input.ContractEndDate)
		if err != nil {
			return nil, err
		}
		endDate = d
	}
	if err := validateContractDateRange(startDate, endDate); err != nil {
		return nil, err
	}
	org.ContractStartDate = startDate
	org.ContractEndDate = endDate
	if input.LoginMethod != nil || input.EmailDomains != nil || input.EntraTenantID != nil {
		if err := s.applyLoginSettings(ctx, org, input); err != nil {
			return nil, err
		}
	}
	if err := s.repo.Update(org); err != nil {
		return nil, err
	}
	return org, nil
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

// applyLoginSettings はログインの設定を確かめてから org に入れる（SOCAIAGENT-985）。
// 同じドメインは1つの方式にしか設定できない: 別の学園のドメイン・テナントと重なれば 409、
// 方式が Microsoft なら学校の SAML の許すドメインと重なっても 409。方式が SAML の学園は、
// 学校の SAML のドメインと重なってよい（それが振り分け先）。
func (s *OrganizationService) applyLoginSettings(ctx context.Context, org *models.Organization, input UpdateOrganizationInput) error {
	method := org.LoginMethod
	if input.LoginMethod != nil {
		method = strings.TrimSpace(*input.LoginMethod)
	}
	switch method {
	case models.OrgLoginNone, models.OrgLoginMicrosoft, models.OrgLoginSAML:
	default:
		return ErrInvalidLoginMethod
	}
	domains := org.EmailDomainList()
	if input.EmailDomains != nil {
		domains = models.SplitEmailDomains(strings.Join(*input.EmailDomains, ","))
		for _, d := range domains {
			if !emailDomainPattern.MatchString(d) {
				return fmt.Errorf("%w: %s", ErrInvalidEmailDomain, d)
			}
		}
	}
	joined := strings.Join(domains, ",")
	if len(joined) > 1000 {
		return ErrEmailDomainsTooLong
	}
	tenant := org.EntraTenantID
	if input.EntraTenantID != nil {
		tenant = nil
		if v := strings.ToLower(strings.TrimSpace(*input.EntraTenantID)); v != "" {
			if !models.IsLowerGUID(v) {
				return ErrInvalidEntraTenantID
			}
			tenant = &v
		}
	}
	if method == models.OrgLoginMicrosoft && (len(domains) == 0 || tenant == nil) {
		return ErrMicrosoftLoginIncomplete
	}

	others, err := s.repo.ListWithLoginSettings(ctx)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID == org.ID {
			continue
		}
		if d, ok := firstOverlap(domains, o.EmailDomainList()); ok {
			return fmt.Errorf("%w: %s", ErrEmailDomainTaken, d)
		}
		if tenant != nil && o.EntraTenantID != nil && *o.EntraTenantID == *tenant {
			return ErrEntraTenantTaken
		}
	}
	if method == models.OrgLoginMicrosoft {
		if s.saml == nil {
			return errors.New("organization: saml config lister is not configured")
		}
		cfgs, err := s.saml.ListWithDomains(ctx)
		if err != nil {
			return err
		}
		for _, c := range cfgs {
			if d, ok := firstOverlap(domains, models.SplitEmailDomains(c.AllowedEmailDomains)); ok {
				return fmt.Errorf("%w: %s", ErrEmailDomainTaken, d)
			}
		}
	}
	org.LoginMethod = method
	org.EmailDomains = joined
	org.EntraTenantID = tenant
	return nil
}

func firstOverlap(a, b []string) (string, bool) {
	for _, d := range a {
		if slices.Contains(b, d) {
			return d, true
		}
	}
	return "", false
}

// FindByEmailDomain はメールのドメインを email_domains に持つ学園を返す。無ければ nil（SOCAIAGENT-985）。
// 状態・方式は見ないので、呼び出し側で確かめる。
func (s *OrganizationService) FindByEmailDomain(ctx context.Context, domain string) (*models.Organization, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return nil, nil
	}
	orgs, err := s.repo.ListWithLoginSettings(ctx)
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
