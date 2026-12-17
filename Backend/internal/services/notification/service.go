// Package notification は個人宛のアプリ内通知（#2033）を扱う。
//
// 締切・選考結果・スカウト・先生の案内を1か所に集め、ヘッダのベルと未読バッジで見落としを防ぐ。
// 通知の作成は本来の処理（応募の更新・スカウトの送信など）の付け足しなので、失敗しても
// 本来の処理は止めず、ログだけ残す（Notify はエラーを返さない）。
package notification

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"Backend/internal/models"
)

// ErrNotFound は本人の通知が見つからない（他人の通知を含む）ことを表す。
var ErrNotFound = errors.New("notification not found")

// Notice は作成する通知の内容。
type Notice struct {
	UserID uint
	Kind   string
	Title  string
	Body   string
	Link   string
	// DedupeKey は同じイベントの二重通知を防ぐキー。空なら重複を見ない。
	DedupeKey string
}

// Notifier は通知を作る側（応募・スカウト・案内）が使う。
type Notifier interface {
	Notify(n Notice)
}

// Store は通知の永続化（repositories.NotificationRepository が満たす）。
type Store interface {
	// Create は新しく作れたら true、同じ dedupe_key がすでにあれば false を返す
	Create(n *models.Notification) (bool, error)
	ListForUser(userID uint, limit int, beforeID uint) ([]models.Notification, error)
	ListUnreadForUser(userID uint, limit int, excludeKinds []string) ([]models.Notification, error)
	UnreadCount(userID uint) (int64, error)
	MarkRead(userID, id uint, at time.Time) (int64, error)
	MarkAllRead(userID uint, at time.Time) error
	ScheduleEventsBetween(from, to time.Time) ([]models.ScheduleEvent, error)
	NotificationSettings(ctx context.Context, userID uint) (models.NotificationSetting, error)
	SaveNotificationSettings(ctx context.Context, s *models.NotificationSetting) error
	ReminderEmail(ctx context.Context, userID uint) (email string, verified bool, err error)
}

// ReminderMailer は予定の通知のメールを送る（email.EmailService が満たす。SOCAIAGENT-603）。
type ReminderMailer interface {
	SendScheduleReminderEmailContext(ctx context.Context, to, heading, when, link string) error
}

// Service はアプリ内通知のサービス。
type Service struct {
	store  Store
	mailer ReminderMailer
	appURL string
	now    func() time.Time

	// メールの送信の時間制限（1通ごと）と、1回の定期処理でメールに使ってよい時間の合計。
	// net/smtp には読み書きの期限が無く、応答しないサーバーで送信が戻らないことがあるため（#3064 のレビュー）。
	emailTimeout time.Duration
	emailBudget  time.Duration
}

// SetReminderMailer は予定の通知のメールの送り先と、メールに載せるリンクの基点（APP_URL）を設定する。
// 設定しなければメールは送らない（アプリ内の通知だけ）。
func (s *Service) SetReminderMailer(m ReminderMailer, appURL string) {
	s.mailer = m
	s.appURL = appURL
}

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now, emailTimeout: reminderEmailTimeout, emailBudget: reminderEmailBudget}
}

const (
	maxTitleRunes = 200
	maxBodyRunes  = 1000
	maxLinkRunes  = 500
	// MaxListLimit は一覧で一度に返す最大件数。
	MaxListLimit = 50
)

func truncateRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Notify は通知を1件作る。宛先・種類・見出しが無ければ作らない。失敗してもログだけ残す。
func (s *Service) Notify(n Notice) {
	s.notify(n)
}

// notify は通知を1件作り、新しく作れたら true を返す（同じ dedupe_key がすでにある・失敗したときは false）。
func (s *Service) notify(n Notice) bool {
	if s == nil || s.store == nil || n.UserID == 0 || n.Kind == "" || strings.TrimSpace(n.Title) == "" {
		return false
	}
	row := &models.Notification{
		UserID: n.UserID,
		Kind:   n.Kind,
		Title:  truncateRunes(n.Title, maxTitleRunes),
		Body:   truncateRunes(n.Body, maxBodyRunes),
		Link:   truncateRunes(n.Link, maxLinkRunes),
	}
	if key := strings.TrimSpace(n.DedupeKey); key != "" {
		row.DedupeKey = &key
	}
	created, err := s.store.Create(row)
	if err != nil {
		log.Printf("[Notification] 作成に失敗 user_id=%d kind=%s: %v", n.UserID, n.Kind, err)
		return false
	}
	return created
}

