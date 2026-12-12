package models

import "time"

// ChatSessionPreference は、チャット診断で本人が伝えた希望（分野・勤務地。SOCAIAGENT-850）。
// 職種は ConversationContext.JobCategoryIDs を使う。
// 値は空=まだ聞いていない、"*"=こだわらない、それ以外はカンマ区切り（jobpref.SplitStored）。
type ChatSessionPreference struct {
	SessionID   string `gorm:"primaryKey;size:255"`
	UserID      uint   `gorm:"not null;index"`
	Industries  string `gorm:"size:255;not null;default:''"`
	Prefectures string `gorm:"size:255;not null;default:''"`
	// Asking は、いま聞いている質問（confirm / industry / location）。空なら聞き終わり。
	Asking    string `gorm:"size:20;not null;default:''"`
	CreatedAt time.Time
	UpdatedAt time.Time
}
