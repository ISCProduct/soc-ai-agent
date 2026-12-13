package models

import (
	"strings"
	"time"
)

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

// Confirming は、拾った希望の確認（asking が confirm*）の答え待ちか。確認前の希望は推薦の段に使わない。
func (p *ChatSessionPreference) Confirming() bool { return strings.HasPrefix(p.Asking, "confirm") }
