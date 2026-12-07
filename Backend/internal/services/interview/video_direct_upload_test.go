package interview

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"
)

// directRepo は直接アップロードの試験用。UpdateStatus の内容を記録する。
type directRepo struct {
	video   *models.InterviewVideo // FindByID が返す
	stale   []models.InterviewVideo
	created *models.InterviewVideo
	updates []string // "<id>:<status>"
}

func (r *directRepo) Create(_ context.Context, v *models.InterviewVideo) error {
	v.ID = 9
	r.created = v
	return nil
}

func (r *directRepo) UpdateStatus(_ context.Context, id uint, status, _ string, _, _ string, _ *time.Time) error {
	r.updates = append(r.updates, statusKey(id, status))
	return nil
}

func (r *directRepo) FindBySessionID(context.Context, uint) ([]models.InterviewVideo, error) {
	return nil, nil
}

func (r *directRepo) FindByID(context.Context, uint) (*models.InterviewVideo, error) {
	if r.video == nil {
		return nil, repository.ErrNotFound
	}
	return r.video, nil
}

func (r *directRepo) ListStaleUploading(context.Context, time.Time, int) ([]models.InterviewVideo, error) {
	return r.stale, nil
}

func statusKey(id uint, status string) string {
	return fmt.Sprintf("%d:%s", id, status)
}

// directStore は S3 の代わり。objects はキー → サイズ。
type directStore struct {
	objects   map[string]int64
	deleted   []string
	presigned string
}

func (s *directStore) UploadReader(context.Context, string, string, io.Reader) (string, string, error) {
	return "", "", errors.New("not used")
}

func (s *directStore) PresignPutURL(_ context.Context, key, _ string, _ int64, _ time.Duration) (string, error) {
	s.presigned = key
	return "https://upload.example.test/signed", nil
}

func (s *directStore) HeadObject(_ context.Context, key string) (int64, bool, error) {
	size, ok := s.objects[key]
	return size, ok, nil
}

func (s *directStore) DeleteObject(_ context.Context, key string) error {
	s.deleted = append(s.deleted, key)
	return nil
}

func TestBeginDirectUpload_ValidatesInput(t *testing.T) {
	cases := []struct {
		name string
		size int64
		mime string
		want error
	}{
		{"サイズ0", 0, "video/webm", ErrVideoInvalidSize},
		{"上限超え", MaxVideoSize + 1, "video/webm", ErrVideoTooLarge},
		{"形式違い", 10, "image/png", ErrVideoInvalidType},
		{"webm", 10, "video/webm", nil},
		{"mp4・上限ちょうど", MaxVideoSize, "video/mp4", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &directRepo{}
			store := &directStore{}
			up, err := NewVideoUploadService(repo, store).BeginDirectUpload(context.Background(), 7, 3, tc.size, tc.mime)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if repo.created != nil {
					t.Fatal("入力が不正なのにレコードを作っている")
				}
				return
			}
			if up.Video.Status != "uploading" || up.Video.DriveFileID == "" || up.Video.DriveFileID != store.presigned {
				t.Fatalf("record = %+v presigned=%q, want uploading でキーを持つ", up.Video, store.presigned)
			}
			if up.ContentType != tc.mime || up.UploadURL == "" {
				t.Fatalf("upload = %+v", up)
			}
		})
	}
}

func TestBeginDirectUpload_StoreWithoutDirectSupport(t *testing.T) {
	_, err := NewVideoUploadService(&directRepo{}, &fakeStore{}).BeginDirectUpload(context.Background(), 1, 2, 10, "video/webm")
	if !errors.Is(err, ErrVideoDirectUnavailable) {
		t.Fatalf("err = %v, want ErrVideoDirectUnavailable", err)
	}
}

func TestCompleteDirectUpload(t *testing.T) {
	const key = "interview-videos/7/3_x.webm"
	uploading := func() *models.InterviewVideo {
		return &models.InterviewVideo{ID: 1, SessionID: 7, UserID: 3, DriveFileID: key, FileSizeBytes: 10, Status: "uploading"}
	}
	cases := []struct {
		name        string
		video       *models.InterviewVideo
		objects     map[string]int64
		user        uint
		want        error
		wantUpdate  string
		wantDeleted bool
	}{
		{"届いている", uploading(), map[string]int64{key: 10}, 3, nil, "1:done", false},
		{"まだ届いていない", uploading(), nil, 3, ErrVideoNotUploaded, "", false},
		{"サイズ違い", uploading(), map[string]int64{key: 11}, 3, ErrVideoSizeMismatch, "1:error", true},
		{"2回目（done 済み）", &models.InterviewVideo{ID: 1, SessionID: 7, UserID: 3, DriveFileID: key, Status: "done"}, nil, 3, nil, "", false},
		{"他人の録画", uploading(), map[string]int64{key: 10}, 4, ErrVideoNotFound, "", false},
		{"存在しない", nil, nil, 3, ErrVideoNotFound, "", false},
		{"旧経路（キーなし）", &models.InterviewVideo{ID: 1, SessionID: 7, UserID: 3, Status: "uploading"}, nil, 3, ErrVideoNotReady, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &directRepo{video: tc.video}
			store := &directStore{objects: tc.objects}
			_, err := NewVideoUploadService(repo, store).CompleteDirectUpload(context.Background(), 7, 1, tc.user)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			got := ""
			if len(repo.updates) > 0 {
				got = repo.updates[0]
			}
			if got != tc.wantUpdate || len(repo.updates) > 1 {
				t.Fatalf("updates = %v, want %q", repo.updates, tc.wantUpdate)
			}
			if (len(store.deleted) > 0) != tc.wantDeleted {
				t.Fatalf("deleted = %v, want %v", store.deleted, tc.wantDeleted)
			}
		})
	}
}

func TestSweepStaleUploads(t *testing.T) {
	repo := &directRepo{stale: []models.InterviewVideo{
		{ID: 1, DriveFileID: "k1", FileSizeBytes: 5, Status: "uploading"}, // 届いている → done
		{ID: 2, DriveFileID: "k2", FileSizeBytes: 5, Status: "uploading"}, // 届いていない → error
		{ID: 3, Status: "uploading"},                                      // 旧経路で途中で止まった → error
	}}
	store := &directStore{objects: map[string]int64{"k1": 5}}

	n, err := NewVideoUploadService(repo, store).SweepStaleUploads(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1:done", "2:error", "3:error"}
	if n != 3 || len(repo.updates) != 3 {
		t.Fatalf("n=%d updates=%v, want %v", n, repo.updates, want)
	}
	for i := range want {
		if repo.updates[i] != want[i] {
			t.Fatalf("updates = %v, want %v", repo.updates, want)
		}
	}
}
