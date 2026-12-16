package edinet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 認証エラーは HTTP 200 の JSON で返るので、空の一覧として扱わない（レビュー指摘）。
func TestClient_ErrorBodyWithStatus200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"StatusCode":401,"message":"Access denied due to invalid subscription key."}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "dummy-key")
	if _, err := c.ListDocuments(context.Background(), time.Now()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("認証エラーを検出していない: %v", err)
	}
	if _, err := c.FetchCSVZip(context.Background(), "S1"); err == nil {
		t.Error("書類取得でも認証エラーを検出する")
	}
}

// URL の解析エラーにキーを含めない。
func TestClient_RequestErrorDoesNotLeakKey(t *testing.T) {
	c := NewClient("https://api.example.com/%zz", "secret-key-123")
	_, err := c.ListDocuments(context.Background(), time.Now())
	if err == nil || strings.Contains(err.Error(), "secret-key-123") {
		t.Errorf("エラー文にキーが含まれる、またはエラーにならない: %v", err)
	}
}

func TestDocument_ViewerURL(t *testing.T) {
	tests := []struct {
		name string
		doc  Document
		want string
	}{
		{"PDF があるときは PDF へ直接つなぐ", Document{DocID: "S100WOE6", PDFFlag: "1"}, "https://disclosure2dl.edinet-fsa.go.jp/searchdocument/pdf/S100WOE6.pdf"},
		{"PDF がないときは閲覧ページ", Document{DocID: "S100WOE6", PDFFlag: "0"}, "https://disclosure2.edinet-fsa.go.jp/WZEK0040.aspx?S100WOE6"},
		{"pdfFlag が無い応答でも閲覧ページ", Document{DocID: "S100WOE6"}, "https://disclosure2.edinet-fsa.go.jp/WZEK0040.aspx?S100WOE6"},
		{"書類 ID の区切り文字はパスに入れない", Document{DocID: "S100/../x", PDFFlag: "1"}, "https://disclosure2dl.edinet-fsa.go.jp/searchdocument/pdf/S100%2F..%2Fx.pdf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.doc.ViewerURL(); got != tt.want {
				t.Errorf("ViewerURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

// 「関係会社の状況」の表は type=1（インライン XBRL）で取る。
func TestClient_FetchXBRLZipRequestsType1(t *testing.T) {
	var gotPath, gotType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotType = r.URL.Path, r.URL.Query().Get("type")
		_, _ = w.Write([]byte("PK"))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "dummy-key").FetchXBRLZip(context.Background(), "S1"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/documents/S1" || gotType != "1" {
		t.Errorf("path=%q type=%q, want /documents/S1 type=1", gotPath, gotType)
	}
}

// 通信の失敗だけを ErrTransport にする（呼び出し側はこれと 429 のときだけその日を打ち切る）。
func TestClient_TransportErrorIsDistinguished(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	c := NewClient(srv.URL, "dummy-key")
	if _, err := c.FetchXBRLZip(context.Background(), "S1"); err == nil || errors.Is(err, ErrTransport) {
		t.Errorf("404 は通信の失敗ではない: %v", err)
	}
	srv.Close()
	if _, err := c.FetchXBRLZip(context.Background(), "S1"); !errors.Is(err, ErrTransport) {
		t.Errorf("接続できないときは ErrTransport: %v", err)
	}
}

// 本文の受信途中で切れた・5xx が返ったときも、取り直せば直り得る失敗として ErrTransport にする（その日を進めない）。
func TestClient_TemporaryFailuresAreTransport(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"本文の受信途中で切れる", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("PK"))
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				_ = conn.Close()
			}
		}},
		{"HTTP 503", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }},
		{"HTTP 500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }},
		{"200 の JSON で StatusCode 500", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"StatusCode":500,"message":"Internal Server Error"}`))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			if _, err := NewClient(srv.URL, "dummy-key").FetchXBRLZip(context.Background(), "S1"); !errors.Is(err, ErrTransport) {
				t.Errorf("ErrTransport にする: %v", err)
			}
		})
	}
}
