package samlsso

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"Backend/internal/models"

	"github.com/crewjam/saml"
)

var (
	// ErrEmailMissing は IdP からメールアドレスを受け取れなかったとき。
	ErrEmailMissing = errors.New("saml: email attribute missing")
	// ErrDomainNotAllowed はメールのドメインが、学校で許したドメインに無いとき。
	ErrDomainNotAllowed = errors.New("saml: email domain not allowed")
)

// よく使われる属性の名前。設定で名前を指定しないときに、この順に探す。
var (
	emailAttrNames = []string{
		"mail", "email", "emailAddress",
		"urn:oid:0.9.2342.19200300.100.1.3",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress",
	}
	nameAttrNames = []string{
		"displayName", "cn", "name",
		"urn:oid:2.16.840.1.113730.3.1.241",
		"urn:oid:2.5.4.3",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name",
	}
	affiliationAttrNames = []string{
		"eduPersonAffiliation", "eduPersonScopedAffiliation",
		"urn:oid:1.3.6.1.4.1.5923.1.1.1.1",
		"urn:oid:1.3.6.1.4.1.5923.1.1.1.9",
	}
)

// Identity は IdP の応答から取り出した、ログインする人の情報。
type Identity struct {
	// SubjectKey は users.oauth_id に入れる値。「学校の ID:SHA-256(IdP の発行元＋本人の目印)」。
	SubjectKey string
	Email      string
	Name       string
	// Affiliations は区分の属性の値（例：student, faculty）。送られないこともある。
	Affiliations []string
	// IsStaff は区分の属性があり、学生の値を1つも含まないとき true。区分の属性が無ければ false（学生として扱う）。
	IsStaff bool
}

// attributes は属性を名前（Name と FriendlyName の両方）から引けるようにする。
func attributes(a *saml.Assertion) map[string][]string {
	out := map[string][]string{}
	for _, st := range a.AttributeStatements {
		for _, attr := range st.Attributes {
			var vals []string
			for _, v := range attr.Values {
				if s := strings.TrimSpace(v.Value); s != "" {
					vals = append(vals, s)
				}
			}
			for _, key := range []string{attr.Name, attr.FriendlyName} {
				if key != "" {
					out[key] = append(out[key], vals...)
				}
			}
		}
	}
	return out
}

// pick は設定で名前が指定されていればその属性だけを、無ければ候補を順に探す。
func pick(attrs map[string][]string, configured string, candidates []string) []string {
	if configured = strings.TrimSpace(configured); configured != "" {
		return attrs[configured]
	}
	for _, name := range candidates {
		if v := attrs[name]; len(v) > 0 {
			return v
		}
	}
	return nil
}

// AttributeNames はテストログインで「何が送られてきたか」を見せるため、属性の名前と値を返す。
func AttributeNames(a *saml.Assertion) map[string][]string {
	return attributes(a)
}

// ExtractIdentity は検証済みの応答から、ログインする人の情報を取り出す。
// メールのドメインが許されていなければ ErrDomainNotAllowed を返す（許すドメインが空なら誰も通さない）。
func ExtractIdentity(a *saml.Assertion, cfg *models.SchoolSAMLConfig) (Identity, error) {
	attrs := attributes(a)
	var nameID, nameIDFormat string
	if a.Subject != nil && a.Subject.NameID != nil {
		nameID = strings.TrimSpace(a.Subject.NameID.Value)
		nameIDFormat = a.Subject.NameID.Format
	}

	email := ""
	if v := pick(attrs, cfg.AttrEmail, emailAttrNames); len(v) > 0 {
		email = v[0]
	} else if strings.TrimSpace(cfg.AttrEmail) == "" && strings.Contains(nameID, "@") {
		// 属性が無くても、NameID がメールアドレスの形なら使う（Entra ID の既定など）
		email = nameID
	}
	email = strings.ToLower(strings.TrimSpace(email))
	domain := EmailDomainOf(email)
	if domain == "" {
		return Identity{}, ErrEmailMissing
	}
	if !AllowsDomain(cfg, domain) {
		return Identity{}, ErrDomainNotAllowed
	}

	id := Identity{Email: email}
	if v := pick(attrs, cfg.AttrName, nameAttrNames); len(v) > 0 {
		id.Name = v[0]
	}
	for _, v := range pick(attrs, cfg.AttrAffiliation, affiliationAttrNames) {
		// eduPersonScopedAffiliation は student@example.ac.jp の形なので、@ より前を使う
		if i := strings.Index(v, "@"); i >= 0 {
			v = v[:i]
		}
		id.Affiliations = append(id.Affiliations, strings.ToLower(v))
	}
	if len(id.Affiliations) > 0 {
		students := splitList(cfg.StudentValues)
		id.IsStaff = !slices.ContainsFunc(id.Affiliations, func(v string) bool { return slices.Contains(students, v) })
	}

	// その場限りの NameID（transient）は毎回変わるので、本人の目印にはメールアドレスを使う
	subject := nameID
	if subject == "" || nameIDFormat == string(saml.TransientNameIDFormat) {
		subject = email
	}
	id.SubjectKey = SubjectKey(cfg.SchoolID, strings.TrimSpace(a.Issuer.Value), subject)
	return id, nil
}

// SubjectKey は users.oauth_id に入れる本人の目印を作る。
//
//   - IdP の発行元（検証済みの Issuer）を含める。学校が IdP を差し替えたとき、新しい IdP の別人が
//     同じ NameID を持っていても、前の IdP の本人と取り違えない。証明書の更新では発行元は変わらない。
//   - ハッシュにする。users.oauth_id は大文字小文字を区別しない照合なので、生の NameID だと
//     Alice と alice が同じ人になる。16進の小文字なら照合の規則に左右されない。長さも 255 文字に収まる。
func SubjectKey(schoolID uint, issuer, subject string) string {
	sum := sha256.Sum256([]byte(issuer + "\x00" + subject))
	return fmt.Sprintf("%d:%s", schoolID, hex.EncodeToString(sum[:]))
}

// SchoolPrefix は SubjectKey の学校の部分。同じ学校の SAML の本人かどうかを見分ける。
func SchoolPrefix(schoolID uint) string {
	return fmt.Sprintf("%d:", schoolID)
}

// splitList はカンマ区切りの設定値を、小文字・前後の空白なしの一覧にする。空の要素は捨てる。
func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// EmailDomainOf はメールアドレスのドメインを小文字で返す。形が違えば空。
func EmailDomainOf(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return ""
	}
	return email[at+1:]
}

// AllowsDomain は設定がそのドメインのログインを許しているか。
func AllowsDomain(cfg *models.SchoolSAMLConfig, domain string) bool {
	return domain != "" && slices.Contains(splitList(cfg.AllowedEmailDomains), domain)
}
