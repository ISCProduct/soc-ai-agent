package companyportal

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/notification"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 同一企業→同一学生への再送クールダウン（#1095）。
const ScoutCooldown = 24 * time.Hour

var (
	ErrScoutCooldown   = errors.New("scout cooldown active")
	ErrScoutBlocked    = errors.New("scout blocked by student")
	ErrScoutNotVisible = errors.New("student not visible for scout")
	// ErrScoutJobUnavailable は添えた求人が使えないとき（SOCAIAGENT-1045）。
	// 他社・非公開・削除済み・存在しないを区別しない（求人 ID の有無を探らせない）。
	ErrScoutJobUnavailable = errors.New("scout job position unavailable")
	ErrScoutNotFound       = shared.ErrNotFound
	// ErrScoutQuotaExceeded は企業ごとの日次・月次の送信上限に達したとき（SOCAIAGENT-694）。
	ErrScoutQuotaExceeded = repository.ErrScoutQuotaExceeded
)

// 企業ごとのスカウト送信上限の既定値（SOCAIAGENT-694）。環境変数で上書きできる。
const (
	defaultScoutDailyLimitPerCompany   = 50
	defaultScoutMonthlyLimitPerCompany = 500
)

// scoutQuotaZone は日次・月次の区切りに使うタイムゾーン（日本時間）。
var scoutQuotaZone = time.FixedZone("JST", 9*60*60)

func envPositiveInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

type scoutStore interface {
	CreateTemplate(t *models.ScoutTemplate) error
	UpdateTemplate(companyID, id uint, title, body string) error
	DeleteTemplate(companyID, id uint) error
	ListTemplates(companyID uint) ([]models.ScoutTemplate, error)
	FindTemplate(companyID, id uint) (*models.ScoutTemplate, error)
	// CreateScoutWithinCooldown はクールダウン中なら残り時間を返し、切れていれば保存する。
	// quotas（企業ごとの送信上限）を超えるなら保存せず repository.ErrScoutQuotaExceeded を返す。
	// 上限・クールダウンの判定と作成はストア側で直列化する（企業単位のロックを含む）。
	CreateScoutWithinCooldown(ctx context.Context, s *models.Scout, cooldown time.Duration, now time.Time, quotas []repository.ScoutQuota) (time.Duration, error)
	ListByCompany(companyID uint, limit, offset int) ([]models.Scout, int64, error)
	ListByUser(userID uint, limit, offset int) ([]models.Scout, int64, error)
	FindByIDForUser(userID, id uint) (*models.Scout, error)
	UpdateStatusForUser(userID, id uint, fromStatuses []string, toStatus string) error
	// AcceptForUser は承諾と、contactSharedAt が非 nil ならメール開示の同意日時を同時に保存する。
	AcceptForUser(ctx context.Context, userID, id uint, fromStatuses []string, contactSharedAt *time.Time) error
	// SharedContactEmails は自社スカウトのうち開示条件を満たすものだけ scout_id → メールを返す。
	SharedContactEmails(ctx context.Context, companyID uint, scoutIDs []uint) (map[uint]string, error)
	LatestBetween(companyID, userID uint) (*models.Scout, error)
	IsBlocked(userID, companyID uint) (bool, error)
	BlockCompany(userID, companyID uint) error
	// ListBlockedCompanies は学生本人のブロックを企業名つきで返す（SOCAIAGENT-1019）。
	ListBlockedCompanies(ctx context.Context, userID uint) ([]repository.BlockedCompany, error)
}

type scoutVisibility interface {
	IsVisible(userID uint) (bool, error)
	VisibleStudentNames(companyID uint, userIDs []uint) (map[uint]string, error)
	IdentityRevealed(companyID, userID uint) (bool, error)
}

type scoutUserReader interface {
	GetUserByID(id uint) (*models.User, error)
}

type scoutCompanyReader interface {
	FindByID(id uint) (*models.Company, error)
	// FindJobPositionByID は論理削除済みを返さない（repository.ErrNotFound）。
	FindJobPositionByID(id uint) (*models.CompanyJobPosition, error)
}

type scoutMailer interface {
	SendScoutOfferEmailContext(ctx context.Context, toEmail, studentName, companyName, message, appURL string) error
}

// scoutEmailJobs はスカウト通知メールの永続キュー（SOCAIAGENT-953）。
// 未設定（Redis 無し）なら今までどおり直接送る。
type scoutEmailJobs interface {
	EnqueueScoutOffer(scoutID, userID uint, message string) error
}

