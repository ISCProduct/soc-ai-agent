package auth

import (
	"Backend/domain/repository"
	"Backend/internal/services/email"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/shared"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/terms"
	"context"
	"log"
)

// bcryptCost パスワードハッシュのコストパラメータ（#328）
// OWASP 推奨: 12 以上。DefaultCost(10) は現代の GPU 攻撃に対して不十分。
const bcryptCost = 12

type AuthService struct {
	userRepo         repository.UserRepository
	pendingRepo      repository.PendingRegistrationRepository
	emailService     *email.EmailService
	deletion         *UserDeletionService
	refreshTokens    *refreshtoken.RefreshTokenService
	jobs             shared.JobEnqueuer
	ownershipClaimer CompanyOwnershipClaimer
	schoolRepo       repository.SchoolRepository
	scoutIndexSyncer ScoutIndexSyncer
	resendLimiter    ResendLimiter
	// binder はメールのドメインから学園に結び付け、学園のサブドメインへ移すかを決める（SOCAIAGENT-988）。
	// nil のときはドメインを見ず、別の学園のサブドメインなら拒否する従来の判定だけを行う。
	binder *tenantbinding.Binder
}

// SetTenantBinder はメールのドメインでの学園の判別を注入する（SOCAIAGENT-988）。
func (s *AuthService) SetTenantBinder(b *tenantbinding.Binder) {
	s.binder = b
}

// CompanyOwnershipClaimer は本登録時に企業クレームを行う（#754）
type CompanyOwnershipClaimer interface {
	ClaimOwnershipOnRegister(userID uint, companyID, submissionID *uint)
}

// ScoutIndexSyncer はプロフィール更新をスカウト検索インデックスへ反映する（#1094）。
// 資格情報はベクトル化対象に含まれるため、プロフィール更新でも同期が必要。
type ScoutIndexSyncer interface {
	Sync(ctx context.Context, userID uint)
}

func NewAuthService(userRepo repository.UserRepository, pendingRepo repository.PendingRegistrationRepository, emailService *email.EmailService) *AuthService {
	return &AuthService{userRepo: userRepo, pendingRepo: pendingRepo, emailService: emailService}
}

// SetJobEnqueuer はメール送信等の非同期ジョブ投入先を設定する（#617）。
func (s *AuthService) SetJobEnqueuer(j shared.JobEnqueuer) {
	s.jobs = j
}

// SetCompanyOwnershipClaimer は企業クレーム処理を注入する
func (s *AuthService) SetCompanyOwnershipClaimer(c CompanyOwnershipClaimer) {
	s.ownershipClaimer = c
}

// SetScoutIndexSyncer はスカウト検索インデックスの同期処理を注入する（#1094）。
// 未設定の場合は同期を行わない（RAG未設定環境でもプロフィール更新は動作する）。
// 退会時の同期は、退会サービス側（UserDeletionService.SetScoutIndexSyncer）に設定する。
func (s *AuthService) SetScoutIndexSyncer(syncer ScoutIndexSyncer) {
	s.scoutIndexSyncer = syncer
}

// SetDeletionService は本人退会（DeleteAccount）に使う退会サービスを設定する。
// 管理者による退会・日次のパージ・アクセス遮断と同じインスタンスを渡すこと。
// 別々に作ると、片方にだけ設定した依存（スカウト検索の同期など）が、もう片方に届かない。
func (s *AuthService) SetDeletionService(d *UserDeletionService) {
	s.deletion = d
}

// SetRefreshTokenService はリフレッシュトークン管理サービスを注入する (#616)
func (s *AuthService) SetRefreshTokenService(rts *refreshtoken.RefreshTokenService) {
	s.refreshTokens = rts
}

// SetSchoolRepo は個別校の自動解決に使うリポジトリを注入する。未設定なら解決をスキップする。
func (s *AuthService) SetSchoolRepo(repo repository.SchoolRepository) {
	s.schoolRepo = repo
}

