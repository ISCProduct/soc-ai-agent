package interview

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/safego"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"time"
)

// MaxVideoSize は面接動画1本の上限(500MB)。
// ルート側のボディ上限(routes/interview_routes.go)はこれに multipart のオーバーヘッドを足した値。
const MaxVideoSize = 500 << 20

// ErrVideoTooLarge は動画が MaxVideoSize を超えていることを表す。
var ErrVideoTooLarge = errors.New("video too large")

// VideoObjectStore は動画の保存先。*storage.S3UploadService が満たす。
type VideoObjectStore interface {
	UploadReader(ctx context.Context, key, mimeType string, r io.Reader) (fileID, url string, err error)
}

// VideoUploadService は面接動画のレコード作成と、保存先への非同期アップロードを担う。
type VideoUploadService struct {
	repo  repository.InterviewVideoRepository
	store VideoObjectStore
}

func NewVideoUploadService(repo repository.InterviewVideoRepository, store VideoObjectStore) *VideoUploadService {
	return &VideoUploadService{repo: repo, store: store}
}

// Start は動画レコード(status=uploading)を作り、アップロードを非同期で始める。
// file はこの関数が引き取り、アップロードの完了(または失敗)時に閉じる。
// 呼び出し側は、エラーが返ったときも返らなかったときも file を閉じなくてよい。
func (s *VideoUploadService) Start(ctx context.Context, sessionID, userID uint, size int64, mimeType string, file io.ReadCloser) (*models.InterviewVideo, error) {
	if size > MaxVideoSize {
		file.Close()
		return nil, ErrVideoTooLarge
	}
	if mimeType == "" {
		mimeType = "video/webm"
	}

	s3Key, video := newVideoRecord(sessionID, userID, size, mimeType)
	if err := s.repo.Create(ctx, video); err != nil {
		file.Close()
		return nil, err
	}

	// アップロードはリクエストより長く続くので、リクエストの ctx は使わない。
	safego.Go(func() {
		defer file.Close()
		bg := context.Background()
		fileID, url, err := s.store.UploadReader(bg, s3Key, video.MimeType, file)
		if err != nil {
			slog.Warn("interview video upload failed", "stage", "legacy_s3", "video_id", video.ID, "session_id", video.SessionID, "error", err)
			if uerr := s.repo.UpdateStatus(bg, video.ID, "error", fmt.Sprintf("S3へのアップロードに失敗しました: %v", err), "", "", nil); uerr != nil {
				log.Printf("[VideoUpload] UpdateStatus(error) failed video_id=%d: %v", video.ID, uerr)
			}
			return
		}
		uploadedAt := time.Now()
		if uerr := s.repo.UpdateStatus(bg, video.ID, "done", "", fileID, url, &uploadedAt); uerr != nil {
			log.Printf("[VideoUpload] UpdateStatus(done) failed video_id=%d: %v", video.ID, uerr)
		}
	})
	return video, nil
}

func newVideoRecord(sessionID, userID uint, size int64, mimeType string) (string, *models.InterviewVideo) {
	stamp := time.Now().Format("20060102_150405")
	s3Key := fmt.Sprintf("interview-videos/%d/%d_%s.webm", sessionID, userID, stamp)
	return s3Key, &models.InterviewVideo{
		SessionID:     sessionID,
		UserID:        userID,
		FileName:      fmt.Sprintf("interview_%d_%d_%s.webm", sessionID, userID, stamp),
		FileSizeBytes: size,
		MimeType:      mimeType,
		Status:        "uploading",
	}
}

// VideoDirectStore はブラウザから保存先へ直接アップロードさせるための操作（SOCAIAGENT-830）。
// *storage.S3UploadService が満たす。
type VideoDirectStore interface {
	PresignPutURL(ctx context.Context, key, contentType string, size int64, expires time.Duration) (string, error)
	// HeadObject はオブジェクトのサイズを返す。無ければ found=false（エラーではない）。
	HeadObject(ctx context.Context, key string) (size int64, found bool, err error)
	DeleteObject(ctx context.Context, key string) error
}

var (
	ErrVideoInvalidType       = errors.New("unsupported video type")
	ErrVideoInvalidSize       = errors.New("invalid video size")
	ErrVideoNotUploaded       = errors.New("video has not arrived yet")
	ErrVideoSizeMismatch      = errors.New("uploaded video size does not match")
	ErrVideoDirectUnavailable = errors.New("direct upload is not configured")
)

const (
	// uploadURLLifetime は署名付き PUT URL の有効期限。500MB を遅い回線で送っても間に合う長さ。
	uploadURLLifetime = time.Hour
	// staleUploadAfter を過ぎても uploading の録画は、URL が切れているので拾い直す。
	staleUploadAfter = 2 * time.Hour
)