// List は本人の通知を新しい順に返す。
func (s *Service) List(userID uint, limit int, beforeID uint) ([]models.Notification, error) {
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	return s.store.ListForUser(userID, limit, beforeID)
}

// ListUnread は本人の未読だけを新しい順に返す。excludeKinds の種類は除く。
func (s *Service) ListUnread(userID uint, limit int, excludeKinds []string) ([]models.Notification, error) {
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	return s.store.ListUnreadForUser(userID, limit, excludeKinds)
}

// UnreadCount は本人の未読の件数を返す。
func (s *Service) UnreadCount(userID uint) (int64, error) {
	return s.store.UnreadCount(userID)
}

// MarkRead は本人の通知1件を既読にする。他人の通知や存在しない通知は ErrNotFound（既読済みも同じ扱いにしない）。
func (s *Service) MarkRead(userID, id uint) error {
	n, err := s.store.MarkRead(userID, id, s.now())
	if err != nil {
		return err
	}
	if n == 0 {
		// 既読済みの本人の通知も0件になる。冪等にするため、本人の通知かどうかだけを見直す
		rows, err := s.store.ListForUser(userID, 1, id+1)
		if err != nil {
			return err
		}
		if len(rows) == 0 || rows[0].ID != id {
			return ErrNotFound
		}
	}
	return nil
}

// MarkAllRead は本人の未読をすべて既読にする。
func (s *Service) MarkAllRead(userID uint) error {
	return s.store.MarkAllRead(userID, s.now())
}

// sameDayStartHour は当日の朝の通知を出し始める時刻（JST）。定期処理は1時間ごとなので、7時台のどこかで届く。
const sameDayStartHour = 7

// dayBeforeLastHour は、24時間より先でも明日の予定の前日の通知を出す時刻（JST）。
// 定期処理は1時間ごとで、起動した時刻（例：毎時20分）を基準に動く。明日の 23:50 の予定は、今日 23:20 の回では
// 24時間より先で、次の 0:20 の回では「今日」の予定になるので、ここで拾わないと前日の通知が抜ける（#3064 のレビュー）。
const dayBeforeLastHour = 23

const (
	// reminderEmailTimeout はメール1通の送信を待つ上限。過ぎたら待たずに次へ進む。
	reminderEmailTimeout = 30 * time.Second
	// reminderEmailBudget は1回の定期処理でメールの送信に使う時間の合計の上限（定期処理の間隔の1時間より十分短く）。
	reminderEmailBudget = 10 * time.Minute
)