// ScoutService は企業ポータルのスカウト送信と学生側の受信操作（#1095）。
type ScoutService struct {
	store     scoutStore
	visible   scoutVisibility
	users     scoutUserReader
	companies scoutCompanyReader
	mailer    scoutMailer
	jobs      scoutEmailJobs
	now       func() time.Time
	appURL    string
	notifier  notification.Notifier
	// contactShareEnabled はメール開示同意の機能が有効か（SOCAIAGENT-897、既定は環境変数）。
	contactShareEnabled func() bool
	// 企業ごとの送信上限（JST の暦日・暦月で数える）
	dailyLimit   int
	monthlyLimit int
}

// SetJobEnqueuer はスカウト通知メールを永続キューで送るようにする（SOCAIAGENT-953）。
func (s *ScoutService) SetJobEnqueuer(j scoutEmailJobs) {
	s.jobs = j
}

// SetNotifier はスカウトの受信を学生へ知らせる通知を設定する（#2033）。
func (s *ScoutService) SetNotifier(n notification.Notifier) {
	s.notifier = n
}

func NewScoutService(
	store scoutStore,
	visible scoutVisibility,
	users scoutUserReader,
	companies scoutCompanyReader,
	mailer scoutMailer,
	appURL string,
) *ScoutService {
	return &ScoutService{
		store:        store,
		visible:      visible,
		users:        users,
		companies:    companies,
		mailer:       mailer,
		now:          time.Now,
		appURL:       strings.TrimRight(strings.TrimSpace(appURL), "/"),
		dailyLimit:   envPositiveInt("SCOUT_DAILY_LIMIT_PER_COMPANY", defaultScoutDailyLimitPerCompany),
		monthlyLimit: envPositiveInt("SCOUT_MONTHLY_LIMIT_PER_COMPANY", defaultScoutMonthlyLimitPerCompany),

		contactShareEnabled: config.ScoutContactShareEnabled,
	}
}

// quotas は企業の当日・当月（JST の暦日・暦月）の送信上限を返す。判定は保存と同じトランザクションで行う。
func (s *ScoutService) quotas(now time.Time) []repository.ScoutQuota {
	y, m, d := now.In(scoutQuotaZone).Date()
	return []repository.ScoutQuota{
		{Since: time.Date(y, m, d, 0, 0, 0, 0, scoutQuotaZone), Limit: s.dailyLimit},
		{Since: time.Date(y, m, 1, 0, 0, 0, 0, scoutQuotaZone), Limit: s.monthlyLimit},
	}
}

type ScoutTemplateInput struct {
	Title string
	Body  string
}

func (in ScoutTemplateInput) Validate() error {
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	if title == "" {
		return &shared.ValidationError{Message: "タイトルは必須です"}
	}
	if body == "" {
		return &shared.ValidationError{Message: "本文は必須です"}
	}
	if utf8.RuneCountInString(title) > models.MaxScoutTemplateTitleLength {
		return &shared.ValidationError{Message: "タイトルが長すぎます"}
	}
	if utf8.RuneCountInString(body) > models.MaxScoutTemplateBodyLength {
		return &shared.ValidationError{Message: "本文が長すぎます"}
	}
	return nil
}

// anonymizeScoutMessage は企業に残す本文から登録氏名を除く。
// クライアントが展開済みの文面を送っても、保存分には実名を残さない。
func anonymizeScoutMessage(message, studentName string) string {
	name := strings.TrimSpace(studentName)
	if name == "" {
		return message
	}
	return strings.ReplaceAll(message, name, "学生")
}

func InterpolateScoutBody(body, studentName, companyName string) string {
	r := strings.NewReplacer(
		"{{学生名}}", studentName,
		"{{企業名}}", companyName,
		"{{name}}", studentName,
		"{{company}}", companyName,
	)
	return r.Replace(body)
}

func (s *ScoutService) ListTemplates(companyID uint) ([]models.ScoutTemplate, error) {
	if companyID == 0 {
		return nil, shared.ErrForbidden
	}
	return s.store.ListTemplates(companyID)
}