// DirectUpload は BeginDirectUpload の結果。UploadURL はログに出さない。
type DirectUpload struct {
	Video       *models.InterviewVideo
	UploadURL   string
	ContentType string
	ExpiresAt   time.Time
}

func (s *VideoUploadService) directStore() (VideoDirectStore, bool) {
	ds, ok := s.store.(VideoDirectStore)
	return ds, ok && ds != nil
}

// BeginDirectUpload は録画レコード（status=uploading）を作り、ブラウザが保存先へ直接 PUT する URL を返す。
// URL はサイズと形式を署名に含むので、申告と違うファイルは保存先が受け付けない。
// セッションの本人確認は呼び出し側（コントローラ）で済ませておく。
func (s *VideoUploadService) BeginDirectUpload(ctx context.Context, sessionID, userID uint, size int64, mimeType string) (*DirectUpload, error) {
	if size <= 0 || size > MaxVideoSize {
		if size > MaxVideoSize {
			return nil, ErrVideoTooLarge
		}
		return nil, ErrVideoInvalidSize
	}
	if mimeType != "video/webm" && mimeType != "video/mp4" {
		return nil, ErrVideoInvalidType
	}
	ds, ok := s.directStore()
	if !ok {
		return nil, ErrVideoDirectUnavailable
	}
	s3Key, video := newVideoRecord(sessionID, userID, size, mimeType)
	// キーは作成時に持たせる。完了の確認・取り残しの拾い直し・退会や保持期間での削除が、このキーで保存先を引く。
	video.DriveFileID = s3Key
	if err := s.repo.Create(ctx, video); err != nil {
		return nil, err
	}
	url, err := ds.PresignPutURL(ctx, s3Key, mimeType, size, uploadURLLifetime)
	if err != nil {
		s.markError(ctx, video, "アップロード先を用意できませんでした")
		return nil, fmt.Errorf("署名付きURLの発行に失敗しました: %w", err)
	}
	return &DirectUpload{Video: video, UploadURL: url, ContentType: mimeType, ExpiresAt: time.Now().Add(uploadURLLifetime).UTC()}, nil
}

// CompleteDirectUpload は保存先にファイルが届いているかを確かめ、届いていれば done にする。
// 2回呼ばれても同じ結果になる（done ならそのまま返す）。
func (s *VideoUploadService) CompleteDirectUpload(ctx context.Context, sessionID, videoID, userID uint) (*models.InterviewVideo, error) {
	video, err := s.repo.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrVideoNotFound
		}
		return nil, fmt.Errorf("録画の取得に失敗しました: %w", err)
	}
	if video == nil || video.SessionID != sessionID || video.UserID != userID {
		return nil, ErrVideoNotFound
	}
	if video.Status == "done" {
		return video, nil
	}
	// 旧経路（サーバー経由）の録画にはキーが無い。完了はその経路の処理に任せる。
	if video.Status != "uploading" || video.DriveFileID == "" {
		return nil, ErrVideoNotReady
	}
	ds, ok := s.directStore()
	if !ok {
		return nil, ErrVideoDirectUnavailable
	}
	return video, s.settle(ctx, ds, video, false)
}

// settle は保存先の状態を見て録画を done / error にする。
// giveUp=false（ブラウザからの完了通知）では、まだ届いていなければ ErrVideoNotUploaded を返して何も変えない。
// giveUp=true（取り残しの拾い直し）では、届いていなければ error にする。
func (s *VideoUploadService) settle(ctx context.Context, ds VideoDirectStore, video *models.InterviewVideo, giveUp bool) error {
	size, found, err := ds.HeadObject(ctx, video.DriveFileID)
	if err != nil {
		return fmt.Errorf("保存先の確認に失敗しました: %w", err)
	}
	switch {
	case !found && !giveUp:
		return ErrVideoNotUploaded
	case !found:
		s.markError(ctx, video, "アップロードが完了しませんでした")
		return nil
	case size != video.FileSizeBytes:
		// 署名でサイズを固定しているので通常は起きない。中身を信用できないので消す。
		if derr := ds.DeleteObject(ctx, video.DriveFileID); derr != nil {
			log.Printf("[VideoUpload] DeleteObject(size mismatch) failed video_id=%d: %v", video.ID, derr)
		}
		s.markError(ctx, video, "アップロードされたファイルのサイズが一致しませんでした")
		if giveUp {
			return nil
		}
		return ErrVideoSizeMismatch
	}
	uploadedAt := time.Now()
	if err := s.repo.UpdateStatus(ctx, video.ID, "done", "", video.DriveFileID, "", &uploadedAt); err != nil {
		return err
	}
	video.Status, video.UploadedAt = "done", &uploadedAt
	return nil
}