// NotifyUpcomingSchedules は予定（締切・面接など）の通知を出す（#2033、SOCAIAGENT-603）。
//   - 前日：予定の日が明日（JST）で、これから24時間以内（23時台の回では、明日の残りの予定もすべて）。見出しは「明日の予定」
//   - 当日の朝：予定の日が今日（JST）で、7時以降・予定の時刻より前。見出しは「今日の予定」
//
// それぞれ学生の設定（notification_settings）でオフにできる。定期処理から何度呼んでも、また複数のタスクで同時に
// 動いても、予定ごと（日時を変えたら別）・種類ごとに1件だけになる（dedupe_key の一意制約）。
// メールは、設定でオンにしていてメール認証が済んでいる学生に、通知を新しく作れたときだけ送る（二重に送らない）。
// メールはアプリ内の通知をすべて作ってから送るので、メールの送信が遅くても後ろの学生の通知は遅れない。
// 退会手続き中の学生の予定は、取得の時点で除く。
func (s *Service) NotifyUpcomingSchedules() {
	ctx := context.Background()
	now := s.now()
	nowJST := now.In(jst)
	today := dateOf(nowJST)
	tomorrow := today.AddDate(0, 0, 1)
	events, err := s.store.ScheduleEventsBetween(now, tomorrow.AddDate(0, 0, 1))
	if err != nil {
		log.Printf("[Notification] 予定の取得に失敗: %v", err)
		return
	}
	settings := map[uint]models.NotificationSetting{}
	var emails []reminderEmail
	for _, ev := range events {
		at := ev.ScheduledAt.In(jst)
		day := dateOf(at)
		var notice Notice
		sameDay := false
		switch {
		case day.Equal(tomorrow) && (ev.ScheduledAt.Sub(now) <= 24*time.Hour || nowJST.Hour() >= dayBeforeLastHour):
			notice = Notice{
				Title: fmt.Sprintf("明日の予定: %s", scheduleLabel(ev)),
				Body:  fmt.Sprintf("明日 %s に予定があります。準備を確認しましょう。", at.Format("1月2日 15:04")),
				// 前日の dedupe_key は #2033 のまま変えない（変えると作り済みの分をもう一度知らせてしまう）
				DedupeKey: fmt.Sprintf("schedule:%d:%d", ev.ID, ev.ScheduledAt.Unix()),
			}
		case day.Equal(today) && nowJST.Hour() >= sameDayStartHour && now.Before(ev.ScheduledAt):
			sameDay = true
			notice = Notice{
				Title:     fmt.Sprintf("今日の予定: %s", scheduleLabel(ev)),
				Body:      fmt.Sprintf("今日 %s に予定があります。", at.Format("15:04")),
				DedupeKey: fmt.Sprintf("schedule-day:%d:%d", ev.ID, ev.ScheduledAt.Unix()),
			}
		default:
			continue
		}
		setting, ok := settings[ev.UserID]
		if !ok {
			setting, err = s.store.NotificationSettings(ctx, ev.UserID)
			if err != nil {
				log.Printf("[Notification] 通知の設定の取得に失敗 user_id=%d: %v", ev.UserID, err)
				continue
			}
			settings[ev.UserID] = setting
		}
		if (sameDay && !setting.ScheduleSameDay) || (!sameDay && !setting.ScheduleDayBefore) {
			continue
		}
		notice.UserID = ev.UserID
		notice.Kind = models.NotificationKindDeadline
		notice.Link = "/schedule"
		if s.notify(notice) && setting.ScheduleEmail {
			emails = append(emails, reminderEmail{userID: ev.UserID, heading: notice.Title, at: at})
		}
	}
	s.sendReminderEmails(ctx, emails)
}

// reminderEmail は、通知を作り終えてから送る予定のメール1通分。
type reminderEmail struct {
	userID  uint
	heading string
	at      time.Time
}

// sendReminderEmails は予定の通知のメールを順に送る。1通ごとに emailTimeout まで待ち、合計で emailBudget を
// 過ぎたら残りは送らずにログだけ残す。メールの送信が戻らなくても、定期処理は先へ進み、次の回も始まる。
// 送れなかったメールは再送しない（通知は作り済みなので、次の回では新しく作れず、メールの対象にならない）。
func (s *Service) sendReminderEmails(ctx context.Context, emails []reminderEmail) {
	if s.mailer == nil || len(emails) == 0 {
		return
	}
	deadline := time.Now().Add(s.emailBudget)
	for i, m := range emails {
		if time.Now().After(deadline) {
			log.Printf("[Notification] 予定のメールの送信時間の上限を過ぎたため、残り %d 通を送らなかった", len(emails)-i)
			return
		}
		s.sendReminderEmail(ctx, m)
	}
}

