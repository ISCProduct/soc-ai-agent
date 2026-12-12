package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/crypto"
	"Backend/internal/models"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"
)

// CalendarSyncService はGoogleカレンダーとの同期を管理するサービス。
type CalendarSyncService struct {
	tokenRepo    repository.UserGoogleTokenRepository
	scheduleRepo repository.ScheduleRepository
	oauthConfig  *oauth2.Config
	jobs         calendarJobStore
	eventIDs     googleEventIDWriter
	// apiBase は Google Calendar API の接続先。テストで差し替える。
	apiBase string
}

// calendarJobStore は同期の送信待ち（*repositories.CalendarSyncJobRepository が満たす）。
type calendarJobStore interface {
	ClaimDue(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]models.CalendarSyncJob, error)
	ClaimBySchedule(ctx context.Context, scheduleID uint, now time.Time, lease time.Duration) (*models.CalendarSyncJob, error)
	Done(ctx context.Context, job models.CalendarSyncJob) error
	Retry(ctx context.Context, job models.CalendarSyncJob, next time.Time, lastError string) error
	Fail(ctx context.Context, job models.CalendarSyncJob, at time.Time, lastError string) error
	RetryFailedForUser(ctx context.Context, userID uint, now time.Time) error
	PurgeFailed(ctx context.Context, before time.Time) error
}

// googleEventIDWriter は Google に作った予定の ID だけを予定に書く（*repositories.ScheduleRepository が満たす）。
// 予定全体を Save すると、同期の間に学生が編集した内容を古い値で上書きしてしまう。
type googleEventIDWriter interface {
	SetGoogleEventID(ctx context.Context, id uint, googleEventID string) error
}

func NewCalendarSyncService(tokenRepo repository.UserGoogleTokenRepository, scheduleRepo repository.ScheduleRepository, oauthCfg *config.OAuthConfig) *CalendarSyncService {
	return &CalendarSyncService{
		tokenRepo:    tokenRepo,
		scheduleRepo: scheduleRepo,
		oauthConfig:  oauthCfg.GoogleCalendar,
		apiBase:      "https://www.googleapis.com/calendar/v3",
	}
}

// SetOutbox は同期の送信待ちと、予定 ID の書き込み先を注入する（SOCAIAGENT-830）。
func (s *CalendarSyncService) SetOutbox(jobs calendarJobStore, eventIDs googleEventIDWriter) {
	s.jobs = jobs
	s.eventIDs = eventIDs
}

// GetAuthURL はカレンダー連携用OAuth認証URLを返す。
func (s *CalendarSyncService) GetAuthURL(state string) string {
	return s.oauthConfig.AuthCodeURL(state, oauth2.AccessTypeOffline)
}

// ExchangeAndSave はコードをトークンに交換して暗号化して保存する。
func (s *CalendarSyncService) ExchangeAndSave(ctx context.Context, userID uint, code string) error {
	token, err := s.oauthConfig.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("failed to exchange code: %w", err)
	}

	encKey := config.TokenEncryptionKey()
	if encKey == "" {
		encKey = "default-key-change-in-production"
	}

	encAccess, err := crypto.EncryptToken(token.AccessToken, encKey)
	if err != nil {
		return fmt.Errorf("failed to encrypt access token: %w", err)
	}
	encRefresh, err := crypto.EncryptToken(token.RefreshToken, encKey)
	if err != nil {
		return fmt.Errorf("failed to encrypt refresh token: %w", err)
	}

	expiry := token.Expiry
	if expiry.IsZero() {
		expiry = time.Now().Add(time.Hour)
	}

	rec := &models.UserGoogleToken{
		UserID:                userID,
		EncryptedAccessToken:  encAccess,
		EncryptedRefreshToken: encRefresh,
		Expiry:                expiry,
		CalendarID:            "primary",
	}
	if err := s.tokenRepo.Upsert(rec); err != nil {
		return err
	}
	// 連携が切れてあきらめていた同期を、連携し直したので拾い直す。
	// 失敗したら連携の失敗として返す（画面で連携し直すと、新しい認可コードでここをもう一度通る）。
	// ログだけにすると、あきらめた行は二度と拾われない。
	if s.jobs != nil {
		if err := s.jobs.RetryFailedForUser(ctx, userID, time.Now()); err != nil {
			return fmt.Errorf("failed to retry calendar sync jobs: %w", err)
		}
	}
	return nil
}

