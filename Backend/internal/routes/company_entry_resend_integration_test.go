package routes_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	cc "Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	"Backend/internal/services/company"
	"Backend/internal/services/email"
	"Backend/internal/services/school"
	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/labstack/echo/v4"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type integrationEntry struct {
	repository.CompanyEntryRepository
	sent bool
}

func (r *integrationEntry) FindSubmission(id uint) (*models.CompanyEntrySubmission, error) {
	return &models.CompanyEntrySubmission{ID: id, CompanyID: 3, ContactEmail: "recipient@example.test"}, nil
}
func (r *integrationEntry) FindCompanyName(uint) (*models.Company, error) {
	return &models.Company{Name: "Example"}, nil
}
func (r *integrationEntry) MarkInviteEmailSent(uint, time.Time) error { r.sent = true; return nil }

type integrationUsers struct{ repository.UserRepository }

func (integrationUsers) GetUserByEmail(string) (*models.User, error) { return nil, nil }

type integrationPending struct {
	repository.PendingRegistrationRepository
	deleted string
	created *models.PendingRegistration
}

func (r *integrationPending) DeleteByEmail(email string) error           { r.deleted = email; return nil }
func (r *integrationPending) Create(p *models.PendingRegistration) error { r.created = p; return nil }

func TestCompanyEntryResend_HTTPToLocalSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	received := make(chan string, 1)
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		r := bufio.NewReader(c)
		fmt.Fprint(c, "220 localhost ESMTP\r\n")
		for {
			line, e := r.ReadString('\n')
			if e != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				fmt.Fprint(c, "250 localhost\r\n")
			case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
				fmt.Fprint(c, "250 OK\r\n")
			case strings.HasPrefix(line, "DATA"):
				fmt.Fprint(c, "354 continue\r\n")
				var b strings.Builder
				for {
					l, e := r.ReadString('\n')
					if e != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				received <- b.String()
				fmt.Fprint(c, "250 queued\r\n")
			case strings.HasPrefix(line, "QUIT"):
				fmt.Fprint(c, "221 bye\r\n")
				return
			default:
				fmt.Fprint(c, "250 OK\r\n")
			}
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	t.Setenv("EMAIL_PROVIDER", "smtp")
	t.Setenv("SMTP_HOST", host)
	t.Setenv("SMTP_PORT", port)
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("EMAIL_FROM", "sender@example.test")
	t.Setenv("APP_URL", "http://example.test")
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gd, err := gorm.Open(mysql.New(mysql.Config{Conn: db, SkipInitializeWithVersion: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const id uint = 42
	const addr = "admin@example.test"
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE email = \\?").WithArgs(addr, 1).WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_admin", "role"}).AddRow(id, addr, true, ""))
	repo := &integrationEntry{}
	pending := &integrationPending{}
	ctrl := cc.NewCompanyEntryController(company.NewCompanyEntryService(repo, integrationUsers{}, pending, email.NewEmailService()))
	e := echo.New()
	routes.SetupCompanyEntryResendRoute(e.Group("/api"), ctrl, repositories.NewUserRepository(gd), school.NewSchoolService(&fakeSchoolRepo{}, nil), classificationAdminSecret)
	srv := httptest.NewServer(e)
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/admin/company-entry-submissions/7/resend-email", nil)
	req.Header.Set("X-Admin-Email", addr)
	req.Header.Set("X-Admin-Token", middleware.GenerateAdminToken(id, addr, classificationAdminSecret))
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	select {
	case msg := <-received:
		if !strings.Contains(msg, "recipient@example.test") {
			t.Fatal("recipient missing")
		}
		if pending.deleted != "recipient@example.test" || pending.created == nil || pending.created.Token == "" {
			t.Fatal("previous registration was not deleted or new registration was not created")
		}
		if pending.created.Email != "recipient@example.test" || pending.created.CompanyID == nil || *pending.created.CompanyID != 3 || pending.created.SubmissionID == nil || *pending.created.SubmissionID != 7 {
			t.Fatal("new registration has incorrect email, company, or submission")
		}
		if !strings.Contains(msg, "/register/confirm?token="+pending.created.Token) {
			t.Fatal("registration URL does not contain the new token")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("SMTP message not received")
	}
	if !repo.sent {
		t.Fatal("sent status missing")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
