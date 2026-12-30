package interview

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/shared"
)

// 離脱・再接続で in_progress のまま残った面接を閉じる定期処理（SOCAIAGENT-1061）。
const (
	defaultStaleGraceMinutes = 15
	// staleSweepBatch は1回の定期処理で閉じる上限。残りは次の回に回す。
	staleSweepBatch = 100
	// staleReportWindow より前に始まった面接は閉じるだけでレポートを作らない。
	// 定期処理を入れた最初の回に、溜まっていた古い面接のレポートを一度に作る負荷と AI 費用を避ける。
	// 通常は閾値（既定60分）を過ぎた直後の回で閉じるので、この制限に掛かるのは長い停止の後だけ。
	staleReportWindow = 24 * time.Hour
)

// staleSessionStore は期限切れ面接の検索と、取り合いに強い終了。
// repositories.InterviewSessionRepository が実装する。
type staleSessionStore interface {
	ListStaleInProgress(ctx context.Context, startedBefore time.Time, limit int) ([]models.InterviewSession, error)
	MarkFinishedIfInProgress(ctx context.Context, id uint, endedAt time.Time) (bool, error)
}

// 本番のリポジトリが実装していることをコンパイル時に確かめる（実装漏れは実行時の型判定で気づけないため）。
var _ staleSessionStore = (*repositories.InterviewSessionRepository)(nil)

// StaleSessionSweepEnabled は定期処理を動かすか。INTERVIEW_STALE_SESSION_SWEEP=off で止める（ロールバック用）。
func StaleSessionSweepEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("INTERVIEW_STALE_SESSION_SWEEP")), "off")
}

// staleSessionThreshold は開始からこの時間を過ぎた in_progress を期限切れとみなす。
// サーバーのターン上限（INTERVIEW_TURN_MAX_MINUTES）を超えた面接はもう続けられないので、
// それに猶予（INTERVIEW_STALE_SESSION_GRACE_MINUTES）を足す。
func staleSessionThreshold() time.Duration {
	grace := shared.GetIntEnv("INTERVIEW_STALE_SESSION_GRACE_MINUTES", defaultStaleGraceMinutes)
	if grace < 0 {
		grace = defaultStaleGraceMinutes
	}
	return turnMaxDuration() + time.Duration(grace)*time.Minute
}

// CloseStaleSessions は期限切れの in_progress を終了にし、枠を返し、費用推定を書き、
// 発話があればレポート生成を投入する。閉じた件数と投入した件数を返す。
// 複数タスクで同時に走っても、条件付き更新に勝った1つだけが後続を行う。
func (s *InterviewService) CloseStaleSessions(ctx context.Context, now time.Time) (closed, enqueued int, err error) {
	store, ok := s.sessionRepo.(staleSessionStore)
	if !ok {
		return 0, 0, errors.New("session repository does not support stale session sweep")
	}
	sessions, err := store.ListStaleInProgress(ctx, now.Add(-staleSessionThreshold()), staleSweepBatch)
	if err != nil {
		return 0, 0, err
	}
	for _, session := range sessions {
		c, e := s.closeStaleSession(ctx, store, session, now)
		if c {
			closed++
		}
		if e {
			enqueued++
		}
	}
	return closed, enqueued, nil
}

// closeStaleSession は1件を閉じる。ログにはセッションIDだけを出す（個人情報を出さない）。
func (s *InterviewService) closeStaleSession(ctx context.Context, store staleSessionStore, session models.InterviewSession, now time.Time) (closed, enqueued bool) {
	won, err := store.MarkFinishedIfInProgress(ctx, session.ID, now)
	if err != nil {
		slog.Warn("interview stale session close failed", "session_id", session.ID, "error", err)
		return false, false
	}
	if !won {
		// 学生の終了や別タスクが先に閉じた
		return false, false
	}
	session.Status = "finished"
	session.EndedAt = &now
	s.capacityGate.Release(ctx, session.ID, session.OrganizationID)
	session.EstimatedCostUSD = s.finishCost(session.ID, session.StartedAt, now)
	if err := s.sessionRepo.Update(&session); err != nil {
		slog.Warn("interview stale session cost update failed", "session_id", session.ID, "error", err)
	}
	if session.StartedAt != nil && now.Sub(*session.StartedAt) > staleReportWindow {
		return true, false
	}
	if s.utterRepo != nil {
		// 取得に失敗したときは通常の終了と同じく投入する（生成側が空の面接を扱う）
		if utterances, err := s.utterRepo.FindBySessionID(session.ID); err == nil && len(utterances) == 0 {
			return true, false
		}
	}
	return true, s.enqueueReportGeneration(session.ID)
}
