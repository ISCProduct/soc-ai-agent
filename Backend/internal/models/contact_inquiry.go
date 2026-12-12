package models

import "time"

// 問い合わせの種別（SOCAIAGENT-895）。
const (
	ContactCategoryGeneral    = "general"    // 一般の問い合わせ
	ContactCategoryDisclosure = "disclosure" // 個人情報の開示請求
	ContactCategoryDeletion   = "deletion"   // 削除依頼
	ContactCategoryOther      = "other"      // その他
)

// ContactCategoryLabels は種別の表示名。ここに無い種別は受け付けない。
var ContactCategoryLabels = map[string]string{
	ContactCategoryGeneral:    "一般の問い合わせ",
	ContactCategoryDisclosure: "個人情報の開示請求",
	ContactCategoryDeletion:   "削除依頼",
	ContactCategoryOther:      "その他",
}

// ContactInquiry はお問い合わせフォームからの受付（SOCAIAGENT-895）。
// プライバシーポリシー第7項が案内する窓口。未ログインでも送れるので UserID は任意。
type ContactInquiry struct {
	ID        uint      `gorm:"primaryKey"`
	UserID    *uint     `gorm:"index"`
	Category  string    `gorm:"size:20;not null"`
	Name      string    `gorm:"size:100;not null"`
	Email     string    `gorm:"size:254;not null"`
	Body      string    `gorm:"type:text;not null"`
	CreatedAt time.Time `gorm:"precision:3"`
}

func (ContactInquiry) TableName() string { return "contact_inquiries" }
