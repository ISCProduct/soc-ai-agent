package calendar

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"Backend/internal/crypto"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/application"
	"Backend/internal/services/notification"
	"Backend/internal/services/shared"
)

const (
	minDurationMin  = 15
	maxDurationMin  = 180
	maxWindow       = 31 * 24 * time.Hour
	maxInterviewers = 5
	maxSlots        = 40
	// leadTime は今から候補にしない・確定させない時間（面接官が予定に気づく余裕）。
	leadTime = time.Hour
	// claimTTL を過ぎても処理中のままの確定は、途中で止まったものとして押さえを外す。
	claimTTL = 5 * time.Minute
)

var interviewStageLabels = map[string]string{"first": "一次面接", "second": "二次面接", "final": "最終面接"}

var (
	// ErrSchedulingInvalid は入力値の誤り（422）。
	ErrSchedulingInvalid = errors.New("scheduling_invalid")
	// ErrSchedulingNotFound は依頼が無い・本人の応募でない（404。存在を区別しない）。
	ErrSchedulingNotFound = errors.New("scheduling_not_found")
	// ErrSchedulingClosed は確定済み・取り消し・期限切れ・選考終了（409）。
	ErrSchedulingClosed = errors.New("scheduling_closed")
	// ErrSlotTaken は確定しようとした枠に面接官の予定が入った（409）。
	ErrSlotTaken = errors.New("scheduling_slot_taken")
	// ErrCalendarUnavailable はカレンダーの API が失敗した（502）。空きを仮定して進めない。
	ErrCalendarUnavailable = errors.New("scheduling_calendar_unavailable")
)

// SchedulingStore は日程調整の永続化（*repositories.SchedulingRepository が満たす）。
type SchedulingStore interface {
	Settings(ctx context.Context, companyID uint) (*models.CompanySchedulingSetting, error)
	SaveSettings(ctx context.Context, s *models.CompanySchedulingSetting) error
	CreateRequest(ctx context.Context, req *models.SchedulingRequest, slots []models.SchedulingSlot) error
	FindRequestByTokenHash(ctx context.Context, tokenHash string) (*models.SchedulingRequest, error)
	FindRequest(ctx context.Context, id uint) (*models.SchedulingRequest, error)
	ListSlots(ctx context.Context, requestID uint) ([]models.SchedulingSlot, error)
	LatestRequest(ctx context.Context, applicationID uint) (*models.SchedulingRequest, error)
	ClaimSlot(ctx context.Context, requestID uint, interviewerIDs []uint, slot models.SchedulingSlot, now, staleBefore time.Time) error
	ReleaseClaim(ctx context.Context, requestID uint, now time.Time) error
	FinishConfirm(ctx context.Context, requestID, interviewID uint, eventID string, now time.Time) (bool, error)
}

type schedulingApps interface {
	FindByID(id uint) (*models.UserApplicationStatus, error)
}

type schedulingMembers interface {
	ListByCompanyID(companyID uint) ([]models.CompanyUser, error)
}

type schedulingCompanies interface {
	FindByID(id uint) (*models.Company, error)
}

// interviewCreator は確定した面接を選考の面接として作る（*application.SelectionService が満たす。SOCAIAGENT-911）。
type interviewCreator interface {
	CreateInterview(ctx context.Context, companyID, applicationID uint, in application.InterviewInput) (*models.SelectionInterview, error)
}

// SchedulingService は面接の日程調整（候補の作成・学生の確定・時間帯の設定）。
type SchedulingService struct {
	conn       *ConnectionService
	store      SchedulingStore
	apps       schedulingApps
	members    schedulingMembers
	companies  schedulingCompanies
	interviews interviewCreator
	notifier   notification.Notifier
	now        func() time.Time
}

func NewSchedulingService(conn *ConnectionService, store SchedulingStore, apps schedulingApps, members schedulingMembers,
	companies schedulingCompanies, interviews interviewCreator, notifier notification.Notifier) *SchedulingService {
	return &SchedulingService{conn: conn, store: store, apps: apps, members: members, companies: companies,
		interviews: interviews, notifier: notifier, now: time.Now}
}

