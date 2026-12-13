package samlsso

import (
	"errors"
	"strings"
	"testing"

	"Backend/internal/models"

	"github.com/crewjam/saml"
)

func assertionWith(nameID, format string, attrs map[string][]string) *saml.Assertion {
	a := &saml.Assertion{Issuer: saml.Issuer{Value: testIssuer}, Subject: &saml.Subject{NameID: &saml.NameID{Value: nameID, Format: format}}}
	st := saml.AttributeStatement{}
	for name, vals := range attrs {
		attr := saml.Attribute{Name: name}
		for _, v := range vals {
			attr.Values = append(attr.Values, saml.AttributeValue{Value: v})
		}
		st.Attributes = append(st.Attributes, attr)
	}
	a.AttributeStatements = []saml.AttributeStatement{st}
	return a
}

const testIssuer = "https://idp.example.ac.jp"

func key(subject string) string { return SubjectKey(7, testIssuer, subject) }

func TestSubjectKey(t *testing.T) {
	cases := []struct {
		name        string
		a, b        string // 発行元|目印
		wantSameKey bool
	}{
		{"同じ IdP の同じ人は同じ目印", "idp-a|abc", "idp-a|abc", true},
		{"IdP を差し替えたら、同じ NameID でも別の人", "idp-a|abc", "idp-b|abc", false},
		{"大文字小文字が違えば別の人（DB の照合に左右されない）", "idp-a|Alice", "idp-a|alice", false},
		{"区切りをずらしても同じにならない", "idp-a|bc", "idp-ab|c", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ia, sa, _ := strings.Cut(tc.a, "|")
			ib, sb, _ := strings.Cut(tc.b, "|")
			ka, kb := SubjectKey(7, ia, sa), SubjectKey(7, ib, sb)
			if (ka == kb) != tc.wantSameKey {
				t.Fatalf("%s と %s: same=%v", ka, kb, ka == kb)
			}
			if ka != strings.ToLower(ka) || len(ka) > 255 || !strings.HasPrefix(ka, SchoolPrefix(7)) {
				t.Fatalf("oauth_id に収まらない形: %s", ka)
			}
		})
	}
}

func TestExtractIdentity(t *testing.T) {
	persistent := string(saml.PersistentNameIDFormat)
	base := models.SchoolSAMLConfig{SchoolID: 7, StudentValues: "student", AllowedEmailDomains: "st.example.ac.jp,example.ac.jp"}
	cases := []struct {
		name    string
		cfg     func(*models.SchoolSAMLConfig)
		a       *saml.Assertion
		want    Identity
		wantErr error
	}{
		{
			name: "よく使われる属性の名前から取る",
			a:    assertionWith("p-1", persistent, map[string][]string{"mail": {"Taro@ST.example.ac.jp"}, "displayName": {"山田 太郎"}, "eduPersonAffiliation": {"student", "member"}}),
			want: Identity{SubjectKey: key("p-1"), Email: "taro@st.example.ac.jp", Name: "山田 太郎", Affiliations: []string{"student", "member"}},
		},
		{
			name: "メールの属性が無くても、NameID がメールの形なら使う",
			a:    assertionWith("hanako@example.ac.jp", "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", nil),
			want: Identity{SubjectKey: key("hanako@example.ac.jp"), Email: "hanako@example.ac.jp"},
		},
		{
			name: "その場限りの NameID は本人の目印にしない（メールを使う）",
			a:    assertionWith("tmp-123", string(saml.TransientNameIDFormat), map[string][]string{"mail": {"taro@st.example.ac.jp"}}),
			want: Identity{SubjectKey: key("taro@st.example.ac.jp"), Email: "taro@st.example.ac.jp"},
		},
		{
			name: "区分に学生の値が無ければ教職員として扱う",
			a:    assertionWith("p-2", persistent, map[string][]string{"mail": {"sensei@example.ac.jp"}, "eduPersonScopedAffiliation": {"faculty@example.ac.jp"}}),
			want: Identity{SubjectKey: key("p-2"), Email: "sensei@example.ac.jp", Affiliations: []string{"faculty"}, IsStaff: true},
		},
		{
			name: "属性の名前を指定したら、その属性だけを見る",
			cfg: func(c *models.SchoolSAMLConfig) {
				c.AttrEmail = "schoolMail"
				c.AttrAffiliation = "kubun"
				c.StudentValues = "gakusei"
			},
			a:    assertionWith("p-3", persistent, map[string][]string{"mail": {"wrong@example.ac.jp"}, "schoolMail": {"taro@example.ac.jp"}, "kubun": {"GAKUSEI"}}),
			want: Identity{SubjectKey: key("p-3"), Email: "taro@example.ac.jp", Affiliations: []string{"gakusei"}},
		},
		{
			name:    "指定したメールの属性が無ければ、NameID に頼らず失敗する",
			cfg:     func(c *models.SchoolSAMLConfig) { c.AttrEmail = "schoolMail" },
			a:       assertionWith("taro@example.ac.jp", persistent, nil),
			wantErr: ErrEmailMissing,
		},
		{
			name:    "許すドメインが空なら誰も通さない",
			cfg:     func(c *models.SchoolSAMLConfig) { c.AllowedEmailDomains = " , " },
			a:       assertionWith("p-4", persistent, map[string][]string{"mail": {"taro@example.ac.jp"}}),
			wantErr: ErrDomainNotAllowed,
		},
		{
			name:    "許したドメインの下の別ドメインは通さない",
			a:       assertionWith("p-5", persistent, map[string][]string{"mail": {"taro@evil.example.ac.jp"}}),
			wantErr: ErrDomainNotAllowed,
		},
		{
			name: "長い NameID でも oauth_id に収める",
			a:    assertionWith(strings.Repeat("x", 300), persistent, map[string][]string{"mail": {"taro@example.ac.jp"}}),
			want: Identity{SubjectKey: key(strings.Repeat("x", 300)), Email: "taro@example.ac.jp"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			if tc.cfg != nil {
				tc.cfg(&cfg)
			}
			got, err := ExtractIdentity(tc.a, &cfg)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got.SubjectKey != tc.want.SubjectKey {
				t.Fatalf("SubjectKey = %q, want %q", got.SubjectKey, tc.want.SubjectKey)
			}
			if got.Email != tc.want.Email || got.Name != tc.want.Name || got.IsStaff != tc.want.IsStaff || strings.Join(got.Affiliations, ",") != strings.Join(tc.want.Affiliations, ",") {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
