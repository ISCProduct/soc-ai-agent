package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

// Google カレンダー同期の送信待ちを処理する（SOCAIAGENT-830）。
//
// 送信待ち（calendar_sync_jobs）は予定の保存と同じトランザクションで入る。ここではその行を確保し、
// その時点の DB の予定に Google を合わせる（作成・更新・削除のどれを送るかは行ではなく予定の有無で決める）。
// 順番が入れ替わっても、何回走っても結果は同じになる。プロセスが落ちても行が残り、次の回で拾い直す。

const (
	calendarJobLease     = 2 * time.Minute
	calendarJobBatch     = 20
	calendarJobMaxTries  = 8
	calendarJobRetention = 30 * 24 * time.Hour
)

// calendarJobTimeout は1件の同期（トークン更新・送信・応答の読み取り）の期限。確保の期間より短くし、
// 期限が切れて別のタスクが同じ行を確保し直す前に、送信を終えるか打ち切る。テストで差し替える。
var calendarJobTimeout = 30 * time.Second

// calendarJobBackoff は attempts 回失敗したあとの待ち時間。足りない分は最後の値。
var calendarJobBackoff = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour,
}

var eventIDEncoding = base32.HexEncoding.WithPadding(base32.NoPadding)

// NewCalendarEventID は Google に作る予定の ID を返す。Google は base32hex の小文字（a-v, 0-9）を受け付ける。
// 予定 ID から計算せずランダムにするのは、staging と本番で同じ Google アカウントを使ったとき、
// 別環境の予定 ID が衝突して相手の予定を上書きしないようにするため。
func NewCalendarEventID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read はエラーを返さない（Go 1.24〜）
	return strings.ToLower(eventIDEncoding.EncodeToString(b))
}

// ShouldSync は利用者の予定を同期するか（連携しているか）。DB の障害は「連携あり」として扱い、送信待ちを残す
// （連携なしとすると、その変更は Google へ届かないまま気づけない。連携が無ければ処理の側で捨てる）。
func (s *CalendarSyncService) ShouldSync(userID uint) bool {
	_, err := s.tokenRepo.FindByUserID(userID)
	return err == nil || !errors.Is(err, repository.ErrNotFound)
}

// SyncNow は予定1件の送信待ちをすぐ処理する。他のタスクが処理中なら何もしない（そちらが同期する）。
func (s *CalendarSyncService) SyncNow(scheduleID uint) {
	if s.jobs == nil {
		return
	}
	ctx := context.Background()
	job, err := s.jobs.ClaimBySchedule(ctx, scheduleID, time.Now(), calendarJobLease)
	if err != nil {
		log.Printf("[CalendarSync] claim schedule=%d: %v", scheduleID, err)
		return
	}
	if job != nil {
		s.runJob(ctx, *job)
	}
}

// RunPending は処理してよい送信待ちをまとめて処理する。定期処理から呼ぶ。
func (s *CalendarSyncService) RunPending() {
	if s.jobs == nil {
		return
	}
	ctx := context.Background()
	now := time.Now()
	jobs, err := s.jobs.ClaimDue(ctx, now, calendarJobBatch, calendarJobLease)
	if err != nil {
		log.Printf("[CalendarSync] claim due: %v", err)
		return
	}
	for _, job := range jobs {
		// 前の行の処理で時間を使い、確保の残りが送信の期限より短くなった行は触らない。処理中に期限が切れると
		// 別のタスクが同じ予定を同時に処理し、古い内容が後から Google に届くことがある。期限が切れれば拾い直される。
		if job.LockedUntil != nil && time.Until(*job.LockedUntil) < calendarJobTimeout {
			log.Printf("[CalendarSync] defer schedule=%d: lease nearly expired", job.ScheduleID)
			continue
		}
		s.runJob(ctx, job)
	}
	if err := s.jobs.PurgeFailed(ctx, now.Add(-calendarJobRetention)); err != nil {
		log.Printf("[CalendarSync] purge failed jobs: %v", err)
	}
}

func (s *CalendarSyncService) runJob(ctx context.Context, job models.CalendarSyncJob) {
	// Google の応答が止まっても戻れるよう期限を付ける。結果の保存は期限の外（ctx）で行う。
	rctx, cancel := context.WithTimeout(ctx, calendarJobTimeout)
	err := s.reconcile(rctx, job)
	cancel()
	var storeErr error
	switch {
	case err == nil:
		storeErr = s.jobs.Done(ctx, job)
	case errors.Is(err, errCalendarNotConnected):
		log.Printf("[CalendarSync] drop schedule=%d user=%d: not connected", job.ScheduleID, job.UserID)
		storeErr = s.jobs.Done(ctx, job)
	case isRetryableCalendar(err) && job.Attempts+1 < calendarJobMaxTries:
		wait := calendarJobBackoff[min(job.Attempts, len(calendarJobBackoff)-1)]
		log.Printf("[CalendarSync] retry schedule=%d user=%d attempt=%d in=%s: %v", job.ScheduleID, job.UserID, job.Attempts+1, wait, err)
		storeErr = s.jobs.Retry(ctx, job, time.Now().Add(wait), truncateError(err))
	default:
		log.Printf("[CalendarSync] gave up schedule=%d user=%d attempt=%d: %v", job.ScheduleID, job.UserID, job.Attempts+1, err)
		storeErr = s.jobs.Fail(ctx, job, time.Now(), truncateError(err))
	}
	if storeErr != nil {
		// 行は確保の期限が切れれば拾い直される。
		log.Printf("[CalendarSync] save job result schedule=%d: %v", job.ScheduleID, storeErr)
	}
}

// reconcile はその時点の DB の予定に Google を合わせる。
func (s *CalendarSyncService) reconcile(ctx context.Context, job models.CalendarSyncJob) error {
	jobEventID := ""
	if job.GoogleEventID != nil {
		jobEventID = *job.GoogleEventID
	}
	ev, err := s.scheduleRepo.FindByID(job.ScheduleID)
	if errors.Is(err, repository.ErrNotFound) {
		return s.DeleteEvent(ctx, job.UserID, jobEventID)
	}
	if err != nil {
		return &retryableCalendarError{msg: fmt.Sprintf("load schedule: %v", err)}
	}
	if ev.GoogleCalendarEventID != "" {
		err := s.putEvent(ctx, job.UserID, ev.GoogleCalendarEventID, ev)
		if !errors.Is(err, errEventGone) {
			return err
		}
		// Google 側で消されていたら作り直す。
	}
	if jobEventID == "" {
		return errors.New("no event id to create")
	}
	if err := s.insertEvent(ctx, job.UserID, jobEventID, ev); err != nil {
		return err
	}
	if err := s.eventIDs.SetGoogleEventID(ctx, ev.ID, jobEventID); err != nil {
		// やり直すと同じ ID で送るので、409 → 更新になり二重にはならない。
		return &retryableCalendarError{msg: fmt.Sprintf("save event id: %v", err)}
	}
	return nil
}

func truncateError(err error) string {
	msg := err.Error()
	if r := []rune(msg); len(r) > 500 {
		return string(r[:500])
	}
	return msg
}
