package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Backend/internal/safego"
	"Backend/internal/services/shared"
)

// CalendarSyncer は予定の変更を Google カレンダーへ伝える（*CalendarSyncService が満たす）。
// 送信待ちは予定の保存と同じトランザクションで DB に残るので、SyncNow が失敗しても定期処理が拾い直す。
type CalendarSyncer interface {
	ShouldSync(userID uint) bool
	SyncNow(scheduleID uint)
}

// calendarSyncStore は予定の保存と同期の送信待ちを同じトランザクションで書く（*repositories.ScheduleRepository が満たす）。
type calendarSyncStore interface {
	CreateWithCalendarSync(ctx context.Context, event *models.ScheduleEvent, eventID string) error
	UpdateWithCalendarSync(ctx context.Context, event *models.ScheduleEvent, eventID string) error
	DeleteWithCalendarSync(ctx context.Context, id, userID uint, googleEventID string) error
}

type ScheduleService struct {
	repo         repository.ScheduleRepository
	calendarSync CalendarSyncer
	syncStore    calendarSyncStore
}

func NewScheduleService(repo repository.ScheduleRepository) *ScheduleService {
	return &ScheduleService{repo: repo}
}

// SetCalendarSyncService はGoogleカレンダー同期サービスを注入する（オプション）。
// repo が送信待ちを書けない（テストの偽物など）ときは同期しない。
func (s *ScheduleService) SetCalendarSyncService(svc CalendarSyncer) {
	store, ok := s.repo.(calendarSyncStore)
	if !ok {
		return
	}
	s.calendarSync = svc
	s.syncStore = store
}

// syncing は、この利用者の予定を Google へ同期するか。連携していない利用者には送信待ちを作らない。
func (s *ScheduleService) syncing(userID uint) bool {
	return s.calendarSync != nil && s.calendarSync.ShouldSync(userID)
}

// syncSoon は送信待ちをすぐ処理する。失敗・プロセス停止でも、送信待ちが残るので定期処理が拾い直す。
func (s *ScheduleService) syncSoon(scheduleID uint) {
	safego.Go(func() { s.calendarSync.SyncNow(scheduleID) })
}

// 予定の作成の入力エラー。controller は errors.Is で 400 にし、それ以外（DB 障害など）は 500 にする（SOCAIAGENT-840）。
// 文言は API の本文にそのまま出るので、以前の errors.New の文言と同じにしている。
var (
	ErrCompanyNameRequired = errors.New("company_name is required")
	ErrScheduledAtRequired = errors.New("scheduled_at is required")
)

func (s *ScheduleService) Create(userID uint, companyName, stage, title string, scheduledAt time.Time, notes string) (*models.ScheduleEvent, error) {
	if strings.TrimSpace(companyName) == "" {
		return nil, ErrCompanyNameRequired
	}
	if scheduledAt.IsZero() {
		return nil, ErrScheduledAtRequired
	}
	event := &models.ScheduleEvent{
		UserID:      userID,
		CompanyName: companyName,
		Stage:       models.ScheduleStage(stage),
		Title:       title,
		ScheduledAt: scheduledAt,
		Notes:       notes,
	}
	if !s.syncing(userID) {
		if err := s.repo.Create(event); err != nil {
			return nil, err
		}
		return event, nil
	}
	if err := s.syncStore.CreateWithCalendarSync(context.Background(), event, NewCalendarEventID()); err != nil {
		return nil, err
	}
	s.syncSoon(event.ID)
	return event, nil
}

func (s *ScheduleService) Get(userID, eventID uint) (*models.ScheduleEvent, error) {
	event, err := s.repo.FindByID(eventID)
	if err != nil {
		return nil, err
	}
	if event.UserID != userID {
		return nil, shared.ErrForbidden
	}
	return event, nil
}