// IsConnected はユーザーがGoogleカレンダーを連携済みかどうかを返す。
func (s *CalendarSyncService) IsConnected(userID uint) bool {
	_, err := s.tokenRepo.FindByUserID(userID)
	return err == nil
}

// Disconnect は保存されているGoogleトークンを削除する。
func (s *CalendarSyncService) Disconnect(userID uint) error {
	return s.tokenRepo.DeleteByUserID(userID)
}

// getOAuthClient は保存済みトークンからOAuth HTTPクライアントを取得する（有効期限切れは自動更新）。
func (s *CalendarSyncService) getOAuthClient(ctx context.Context, userID uint) (*http.Client, string, error) {
	rec, err := s.tokenRepo.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, "", errCalendarNotConnected
		}
		// DB の一時的な障害。あきらめずにやり直す（ShouldSync が残した送信待ちを、ここで捨てない）。
		return nil, "", &retryableCalendarError{msg: fmt.Sprintf("failed to get token: %v", err)}
	}

	encKey := config.TokenEncryptionKey()
	if encKey == "" {
		encKey = "default-key-change-in-production"
	}

	accessToken, err := crypto.DecryptToken(rec.EncryptedAccessToken, encKey)
	if err != nil {
		return nil, "", fmt.Errorf("failed to decrypt access token: %w", err)
	}
	refreshToken, err := crypto.DecryptToken(rec.EncryptedRefreshToken, encKey)
	if err != nil {
		return nil, "", fmt.Errorf("failed to decrypt refresh token: %w", err)
	}

	token := &oauth2.Token{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Expiry:       rec.Expiry,
	}

	tokenSource := s.oauthConfig.TokenSource(ctx, token)
	newToken, err := tokenSource.Token()
	if err == nil && newToken.AccessToken != accessToken {
		// アクセストークンが更新された場合は保存し直す
		newEnc, encErr := crypto.EncryptToken(newToken.AccessToken, encKey)
		if encErr == nil {
			rec.EncryptedAccessToken = newEnc
			rec.Expiry = newToken.Expiry
			if uErr := s.tokenRepo.Upsert(rec); uErr != nil {
				log.Printf("[CalendarSync] failed to update refreshed token for user %d: %v", userID, uErr)
			}
		}
	}

	return oauth2.NewClient(ctx, tokenSource), rec.CalendarID, nil
}

type calendarEventBody struct {
	Summary     string            `json:"summary"`
	Description string            `json:"description,omitempty"`
	Start       calendarEventTime `json:"start"`
	End         calendarEventTime `json:"end"`
}

type calendarEventTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

type calendarEventResponse struct {
	ID string `json:"id"`
}

func buildEventBody(ev *models.ScheduleEvent) calendarEventBody {
	title := ev.Title
	if title == "" {
		title = fmt.Sprintf("%s - %s", ev.CompanyName, ev.Stage)
	}
	start := ev.ScheduledAt.Format(time.RFC3339)
	end := ev.ScheduledAt.Add(time.Hour).Format(time.RFC3339)
	return calendarEventBody{
		Summary:     title,
		Description: ev.Notes,
		Start:       calendarEventTime{DateTime: start, TimeZone: "Asia/Tokyo"},
		End:         calendarEventTime{DateTime: end, TimeZone: "Asia/Tokyo"},
	}
}

// retryableCalendarError は通信断や 429/5xx のように、同じ操作をやり直せば通る失敗。
type retryableCalendarError struct{ msg string }