func (s *ScoutService) CreateTemplate(companyID, companyUserID uint, in ScoutTemplateInput) (*models.ScoutTemplate, error) {
	if companyID == 0 || companyUserID == 0 {
		return nil, shared.ErrForbidden
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	t := &models.ScoutTemplate{
		CompanyID: companyID,
		Title:     strings.TrimSpace(in.Title),
		Body:      strings.TrimSpace(in.Body),
		CreatedBy: companyUserID,
	}
	if err := s.store.CreateTemplate(t); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *ScoutService) UpdateTemplate(companyID, id uint, in ScoutTemplateInput) (*models.ScoutTemplate, error) {
	if companyID == 0 {
		return nil, shared.ErrForbidden
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if err := s.store.UpdateTemplate(companyID, id, strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrScoutNotFound
		}
		return nil, err
	}
	return s.store.FindTemplate(companyID, id)
}

func (s *ScoutService) DeleteTemplate(companyID, id uint) error {
	if companyID == 0 {
		return shared.ErrForbidden
	}
	if err := s.store.DeleteTemplate(companyID, id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrScoutNotFound
		}
		return err
	}
	return nil
}

type SendScoutInput struct {
	UserID     uint
	TemplateID uint
	// Message を渡すとテンプレート差し込み結果を上書きできる（プレビュー確定文）。
	Message string
	// JobPositionID は添える自社の公開中の求人（任意、0 は添えない。SOCAIAGENT-1045）。
	JobPositionID uint
}

type SendScoutResult struct {
	Scout       *models.Scout
	RemainingMs int64
}

func (s *ScoutService) CooldownRemaining(companyID, userID uint) (time.Duration, error) {
	last, err := s.store.LatestBetween(companyID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return 0, nil
		}
		return 0, err
	}
	elapsed := s.now().Sub(last.CreatedAt)
	if elapsed >= ScoutCooldown {
		return 0, nil
	}
	return ScoutCooldown - elapsed, nil
}

func (s *ScoutService) Send(ctx context.Context, companyID, companyUserID uint, in SendScoutInput) (*SendScoutResult, error) {
	if companyID == 0 || companyUserID == 0 {
		return nil, shared.ErrForbidden
	}
	if in.UserID == 0 {
		return nil, &shared.ValidationError{Message: "送信先の学生を指定してください"}
	}
	if in.TemplateID == 0 && strings.TrimSpace(in.Message) == "" {
		return nil, &shared.ValidationError{Message: "テンプレートか文面を指定してください"}
	}

	visible, err := s.visible.IsVisible(in.UserID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, ErrScoutNotVisible
	}

	blocked, err := s.store.IsBlocked(in.UserID, companyID)
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, ErrScoutBlocked
	}

	company, err := s.companies.FindByID(companyID)
	if err != nil || company == nil {
		return nil, fmt.Errorf("company lookup: %w", err)
	}
	student, err := s.users.GetUserByID(in.UserID)
	if err != nil || student == nil {
		return nil, ErrScoutNotVisible
	}

	var templateID *uint
	message := strings.TrimSpace(in.Message)
	emailMessage := message
	if in.TemplateID != 0 {
		tpl, err := s.store.FindTemplate(companyID, in.TemplateID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return nil, &shared.ValidationError{Message: "テンプレートが見つかりません"}
			}
			return nil, err
		}
		id := tpl.ID
		templateID = &id
		if message == "" {
			// 学生本人へのメールは実名。企業に残す文面は下で匿名にする。
			emailMessage = InterpolateScoutBody(tpl.Body, student.Name, company.Name)
			message = InterpolateScoutBody(tpl.Body, "学生", company.Name)
		}
	}
	// 画面は展開済みの本文を送る。空のときだけ匿名化するのでは、実名が保存される。
	if emailMessage == message {
		message = anonymizeScoutMessage(message, student.Name)
	}
	if message == "" {
		return nil, &shared.ValidationError{Message: "文面が空です"}
	}
	if utf8.RuneCountInString(message) > models.MaxScoutMessageLength {
		return nil, &shared.ValidationError{Message: "文面が長すぎます"}
	}

	// 求人の検証は保存より前。使えない求人ならスカウトを保存しない。
	jobPositionID, err := s.publishedJobID(companyID, in.JobPositionID)
	if err != nil {
		return nil, err
	}

	scout := &models.Scout{
		CompanyID:     companyID,
		UserID:        in.UserID,
		TemplateID:    templateID,
		JobPositionID: jobPositionID,
		SentBy:        companyUserID,
		Message:       message,
		Status:        models.ScoutStatusSent,
	}
	// 上限超過は保存・通知・メールより前に止まる（SOCAIAGENT-694）。
	now := s.now()
	remaining, err := s.store.CreateScoutWithinCooldown(ctx, scout, ScoutCooldown, now, s.quotas(now))
	if err != nil {
		return nil, err
	}
	if remaining > 0 {
		return &SendScoutResult{RemainingMs: remaining.Milliseconds()}, ErrScoutCooldown
	}

	// アプリ内通知はメールより先に作る。メール送信（SMTP）が応答しないと、通知まで届かなくなるため（#2033）
	if s.notifier != nil {
		s.notifier.Notify(notification.Notice{
			UserID:    in.UserID,
			Kind:      models.NotificationKindScout,
			Title:     "企業からスカウトが届きました",
			Body:      company.Name + " からスカウトが届きました。内容を確認しましょう。",
			Link:      "/scout",
			DedupeKey: fmt.Sprintf("scout:%d", scout.ID),
		})
	}

	if student.Email != "" && !student.IsGuest {
		s.sendOfferEmail(scout.ID, student, company.Name, emailMessage)
	}

	return &SendScoutResult{Scout: scout}, nil
}