func (s *VideoUploadService) markError(ctx context.Context, video *models.InterviewVideo, msg string) {
	// 録画が残らなかった件数を本番ログで数えられるようにする（SOCAIAGENT-843）。保存先のキーやURLは出さない
	slog.Warn("interview video upload failed", "video_id", video.ID, "session_id", video.SessionID, "reason", msg)
	if err := s.repo.UpdateStatus(ctx, video.ID, "error", msg, video.DriveFileID, "", nil); err != nil {
		log.Printf("[VideoUpload] UpdateStatus(error) failed video_id=%d: %v", video.ID, err)
		return
	}
	video.Status, video.ErrorMessage = "error", msg
}

// SweepStaleUploads は、URL の期限を過ぎても uploading のままの録画を done / error に確定させる。
// ブラウザが完了通知の前に閉じた録画は done に、旧経路でサーバーが途中で落ちた録画（キーが無い）は error になる。
func (s *VideoUploadService) SweepStaleUploads(ctx context.Context, now time.Time) (int, error) {
	videos, err := s.repo.ListStaleUploading(ctx, now.Add(-staleUploadAfter), 100)
	if err != nil {
		return 0, err
	}
	ds, hasStore := s.directStore()
	n := 0
	for i := range videos {
		video := &videos[i]
		if video.DriveFileID == "" || !hasStore {
			s.markError(ctx, video, "アップロードが完了しませんでした")
			n++
			continue
		}
		if err := s.settle(ctx, ds, video, true); err != nil {
			log.Printf("[VideoUpload] sweep video_id=%d: %v", video.ID, err)
			continue
		}
		n++
	}
	return n, nil
}

// StudentVideo は学生に返してよい録画メタデータ。保存先のキーや恒久URLは含めない。
type StudentVideo struct {
	ID         uint       `json:"id"`
	Status     string     `json:"status"`
	MimeType   string     `json:"mime_type"`
	UploadedAt *time.Time `json:"uploaded_at,omitempty"`
}

// VideoPresigner は保存済みオブジェクトの短時間URLを発行する。
type VideoPresigner interface {
	PresignGetURL(ctx context.Context, key string, expires time.Duration) (string, error)
}

var (
	ErrVideoNotFound            = errors.New("video not found")
	ErrVideoNotReady            = errors.New("video is not available yet")
	ErrVideoPlaybackUnavailable = errors.New("video playback is not configured")
)

const playbackURLLifetime = 15 * time.Minute

// ListForUser はセッションの録画のうち、そのユーザーのものだけを返す。
func (s *VideoUploadService) ListForUser(ctx context.Context, sessionID, userID uint) ([]StudentVideo, error) {
	videos, err := s.repo.FindBySessionID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]StudentVideo, 0, len(videos))
	for _, video := range videos {
		if video.UserID != userID {
			continue
		}
		out = append(out, StudentVideo{
			ID:         video.ID,
			Status:     video.Status,
			MimeType:   video.MimeType,
			UploadedAt: video.UploadedAt,
		})
	}
	return out, nil
}

// PresignForUser は本人の完了済み録画にだけ、短時間の再生URLを発行する。
// セッションIDとユーザーIDが一致しない録画は、存在しないものとして扱う。
func (s *VideoUploadService) PresignForUser(ctx context.Context, sessionID, videoID, userID uint) (string, time.Time, error) {
	video, err := s.repo.FindByID(ctx, videoID)
	if err != nil {
		// 存在しない録画だけを404にする。DB障害まで404にすると、障害が「動画が無い」に化けて気づけない。
		if errors.Is(err, repository.ErrNotFound) {
			return "", time.Time{}, ErrVideoNotFound
		}
		return "", time.Time{}, fmt.Errorf("録画の取得に失敗しました: %w", err)
	}
	if video == nil || video.SessionID != sessionID || video.UserID != userID {
		return "", time.Time{}, ErrVideoNotFound
	}
	if video.Status != "done" || video.DriveFileID == "" {
		return "", time.Time{}, ErrVideoNotReady
	}
	presigner, ok := s.store.(VideoPresigner)
	if !ok || presigner == nil {
		return "", time.Time{}, ErrVideoPlaybackUnavailable
	}
	url, err := presigner.PresignGetURL(ctx, video.DriveFileID, playbackURLLifetime)
	if err != nil {
		return "", time.Time{}, err
	}
	return url, time.Now().Add(playbackURLLifetime).UTC(), nil
}
