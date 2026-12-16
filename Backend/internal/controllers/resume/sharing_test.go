package resume

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/middleware"
	"Backend/internal/models"
	resumesvc "Backend/internal/services/resume"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
)

type shareStoreStub struct {
	resumeShareStore
	student  uint
	company  uint
	share    models.ResumeShare
	document models.ResumeDocument
}

func (s *shareStoreStub) ActiveStudent(_ context.Context, userID uint) (bool, error) {
	return userID == s.student, nil
}

func (s *shareStoreStub) ApplicationStudent(_ context.Context, companyID, _ uint) (uint, error) {
	if companyID != s.company {
		return 0, repository.ErrNotFound
	}
	return s.student, nil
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
	if s.share.RevokedAt != nil || s.company != companyID || s.share.ID != id {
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
	}{
		{"他人の書類", `{"resume_document_id":11,"company_id":8,"application_id":6}`, 403},
		{"他社を指定", `{"resume_document_id":7,"company_id":10,"application_id":6}`, 409},
		{"関連先を二重指定", `{"resume_document_id":7,"company_id":8,"application_id":6,"scout_id":4}`, 400},
		{"有効な共有", `{"resume_document_id":7,"company_id":8,"application_id":6}`, 201},
	} {
		t.Run(tt.name, func(t *testing.T) {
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