func (s *ScheduleService) Update(userID, eventID uint, companyName, stage string, title *string, scheduledAt time.Time, notes *string) (*models.ScheduleEvent, error) {
	event, err := s.repo.FindByID(eventID)
	if err != nil {
		return nil, err
	}
	if event.UserID != userID {
		return nil, shared.ErrForbidden
	}
	if strings.TrimSpace(companyName) != "" {
		event.CompanyName = companyName
	}
	if stage != "" {
		event.Stage = models.ScheduleStage(stage)
	}
	// title・notes は、送られていない（nil）なら変えない。空文字が送られたら空にする（SOCAIAGENT-777）
	if title != nil {
		event.Title = *title
	}
	if !scheduledAt.IsZero() {
		event.ScheduledAt = scheduledAt
	}
	if notes != nil {
		event.Notes = *notes
	}
	if !s.syncing(userID) {
		if err := s.repo.Update(event); err != nil {
			return nil, err
		}
		return event, nil
	}
	if err := s.syncStore.UpdateWithCalendarSync(context.Background(), event, NewCalendarEventID()); err != nil {
		return nil, err
	}
	s.syncSoon(event.ID)
	return event, nil
}

func (s *ScheduleService) Delete(userID, eventID uint) error {
	event, err := s.repo.FindByID(eventID)
	if err != nil {
		return err
	}
	if event.UserID != userID {
		return shared.ErrForbidden
	}
	if !s.syncing(userID) {
		return s.repo.Delete(eventID)
	}
	if err := s.syncStore.DeleteWithCalendarSync(context.Background(), eventID, userID, event.GoogleCalendarEventID); err != nil {
		return err
	}
	s.syncSoon(eventID)
	return nil
}

func (s *ScheduleService) List(userID uint) ([]models.ScheduleEvent, error) {
	return s.repo.ListByUser(userID)
}

func (s *ScheduleService) ListByRange(userID uint, from, to time.Time) ([]models.ScheduleEvent, error) {
	return s.repo.ListByUserAndRange(userID, from, to)
}

// ExportICS は指定ユーザーの全スケジュールを iCalendar 形式で返す。
func (s *ScheduleService) ExportICS(userID uint) (string, error) {
	events, err := s.repo.ListByUser(userID)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//soc-ai-agent//Schedule//JA\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString("METHOD:PUBLISH\r\n")

	for _, ev := range events {
		title := ev.Title
		if title == "" {
			title = fmt.Sprintf("%s - %s", ev.CompanyName, ev.Stage)
		}
		dtStart := ev.ScheduledAt.UTC().Format("20060102T150405Z")
		dtEnd := ev.ScheduledAt.UTC().Add(time.Hour).Format("20060102T150405Z")
		uid := fmt.Sprintf("schedule-%d@soc-ai-agent", ev.ID)

		b.WriteString("BEGIN:VEVENT\r\n")
		b.WriteString(foldICSLine("UID:" + uid))
		b.WriteString(foldICSLine("DTSTART:" + dtStart))
		b.WriteString(foldICSLine("DTEND:" + dtEnd))
		b.WriteString(foldICSLine("SUMMARY:" + escapeICS(title)))
		if ev.Notes != "" {
			b.WriteString(foldICSLine("DESCRIPTION:" + escapeICS(ev.Notes)))
		}
		b.WriteString(foldICSLine("CATEGORIES:" + escapeICS(string(ev.Stage))))
		b.WriteString("END:VEVENT\r\n")
	}

	b.WriteString("END:VCALENDAR\r\n")
	return b.String(), nil
}

// foldICSLine は RFC 5545 に従い、75オクテット超の行を CRLF + スペースで折り返す
func foldICSLine(line string) string {
	const maxOctets = 75
	var b strings.Builder
	octets := 0
	for _, r := range line {
		encoded := []byte(string(r))
		if octets+len(encoded) > maxOctets {
			b.WriteString("\r\n ")
			octets = 1 // 折り返しの先頭スペース分
		}
		b.WriteRune(r)
		octets += len(encoded)
	}
	b.WriteString("\r\n")
	return b.String()
}

func escapeICS(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, ";", "\\;")
	s = strings.ReplaceAll(s, ",", "\\,")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return s
}

// FoldICSLine is an exported wrapper for foldICSLine for use in external tests.
func FoldICSLine(line string) string { return foldICSLine(line) }