// resolveSchoolID は school_name から school_id をベストエフォートで解決する。
// 完全一致のあと正規化した表記ゆれでも照合する。一致しない・未設定・エラー時は nil。
//
// organizationID を必ず渡すこと。学校名は本人の自己申告なので、学園を跨いだ解決を許すと
// 学生が自分の学校名を他学園の校名に書き換えるだけでその学校の school_id を得てしまう（#1675）。
// 戻り値の error は「解決できなかった」ではなく「解決を試みられなかった」を表す。
// 一時的な DB エラーで既存の school_id を消さないため、呼び出し元が区別できるようにする。
// 見つからない場合は (nil, nil)。
func (s *AuthService) resolveSchoolID(schoolName string, organizationID uint) (*uint, error) {
	if s.schoolRepo == nil || schoolName == "" {
		return nil, nil
	}
	school, err := s.schoolRepo.FindByName(schoolName, organizationID)
	if err != nil {
		log.Printf("[Auth] school_id lookup failed: organization=%d name=%q err=%v", organizationID, schoolName, err)
		return nil, err
	}
	if school == nil {
		return nil, nil
	}
	return &school.ID, nil
}

// issueRefreshToken はリフレッシュトークンを発行する（サービス未注入時は空文字を返す）
func (s *AuthService) issueRefreshToken(userID uint) string {
	if s.refreshTokens == nil {
		return ""
	}
	token, err := s.refreshTokens.Issue(userID)
	if err != nil {
		log.Printf("refresh token issue failed user_id=%d error=%v", userID, err)
		return ""
	}
	return token
}

type RegisterRequest struct {
	terms.Versions
	// メール形式と名前の必須は、ここへ足すと今通っている登録が 400 になる。
	// サービスが要求しているのはメールとパスワードの有無、パスワード長だけ。
	Email                    string `json:"email"    validate:"required"`
	Password                 string `json:"password" validate:"required,min=8"`
	Name                     string `json:"name"`
	TargetLevel              string `json:"target_level"`
	SchoolName               string `json:"school_name"`
	CertificationsAcquired   string `json:"certifications_acquired"`
	CertificationsInProgress string `json:"certifications_in_progress"`
	RegistrationToken        string `json:"registration_token"`
	// PromoteGuest はゲストの診断結果を引き継いで本登録するかどうか。
	//
	// 対象のゲストは X-User-Token から特定する。この値は「引き継ぐ意思」の
	// 表明にすぎず、誰を昇格するかの決定には使わない。ボディで対象を
	// 指定できると、他人のゲストアカウントを奪える。
	PromoteGuest bool `json:"promote_guest"`
}

// LoginRequest ログインリクエスト
type LoginRequest struct {
	Email    string `json:"email"    validate:"required"`
	Password string `json:"password" validate:"required"`
	// HandoffBind はルートのホストで始めたログインの照合値（base64url(SHA-256(verifier))）。
	// あれば学園のサブドメインへの案内のときに、そこで交換する使い捨てコードを出す（SOCAIAGENT-988）。
	HandoffBind string `json:"handoff_bind,omitempty"`
}

// UpdateProfileRequest プロフィール更新リクエスト
type UpdateProfileRequest struct {
	UserID                   uint   `json:"user_id"`
	Name                     string `json:"name"`
	TargetLevel              string `json:"target_level"`
	SchoolName               string `json:"school_name"`
	CertificationsAcquired   string `json:"certifications_acquired"`
	CertificationsInProgress string `json:"certifications_in_progress"`
}

// AuthResponse 認証レスポンス
type AuthResponse struct {
	UserID                   uint   `json:"user_id"`
	Email                    string `json:"email"`
	Name                     string `json:"name"`
	IsGuest                  bool   `json:"is_guest"`
	TargetLevel              string `json:"target_level"`
	SchoolName               string `json:"school_name,omitempty"`
	IsAdmin                  bool   `json:"is_admin"`
	IsStaff                  bool   `json:"is_staff"` // 学校職員（教員・キャリア担当）。ログイン後の遷移先判定に使う。
	CertificationsAcquired   string `json:"certifications_acquired,omitempty"`
	CertificationsInProgress string `json:"certifications_in_progress,omitempty"`
	AvatarURL                string `json:"avatar_url,omitempty"`
	OAuthProvider            string `json:"oauth_provider,omitempty"` // OAuth連携プロバイダ
	Token                    string `json:"token,omitempty"`          // 管理者トークン（管理者ユーザーのみ）
	UserToken                string `json:"user_token,omitempty"`     // ユーザー認証トークン（全ユーザー・短TTL）
	RefreshToken             string `json:"refresh_token,omitempty"`  // リフレッシュトークン (#616)
	EmailVerified            bool   `json:"email_verified"`
	RequiresReVerification   bool   `json:"requires_re_verification,omitempty"`
}
