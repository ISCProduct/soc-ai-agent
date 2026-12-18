package maintenance

import (
	"log/slog"
	"time"
)

// GuestContactInquiryRetention は未ログインの問い合わせを残す期間（SOCAIAGENT-895）。
// ログイン中の問い合わせは退会の物理削除で消えるので、ここでは扱わない。
const GuestContactInquiryRetention = 90 * 24 * time.Hour

// NewGuestContactInquiryPurger は、作成から90日を過ぎた未ログインの問い合わせを消す日次ジョブを作る。
// 削除の進め方（バッチ・上限・ログ）は期限切れトークンの削除と同じ。
// deleter には ContactInquiryRepository.DeleteExpired を ExpiredDeleterFunc で包んで渡す。
func NewGuestContactInquiryPurger(deleter ExpiredDeleter, logger *slog.Logger) *ExpiredTokenPurger {
	return &ExpiredTokenPurger{
		targets: []purgeTarget{{
			name:    "contact_inquiries",
			deleter: deleter,
			cutoff:  func(now time.Time) time.Time { return now.Add(-GuestContactInquiryRetention) },
		}},
		batchSize:  purgeBatchSize,
		maxBatches: purgeMaxBatches,
		pause:      purgeBatchPause,
		sleep:      time.Sleep,
		logger:     logger,
	}
}

// ExpiredDeleterFunc は関数を ExpiredDeleter として使う（context を受けるリポジトリのメソッドを渡すため）。
type ExpiredDeleterFunc func(cutoff time.Time, limit int) (int64, error)

func (f ExpiredDeleterFunc) DeleteExpired(cutoff time.Time, limit int) (int64, error) {
	return f(cutoff, limit)
}
