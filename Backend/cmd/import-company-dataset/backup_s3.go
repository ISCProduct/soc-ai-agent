package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const maxBackupBytes = 256 << 20

var backupKeyFilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.json$`)

func validateBackupS3Key(key, target string) error {
	if target != "staging" && target != "production" {
		return fmt.Errorf("S3 backupは staging / production だけに対応しています")
	}
	prefix := "company-data-import-backups/" + target + "/"
	if !strings.HasPrefix(key, prefix) || !backupKeyFilePattern.MatchString(strings.TrimPrefix(key, prefix)) {
		return fmt.Errorf("S3 backup keyは %s<一意な名前>.json の形式にしてください", prefix)
	}
	return nil
}

func newBackupS3Client(ctx context.Context) (*s3.Client, string, error) {
	bucket := strings.TrimSpace(os.Getenv("AWS_S3_BUCKET"))
	if bucket == "" {
		return nil, "", fmt.Errorf("AWS_S3_BUCKET が設定されていません")
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("AWS設定を読み込めません: %w", err)
	}
	return s3.NewFromConfig(cfg), bucket, nil
}

func uploadBackupToS3(path, key, target string) error {
	if err := validateBackupS3Key(key, target); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxBackupBytes {
		return fmt.Errorf("backupがサイズ上限を超えています")
	}
	client, bucket, err := newBackupS3Client(context.Background())
	if err != nil {
		return err
	}
	_, err = client.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        f,
		ContentType: aws.String("application/json"),
		IfNoneMatch: aws.String("*"),
	})
	if err != nil {
		return fmt.Errorf("S3 backupの保存に失敗しました: %w", err)
	}
	return nil
}

func downloadBackupFromS3(key, target string) (string, func(), error) {
	if err := validateBackupS3Key(key, target); err != nil {
		return "", func() {}, err
	}
	client, bucket, err := newBackupS3Client(context.Background())
	if err != nil {
		return "", func() {}, err
	}
	object, err := client.GetObject(context.Background(), &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return "", func() {}, fmt.Errorf("S3 backupの取得に失敗しました: %w", err)
	}
	defer object.Body.Close()
	if object.ContentLength != nil && *object.ContentLength > maxBackupBytes {
		return "", func() {}, fmt.Errorf("backupがサイズ上限を超えています")
	}
	tmpDir, err := os.MkdirTemp("", "company-import-restore-")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	path := filepath.Join(tmpDir, "restore.json")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	if _, err := io.Copy(file, io.LimitReader(object.Body, maxBackupBytes+1)); err != nil {
		_ = file.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	if info, err := os.Stat(path); err != nil {
		cleanup()
		return "", func() {}, err
	} else if info.Size() > maxBackupBytes {
		cleanup()
		return "", func() {}, fmt.Errorf("backupがサイズ上限を超えています")
	}
	return path, cleanup, nil
}