func invalid(msg string) error { return fmt.Errorf("%w: %s", ErrSchedulingInvalid, msg) }

// ---- 面接を入れてよい時間帯 ----

// HoursSetting は画面とやり取りする時間帯。時刻は "HH:MM"。
type HoursSetting struct {
	Weekdays []int  `json:"weekdays"`
	Start    string `json:"start"`
	End      string `json:"end"`
	TimeZone string `json:"time_zone"`
}

func formatMinute(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func parseMinute(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// Hours は企業の時間帯を返す。未設定なら既定値（平日 9〜18 時 JST）。
func (s *SchedulingService) Hours(ctx context.Context, companyID uint) (*HoursSetting, error) {
	row, err := s.store.Settings(ctx, companyID)
	if err != nil {
		return nil, err
	}
	h, err := HoursFromSetting(row)
	if err != nil {
		return nil, err
	}
	out := &HoursSetting{Start: formatMinute(h.StartMinute), End: formatMinute(h.EndMinute), TimeZone: h.Location.String()}
	for _, d := range h.Weekdays {
		out.Weekdays = append(out.Weekdays, int(d))
	}
	return out, nil
}

// SaveHours は企業の時間帯を保存する。
func (s *SchedulingService) SaveHours(ctx context.Context, companyID uint, in HoursSetting) (*HoursSetting, error) {
	start, ok1 := parseMinute(in.Start)
	end, ok2 := parseMinute(in.End)
	if in.End == "24:00" {
		end, ok2 = 24*60, true
	}
	switch {
	case !ok1 || !ok2:
		return nil, invalid("開始と終了の時刻は HH:MM で入力してください")
	case start >= end:
		return nil, invalid("終了の時刻は開始より後にしてください")
	case len(in.Weekdays) == 0:
		return nil, invalid("面接を入れてよい曜日を1つ以上選んでください")
	}
	if _, err := time.LoadLocation(in.TimeZone); err != nil || in.TimeZone == "" || in.TimeZone == "Local" {
		return nil, invalid("タイムゾーンが正しくありません")
	}
	days := slices.Clone(in.Weekdays)
	slices.Sort(days)
	days = slices.Compact(days)
	parts := make([]string, 0, len(days))
	for _, d := range days {
		if d < 0 || d > 6 {
			return nil, invalid("曜日の値が正しくありません")
		}
		parts = append(parts, strconv.Itoa(d))
	}
	if err := s.store.SaveSettings(ctx, &models.CompanySchedulingSetting{
		CompanyID: companyID, Weekdays: strings.Join(parts, ","), StartMinute: start, EndMinute: end,
		TimeZone: in.TimeZone, UpdatedAt: s.now(),
	}); err != nil {
		return nil, err
	}
	return s.Hours(ctx, companyID)
}

// ---- 面接官 ----

// InterviewerOption は日程調整で選べる面接官。
type InterviewerOption struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// activeMembers は企業の有効な担当者（招待を受けてパスワードを決め、無効化されていない人）。
func (s *SchedulingService) activeMembers(companyID uint) (map[uint]models.CompanyUser, error) {
	list, err := s.members.ListByCompanyID(companyID)
	if err != nil {
		return nil, err
	}
	out := map[uint]models.CompanyUser{}
	for _, u := range list {
		if u.PasswordSet() && !u.Disabled() {
			out[u.ID] = u
		}
	}
	return out, nil
}

// Interviewers は企業の担当者と、Google カレンダーを連携しているかを返す。
func (s *SchedulingService) Interviewers(ctx context.Context, companyID uint) ([]InterviewerOption, error) {
	members, err := s.activeMembers(companyID)
	if err != nil {
		return nil, err
	}
	out := make([]InterviewerOption, 0, len(members))
	for _, u := range members {
		conn, err := s.conn.store.FindConnection(ctx, u.ID, models.CalendarProviderGoogle)
		if err != nil {
			return nil, err
		}
		name := u.Name
		if name == "" {
			name = u.Email
		}
		out = append(out, InterviewerOption{ID: u.ID, Name: name, Connected: conn.Active()})
	}
	slices.SortFunc(out, func(a, b InterviewerOption) int { return int(a.ID) - int(b.ID) })
	return out, nil
}

// refreshToken は面接官の Google の refresh token を返す。未連携・解除済みなら ok=false。
func (s *SchedulingService) refreshToken(ctx context.Context, companyUserID uint) (string, bool, error) {
	conn, err := s.conn.store.FindConnection(ctx, companyUserID, models.CalendarProviderGoogle)
	if err != nil {
		return "", false, err
	}
	if !conn.Active() {
		return "", false, nil
	}
	tok, err := crypto.DecryptToken(*conn.EncryptedRefreshToken, s.conn.encKey)
	if err != nil {
		return "", false, fmt.Errorf("refresh token の復号に失敗: %w", err)
	}
	return tok, true, nil
}

func (s *SchedulingService) google() (Provider, error) {
	p, ok := s.conn.providers[models.CalendarProviderGoogle]
	if !ok || s.conn.encKey == "" {
		return nil, ErrNotConfigured
	}
	return p, nil
}

// callCalendar はカレンダーの API の失敗を ErrCalendarUnavailable にする。
// refresh token が無効になっていたら連携を解除済みにする（設定画面で連携し直してもらう）。
func (s *SchedulingService) callCalendar(ctx context.Context, companyUserID uint, err error) error {
	if errors.Is(err, ErrTokenRevoked) {
		if rerr := s.conn.store.RevokeConnection(ctx, companyUserID, models.CalendarProviderGoogle, s.now()); rerr != nil {
			log.Printf("[Scheduling] 失効した連携の解除に失敗 company_user_id=%d: %v", companyUserID, rerr)
		}
		return fmt.Errorf("%w: 面接官のカレンダー連携が切れています。設定画面から連携し直してください", ErrCalendarUnavailable)
	}
	log.Printf("[Scheduling] カレンダーの API が失敗 company_user_id=%d: %v", companyUserID, err)
	return fmt.Errorf("%w: カレンダーの空き時間を確認できませんでした。時間をおいてもう一度お試しください", ErrCalendarUnavailable)
}

// ---- 候補の作成（企業） ----

// CreateInput は日程調整の開始の内容。
type CreateInput struct {
	Stage          string
	DurationMin    int
	WindowFrom     time.Time
	WindowTo       time.Time
	InterviewerIDs []uint
}

// RequestView は企業に返す日程調整の依頼。
type RequestView struct {
	ID             uint                    `json:"id"`
	Stage          string                  `json:"stage"`
	DurationMin    int                     `json:"duration_min"`
	Status         string                  `json:"status"`
	InterviewerIDs []uint                  `json:"interviewer_ids"`
	Slots          []models.SchedulingSlot `json:"slots"`
	ConfirmedSlot  *models.SchedulingSlot  `json:"confirmed_slot,omitempty"`
	CreatedAt      time.Time               `json:"created_at"`
	ConfirmedAt    *time.Time              `json:"confirmed_at,omitempty"`
}

func (s *SchedulingService) companyApplication(companyID, applicationID uint) (*models.UserApplicationStatus, error) {
	if companyID == 0 {
		return nil, shared.ErrForbidden
	}
	app, err := s.apps.FindByID(applicationID)
	if err != nil || app == nil || app.CompanyID != companyID {
		return nil, shared.ErrForbidden
	}
	return app, nil
}

// Create は面接官全員の空き時間から候補を作り、学生にリンクを知らせる。
func (s *SchedulingService) Create(ctx context.Context, companyID, requesterID, applicationID uint, in CreateInput) (*RequestView, error) {
	app, err := s.companyApplication(companyID, applicationID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	switch {
	case interviewStageLabels[in.Stage] == "":
		return nil, invalid("面接の段階は一次・二次・最終から選んでください")
	case in.DurationMin < minDurationMin || in.DurationMin > maxDurationMin || in.DurationMin%minDurationMin != 0:
		return nil, invalid("面接の長さは 15 分単位で 15〜180 分にしてください")
	case in.WindowFrom.IsZero() || in.WindowTo.IsZero() || !in.WindowFrom.Before(in.WindowTo):
		return nil, invalid("候補を探す期間の開始と終了を正しく入力してください")
	case !in.WindowTo.After(now):
		return nil, invalid("候補を探す期間が過ぎています")
	case in.WindowTo.Sub(in.WindowFrom) > maxWindow:
		return nil, invalid("候補を探す期間は 31 日以内にしてください")
	}
	// 先頭の面接官のカレンダーに予定を作るので、順番を保ったまま重複を除く。
	var ids []uint
	for _, id := range in.InterviewerIDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		ids = []uint{requesterID}
	}
	if len(ids) > maxInterviewers {
		return nil, invalid("面接官は 5 人までにしてください")
	}
	p, err := s.google()
	if err != nil {
		return nil, err
	}
	members, err := s.activeMembers(companyID)
	if err != nil {
		return nil, err
	}
	from := in.WindowFrom
	if notBefore := now.Add(leadTime); from.Before(notBefore) {
		from = notBefore
	}
	var busy []Interval
	for _, id := range ids {
		u, ok := members[id]
		if !ok {
			return nil, invalid("面接官は自社の有効な担当者から選んでください")
		}
		tok, connected, err := s.refreshToken(ctx, id)
		if err != nil {
			return nil, err
		}
		if !connected {
			return nil, invalid(fmt.Sprintf("%s さんが Google カレンダーを連携していません。連携してから日程調整を始めてください", displayName(u)))
		}
		b, err := p.FreeBusy(ctx, tok, from, in.WindowTo)
		if err != nil {
			return nil, s.callCalendar(ctx, id, err)
		}
		busy = append(busy, b...)
	}
	setting, err := s.store.Settings(ctx, companyID)
	if err != nil {
		return nil, err
	}
	hours, err := HoursFromSetting(setting)
	if err != nil {
		return nil, err
	}
	candidates := CandidateSlots(from, in.WindowTo, time.Duration(in.DurationMin)*time.Minute, hours, busy, from, maxSlots)
	if len(candidates) == 0 {
		return nil, invalid("期間内に、面接官全員が空いている時間がありません。期間を広げるか、面接を入れてよい時間帯を見直してください")
	}
	token, err := newLinkToken()
	if err != nil {
		return nil, err
	}
	req := &models.SchedulingRequest{
		CompanyID: companyID, ApplicationID: app.ID, CreatedBy: &requesterID, Stage: in.Stage, DurationMin: in.DurationMin,
		InterviewerIDs: ids, TokenHash: hashState(token), Status: models.SchedulingStatusOpen, CreatedAt: now, UpdatedAt: now,
	}
	slots := make([]models.SchedulingSlot, 0, len(candidates))
	for _, c := range candidates {
		slots = append(slots, models.SchedulingSlot{StartAt: c.Start.UTC(), EndAt: c.End.UTC()})
	}
	if err := s.store.CreateRequest(ctx, req, slots); err != nil {
		return nil, fmt.Errorf("日程調整の保存エラー: %w", err)
	}
	if s.notifier != nil {
		s.notifier.Notify(notification.Notice{
			UserID:    app.UserID,
			Kind:      models.NotificationKindApplication,
			Title:     "面接の日時を選んでください",
			Body:      s.companyName(companyID) + " から" + interviewStageLabels[in.Stage] + "の候補日時が届きました。",
			Link:      "/scheduling/" + token,
			DedupeKey: fmt.Sprintf("scheduling:%d", req.ID),
		})
	}
	return &RequestView{ID: req.ID, Stage: req.Stage, DurationMin: req.DurationMin, Status: req.Status,
		InterviewerIDs: req.InterviewerIDs, Slots: slots, CreatedAt: req.CreatedAt}, nil
}

func displayName(u models.CompanyUser) string {
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

func (s *SchedulingService) companyName(companyID uint) string {
	if c, err := s.companies.FindByID(companyID); err == nil && c != nil && c.Name != "" {
		return c.Name
	}
	return "企業"
}

// newLinkToken は学生に送るリンクのトークン（推測できない 256 bit）。保存するのは SHA-256 だけ。
func newLinkToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Latest は応募の最新の日程調整を返す。無ければ nil。
func (s *SchedulingService) Latest(ctx context.Context, companyID, applicationID uint) (*RequestView, error) {
	if _, err := s.companyApplication(companyID, applicationID); err != nil {
		return nil, err
	}
	req, err := s.store.LatestRequest(ctx, applicationID)
	if err != nil || req == nil {
		return nil, err
	}
	slots, err := s.store.ListSlots(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	v := &RequestView{ID: req.ID, Stage: req.Stage, DurationMin: req.DurationMin, Status: req.Status,
		InterviewerIDs: req.InterviewerIDs, Slots: slots, CreatedAt: req.CreatedAt, ConfirmedAt: req.ConfirmedAt}
	if req.Status == models.SchedulingStatusConfirming {
		v.Status = models.SchedulingStatusOpen
	}
	if req.Status == models.SchedulingStatusConfirmed && req.ConfirmedSlotID != nil {
		for i := range slots {
			if slots[i].ID == *req.ConfirmedSlotID {
				v.ConfirmedSlot = &slots[i]
			}
		}
	}
	return v, nil
}

// ---- 学生 ----

// StudentView は学生に見せる日程調整。
type StudentView struct {
	CompanyName string `json:"company_name"`
	Stage       string `json:"stage"`
	DurationMin int    `json:"duration_min"`
	// Status は open / confirmed / cancelled / expired（候補がすべて過ぎた）。
	Status        string                  `json:"status"`
	Slots         []models.SchedulingSlot `json:"slots"`
	ConfirmedSlot *models.SchedulingSlot  `json:"confirmed_slot,omitempty"`
}

// studentRequest はリンクのトークンから、学生本人の応募の依頼を返す。他人の応募は無いものとして扱う。
func (s *SchedulingService) studentRequest(ctx context.Context, userID uint, token string) (*models.SchedulingRequest, error) {
	if userID == 0 || token == "" || len(token) > 128 {
		return nil, ErrSchedulingNotFound
	}
	req, err := s.store.FindRequestByTokenHash(ctx, hashState(token))
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, ErrSchedulingNotFound
	}
	app, err := s.apps.FindByID(req.ApplicationID)
	if err != nil || app == nil || app.UserID != userID {
		return nil, ErrSchedulingNotFound
	}
	return req, nil
}

func (s *SchedulingService) studentView(ctx context.Context, req *models.SchedulingRequest) (*StudentView, error) {
	slots, err := s.store.ListSlots(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	status := req.Status
	if status == models.SchedulingStatusConfirming {
		// 確定の途中。学生には回答待ちとして見せる（もう一度押すと 409 で理由が出る）。
		status = models.SchedulingStatusOpen
	}
	v := &StudentView{CompanyName: s.companyName(req.CompanyID), Stage: req.Stage, DurationMin: req.DurationMin, Status: status, Slots: []models.SchedulingSlot{}}
	earliest := s.now().Add(leadTime)
	for i, sl := range slots {
		if req.Status == models.SchedulingStatusConfirmed && req.ConfirmedSlotID != nil && sl.ID == *req.ConfirmedSlotID {
			v.ConfirmedSlot = &slots[i]
		}
		if status == models.SchedulingStatusOpen && !sl.StartAt.Before(earliest) {
			v.Slots = append(v.Slots, sl)
		}
	}
	if req.Status == models.SchedulingStatusOpen && len(v.Slots) == 0 {
		v.Status = "expired"
	}
	return v, nil
}

// ForStudent は学生本人に候補を見せる。
func (s *SchedulingService) ForStudent(ctx context.Context, userID uint, token string) (*StudentView, error) {
	req, err := s.studentRequest(ctx, userID, token)
	if err != nil {
		return nil, err
	}
	return s.studentView(ctx, req)
}

// Confirm は学生が選んだ候補で面接を確定する。
//
//  1. 枠を押さえる（ClaimSlot）。同じ面接官を含む確定済み・処理中の枠と重なれば ErrSlotTaken（409）。
//     押さえた依頼は、企業が作り直しても取り消されない
//  2. 面接官全員の Google カレンダーの空きを確かめ直す。埋まっていれば押さえを外して ErrSlotTaken
//  3. 先頭の面接官のカレンダーに Google Meet 付きの予定を作る（他の面接官は出席者）
//  4. 選考の面接（SOCAIAGENT-911）を作り、確定にする
//
// 2 以降で失敗したら、作った予定を消して押さえを外す（未確定に戻る）。
func (s *SchedulingService) Confirm(ctx context.Context, userID uint, token string, slotID uint) (*StudentView, error) {
	req, err := s.studentRequest(ctx, userID, token)
	if err != nil {
		return nil, err
	}
	if req.Status != models.SchedulingStatusOpen {
		return nil, closedError(req.Status)
	}
	slots, err := s.store.ListSlots(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(slots, func(sl models.SchedulingSlot) bool { return sl.ID == slotID })
	if idx < 0 {
		return nil, fmt.Errorf("%w: 選んだ候補が見つかりません", ErrSchedulingInvalid)
	}
	slot := slots[idx]
	now := s.now()
	if slot.StartAt.Before(now.Add(leadTime)) {
		return nil, fmt.Errorf("%w: 選んだ候補は開始まで時間がないため選べません。別の候補を選んでください", ErrSlotTaken)
	}
	p, err := s.google()
	if err != nil {
		return nil, err
	}
	members, err := s.activeMembers(req.CompanyID)
	if err != nil {
		return nil, err
	}
	tokens := make([]string, len(req.InterviewerIDs))
	var attendees []string
	for i, id := range req.InterviewerIDs {
		tok, connected, err := s.refreshToken(ctx, id)
		if err != nil {
			return nil, err
		}
		u, active := members[id]
		if !connected || !active {
			return nil, fmt.Errorf("%w: 面接官のカレンダーを確認できないため確定できません。企業に連絡してください", ErrSchedulingClosed)
		}
		tokens[i] = tok
		if i > 0 {
			attendees = append(attendees, u.Email)
		}
	}

	switch err := s.store.ClaimSlot(ctx, req.ID, req.InterviewerIDs, slot, now, now.Add(-claimTTL)); {
	case errors.Is(err, repositories.ErrSchedulingSlotBooked):
		return nil, fmt.Errorf("%w: 選んだ日時は面接官の予定が入ったため選べなくなりました。別の候補を選んでください", ErrSlotTaken)
	case errors.Is(err, repositories.ErrSchedulingNotOpen):
		return nil, fmt.Errorf("%w: この日程調整はすでに確定したか、確定の途中か、取り消されています", ErrSchedulingClosed)
	case err != nil:
		return nil, err
	}
	// 学生が画面を閉じても後始末は最後まで行う。
	cleanupCtx := context.WithoutCancel(ctx)
	release := func() {
		if err := s.store.ReleaseClaim(cleanupCtx, req.ID, s.now()); err != nil {
			log.Printf("[Scheduling] 押さえの解除に失敗 request=%d: %v", req.ID, err)
		}
	}
	for i, id := range req.InterviewerIDs {
		busy, err := p.FreeBusy(ctx, tokens[i], slot.StartAt, slot.EndAt)
		if err != nil {
			release()
			return nil, s.callCalendar(cleanupCtx, id, err)
		}
		if len(busy) > 0 {
			release()
			return nil, fmt.Errorf("%w: 選んだ日時は面接官の予定が入ったため選べなくなりました。別の候補を選んでください", ErrSlotTaken)
		}
	}
	requestID, err := newLinkToken()
	if err != nil {
		release()
		return nil, err
	}
	ev, err := p.CreateEvent(ctx, tokens[0], EventInput{
		Summary:     "【AI就活エージェント】" + interviewStageLabels[req.Stage],
		Description: fmt.Sprintf("応募ID %d の%s。応募者の情報は企業ポータルで確認してください。", req.ApplicationID, interviewStageLabels[req.Stage]),
		Start:       slot.StartAt,
		End:         slot.EndAt,
		Attendees:   attendees,
		// やり直しのたびに変える（同じ値だと Google が会議の作成を重複として無視しうる）。
		RequestID: requestID,
	})
	if err != nil {
		release()
		return nil, s.callCalendar(cleanupCtx, req.InterviewerIDs[0], err)
	}
	undo := func(reason string) {
		if derr := p.DeleteEvent(cleanupCtx, tokens[0], ev.ID); derr != nil {
			log.Printf("[Scheduling] 作った予定の取り消しに失敗 request=%d (%s): %v", req.ID, reason, derr)
		}
	}
	// ponytail: Meet の URL の発行が非同期で遅れた場合も失敗として扱う（もう一度確定すれば作り直す）。
	if ev.MeetingURL == "" {
		undo("meet url missing")
		release()
		return nil, fmt.Errorf("%w: 面接の参加リンクを発行できませんでした。時間をおいてもう一度お試しください", ErrCalendarUnavailable)
	}
	iv, err := s.interviews.CreateInterview(cleanupCtx, req.CompanyID, req.ApplicationID, application.InterviewInput{
		Stage: req.Stage, ScheduledAt: slot.StartAt, MeetingProvider: "meet", MeetingURL: ev.MeetingURL,
	})
	if err != nil {
		undo("create interview")
		release()
		if errors.Is(err, application.ErrSelectionConflict) || errors.Is(err, shared.ErrForbidden) {
			return nil, fmt.Errorf("%w: この応募の選考は終わっているため、面接を確定できません", ErrSchedulingClosed)
		}
		return nil, err
	}
	ok, err := s.store.FinishConfirm(cleanupCtx, req.ID, iv.ID, ev.ID, s.now())
	if err != nil || !ok {
		// ponytail: 押さえが claimTTL を過ぎて他に取られたときだけ起きる。予定は消すが、作った面接は残る
		// （企業ポータルの一覧に出るので、企業が確認できる）。面接の削除が要るなら SelectionStore に足す。
		undo("finish confirm")
		log.Printf("[Scheduling] 確定の保存に失敗 request=%d interview=%d ok=%v: %v", req.ID, iv.ID, ok, err)
		return nil, fmt.Errorf("%w: 確定の保存に失敗しました。時間をおいて画面を開き直してください", ErrSchedulingClosed)
	}
	if s.notifier != nil {
		s.notifier.Notify(notification.Notice{
			UserID:    userID,
			Kind:      models.NotificationKindApplication,
			Title:     "面接の日時が確定しました",
			Body:      s.companyName(req.CompanyID) + " の" + interviewStageLabels[req.Stage] + "の日時が確定しました。参加リンクは応募の一覧から確認できます。",
			Link:      "/applications",
			DedupeKey: fmt.Sprintf("scheduling-confirmed:%d", req.ID),
		})
	}
	confirmed, err := s.store.FindRequest(cleanupCtx, req.ID)
	if err != nil || confirmed == nil {
		return nil, fmt.Errorf("確定した日程調整の取得エラー: %w", err)
	}
	return s.studentView(cleanupCtx, confirmed)
}

func closedError(status string) error {
	if status == models.SchedulingStatusConfirming {
		return fmt.Errorf("%w: 確定の途中です。少し待ってから画面を開き直してください", ErrSchedulingClosed)
	}
	return fmt.Errorf("%w: この日程調整はすでに確定したか、取り消されています", ErrSchedulingClosed)
}
