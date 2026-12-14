package repository

import (
	"context"

	"Backend/internal/models"
)

// OrganizationRepository はテナント（組織）とメンバーシップの永続化インターフェース。
type OrganizationRepository interface {
	Create(org *models.Organization) error
	Update(org *models.Organization) error
	FindByID(id uint) (*models.Organization, error)
	FindBySlug(slug string) (*models.Organization, error)
	List(limit, offset int) ([]models.Organization, int64, error)
	// ListWithLoginSettings はメールのドメインか Entra のテナント ID を設定した学園を返す（SOCAIAGENT-985）。
	// ドメインから学園を引く・ドメインとテナントの重複を確かめるのに使う。学園の数は少ないので全件を返す。
	ListWithLoginSettings(ctx context.Context) ([]models.Organization, error)
	// UpdateWithLoginSettingsCheck は、ログインの設定のロックを取ってから学園と学校の SAML のドメインを読み、
	// check が通れば学園を保存する。確認と保存は1つのトランザクション（同時の保存で重複が両方通らない）。
	UpdateWithLoginSettingsCheck(ctx context.Context, org *models.Organization,
		check func(orgs []models.Organization, samlConfigs []models.SchoolSAMLConfig) error) error

	UpdateMembership(m *models.OrganizationMembership) error
	FindMembership(organizationID, userID uint) (*models.OrganizationMembership, error)
	FindMembershipByUserID(userID uint) (*models.OrganizationMembership, error)
	ListMembers(organizationID uint) ([]models.OrganizationMembership, error)

	GetUserOrganizationID(userID uint) (uint, error)
	SetUserOrganizationID(userID, organizationID uint) error
	FindUserInOrganization(organizationID, userID uint) (*models.User, error)
	IsUserAdmin(userID uint) (bool, error)

	// AddMemberTransactional は membership 作成・users.organization_id 更新・関連行の org 付け替えを同一 TX で行う。
	AddMemberTransactional(m *models.OrganizationMembership) error
	// RemoveMemberTransactional は membership 削除と users.organization_id のデフォルト復帰を同一 TX で行う。
	RemoveMemberTransactional(organizationID, userID uint) error

	FindChatMessageInOrganization(organizationID, messageID uint) (*models.ChatMessage, error)
	FindInterviewSessionInOrganization(organizationID, sessionID uint) (*models.InterviewSession, error)
	FindResumeDocumentInOrganization(organizationID, documentID uint) (*models.ResumeDocument, error)
}
