package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"golang.org/x/oauth2"
)

var companyScopes = []string{
	"https://www.googleapis.com/auth/calendar.events",
	"https://www.googleapis.com/auth/calendar.freebusy",
}

func TestGoogleProvider_AuthURLはPKCEとofflineとconsentを付ける(t *testing.T) {
	g := NewGoogleProvider(&oauth2.Config{
		ClientID: "cid", RedirectURL: "https://example.test/api/google-calendar/callback",
		Scopes: companyScopes, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/auth"},
	})
	u, err := url.Parse(g.AuthURL("company:7|n|1.sig", "verifier-123"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	want := map[string]string{
		"state":                 "company:7|n|1.sig",
		"access_type":           "offline",
		"prompt":                "consent",
		"code_challenge_method": "S256",
		"code_challenge":        oauth2.S256ChallengeFromVerifier("verifier-123"),
		"scope":                 companyScopes[0] + " " + companyScopes[1],
		"redirect_uri":          "https://example.test/api/google-calendar/callback",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if q.Has("include_granted_scopes") {
		t.Error("include_granted_scopes は付けない")
	}
}

func TestGoogleProvider_Exchangeはverifierを送り権限を確かめる(t *testing.T) {
	cases := []struct {
		name    string
		scope   string
		wantErr error
	}{
		{name: "両方の権限がある", scope: companyScopes[0] + " " + companyScopes[1]},
		{name: "freebusyが外された", scope: companyScopes[0], wantErr: ErrScopeMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotVerifier string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				gotVerifier = r.PostForm.Get("code_verifier")
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"access_token":"at","refresh_token":"rt","token_type":"Bearer","expires_in":3600,"scope":%q}`, tc.scope)
			}))
			defer srv.Close()
			g := NewGoogleProvider(&oauth2.Config{ClientID: "cid", ClientSecret: "sec", Scopes: companyScopes,
				Endpoint: oauth2.Endpoint{TokenURL: srv.URL, AuthStyle: oauth2.AuthStyleInParams}})
			grant, err := g.Exchange(context.Background(), "code", "verifier-123")
			if gotVerifier != "verifier-123" {
				t.Fatalf("code_verifier = %q", gotVerifier)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && grant.RefreshToken != "rt" {
				t.Fatalf("refresh token = %q", grant.RefreshToken)
			}
		})
	}
}
