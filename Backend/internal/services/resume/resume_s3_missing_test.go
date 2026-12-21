package resume

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3 に書類のファイルが無い（NoSuchKey）ときは、手元のファイルが無いときと同じ ErrDocumentFileNotReady（404）にする。
// それ以外の S3 の失敗は、そのまま返す（500）（SOCAIAGENT-967 のレビュー指摘）。
func TestOpenStoredPDF_S3のファイルが無いときは未準備(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		code        string
		wantMissing bool
	}{
		{"ファイルが無い", http.StatusNotFound, "NoSuchKey", true},
		{"権限が無い", http.StatusForbidden, "AccessDenied", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>` + tc.code + `</Code><Message>x</Message></Error>`))
			}))
			t.Cleanup(srv.Close)

			client := s3.New(s3.Options{
				Region:           "ap-northeast-1",
				BaseEndpoint:     aws.String(srv.URL),
				UsePathStyle:     true,
				Credentials:      credentials.NewStaticCredentialsProvider("test", "test", ""),
				RetryMaxAttempts: 1,
			})
			s := &ResumeService{s3: &s3Storage{client: client, bucket: "resumes"}}

			_, err := s.openStoredPDF("s3://resumes/docs/1.pdf")
			if err == nil {
				t.Fatal("エラーにならない")
			}
			if got := errors.Is(err, ErrDocumentFileNotReady); got != tc.wantMissing {
				t.Errorf("未準備の扱い = %v, want %v（err=%v）", got, tc.wantMissing, err)
			}
		})
	}
}
