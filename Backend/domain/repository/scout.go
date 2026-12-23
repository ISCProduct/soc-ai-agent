package repository

import (
	"errors"
	"time"
)

// ErrScoutQuotaExceeded は企業ごとのスカウト送信上限に達したとき（SOCAIAGENT-694）。
var ErrScoutQuotaExceeded = errors.New("scout quota exceeded")

// ScoutQuota は「Since 以降に企業が送ったスカウトは Limit 件まで」という上限。
type ScoutQuota struct {
	Since time.Time
	Limit int
}

// BlockedCompany は学生がブロックした企業（SOCAIAGENT-1019）。学生に返す企業の情報は ID と企業名だけ。
// 企業の行が無く名前が取れないときは Name が空。
type BlockedCompany struct {
	ID   uint
	Name string
}