// publishedJobID は添える求人が自社の公開中の求人なら ID を返す。jobID が 0 なら添えない（nil）。
// 所有は認証済みの companyID と照合する。ログには企業 ID と求人 ID だけを残す。
func (s *ScoutService) publishedJobID(companyID, jobID uint) (*uint, error) {
	if jobID == 0 {
		return nil, nil
	}
	job, err := s.companies.FindJobPositionByID(jobID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, fmt.Errorf("job position lookup: %w", err)
	}
	if err != nil || job == nil || job.CompanyID != companyID || !jobPublished(job) {
		log.Printf("[ScoutService] 求人を添えられない company_id=%d job_position_id=%d", companyID, jobID)
		return nil, ErrScoutJobUnavailable
	}
	id := job.ID
	return &id, nil
}

// publishedJobTitle は一覧に出す求人名。送信後に非公開・削除になった求人は出さない（空）。
func publishedJobTitle(job *models.CompanyJobPosition) string {
	if !jobPublished(job) {
		return ""
	}
	return job.Title
}

// sendOfferEmail はキューがあれば投入だけして返る（メール基盤の遅さで API を止めない）。
// キューが無い・投入に失敗したときは今までどおり直接送る。
func (s *ScoutService) sendOfferEmail(scoutID uint, student *models.User, companyName, message string) {
	if s.jobs != nil {
		err := s.jobs.EnqueueScoutOffer(scoutID, student.ID, message)
		if err == nil {
			return
		}
		log.Printf("[ScoutService] メール投入失敗、直接送信へ scout_id=%d: %v", scoutID, err)
	}
	if s.mailer == nil {
		return
	}
	if err := s.mailer.SendScoutOfferEmailContext(context.Background(), student.Email, student.Name, companyName, message, s.mailAppURL()); err != nil {
		log.Printf("[ScoutService] メール送信失敗 scout_id=%d: %v", scoutID, err)
	}
}

func (s *ScoutService) mailAppURL() string {
	if s.appURL == "" {
		return "http://localhost:3000"
	}
	return s.appURL
}

// DeliverScoutOffer はキューのワーカーからスカウト通知メールを送る（SOCAIAGENT-953）。
// 宛先は ID で引き直す。スカウト・学生が消えた、ゲスト、送信前にブロック・非公開にされた場合は送らない。
// 送信失敗は error を返し、asynq に再試行させる。
func (s *ScoutService) DeliverScoutOffer(ctx context.Context, scoutID, userID uint, message string) error {
	if s.mailer == nil {
		return nil
	}
	scout, err := s.store.FindByIDForUser(userID, scoutID)
	if errors.Is(err, repository.ErrNotFound) {
		log.Printf("[ScoutService] メール送信を中止（スカウトなし） scout_id=%d", scoutID)
		return nil
	}
	if err != nil {
		return err
	}
	student, err := s.users.GetUserByID(userID)
	if err != nil {
		return err
	}
	if student == nil || student.Email == "" || student.IsGuest {
		log.Printf("[ScoutService] メール送信を中止（宛先なし） scout_id=%d", scoutID)
		return nil
	}
	blocked, err := s.store.IsBlocked(userID, scout.CompanyID)
	if err != nil {
		return err
	}
	if blocked {
		log.Printf("[ScoutService] メール送信を中止（ブロック済み） scout_id=%d", scoutID)
		return nil
	}
	// 投入後に公開をやめた（退会・ゲスト化を含む）学生には送らない。
	visible, err := s.visible.IsVisible(userID)
	if err != nil {
		return err
	}
	if !visible {
		log.Printf("[ScoutService] メール送信を中止（非公開） scout_id=%d", scoutID)
		return nil
	}
	company, err := s.companies.FindByID(scout.CompanyID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && company == nil) {
		log.Printf("[ScoutService] メール送信を中止（企業なし） scout_id=%d", scoutID)
		return nil
	}
	if err != nil {
		return err
	}
	// 打ち切られたジョブ（asynq の Timeout・停止）は送る前に止める。ctx は送信まで通す（冪等キーを含む。SOCAIAGENT-975）。
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.mailer.SendScoutOfferEmailContext(ctx, student.Email, student.Name, company.Name, message, s.mailAppURL())
}

