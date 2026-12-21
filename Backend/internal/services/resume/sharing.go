package resume

import (
	"errors"
	"io"
	"path/filepath"
	"strings"

	"Backend/internal/models"
)

// 共有はアップロード済みの元の PDF に固定する。添削や再解析の成果物は配信しない。
func IsShareablePDF(doc models.ResumeDocument) bool {
	return strings.EqualFold(doc.SourceType, "pdf") &&
		strings.EqualFold(filepath.Ext(doc.StoredPath), ".pdf")
}

func (s *ResumeService) OpenSharePDF(doc models.ResumeDocument) (*AnnotatedFile, error) {
	if !IsShareablePDF(doc) {
		return nil, ErrDocumentFileNotReady
	}
	if isS3URI(doc.StoredPath) && s.s3 == nil {
		return nil, errors.New("resume S3 storage unavailable")
	}
	file, err := s.openStoredPDF(doc.StoredPath)
	if err != nil {
		return nil, err
	}
	header := make([]byte, len("%PDF-"))
	if _, err := io.ReadFull(file.Reader, header); err != nil || string(header) != "%PDF-" {
		_ = file.CloseFunc()
		return nil, ErrDocumentFileNotReady
	}
	// openStoredPDF は S3・ローカルの両方をシーク可能な Reader に揃えている。
	reader, ok := file.Reader.(io.Seeker)
	if !ok {
		_ = file.CloseFunc()
		return nil, errors.New("resume PDF is not seekable")
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		_ = file.CloseFunc()
		return nil, err
	}
	return file, nil
}
