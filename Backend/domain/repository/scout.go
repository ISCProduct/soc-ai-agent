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
