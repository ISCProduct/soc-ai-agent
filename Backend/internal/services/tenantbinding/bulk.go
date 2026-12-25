package tenantbinding

import (
	"context"
	"fmt"
)

// Summary は一括の移し替えの結果。件数だけを持ち、メールアドレスは持たない。
type Summary struct {
	// BySlug は移す（dry-run では移す予定の）件数を学園の slug ごとに数えたもの。
	BySlug map[string]int
	// Skipped はどの学園のドメインにも一致しなかった件数。
	Skipped int
	// Moved は実際に移した件数（dry-run では 0）。
	Moved int
	// Related は付け替える（dry-run では付け替える予定の）関連データの件数。表の名前ごと（api_call_logs を含む）。
	// 日次の集計（api_call_log_daily）は24ヶ月より古い明細を畳んで消した合計で利用者を持たないため、作り直す件数は常に 0。
	Related map[string]int64
}

// BindDefaultUsers は既定組織にいる、メール確認済みの利用者を、メールのドメインの学園へ移す（J7）。
// dryRun なら件数だけを数えて何も変えない。対象はシステム管理者・ゲスト・退会済みを除く。
// 1人ずつ別のトランザクションで移すので、途中で失敗しても、それまでに移した利用者はそのまま残る（もう一度走らせれば続きから移す）。
func (b *Binder) BindDefaultUsers(ctx context.Context, dryRun bool) (Summary, error) {
	sum := Summary{BySlug: map[string]int{}, Related: map[string]int64{}}
	users, err := b.orgs.ListBindableDefaultUsers(ctx)
	if err != nil {
		return sum, err
	}
	for i := range users {
		u := &users[i]
		org, school, err := b.orgs.ResolveByEmail(ctx, u.Email)
		if err != nil {
			return sum, err
		}
		if org == nil {
			sum.Skipped++
			continue
		}
		sum.BySlug[org.Slug]++
		counts, err := b.orgs.CountUserScopedRows(ctx, u.ID)
		if err != nil {
			return sum, err
		}
		for table, n := range counts {
			if n > 0 {
				sum.Related[table] += n
			}
		}
		if dryRun {
			continue
		}
		if err := b.Move(ctx, u, org.ID, schoolIDOf(school)); err != nil {
			return sum, fmt.Errorf("user_id=%d: %w", u.ID, err)
		}
		sum.Moved++
	}
	return sum, nil
}