// sendReminderEmail は予定の通知のメールを1通送る。メール認証が済んでいない学生には送らない。
// 本文は見出し・日時・リンクだけ（予定のメモは載せない）。ログにメールアドレスは出さない
// （送信のエラーの文に宛先が含まれることがあるので、伏せてから出す）。
func (s *Service) sendReminderEmail(ctx context.Context, m reminderEmail) {
	to, verified, err := s.store.ReminderEmail(ctx, m.userID)
	if err != nil {
		log.Printf("[Notification] 予定のメールの宛先の取得に失敗 user_id=%d: %v", m.userID, err)
		return
	}
	if !verified || strings.TrimSpace(to) == "" {
		return
	}
	link := strings.TrimRight(s.appURL, "/") + "/schedule"
	when := m.at.Format("2006年1月2日 15:04")
	// 1 通ごとの上限を ctx の期限で渡す。期限が来たら送信側が接続を切って戻るので、
	// 応答しないメールサーバーに送信が残り続けない（SOCAIAGENT-895 の dispatchCtx と同じ経路）。
	sendCtx, cancel := context.WithTimeout(ctx, s.emailTimeout)
	defer cancel()
	err = s.mailer.SendScheduleReminderEmailContext(sendCtx, to, m.heading, when, link)
	switch {
	case err == nil:
	case sendCtx.Err() != nil:
		log.Printf("[Notification] 予定のメールの送信が %s 以内に終わらなかったため、止めて次へ進む user_id=%d", s.emailTimeout, m.userID)
	default:
		// 宛先を伏せた文にしてから出す（ログの検査 logpolicy は宛先の変数をログの引数に置くこと自体を禁じている）
		detail := strings.ReplaceAll(err.Error(), to, "<宛先>")
		log.Printf("[Notification] 予定のメールの送信に失敗 user_id=%d: %s", m.userID, detail)
	}
}

// NotificationSettings は本人の予定の通知の設定を返す（行が無ければ初期値）。
func (s *Service) NotificationSettings(ctx context.Context, userID uint) (models.NotificationSetting, error) {
	return s.store.NotificationSettings(ctx, userID)
}

// SaveNotificationSettings は本人の予定の通知の設定を保存し、保存した値を返す。
func (s *Service) SaveNotificationSettings(ctx context.Context, userID uint, dayBefore, sameDay, email bool) (models.NotificationSetting, error) {
	setting := models.NotificationSetting{
		UserID:            userID,
		ScheduleDayBefore: dayBefore,
		ScheduleSameDay:   sameDay,
		ScheduleEmail:     email,
		UpdatedAt:         s.now(),
	}
	if err := s.store.SaveNotificationSettings(ctx, &setting); err != nil {
		return models.NotificationSetting{}, err
	}
	return setting, nil
}

// dateOf は JST の日付（時刻を 0:00 にそろえたもの）。
func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// scheduleLabel は予定の見出し。タイトルは任意入力なので、空なら会社名と選考段階で補う
// （ICS 出力と同じ考え方。同じ日に複数の予定があっても区別できるように）。
func scheduleLabel(ev models.ScheduleEvent) string {
	if t := strings.TrimSpace(ev.Title); t != "" {
		return t
	}
	parts := make([]string, 0, 2)
	if c := strings.TrimSpace(ev.CompanyName); c != "" {
		parts = append(parts, c)
	}
	if st := strings.TrimSpace(string(ev.Stage)); st != "" {
		parts = append(parts, st)
	}
	if len(parts) == 0 {
		return "予定"
	}
	return strings.Join(parts, " ")
}

var jst = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Tokyo"); err == nil {
		return loc
	}
	return time.FixedZone("JST", 9*60*60)
}()

// applicationStatusLabels は学生に知らせる選考ステータスと、その見出し。
// 学生が自分で変えたとき（応募・辞退・承諾）は通知しない（呼び出し側で学校・企業の更新だけに絞る）。
var applicationStatusLabels = map[string]string{
	"document_screening":    "書類選考が始まりました",
	"document_passed":       "書類選考を通過しました",
	"interview_scheduled":   "面接の予定が入りました",
	"interview_in_progress": "面接の選考が進んでいます",
	"offered":               "内定の連絡がありました",
	"rejected":              "選考結果のお知らせ",
}

// ApplicationStatusNotice は学校・企業が選考ステータスを変えたときの通知を返す。知らせない変更なら ok=false。
func ApplicationStatusNotice(userID, applicationID uint, status, companyName string) (Notice, bool) {
	label, ok := applicationStatusLabels[status]
	if !ok || userID == 0 {
		return Notice{}, false
	}
	body := "応募の状況を確認しましょう。"
	if companyName != "" {
		body = companyName + " の選考状況が更新されました。応募の状況を確認しましょう。"
	}
	return Notice{
		UserID:    userID,
		Kind:      models.NotificationKindApplication,
		Title:     label,
		Body:      body,
		Link:      "/applications",
		DedupeKey: fmt.Sprintf("application:%d:%s", applicationID, status),
	}, true
}
