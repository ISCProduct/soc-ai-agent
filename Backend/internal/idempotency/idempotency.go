// Package idempotency は、外部 API へ渡す冪等キーを context で運ぶ（SOCAIAGENT-975）。
//
// キューのワーカーがジョブ ID から作ったキーを載せ、メール送信の transport が Resend の Idempotency-Key に渡す。
// 再試行でも同じキーになるので、前の試行で送れていたメールはもう一度送られない。
// キーにはメールアドレス・トークンなどの個人情報を入れないこと（ジョブの種別と ID だけ）。
package idempotency

import "context"

type ctxKey struct{}

// WithKey は key を載せた context を返す。key が空なら ctx をそのまま返す。
func WithKey(ctx context.Context, key string) context.Context {
	if key == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, key)
}

// Key は ctx に載っている冪等キーを返す。無ければ空。
func Key(ctx context.Context) string {
	key, _ := ctx.Value(ctxKey{}).(string)
	return key
}
