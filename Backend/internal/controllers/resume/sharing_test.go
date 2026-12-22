package resume

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	resumesvc "Backend/internal/services/resume"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
)

type shareStoreStub struct {
	student            uint
	company            uint
	share              models.ResumeShare
	document           models.ResumeDocument
	hidden             bool
	dbErr              error
	unrelated          bool
	invalidSource      bool
	otherActiveStudent uint
	viewCount          int
}

func (s *shareStoreStub) Documents(context.Context, uint) ([]models.ResumeDocument, error) {
	return nil, s.dbErr
}
func (s *shareStoreStub) List(context.Context, uint) ([]repositories.ResumeShareSummary, error) {
	return nil, s.dbErr
}
func (s *shareStoreStub) Revoke(_ context.Context, userID, id uint) error {
	if s.student != userID || s.share.ID != id {
		return repository.ErrNotFound
	}
	now := time.Now()
	s.share.RevokedAt = &now
	return s.dbErr
}

func (s *shareStoreStub) ActiveStudent(_ context.Context, userID uint) (bool, error) {
	return userID == s.student || (s.otherActiveStudent != 0 && userID == s.otherActiveStudent), s.dbErr
}
func (s *shareStoreStub) VisibleStudent(_ context.Context, companyID, userID uint) (bool, error) {
	return userID == s.student && companyID == s.company && !s.hidden, s.dbErr
}
func (s *shareStoreStub) AcceptedScoutStudent(ctx context.Context, companyID, id uint) (uint, error) {
	return s.ApplicationStudent(ctx, companyID, id)
}
func (s *shareStoreStub) StudentRelationship(_ context.Context, companyID, studentID uint) (bool, error) {
	return s.student == studentID && s.company == companyID && !s.unrelated, s.dbErr
}
func (s *shareStoreStub) ForStudent(ctx context.Context, companyID, userID uint) (models.ResumeShare, error) {
	return s.ForApplication(ctx, companyID, userID)
}

func (s *shareStoreStub) ApplicationStudent(_ context.Context, companyID, _ uint) (uint, error) {
	if companyID != s.company {
		return 0, repository.ErrNotFound
	}
	return s.student, nil
}

func (s *shareStoreStub) ApplicationStudentForConsent(ctx context.Context, companyID, id uint) (uint, error) {
	return s.ApplicationStudent(ctx, companyID, id)
}

func (s *shareStoreStub) ForApplication(_ context.Context, _, _ uint) (models.ResumeShare, error) {
	if s.share.ID == 0 {
		return models.ResumeShare{}, repository.ErrNotFound
	}
	return s.share, nil
}

func (s *shareStoreStub) Document(_ context.Context, userID, id uint) (models.ResumeDocument, error) {
	if s.document.UserID != userID || s.document.ID != id {
		return models.ResumeDocument{}, repository.ErrNotFound
	}
	return s.document, nil
}

func (s *shareStoreStub) View(_ context.Context, companyID, _, id uint) (models.ResumeShare, error) {
	share, err := s.ForView(context.Background(), companyID, id)
	if err == nil {
		s.viewCount++
	}
	return share, err
}

func (s *shareStoreStub) ForView(_ context.Context, companyID, id uint) (models.ResumeShare, error) {
	if s.dbErr != nil {
		return models.ResumeShare{}, s.dbErr
	}
	if s.share.RevokedAt != nil || s.company != companyID || s.share.ID != id || s.hidden || s.unrelated || s.invalidSource {
		return models.ResumeShare{}, repository.ErrNotFound
	}
	return s.share, nil
}

func (s *shareStoreStub) Create(_ context.Context, share models.ResumeShare) (models.ResumeShare, error) {
	s.share = share
	s.share.ID = 9
	return s.share, nil
}

func TestResumeShareApplicationStates(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name    string
		company uint
		share   models.ResumeShare
		status  int
		reason  string
	}{
		{"共有中", 8, models.ResumeShare{ID: 9, UserID: 3}, 200, ""},
		{"未共有", 8, models.ResumeShare{}, 200, "not_shared"},
		{"取り消し", 8, models.ResumeShare{ID: 9, UserID: 3, RevokedAt: &now}, 200, "revoked"},
		{"他社", 2, models.ResumeShare{ID: 9, UserID: 3}, 403, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &shareStoreStub{student: 3, company: 8, share: tt.share}
			ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
			e := echo.New()
			e.GET("/applications/:id/resume", ctrl.ForApplication)
			req := companyShareRequest("/applications/6/resume", tt.company, 7)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tt.status {
				t.Fatalf("status = %d, body = %s", res.Code, res.Body)
			}
			var body companyShareResponse
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			wantShared := tt.status == 200 && tt.reason == ""
			if body.Shared != wantShared || (body.URL != "") != wantShared || body.Reason != tt.reason {
				t.Fatalf("unexpected share state: %#v", body)
			}
		})
	}
}