type CompanyScoutView struct {
	models.Scout
	StudentName string `json:"student_name"`
	// StudentEmail は学生がこの企業へのメール開示に同意したスカウトだけ入る（SOCAIAGENT-897）。
	StudentEmail string `json:"student_email,omitempty"`
	// JobTitle は添えた求人が今も公開中のときだけ入る（SOCAIAGENT-1045）。
	JobTitle string `json:"job_title,omitempty"`
}

// ContactShareEnabled はメール開示同意の機能が有効か。画面で同意欄を出すかの判定に使う。
func (s *ScoutService) ContactShareEnabled() bool {
	return s.contactShareEnabled != nil && s.contactShareEnabled()
}

func (s *ScoutService) ListCompanyScouts(ctx context.Context, companyID uint, limit, offset int) ([]CompanyScoutView, int64, error) {
	if companyID == 0 {
		return nil, 0, shared.ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := s.store.ListByCompany(companyID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	revealed := map[uint]bool{}
	ids := make([]uint, 0, len(rows))
	seen := map[uint]struct{}{}
	for i := range rows {
		id := rows[i].UserID
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if s.visible == nil {
			continue
		}
		ok, err := s.visible.IdentityRevealed(companyID, id)
		if err != nil {
			return nil, 0, err
		}
		if ok {
			revealed[id] = true
			ids = append(ids, id)
		}
	}
	names := map[uint]string{}
	if s.visible != nil && len(ids) > 0 {
		names, err = s.visible.VisibleStudentNames(companyID, ids)
		if err != nil {
			return nil, 0, err
		}
	}
	emails := map[uint]string{}
	if s.ContactShareEnabled() && len(rows) > 0 {
		scoutIDs := make([]uint, len(rows))
		for i := range rows {
			scoutIDs[i] = rows[i].ID
		}
		emails, err = s.store.SharedContactEmails(ctx, companyID, scoutIDs)
		if err != nil {
			return nil, 0, err
		}
	}
	out := make([]CompanyScoutView, 0, len(rows))
	for i := range rows {
		name := ""
		if revealed[rows[i].UserID] {
			name = names[rows[i].UserID]
		}
		// 一覧取得後に承諾された行は、返す状態が未承諾のままなのでメールを付けない（状態と表示を揃える）。
		email := ""
		if rows[i].Status == models.ScoutStatusAccepted {
			email = emails[rows[i].ID]
		}
		out = append(out, CompanyScoutView{
			Scout:        rows[i],
			StudentName:  name,
			StudentEmail: email,
			JobTitle:     publishedJobTitle(rows[i].JobPosition),
		})
	}
	return out, total, nil
}

type StudentScoutView struct {
	models.Scout
	CompanyName string `json:"company_name"`
	// JobTitle は添えた求人が今も公開中のときだけ入る（下書き・非公開・削除済みの求人名は出さない）。
	JobTitle string `json:"job_title,omitempty"`
}

func (s *ScoutService) ListStudentScouts(userID uint, limit, offset int) ([]StudentScoutView, int64, error) {
	if userID == 0 {
		return nil, 0, shared.ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := s.store.ListByUser(userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]StudentScoutView, 0, len(rows))
	for i := range rows {
		name := ""
		if c, err := s.companies.FindByID(rows[i].CompanyID); err == nil && c != nil {
			name = c.Name
		}
		out = append(out, StudentScoutView{Scout: rows[i], CompanyName: name, JobTitle: publishedJobTitle(rows[i].JobPosition)})
	}
	return out, total, nil
}

func (s *ScoutService) MarkViewed(userID, scoutID uint) (*models.Scout, error) {
	scout, err := s.store.FindByIDForUser(userID, scoutID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrScoutNotFound
		}
		return nil, err
	}
	if scout.Status == models.ScoutStatusSent {
		if err := s.store.UpdateStatusForUser(userID, scoutID, []string{models.ScoutStatusSent}, models.ScoutStatusViewed); err != nil {
			if !errors.Is(err, repository.ErrNotFound) {
				return nil, err
			}
		} else {
			scout.Status = models.ScoutStatusViewed
		}
	}
	return scout, nil
}

// Accept は学生がスカウトを承諾する。承諾した企業にだけ氏名を公開する。
// 辞退済みは戻せない。既に承諾済みならそのまま返す（承諾済みに後から開示同意は付けない）。
// shareEmail が true のときは、その企業へメールアドレスを開示する同意日時も同じ更新で残す（SOCAIAGENT-897）。
// ゲスト・機能無効のときは同意を記録しない。
func (s *ScoutService) Accept(ctx context.Context, userID, scoutID uint, shareEmail bool) (*models.Scout, error) {
	scout, err := s.store.FindByIDForUser(userID, scoutID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrScoutNotFound
		}
		return nil, err
	}
	if scout.Status == models.ScoutStatusDeclined {
		return nil, &shared.ValidationError{Message: "辞退したスカウトは承諾できません"}
	}
	if scout.Status == models.ScoutStatusAccepted {
		return scout, nil
	}
	var sharedAt *time.Time
	if shareEmail {
		// 同意の可否を確かめられないときは、同意なしで承諾を通さず止める（本人の意思と違う結果にしない）。
		ok, err := s.canShareContact(userID)
		if err != nil {
			return nil, fmt.Errorf("contact share check: %w", err)
		}
		if ok {
			now := s.now()
			sharedAt = &now
		}
	}
	if err := s.store.AcceptForUser(
		ctx, userID, scoutID,
		[]string{models.ScoutStatusSent, models.ScoutStatusViewed},
		sharedAt,
	); err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			return nil, err
		}
		// 同時に承諾された（二重送信など）なら、後着も成功として返す。
		cur, ferr := s.store.FindByIDForUser(userID, scoutID)
		if ferr == nil && cur.Status == models.ScoutStatusAccepted {
			return cur, nil
		}
		return nil, ErrScoutNotFound
	}
	// 件数を数えるための記録。メールアドレスは出さない。
	log.Printf("[ScoutService] スカウト承諾 scout_id=%d contact_shared=%t", scoutID, sharedAt != nil)
	return s.store.FindByIDForUser(userID, scoutID)
}

