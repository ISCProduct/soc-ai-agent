// Package terms は現行の規約と、登録時に受理する版を管理する。
package terms

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

const PrivacyVersion = "2026-11-19"

var ErrVersionsRequired = errors.New("最新版の利用規約とプライバシーポリシーを確認し、同意してください")

type Versions struct {
	Terms   string `json:"terms_version"`
	Privacy string `json:"privacy_version"`
}

type Policy struct {
	Versions
	Body             string `json:"-"`
	ReconsentEnabled bool   `json:"-"`
}

func FromEnvironment() Policy {
	reconsent, _ := strconv.ParseBool(os.Getenv("TERMS_RECONSENT_ENABLED"))
	return NewPolicy(os.Getenv("TERMS_VERSION"), os.Getenv("TERMS_BODY"), reconsent)
}

func NewPolicy(version, body string, reconsent bool) Policy {
	policy := Policy{Versions: Versions{Privacy: PrivacyVersion}}
	if _, err := time.Parse(time.DateOnly, version); err == nil && strings.TrimSpace(body) != "" {
		policy.Terms = version
		policy.Body = body
		policy.ReconsentEnabled = reconsent
	}
	return policy
}

func (p Policy) Published() bool { return p.Terms != "" }

func (p Policy) Registration(input Versions) (Versions, error) {
	if !p.Published() {
		return Versions{}, nil
	}
	if input != p.Versions {
		return Versions{}, ErrVersionsRequired
	}
	return input, nil
}

type policyKey struct{}

func WithPolicy(ctx context.Context, policy Policy) context.Context {
	return context.WithValue(ctx, policyKey{}, policy)
}

func PolicyFromContext(ctx context.Context) Policy {
	policy, _ := ctx.Value(policyKey{}).(Policy)
	return policy
}
