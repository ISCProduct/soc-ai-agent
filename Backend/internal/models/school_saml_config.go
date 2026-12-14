package models

import "time"

// 学校の SAML ログインの状態（SOCAIAGENT-858）。
const (
	// SAMLStatusDisabled はログインに使わない。
	SAMLStatusDisabled = "disabled"
	// SAMLStatusTesting はテストログイン（属性の確認）だけ受け付ける。ログインはさせない。
	SAMLStatusTesting = "testing"
	// SAMLStatusEnabled はログインに使う。テストログインも受け付ける。
	SAMLStatusEnabled = "enabled"
)

// SchoolSAMLConfig は学校ごとの SAML ログインの設定（SOCAIAGENT-858）。
// 学園の中でも学校ごとに IdP が違ってよいように、学校単位で1行持つ。
type SchoolSAMLConfig struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	SchoolID uint   `gorm:"not null;uniqueIndex" json:"school_id"`
	Status   string `gorm:"size:16;not null;default:'disabled'" json:"status"`
	// IdPMetadataXML は学校の IdP のメタデータ（XML）。署名の証明書と SSO の宛先をここから読む。
	IdPMetadataXML string `gorm:"column:idp_metadata_xml;type:mediumtext;not null" json:"idp_metadata_xml"`
	// IdPDisplayName はログイン画面に出す IdP の名前（例：Microsoft アカウント）。
	IdPDisplayName string `gorm:"column:idp_display_name;size:100;not null;default:''" json:"idp_display_name"`
	// 属性の名前。空なら、よく使われる名前を順に探す。
	AttrEmail       string `gorm:"size:255;not null;default:''" json:"attr_email"`
	AttrName        string `gorm:"size:255;not null;default:''" json:"attr_name"`
	AttrAffiliation string `gorm:"size:255;not null;default:''" json:"attr_affiliation"`
	// StudentValues は区分の属性のうち、学生とみなす値（カンマ区切り）。
	StudentValues string `gorm:"size:255;not null;default:'student'" json:"student_values"`
	// AllowedEmailDomains はログインを許すメールのドメイン（カンマ区切り）。空なら誰もログインできない。
	AllowedEmailDomains string    `gorm:"size:1000;not null;default:''" json:"allowed_email_domains"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func (SchoolSAMLConfig) TableName() string {
	return "school_saml_configs"
}
