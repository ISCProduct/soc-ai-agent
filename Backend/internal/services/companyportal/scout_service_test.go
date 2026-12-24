package companyportal

import (
	"Backend/domain/repository"
	"Backend/internal/idempotency"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

type fakeScoutStore struct {
	mu        sync.Mutex
	templates []models.ScoutTemplate
	scouts    []models.Scout
	blocks    map[uint]map[uint]bool
	nextID    uint
	// contactEmails は SharedContactEmails が返すメール（scout_id → email）。開示条件の判定はリポジトリの結合テストで見る。
	contactEmails       map[uint]string
	contactEmailsCalled bool
	// beforeAccept は AcceptForUser の直前に呼ぶ（同時承諾の再現用）。
	beforeAccept func()
	// jobs は一覧で読む求人（本物の Preload と同じく論理削除済みは読まない）。
	jobs map[uint]*models.CompanyJobPosition
}

func (f *fakeScoutStore) withJob(s models.Scout) models.Scout {
	if s.JobPositionID != nil {
		if j, ok := f.jobs[*s.JobPositionID]; ok && !j.DeletedAt.Valid {
			s.JobPosition = j
		}
	}
	return s
}

func newFakeScoutStore() *fakeScoutStore {
	return &fakeScoutStore{
		blocks: map[uint]map[uint]bool{},
		nextID: 1,
	}
}

func (f *fakeScoutStore) CreateTemplate(t *models.ScoutTemplate) error {
	t.ID = f.nextID
	f.nextID++
	f.templates = append(f.templates, *t)
	return nil
}

func (f *fakeScoutStore) UpdateTemplate(companyID, id uint, title, body string) error {
	for i := range f.templates {
		if f.templates[i].ID == id && f.templates[i].CompanyID == companyID {
			f.templates[i].Title = title
			f.templates[i].Body = body
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeScoutStore) DeleteTemplate(companyID, id uint) error {
	for i := range f.templates {
		if f.templates[i].ID == id && f.templates[i].CompanyID == companyID {
			f.templates = append(f.templates[:i], f.templates[i+1:]...)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeScoutStore) ListTemplates(companyID uint) ([]models.ScoutTemplate, error) {
	out := []models.ScoutTemplate{}
	for _, t := range f.templates {
		if t.CompanyID == companyID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeScoutStore) FindTemplate(companyID, id uint) (*models.ScoutTemplate, error) {
	for i := range f.templates {
		if f.templates[i].ID == id && f.templates[i].CompanyID == companyID {
			return &f.templates[i], nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

// CreateScoutWithinCooldown は本物と同じく、上限・クールダウンの判定と保存を1つのロックの中で行う。
func (f *fakeScoutStore) CreateScoutWithinCooldown(_ context.Context, s *models.Scout, cooldown time.Duration, now time.Time, quotas []repository.ScoutQuota) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range quotas {
		n := 0
		for _, sc := range f.scouts {
			if sc.CompanyID == s.CompanyID && !sc.CreatedAt.Before(q.Since) {
				n++
			}
		}
		if n >= q.Limit {
			return 0, repository.ErrScoutQuotaExceeded
		}
	}
	last, err := f.latestBetween(s.CompanyID, s.UserID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	if err == nil {
		elapsed := now.Sub(last.CreatedAt)
		if elapsed < cooldown {
			return cooldown - elapsed, nil
		}
	}
	s.ID = f.nextID
	f.nextID++
	s.CreatedAt = now
	f.scouts = append(f.scouts, *s)
	return 0, nil
}

func (f *fakeScoutStore) ListByCompany(companyID uint, _, _ int) ([]models.Scout, int64, error) {
	out := []models.Scout{}
	for _, s := range f.scouts {
		if s.CompanyID == companyID {
			out = append(out, f.withJob(s))
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeScoutStore) ListByUser(userID uint, _, _ int) ([]models.Scout, int64, error) {
	out := []models.Scout{}
	for _, s := range f.scouts {
		if s.UserID == userID {
			out = append(out, f.withJob(s))
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeScoutStore) FindByIDForUser(userID, id uint) (*models.Scout, error) {
	for i := range f.scouts {
		if f.scouts[i].ID == id && f.scouts[i].UserID == userID {
			return &f.scouts[i], nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeScoutStore) UpdateStatusForUser(userID, id uint, fromStatuses []string, toStatus string) error {
	for i := range f.scouts {
		if f.scouts[i].ID != id || f.scouts[i].UserID != userID {
			continue
		}
		for _, st := range fromStatuses {
			if f.scouts[i].Status == st {
				f.scouts[i].Status = toStatus
				return nil
			}
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeScoutStore) AcceptForUser(_ context.Context, userID, id uint, fromStatuses []string, contactSharedAt *time.Time) error {
	if f.beforeAccept != nil {
		f.beforeAccept()
	}
	if err := f.UpdateStatusForUser(userID, id, fromStatuses, models.ScoutStatusAccepted); err != nil {
		return err
	}
	for i := range f.scouts {
		if f.scouts[i].ID == id && contactSharedAt != nil {
			v := *contactSharedAt
			f.scouts[i].ContactSharedAt = &v
		}
	}
	return nil
}

func (f *fakeScoutStore) SharedContactEmails(_ context.Context, _ uint, scoutIDs []uint) (map[uint]string, error) {
	f.contactEmailsCalled = true
	out := map[uint]string{}
	for _, id := range scoutIDs {
		if e, ok := f.contactEmails[id]; ok {
			out[id] = e
		}
	}
	return out, nil
}

func (f *fakeScoutStore) LatestBetween(companyID, userID uint) (*models.Scout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.latestBetween(companyID, userID)
}

func (f *fakeScoutStore) latestBetween(companyID, userID uint) (*models.Scout, error) {
	var latest *models.Scout
	for i := range f.scouts {
		s := &f.scouts[i]
		if s.CompanyID == companyID && s.UserID == userID {
			if latest == nil || s.CreatedAt.After(latest.CreatedAt) || (s.CreatedAt.Equal(latest.CreatedAt) && s.ID > latest.ID) {
				cp := *s
				latest = &cp
			}
		}
	}
	if latest == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return latest, nil
}

func (f *fakeScoutStore) IsBlocked(userID, companyID uint) (bool, error) {
	return f.blocks[userID][companyID], nil
}

func (f *fakeScoutStore) BlockCompany(userID, companyID uint) error {
	if f.blocks[userID] == nil {
		f.blocks[userID] = map[uint]bool{}
	}
	f.blocks[userID][companyID] = true
	return nil
}

func (f *fakeScoutStore) ListBlockedCompanies(_ context.Context, userID uint) ([]repository.BlockedCompany, error) {
	out := []repository.BlockedCompany{}
	for id := range f.blocks[userID] {
		out = append(out, repository.BlockedCompany{ID: id})
	}
	return out, nil
}

type fakeVisible struct{ ok bool }

func (f fakeVisible) IsVisible(uint) (bool, error) { return f.ok, nil }

func (f fakeVisible) VisibleStudentNames(uint, []uint) (map[uint]string, error) {
	return map[uint]string{}, nil
}

func (f fakeVisible) IdentityRevealed(uint, uint) (bool, error) { return false, nil }

type namedVisible struct {
	names    map[uint]string
	revealed map[uint]bool
}

func (n namedVisible) IsVisible(uint) (bool, error) { return true, nil }

func (n namedVisible) VisibleStudentNames(_ uint, ids []uint) (map[uint]string, error) {
	out := map[uint]string{}
	for _, id := range ids {
		if name, ok := n.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func (n namedVisible) IdentityRevealed(_ uint, userID uint) (bool, error) {
	return n.revealed[userID], nil
}

type fakeUserReader struct {
	user *models.User
	err  error
}

func (f fakeUserReader) GetUserByID(uint) (*models.User, error) { return f.user, f.err }

type fakeCompanyReader struct {
	company *models.Company
	// jobs は FindJobPositionByID が返す求人。本物と同じく論理削除済みは返さない。
	jobs map[uint]*models.CompanyJobPosition
}

func (f fakeCompanyReader) FindByID(uint) (*models.Company, error) { return f.company, nil }

func (f fakeCompanyReader) FindJobPositionByID(id uint) (*models.CompanyJobPosition, error) {
	j, ok := f.jobs[id]
	if !ok || j.DeletedAt.Valid {
		return nil, gorm.ErrRecordNotFound
	}
	return j, nil
}

type fakeMailer struct {
	mu       sync.Mutex
	sent     int
	lastBody string
	lastKey  string // 送信に届いた冪等キー（SOCAIAGENT-975）
}

func (f *fakeMailer) SendScoutOfferEmailContext(ctx context.Context, _, _, _, message, _ string) error {
	f.mu.Lock()
	f.sent++
	f.lastBody = message
	f.lastKey = idempotency.Key(ctx)
	f.mu.Unlock()
	return nil
}

func TestScoutService_Send_クールダウンとブロック(t *testing.T) {
	store := newFakeScoutStore()
	_ = store.CreateTemplate(&models.ScoutTemplate{
		CompanyID: 1, Title: "案内", Body: "{{学生名}} さん / {{企業名}}", CreatedBy: 9,
	})
	mailer := &fakeMailer{}
	svc := NewScoutService(
		store,
		fakeVisible{ok: true},
		fakeUserReader{user: &models.User{ID: 101, Name: "山田", Email: "a@example.com"}},
		fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}},
		mailer,
		"http://localhost:3000",
	)
	now := time.UnixMilli(1_700_000_000_000)
	svc.now = func() time.Time { return now }

	first, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if first.Scout.Message != "学生 さん / デモ株式会社" {
		t.Fatalf("承諾前の文面に実名を残している: %q", first.Scout.Message)
	}
	if mailer.lastBody != "山田 さん / デモ株式会社" {
		t.Fatalf("学生へのメールは実名であるべき: %q", mailer.lastBody)
	}
	if mailer.sent != 1 {
		t.Fatalf("mail sent=%d", mailer.sent)
	}

	_, err = svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1})
	if !errors.Is(err, ErrScoutCooldown) {
		t.Fatalf("cooldown want %v got %v", ErrScoutCooldown, err)
	}

	_ = store.BlockCompany(101, 1)
	svc.now = func() time.Time { return now.Add(ScoutCooldown + time.Minute) }
	_, err = svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1})
	if !errors.Is(err, ErrScoutBlocked) {
		t.Fatalf("blocked want %v got %v", ErrScoutBlocked, err)
	}
}

func TestScoutService_Send_並行送信は1件だけ保存してメールも1通(t *testing.T) {
	store := newFakeScoutStore()
	_ = store.CreateTemplate(&models.ScoutTemplate{
		CompanyID: 1, Title: "案内", Body: "{{学生名}} さん", CreatedBy: 9,
	})
	mailer := &fakeMailer{}
	svc := NewScoutService(
		store,
		fakeVisible{ok: true},
		fakeUserReader{user: &models.User{ID: 101, Name: "山田", Email: "a@example.com"}},
		fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}},
		mailer,
		"http://localhost:3000",
	)
	now := time.UnixMilli(1_700_000_000_000)
	svc.now = func() time.Time { return now }

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	cooldownCount := 0
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okCount++
			case errors.Is(err, ErrScoutCooldown):
				cooldownCount++
			default:
				t.Errorf("並行送信: %v", err)
			}
		}()
	}
	wg.Wait()

	if okCount != 1 || cooldownCount != 1 {
		t.Fatalf("成功=%d クールダウン=%d、同時送信は1件だけ通る", okCount, cooldownCount)
	}
	mailer.mu.Lock()
	sent := mailer.sent
	mailer.mu.Unlock()
	if sent != 1 {
		t.Fatalf("メールは1通であるべき、実際は %d", sent)
	}
	if len(store.scouts) != 1 {
		t.Fatalf("保存件数=%d", len(store.scouts))
	}
}

func TestScoutService_CreateTemplate_バリデーション(t *testing.T) {
	svc := NewScoutService(newFakeScoutStore(), fakeVisible{ok: true}, nil, nil, nil, "")
	_, err := svc.CreateTemplate(1, 2, ScoutTemplateInput{Title: "", Body: "x"})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("validation expected, got %v", err)
	}
}

func TestScoutService_ListCompanyScouts_承諾前は氏名を返さない(t *testing.T) {
	store := newFakeScoutStore()
	store.scouts = []models.Scout{
		{ID: 1, CompanyID: 1, UserID: 10, Status: models.ScoutStatusSent, Message: "未承諾"},
		{ID: 2, CompanyID: 1, UserID: 11, Status: models.ScoutStatusAccepted, Message: "承諾済"},
	}
	svc := NewScoutService(store, namedVisible{
		names:    map[uint]string{10: "山田", 11: "佐藤"},
		revealed: map[uint]bool{11: true},
	}, nil, nil, nil, "")

	views, total, err := svc.ListCompanyScouts(context.Background(), 1, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(views) != 2 {
		t.Fatalf("total=%d len=%d", total, len(views))
	}
	byUser := map[uint]string{}
	for _, v := range views {
		byUser[v.UserID] = v.StudentName
	}
	if byUser[10] != "" {
		t.Fatalf("承諾前の氏名が漏れている: %q", byUser[10])
	}
	if byUser[11] != "佐藤" {
		t.Fatalf("承諾後の氏名: %q", byUser[11])
	}
}

func TestScoutService_ListCompanyScouts_同じ学生の未承諾履歴にも氏名を出す(t *testing.T) {
	store := newFakeScoutStore()
	store.scouts = []models.Scout{
		{ID: 1, CompanyID: 1, UserID: 10, Status: models.ScoutStatusSent, Message: "1通目"},
		{ID: 2, CompanyID: 1, UserID: 10, Status: models.ScoutStatusAccepted, Message: "2通目"},
	}
	svc := NewScoutService(store, namedVisible{
		names:    map[uint]string{10: "山田"},
		revealed: map[uint]bool{10: true},
	}, nil, nil, nil, "")

	views, _, err := svc.ListCompanyScouts(context.Background(), 1, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.StudentName != "山田" {
			t.Fatalf("id=%d status=%s name=%q", v.ID, v.Status, v.StudentName)
		}
	}
}

func TestScoutService_Send_展開済み本文からも実名を除いて保存する(t *testing.T) {
	store := newFakeScoutStore()
	_ = store.CreateTemplate(&models.ScoutTemplate{
		CompanyID: 1, Title: "案内", Body: "{{学生名}}さん", CreatedBy: 9,
	})
	mailer := &fakeMailer{}
	svc := NewScoutService(
		store,
		fakeVisible{ok: true},
		fakeUserReader{user: &models.User{ID: 101, Name: "山田", Email: "a@example.com"}},
		fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}},
		mailer,
		"http://localhost:3000",
	)
	got, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1, Message: "山田さん、デモ株式会社です"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Scout.Message != "学生さん、デモ株式会社です" {
		t.Fatalf("保存文面: %q", got.Scout.Message)
	}
	if mailer.lastBody != "山田さん、デモ株式会社です" {
		t.Fatalf("学生へのメール: %q", mailer.lastBody)
	}
}

func TestScoutService_Accept_未読と既読を承諾でき辞退はできない(t *testing.T) {
	store := newFakeScoutStore()
	store.scouts = []models.Scout{
		{ID: 1, CompanyID: 1, UserID: 10, Status: models.ScoutStatusSent},
		{ID: 2, CompanyID: 1, UserID: 10, Status: models.ScoutStatusDeclined},
	}
	svc := NewScoutService(store, fakeVisible{ok: true}, nil, nil, nil, "")

	got, err := svc.Accept(context.Background(), 10, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ScoutStatusAccepted {
		t.Fatalf("status=%s", got.Status)
	}
	again, err := svc.Accept(context.Background(), 10, 1, false)
	if err != nil || again.Status != models.ScoutStatusAccepted {
		t.Fatalf("再承諾: %+v %v", again, err)
	}
	_, err = svc.Accept(context.Background(), 10, 2, false)
	if err == nil {
		t.Fatal("辞退済みを承諾できてしまっている")
	}
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("validation expected, got %v", err)
	}
}

func TestInterpolateScoutBody(t *testing.T) {
	got := InterpolateScoutBody("{{学生名}}@{{企業名}}", "A", "B")
	if got != "A@B" {
		t.Fatalf("got %q", got)
	}
}

// SOCAIAGENT-694: 企業ごとのスカウト送信に日次・月次の上限を設け、超過時はメールを送らずに拒否する。
func TestScoutService_Send_企業ごとの送信上限(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	// 2026-11-10 10:00 JST
	base := time.Date(2026, 11, 10, 10, 0, 0, 0, jst)

	type step struct {
		companyID uint
		userID    uint
		at        time.Time
		wantErr   error
	}
	tests := []struct {
		name    string
		daily   int
		monthly int
		steps   []step
	}{
		{
			name:  "日次上限を超えると拒否し、翌日(JST)は送れる",
			daily: 2, monthly: 100,
			steps: []step{
				{1, 101, base, nil},
				{1, 102, base, nil},
				{1, 103, base, ErrScoutQuotaExceeded},
				// 同じ日の 23:59 JST も同じ日
				{1, 103, time.Date(2026, 11, 10, 23, 59, 0, 0, jst), ErrScoutQuotaExceeded},
				// 翌日 0:00 JST（UTC ではまだ 11/10）
				{1, 103, time.Date(2026, 11, 11, 0, 0, 0, 0, jst), nil},
			},
		},
		{
			name:  "月次上限を超えると拒否し、翌月は送れる",
			daily: 100, monthly: 2,
			steps: []step{
				{1, 101, base, nil},
				{1, 102, base.AddDate(0, 0, 5), nil},
				{1, 103, base.AddDate(0, 0, 10), ErrScoutQuotaExceeded},
				{1, 103, time.Date(2026, 12, 1, 0, 0, 0, 0, jst), nil},
			},
		},
		{
			name:  "上限は企業ごとに数える",
			daily: 1, monthly: 100,
			steps: []step{
				{1, 101, base, nil},
				{2, 101, base, nil},
				{1, 102, base, ErrScoutQuotaExceeded},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeScoutStore()
			mailer := &fakeMailer{}
			svc := NewScoutService(
				store,
				fakeVisible{ok: true},
				fakeUserReader{user: &models.User{ID: 101, Name: "山田", Email: "a@example.com"}},
				fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}},
				mailer,
				"http://localhost:3000",
			)
			svc.dailyLimit, svc.monthlyLimit = tt.daily, tt.monthly
			wantMails := 0
			for i, st := range tt.steps {
				at := st.at
				svc.now = func() time.Time { return at }
				_, err := svc.Send(context.Background(), st.companyID, 9, SendScoutInput{UserID: st.userID, Message: "ご案内です"})
				if !errors.Is(err, st.wantErr) {
					t.Fatalf("step %d: want %v got %v", i, st.wantErr, err)
				}
				if st.wantErr == nil {
					wantMails++
				}
				if mailer.sent != wantMails {
					t.Fatalf("step %d: 上限超過でメールを送っている sent=%d want=%d", i, mailer.sent, wantMails)
				}
			}
		})
	}
}

func TestScoutQuotaLimitsFromEnv(t *testing.T) {
	tests := []struct {
		name               string
		daily, monthly     string
		wantDay, wantMonth int
	}{
		{"未設定は既定", "", "", 50, 500},
		{"正の整数は採用", "10", "200", 10, 200},
		{"0・負数・不正値は既定", "0", "abc", 50, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SCOUT_DAILY_LIMIT_PER_COMPANY", tt.daily)
			t.Setenv("SCOUT_MONTHLY_LIMIT_PER_COMPANY", tt.monthly)
			svc := NewScoutService(newFakeScoutStore(), nil, nil, nil, nil, "")
			if svc.dailyLimit != tt.wantDay || svc.monthlyLimit != tt.wantMonth {
				t.Fatalf("got %d/%d want %d/%d", svc.dailyLimit, svc.monthlyLimit, tt.wantDay, tt.wantMonth)
			}
		})
	}
}