func (e *retryableCalendarError) Error() string { return e.msg }

func isRetryableCalendar(err error) bool {
	var retryable *retryableCalendarError
	return errors.As(err, &retryable)
}

func calendarStatusError(status int) error {
	msg := fmt.Sprintf("unexpected status %d", status)
	if status == http.StatusTooManyRequests || status >= 500 {
		return &retryableCalendarError{msg: msg}
	}
	return errors.New(msg)
}

// errEventGone は、更新しようとした予定が Google 側に無い（学生がカレンダーで消した等）こと。
var errEventGone = errors.New("google calendar event not found")

// errCalendarNotConnected は利用者が連携していない（解除した）こと。同期は捨てる。
var errCalendarNotConnected = errors.New("google calendar not connected")

// insertEvent は id を指定して予定を作る。同じ id で2回目を送ると Google は 409 を返すので、
// 409 は「作成済み」として内容を更新する。やり直しても予定が二重にできない。
func (s *CalendarSyncService) insertEvent(ctx context.Context, userID uint, id string, ev *models.ScheduleEvent) error {
	body := struct {
		ID string `json:"id"`
		calendarEventBody
	}{ID: id, calendarEventBody: buildEventBody(ev)}
	status, err := s.send(ctx, userID, http.MethodPost, "/events", body)
	if err != nil {
		return err
	}
	if status == http.StatusConflict {
		return s.putEvent(ctx, userID, id, ev)
	}
	if status < 200 || status >= 300 {
		return calendarStatusError(status)
	}
	return nil
}

// putEvent は予定を更新する。Google 側に無ければ errEventGone。
func (s *CalendarSyncService) putEvent(ctx context.Context, userID uint, id string, ev *models.ScheduleEvent) error {
	status, err := s.send(ctx, userID, http.MethodPut, "/events/"+url.PathEscape(id), buildEventBody(ev))
	if err != nil {
		return err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		return errEventGone
	}
	if status < 200 || status >= 300 {
		return calendarStatusError(status)
	}
	return nil
}

// send は利用者のカレンダーへリクエストを送り、状態コードを返す。通信の失敗はやり直せる失敗にする。
func (s *CalendarSyncService) send(ctx context.Context, userID uint, method, path string, body any) (int, error) {
	client, calID, err := s.getOAuthClient(ctx, userID)
	if err != nil {
		return 0, err
	}
	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("marshal error: %w", err)
		}
		payload = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.apiBase+"/calendars/"+url.PathEscape(calID)+path, payload)
	if err != nil {
		return 0, fmt.Errorf("build request error: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, classifyHTTPError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// classifyHTTPError は送信の失敗を、やり直せるかで分ける。
// トークン更新の失敗（RetrieveError）は、429/5xx ならやり直し、それ以外（invalid_grant 等の失効）はやり直さない。
// 通信の失敗・期限切れはやり直す。
func classifyHTTPError(err error) error {
	var rerr *oauth2.RetrieveError
	if errors.As(err, &rerr) {
		if rerr.Response != nil && (rerr.Response.StatusCode == http.StatusTooManyRequests || rerr.Response.StatusCode >= 500) {
			return &retryableCalendarError{msg: fmt.Sprintf("token refresh failed: status %d", rerr.Response.StatusCode)}
		}
		return fmt.Errorf("token refresh failed: %s", rerr.ErrorCode)
	}
	return &retryableCalendarError{msg: fmt.Sprintf("http error: %v", err)}
}

// DeleteEvent はGoogleカレンダーのイベントを削除する。無ければ成功とする。
func (s *CalendarSyncService) DeleteEvent(ctx context.Context, userID uint, googleEventID string) error {
	if googleEventID == "" {
		return nil
	}
	status, err := s.send(ctx, userID, http.MethodDelete, "/events/"+url.PathEscape(googleEventID), nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		return nil
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return calendarStatusError(status)
	}
	return nil
}
