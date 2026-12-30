package company

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

type stubBriefRepo struct {
	companies []models.Company
	err       error
	gotLimit  int
	gotName   string
}

func (s *stubBriefRepo) GetCompaniesFiltered(limit, offset int, industry, name, tech string) ([]models.Company, int64, error) {
	s.gotLimit = limit
	s.gotName = name
	if s.err != nil {
		return nil, 0, s.err
	}
	return s.companies, int64(len(s.companies)), nil
}

func TestInterviewHintsService_BriefByName(t *testing.T) {
	exact := models.Company{ID: 7, Name: "架空株式会社", Description: "会社概要", IsActive: true}
	other := models.Company{ID: 8, Name: "架空株式会社ホールディングス", Description: "別企業", IsActive: true}
	cases := []struct {
		name      string
		companies []models.Company
		wantExact bool
		wantID    uint
		wantBrief bool
	}{
		{"完全一致が2件目", []models.Company{other, exact}, true, 7, true},
		{"部分一致だけ", []models.Company{other}, false, 8, true},
		{"該当なし", nil, false, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubBriefRepo{companies: tc.companies}
			svc := NewInterviewHintsService(repo, nil)
			brief, id, gotExact, err := svc.BriefByName("架空株式会社")
			if err != nil {
				t.Fatal(err)
			}
			if repo.gotLimit != 20 {
				t.Fatalf("候補数 = %d, want 20", repo.gotLimit)
			}
			if gotExact != tc.wantExact || id != tc.wantID || (brief != "") != tc.wantBrief {
				t.Fatalf("brief=%q id=%d exact=%v", brief, id, gotExact)
			}
		})
	}
}

func TestInterviewHintsService_FirstCompanyUsesLimitOne(t *testing.T) {
	repo := &stubBriefRepo{companies: []models.Company{{ID: 1, Name: "合成株式会社"}}}
	svc := NewInterviewHintsService(repo, nil)
	got, found, err := svc.FirstCompany("合成株式会社")
	if err != nil || !found || got.ID != 1 {
		t.Fatalf("got=%+v found=%v err=%v", got, found, err)
	}
	if repo.gotLimit != 1 {
		t.Fatalf("limit = %d, want 1", repo.gotLimit)
	}
}

func TestInterviewHintsService_FetchHints(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		handler http.HandlerFunc
		want    error
	}{
		{"RAG未設定", "", nil, ErrHintsRAGNotConfigured},
		{"接続不可", "http://127.0.0.1:1", nil, ErrHintsRAGUnavailable},
		{"200以外", "server", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, ErrHintsRAGBadResponse},
		{"不正JSON", "server", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{`))
		}, ErrHintsRAGInvalidBody},
		{"必須項目欠落", "server", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"style_tags":["論理重視"]}`))
		}, ErrHintsRAGInvalidBody},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.url == "server" {
				srv := httptest.NewServer(tc.handler)
				t.Cleanup(srv.Close)
				t.Setenv("RAG_REVIEW_URL", srv.URL)
			} else {
				t.Setenv("RAG_REVIEW_URL", tc.url)
			}
			svc := NewInterviewHintsService(&stubBriefRepo{}, nil)
			_, err := svc.FetchHints(context.Background(), "架空株式会社", "エンジニア", "")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
		})
	}

	t.Run("成功", func(t *testing.T) {
		var sent map[string]string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"style_tags":["論理重視"],"top_questions":["志望動機は？"]}`))
		}))
		t.Cleanup(srv.Close)
		t.Setenv("RAG_REVIEW_URL", srv.URL)
		svc := NewInterviewHintsService(&stubBriefRepo{}, nil)
		out, err := svc.FetchHints(context.Background(), "架空株式会社", "エンジニア", "企業名: 架空株式会社")
		if err != nil {
			t.Fatal(err)
		}
		if len(out.StyleTags) != 1 || out.CompanyBrief != "企業名: 架空株式会社" {
			t.Fatalf("out=%+v", out)
		}
		if sent["company_context"] != "企業名: 架空株式会社" || sent["position"] != "エンジニア" {
			t.Fatalf("sent=%v", sent)
		}
	})
}

func TestInterviewHintsService_FetchHintsRecordsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"style_tags":["論理重視"],"top_questions":["志望動機は？"],"usage":{"model":"gpt-test","prompt_tokens":30,"completion_tokens":10,"calls":1}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	var got []openai.Usage
	cli := &openai.Client{OnUsage: func(u openai.Usage) { got = append(got, u) }}
	svc := NewInterviewHintsService(&stubBriefRepo{}, cli)
	if _, err := svc.FetchHints(context.Background(), "架空株式会社", "エンジニア", ""); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Feature != usagectx.FeatureInterviewHints || got[0].PromptTokens != 30 {
		t.Fatalf("usage=%+v", got)
	}
}
