package organization

import (
	"context"
	"slices"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/repositories"

	"errors"
	"fmt"
	"golang.org/x/net/idna"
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
	org, err := s.repo.UpdateLocked(ctx, id, func(org *models.Organization, orgsWithDomains []models.Organization) error {
		if err := applyOrganizationUpdate(org, input); err != nil {
			return err
		}
		if domains == nil {
			return nil
		}
		org.EmailDomains = *domains
		return checkEmailDomainConflicts(org, orgsWithDomains)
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
	startDate := org.ContractStartDate
	if input.ContractStartDate != nil {
		d, err := parseContractDate(*input.ContractStartDate)
		if err != nil {
			return err
		}
		startDate = d
	}
	endDate := org.ContractEndDate
	if input.ContractEndDate != nil {
		d, err := parseContractDate(*input.ContractEndDate)
		if err != nil {
			return err
		}
		endDate = d
	}
	if err := validateContractDateRange(startDate, endDate); err != nil {
		return err
	}
	org.ContractStartDate = startDate
	org.ContractEndDate = endDate
	return nil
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

// checkEmailDomainConflicts は、1つのドメインが1つの学園にだけ属することを確かめる。別の学園と重なれば 409。
func checkEmailDomainConflicts(org *models.Organization, orgs []models.Organization) error {
	domains := org.EmailDomainList()
	for _, o := range orgs {
		if o.ID == org.ID {
			continue
		}
		for _, d := range domains {
			if slices.Contains(o.EmailDomainList(), d) {
				return fmt.Errorf("%w: %s", ErrEmailDomainTaken, d)
			}
		}
	}
	return nil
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

// ResolveByEmail はメールアドレスのドメインから学園を返す（SOCAIAGENT-988）。一致が無い・無効な学園なら nil。
// 988 では学園のドメインだけを見る（学校のドメインは SOCAIAGENT-989 で足す）。
func (s *OrganizationService) ResolveByEmail(ctx context.Context, email string) (*models.Organization, error) {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return nil, nil
	}
	org, err := s.FindByEmailDomain(ctx, email[at+1:])
	if err != nil || org == nil || org.Status == models.OrgStatusDisabled {
		return nil, err
	}
	return org, nil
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
