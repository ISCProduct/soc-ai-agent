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
	// ListWithEmailDomains はメールのドメインを設定した学園を返す（SOCAIAGENT-987）。
	ListWithEmailDomains(ctx context.Context) ([]models.Organization, error)
	// UpdateLocked は学園の更新のロックを取ってから、最新の学園の行とドメインを設定した学園を読み、apply が通れば保存する。
	// 確認と保存は1つのトランザクション（同時の保存で重複が両方通らず、間に入った保存を古い値で消さない）。学園が無ければ nil, nil。
	UpdateLocked(ctx context.Context, id uint, apply func(org *models.Organization, orgsWithDomains []models.Organization) error) (*models.Organization, error)
	// MoveUserFromDefault は既定組織にいる利用者（システム管理者を除く）を学園へ移す（SOCAIAGENT-988）。
	// 関連データの organization_id と学校も1つのトランザクションで付け替える。移さなかったら false。
	MoveUserFromDefault(ctx context.Context, userID, organizationID uint, schoolID *uint) (bool, error)
	// ListBindableDefaultUsers は既定組織にいる、メール確認済みの利用者（システム管理者・ゲスト・退会済みを除く）を返す。
	// 学園への一括の移し替え（cmd/bind-org-email-domains）の候補。
	ListBindableDefaultUsers(ctx context.Context) ([]models.User, error)
	// CountUserScopedRows は既定組織からの移し替えで付け替える行の件数を表ごとに返す（一括の移し替えの dry-run で出す）。
	CountUserScopedRows(ctx context.Context, userID uint) (map[string]int64, error)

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