func TestResumeShareCreateChecksDocumentAndApplicationOwnership(t *testing.T) {
	store := &shareStoreStub{
		student: 3, company: 8,
		document: models.ResumeDocument{ID: 7, UserID: 3, SourceType: "pdf", StoredPath: "original.pdf"},
	}
	ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
	e := echo.New()
	e.POST("/resume-shares", ctrl.Create)
	for _, tt := range []struct {
		name   string
		body   string
		status int
		hidden bool
	}{
		{"他人の書類", `{"resume_document_id":11,"company_id":8,"application_id":6}`, 403, false},
		{"他社を指定", `{"resume_document_id":7,"company_id":10,"application_id":6}`, 409, false},
		{"関連先を二重指定", `{"resume_document_id":7,"company_id":8,"application_id":6,"scout_id":4}`, 400, false},
		{"有効な共有", `{"resume_document_id":7,"company_id":8,"application_id":6}`, 201, false},
		{"スカウト経由の共有", `{"resume_document_id":7,"company_id":8,"scout_id":4}`, 201, false},
		{"公開対象外", `{"resume_document_id":7,"company_id":8,"scout_id":4}`, 403, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store.hidden = tt.hidden
			req := httptest.NewRequest(http.MethodPost, "/resume-shares", strings.NewReader(tt.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(3)))
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tt.status {
				t.Fatalf("status = %d, body = %s", res.Code, res.Body)
			}
		})
	}
}

func TestResumeShareHiddenStudentDoesNotRevealShareState(t *testing.T) {
	now := time.Now()
	for _, share := range []models.ResumeShare{{}, {ID: 9, UserID: 3, RevokedAt: &now}} {
		store := &shareStoreStub{student: 3, company: 8, hidden: true, share: share}
		ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
		e := echo.New()
		e.GET("/students/:userID/resume", ctrl.ForStudent)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, companyShareRequest("/students/3/resume", 8, 7))
		if res.Code != 403 || strings.Contains(res.Body.String(), "\"reason\"") {
			t.Fatalf("status=%d body=%s", res.Code, res.Body)
		}
	}
}

func TestResumeShareRevoke(t *testing.T) {
	store := &shareStoreStub{student: 3, otherActiveStudent: 4, company: 8, share: models.ResumeShare{ID: 9, UserID: 3}}
	ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
	e := echo.New()
	e.DELETE("/resume-shares/:id", ctrl.Revoke)
	for _, tc := range []struct {
		user   uint
		status int
	}{{4, 403}, {3, 204}, {3, 204}} {
		req := httptest.NewRequest(http.MethodDelete, "/resume-shares/9", nil)
		req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, tc.user))
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("user=%d status=%d body=%s", tc.user, res.Code, res.Body)
		}
	}
}

func TestResumeShareVisibilityChangesAfterURLIssued(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*shareStoreStub)
		status int
	}{
		{"正常", func(*shareStoreStub) {}, 200},
		{"公開対象外", func(s *shareStoreStub) { s.hidden = true }, 403},
		{"共有元の関係が終了", func(s *shareStoreStub) { s.invalidSource = true }, 403},
		{"DB障害", func(s *shareStoreStub) { s.dbErr = errors.New("DB unavailable") }, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &shareStoreStub{student: 3, company: 8,
				share:    models.ResumeShare{ID: 9, UserID: 3, CompanyID: 8, ResumeDocumentID: 7},
				document: models.ResumeDocument{ID: 7, UserID: 3}}
			ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
			ctrl.openPDF = func(models.ResumeDocument) (*resumesvc.AnnotatedFile, error) {
				return &resumesvc.AnnotatedFile{Reader: strings.NewReader("%PDF-test"), Size: 9, CloseFunc: func() error { return nil }}, nil
			}
			e := echo.New()
			e.GET("/students/:userID/resume", ctrl.ForStudent)
			e.GET("/resume-pdf", ctrl.PDF)
			issue := httptest.NewRecorder()
			e.ServeHTTP(issue, companyShareRequest("/students/3/resume", 8, 7))
			var response companyShareResponse
			if err := json.Unmarshal(issue.Body.Bytes(), &response); err != nil || !response.Shared {
				t.Fatalf("URL発行失敗: %s", issue.Body)
			}
			tc.change(store)
			issue = httptest.NewRecorder()
			e.ServeHTTP(issue, companyShareRequest("/students/3/resume", 8, 7))
			if issue.Code != tc.status || (tc.status != 200 && strings.Contains(issue.Body.String(), "resume-pdf#")) {
				t.Fatalf("URL再発行: %d %s", issue.Code, issue.Body)
			}
			req := companyShareRequest("/resume-pdf", 8, 7)
			req.Header.Set("X-Resume-View", strings.TrimPrefix(response.URL, "/api/company-portal/resume-pdf#"))
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tc.status || (tc.status != 200 && (store.viewCount != 0 || strings.Contains(res.Body.String(), "%PDF-"))) {
				t.Fatalf("PDF取得: %d %s, views=%d", res.Code, res.Body, store.viewCount)
			}
		})
	}
}

