package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"Backend/internal/services/shared"
)

// S3UploadService uploads files to AWS S3.
type S3UploadService struct {
	bucket   string
	region   string
	client   *s3.Client
	uploader *transfermanager.Client
}

// NewS3UploadService initialises the service from environment variables
// (AWS_REGION, AWS_S3_BUCKET, AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY).
func NewS3UploadService() (*S3UploadService, error) {
	bucket := shared.S3BucketFromEnv()
	region := os.Getenv("AWS_REGION")
	if bucket == "" {
		return nil, fmt.Errorf("AWS_S3_BUCKET is not set")
	}
	if region == "" {
		region = "ap-northeast-1"
	}

	cfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("loading AWS config: %w", err)
	}

	client := s3.NewFromConfig(cfg)
	uploader := transfermanager.New(client)

	return &S3UploadService{
		bucket:   bucket,
		region:   region,
		client:   client,
		uploader: uploader,
	}, nil
}

// UploadFile uploads data to S3 and returns (s3Key, publicURL, error).
func (s *S3UploadService) UploadFile(ctx context.Context, key, mimeType string, data []byte) (string, string, error) {
	return s.UploadReader(ctx, key, mimeType, bytes.NewReader(data))
}

// UploadReader streams an io.Reader to S3 using multipart upload.
// This avoids loading the entire file into memory and supports files larger than 32 MB.
func (s *S3UploadService) UploadReader(ctx context.Context, key, mimeType string, r io.Reader) (string, string, error) {
	_, err := s.uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        r,
		ContentType: aws.String(mimeType),
	})
	if err != nil {
		return "", "", fmt.Errorf("s3 upload: %w", err)
	}

	url := fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", s.bucket, s.region, key)
	return key, url, nil
}

// PresignGetURL returns a presigned GET URL valid for the given duration.
// key is the S3 object key (DriveFileID stored in InterviewVideo).
func (s *S3UploadService) PresignGetURL(ctx context.Context, key string, expires time.Duration) (string, error) {
	return s.presignGet(ctx, key, "inline", expires)
}

// PresignDownloadURL は保存用（attachment）の署名付き GET URL を返す。
// fileName は日本語でも崩れないよう mime.FormatMediaType で符号化する（SOCAIAGENT-916）。
func (s *S3UploadService) PresignDownloadURL(ctx context.Context, key, fileName string, expires time.Duration) (string, error) {
	disposition := "attachment"
	if fileName != "" {
		if v := mime.FormatMediaType("attachment", map[string]string{"filename": fileName}); v != "" {
			disposition = v
		}
	}
	return s.presignGet(ctx, key, disposition, expires)
}

func (s *S3UploadService) presignGet(ctx context.Context, key, disposition string, expires time.Duration) (string, error) {
	presignClient := s3.NewPresignClient(s.client)
	req, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.bucket),
		Key:                        aws.String(key),
		ResponseContentDisposition: aws.String(disposition),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign: %w", err)
	}
	return req.URL, nil
}

// PresignPutURL はブラウザが直接 PUT するための署名付き URL を返す（SOCAIAGENT-830）。
// Content-Length と Content-Type を署名に含めるので、申告と違うサイズ・形式は S3 が拒否する。
func (s *S3UploadService) PresignPutURL(ctx context.Context, key, contentType string, size int64, expires time.Duration) (string, error) {
	req, err := s3.NewPresignClient(s.client).PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign put: %w", err)
	}
	return req.URL, nil
}

// HeadObject はオブジェクトのサイズを返す。無ければ found=false でエラーにしない。
func (s *S3UploadService) HeadObject(ctx context.Context, key string) (int64, bool, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("s3 head: %w", err)
	}
	return aws.ToInt64(out.ContentLength), true, nil
}

// DeleteObject は S3 オブジェクトを削除する（退会時の PII 削除用）。
func (s *S3UploadService) DeleteObject(ctx context.Context, key string) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("s3 client not configured")
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("s3 delete: %w", err)
	}
	return nil
}
