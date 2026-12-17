package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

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
	DeleteWithCalendarSync(ctx context.Context, id, userID uint) error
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
	// ErrInvalidStage は選考段階が一覧（models.ScheduleStages）に無い（SOCAIAGENT-972）。
	ErrInvalidStage = errors.New("stage must be one of 書類選考, 1次面接, 2次面接, 最終面接, 内定, その他")
	// ErrScheduleFieldTooLong は文字列が列の長さを超えている（SOCAIAGENT-972）。errors.Is で判定する。
	ErrScheduleFieldTooLong = errors.New("schedule field too long")
)

// fieldTooLongError は、どの項目が何文字までかを本文に出す。errors.Is(err, ErrScheduleFieldTooLong) で判定できる。
type fieldTooLongError struct {
	field string
	max   int
	unit  string // characters / bytes
}

func (e *fieldTooLongError) Error() string {
	return fmt.Sprintf("%s must be at most %d %s", e.field, e.max, e.unit)
}

func (e *fieldTooLongError) Is(target error) bool { return target == ErrScheduleFieldTooLong }

// checkLen は文字数（rune 数。MySQL の varchar の長さと同じ数え方）で上限を確かめる。
func checkLen(field, value string, max int) error {
	if utf8.RuneCountInString(value) > max {
		return &fieldTooLongError{field: field, max: max, unit: "characters"}
	}
	return nil
}

// checkBytes はバイト数で上限を確かめる（MySQL の TEXT 列はバイト数で決まる）。
func checkBytes(field, value string, max int) error {
	if len(value) > max {
		return &fieldTooLongError{field: field, max: max, unit: "bytes"}
	}
	return nil
}

func checkStage(stage string) error {
	if !models.ScheduleStage(stage).Valid() {
		return ErrInvalidStage
	}
	return nil
}

func (s *ScheduleService) Create(userID uint, companyName, stage, title string, scheduledAt time.Time, notes string) (*models.ScheduleEvent, error) {
	companyName = strings.TrimSpace(companyName)
	if companyName == "" {
		return nil, ErrCompanyNameRequired
	}
	if scheduledAt.IsZero() {
		return nil, ErrScheduledAtRequired
	}
	// 入力の検査（SOCAIAGENT-972）。列の長さを超えると DB エラー（500）になり、一覧に無い段階は画面で扱えない。
	if err := checkLen("company_name", companyName, models.ScheduleCompanyNameMaxLen); err != nil {
		return nil, err
	}
	if err := checkStage(stage); err != nil {
		return nil, err
	}
	if err := checkLen("title", title, models.ScheduleTitleMaxLen); err != nil {
		return nil, err
	}
	if err := checkBytes("notes", notes, models.ScheduleNotesMaxBytes); err != nil {
		return nil, err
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
	// 送られた値だけを検査する（SOCAIAGENT-972）。送られていない項目は、今の値が一覧外でも変えない。
	companyName = strings.TrimSpace(companyName)
	if err := checkLen("company_name", companyName, models.ScheduleCompanyNameMaxLen); err != nil {
		return nil, err
	}
	if title != nil {
		if err := checkLen("title", *title, models.ScheduleTitleMaxLen); err != nil {
			return nil, err
		}
	}
	if notes != nil {
		if err := checkBytes("notes", *notes, models.ScheduleNotesMaxBytes); err != nil {
			return nil, err
		}
	}
	event, err := s.repo.FindByID(eventID)
	if err != nil {
		return nil, err
	}
	if event.UserID != userID {
		return nil, shared.ErrForbidden
	}
	// 段階は、今の値から変えるときだけ一覧で検査する。編集画面はフォーム全体（今の段階を含む）を送るので、
	// 一覧外の古い段階の予定でも、段階を変えずにタイトルなどを直して保存できるようにする。
	if stage != "" && stage != string(event.Stage) {
		if err := checkStage(stage); err != nil {
			return nil, err
		}
	}
	if companyName != "" {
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
	if err := s.syncStore.DeleteWithCalendarSync(context.Background(), eventID, userID); err != nil {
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
