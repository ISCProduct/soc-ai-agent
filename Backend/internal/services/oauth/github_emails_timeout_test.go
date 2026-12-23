package oauth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"Backend/internal/services/tenantbinding/bindingtest"
	"Backend/internal/terms"

	"golang.org/x/oauth2"
)

// hangingEmails は GitHub の /user/emails だけ、要求の context が終わるまで応答しない。ほかは fake に任せる。
type hangingEmails struct{ fake *fakeProvider }

func (h hangingEmails) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme+"://"+req.URL.Host+req.URL.Path == githubEmailsURL {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return h.fake.RoundTrip(req)
}

// Codex レビュー Minor: GitHub のメール一覧が返ってこなくても、短い時間で打ち切って未確認として扱う。
// 学園のサブドメインでは、未確認なので学園に入れずに拒否する（作らない）。
func TestHandleGitHubCallback_EmailsTimeoutIsUnverified(t *testing.T) {
	t.Setenv("USER_SECRET", userSecret)
	prev := githubEmailsTimeout
	githubEmailsTimeout = 50 * time.Millisecond
	t.Cleanup(func() { githubEmailsTimeout = prev })

	fake := &fakeProvider{t: t, responses: map[string]fakeResponse{
		fakeTokenURL:  okToken,
		githubUserURL: {200, `{"id":42,"login":"octo","email":"s@a.example.ac.jp"}`},
	}}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: hangingEmails{fake: fake}})
	repo := &oauthUserRepoStub{}
	binder, _ := bindingtest.New()
	svc := newOAuthTestService(repo, terms.Policy{})
	svc.SetTenantBinder(binder)

	start := time.Now()
	_, err := svc.HandleGitHubCallback(ctx, "code", bindingtest.OrgA)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("打ち切られていない: %v", elapsed)
	}
	if err == nil || err.Error() != "tenant email not verified" {
		t.Fatalf("err = %v, want tenant email not verified", err)
	}
	if len(repo.created) != 0 {
		t.Fatalf("拒否したのに作った: %+v", repo.created[0])
	}
}