// canShareContact は学生がメール開示に同意できる状態か。
// ゲスト・退会済み・メール未登録は「記録しない」で続ける。学生を取得できないときはエラーを返す。
func (s *ScoutService) canShareContact(userID uint) (bool, error) {
	if !s.ContactShareEnabled() || s.users == nil {
		return false, nil
	}
	u, err := s.users.GetUserByID(userID)
	if err != nil {
		return false, err
	}
	return u != nil && !u.IsGuest && !u.IsWithdrawn() && strings.TrimSpace(u.Email) != "", nil
}

// ContactShareEnabledFor はこの学生に承諾時の開示同意欄を出すか。ゲスト・機能無効は false。
// 学生の取得失敗は「機能無効」と区別してエラーで返す（同意欄が消えたまま承諾させない）。
func (s *ScoutService) ContactShareEnabledFor(userID uint) (bool, error) {
	return s.canShareContact(userID)
}

func (s *ScoutService) Decline(userID, scoutID uint) (*models.Scout, error) {
	if err := s.store.UpdateStatusForUser(
		userID, scoutID,
		[]string{models.ScoutStatusSent, models.ScoutStatusViewed, models.ScoutStatusAccepted},
		models.ScoutStatusDeclined,
	); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrScoutNotFound
		}
		return nil, err
	}
	return s.store.FindByIDForUser(userID, scoutID)
}

func (s *ScoutService) BlockCompany(userID, companyID uint) error {
	if userID == 0 || companyID == 0 {
		return &shared.ValidationError{Message: "企業が指定されていません"}
	}
	return s.store.BlockCompany(userID, companyID)
}

// ListBlockedCompanies は学生本人がブロックした企業を、企業名つきでブロックした順に返す（SOCAIAGENT-1019）。
func (s *ScoutService) ListBlockedCompanies(ctx context.Context, userID uint) ([]repository.BlockedCompany, error) {
	if userID == 0 {
		return nil, shared.ErrForbidden
	}
	return s.store.ListBlockedCompanies(ctx, userID)
}