func TestResumeSharePDFOpenFailureAndRecheck(t *testing.T) {
	for _, tc := range []struct {
		name             string
		openErr          error
		revokeDuringOpen bool
		status           int
	}{
		{"ファイルなし", resumesvc.ErrDocumentFileNotReady, false, 404},
		{"ストレージ障害", errors.New("private-path.pdf"), false, 500},
		{"取得準備中に取り消し", nil, true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &shareStoreStub{student: 3, company: 8,
				share:    models.ResumeShare{ID: 9, UserID: 3, CompanyID: 8, ResumeDocumentID: 7},
				document: models.ResumeDocument{ID: 7, UserID: 3}}
			ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
			ctrl.openPDF = func(models.ResumeDocument) (*resumesvc.AnnotatedFile, error) {
				if tc.openErr != nil {
					return nil, tc.openErr
				}
				if tc.revokeDuringOpen {
					now := time.Now()
					store.share.RevokedAt = &now
				}
				return &resumesvc.AnnotatedFile{Reader: strings.NewReader("%PDF-test"), Size: 9, CloseFunc: func() error { return nil }}, nil
			}
			e := echo.New()
			e.GET("/resume-pdf", ctrl.PDF)
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, sharePDFClaims{
				ShareID: 9, CompanyID: 8, CompanyUserID: 7,
				RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))},
			}).SignedString(ctrl.signKey)
			if err != nil {
				t.Fatal(err)
			}
			req := companyShareRequest("/resume-pdf", 8, 7)
			req.Header.Set("X-Resume-View", token)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tc.status || store.viewCount != 0 || strings.Contains(res.Body.String(), "private-path.pdf") || strings.Contains(res.Body.String(), "%PDF-") {
				t.Fatalf("status=%d body=%s views=%d", res.Code, res.Body, store.viewCount)
			}
		})
	}
}

func TestResumeSharePDFChecksExpiryViewerAndRevocation(t *testing.T) {
	store := &shareStoreStub{
		student: 3, company: 8,
		share:    models.ResumeShare{ID: 9, UserID: 3, CompanyID: 8, ResumeDocumentID: 7},
		document: models.ResumeDocument{ID: 7, UserID: 3},
	}
	ctrl := NewResumeShareController(store, &resumesvc.ResumeService{}, "test-signing-key")
	ctrl.openPDF = func(doc models.ResumeDocument) (*resumesvc.AnnotatedFile, error) {
		const pdf = "%PDF-test"
		return &resumesvc.AnnotatedFile{Reader: strings.NewReader(pdf), Size: int64(len(pdf)), CloseFunc: func() error { return nil }}, nil
	}
	e := echo.New()
	e.GET("/resume-pdf", ctrl.PDF)
	now := time.Now()
	for _, tt := range []struct {
		name    string
		user    uint
		expires time.Time
		revoked *time.Time
		status  int
	}{
		{"閲覧できる", 7, now.Add(time.Minute), nil, 200},
		{"別担当者", 6, now.Add(time.Minute), nil, 403},
		{"有効期限切れ", 7, now.Add(-time.Second), nil, 403},
		{"発行後に取り消し", 7, now.Add(time.Minute), &now, 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store.share.RevokedAt = tt.revoked
			req := companyShareRequest("/resume-pdf", 8, tt.user)
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, sharePDFClaims{
				ShareID: 9, CompanyID: 8, CompanyUserID: 7,
				RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(tt.expires)},
			}).SignedString(ctrl.signKey)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Resume-View", token)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tt.status || res.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("status = %d, response = %s, headers = %v", res.Code, res.Body, res.Header())
			}
			if res.Code == 200 && (res.Header().Get("Content-Type") != "application/pdf" || res.Body.String() != "%PDF-test") {
				t.Fatalf("PDF response invalid: %s", res.Body)
			}
		})
	}
}

func companyShareRequest(path string, companyID, companyUserID uint) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	ctx := context.WithValue(req.Context(), middleware.CompanyIDContextKey, companyID)
	ctx = context.WithValue(ctx, middleware.CompanyUserIDContextKey, companyUserID)
	return req.WithContext(ctx)
}
