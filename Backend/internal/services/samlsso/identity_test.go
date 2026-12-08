package samlsso

import (
	"errors"
	"strings"
	"testing"

	"Backend/internal/models"

	"github.com/crewjam/saml"
)

func assertionWith(nameID, format string, attrs map[string][]string) *saml.Assertion {
	a := &saml.Assertion{Subject: &saml.Subject{NameID: &saml.NameID{Value: nameID, Format: format}}}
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
			want: Identity{SubjectKey: "7:p-1", Email: "taro@st.example.ac.jp", Name: "山田 太郎", Affiliations: []string{"student", "member"}},
		},
		{
			name: "メールの属性が無くても、NameID がメールの形なら使う",
			a:    assertionWith("hanako@example.ac.jp", "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", nil),
			want: Identity{SubjectKey: "7:hanako@example.ac.jp", Email: "hanako@example.ac.jp"},
		},
		{
			name: "その場限りの NameID は本人の目印にしない（メールを使う）",
			a:    assertionWith("tmp-123", string(saml.TransientNameIDFormat), map[string][]string{"mail": {"taro@st.example.ac.jp"}}),
			want: Identity{SubjectKey: "7:taro@st.example.ac.jp", Email: "taro@st.example.ac.jp"},
		},
		{
			name: "区分に学生の値が無ければ教職員として扱う",
			a:    assertionWith("p-2", persistent, map[string][]string{"mail": {"sensei@example.ac.jp"}, "eduPersonScopedAffiliation": {"faculty@example.ac.jp"}}),
			want: Identity{SubjectKey: "7:p-2", Email: "sensei@example.ac.jp", Affiliations: []string{"faculty"}, IsStaff: true},
		},
		{
			name: "属性の名前を指定したら、その属性だけを見る",
			cfg: func(c *models.SchoolSAMLConfig) {
				c.AttrEmail = "schoolMail"
				c.AttrAffiliation = "kubun"
				c.StudentValues = "gakusei"
			},
			a:    assertionWith("p-3", persistent, map[string][]string{"mail": {"wrong@example.ac.jp"}, "schoolMail": {"taro@example.ac.jp"}, "kubun": {"GAKUSEI"}}),
			want: Identity{SubjectKey: "7:p-3", Email: "taro@example.ac.jp", Affiliations: []string{"gakusei"}},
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
			name: "長すぎる NameID はハッシュにして oauth_id に収める",
			a:    assertionWith(strings.Repeat("x", 300), persistent, map[string][]string{"mail": {"taro@example.ac.jp"}}),
			want: Identity{SubjectKey: "7:sha256:", Email: "taro@example.ac.jp"},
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
			if !strings.HasPrefix(got.SubjectKey, tc.want.SubjectKey) || len(got.SubjectKey) > maxSubjectKeyLen {
				t.Fatalf("SubjectKey = %q, want prefix %q", got.SubjectKey, tc.want.SubjectKey)
			}
			if got.Email != tc.want.Email || got.Name != tc.want.Name || got.IsStaff != tc.want.IsStaff || strings.Join(got.Affiliations, ",") != strings.Join(tc.want.Affiliations, ",") {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
