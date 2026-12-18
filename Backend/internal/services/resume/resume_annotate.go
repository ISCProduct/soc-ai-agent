package resume

import (
	"Backend/domain/repository"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"Backend/internal/models"
	"Backend/internal/services/shared"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// ErrDocumentFileNotReady は、書類のファイル（注釈PDF・PDFに揃えた元の書類）がまだ無いこと。
// 作成前・手元のファイルが消えたときに返す。controller で 404 にする（DB 障害の 500 と分ける。SOCAIAGENT-967）。
var ErrDocumentFileNotReady = errors.New("document file not ready")

func (s *ResumeService) OpenAnnotatedFile(documentID uint, requestingUserID uint) (*AnnotatedFile, error) {
	doc, err := s.repo.FindDocumentByIDForUser(documentID, requestingUserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, shared.ErrForbidden
		}
		return nil, err
	}
	if strings.TrimSpace(doc.AnnotatedPath) == "" {
		return nil, ErrDocumentFileNotReady
	}
	return s.openStoredPDF(doc.AnnotatedPath)
}

// OpenNormalizedFile は、レビュー画面で書類そのものを見せるための、PDFに揃えた元の書類を開く。
// DOCX・Google Docs もレビュー時に PDF へ変換して保存してあるので、画面はどれも PDF として描ける。
// 注釈PDFと違い、指摘の強調は入っていない（画面側が番号つきで重ねる）。
func (s *ResumeService) OpenNormalizedFile(documentID uint, requestingUserID uint) (*AnnotatedFile, error) {
	doc, err := s.repo.FindDocumentByIDForUser(documentID, requestingUserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, shared.ErrForbidden
		}
		return nil, err
	}
	if strings.TrimSpace(doc.NormalizedPath) == "" {
		return nil, ErrDocumentFileNotReady
	}
	return s.openStoredPDF(doc.NormalizedPath)
}

// openStoredPDF は、手元またはS3に保存したPDFを開く。
func (s *ResumeService) openStoredPDF(path string) (*AnnotatedFile, error) {
	if !isS3URI(path) {
		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("%w: %v", ErrDocumentFileNotReady, err)
			}
			return nil, err
		}
		stat, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}
		return &AnnotatedFile{
			Reader:      f,
			Size:        stat.Size(),
			ContentType: "application/pdf",
			Filename:    filepath.Base(path),
			CloseFunc:   f.Close,
		}, nil
	}
	if err := s.ensureS3Available(); err != nil {
		return nil, err
	}
	bucket, key, ok := shared.ParseS3URI(path)
	if !ok {
		return nil, errors.New("invalid s3 path")
	}
	if bucket != s.s3.bucket {
		return nil, errors.New("s3 bucket mismatch")
	}
	resp, err := s.s3.getObject(context.Background(), key)
	if err != nil {
		// S3 にファイルが無いときも、手元のファイルが無いときと同じ 404 にする（SOCAIAGENT-967）
		var nsk *types.NoSuchKey
		if errors.As(err, &nsk) {
			return nil, fmt.Errorf("%w: %v", ErrDocumentFileNotReady, err)
		}
		return nil, err
	}
	contentType := "application/pdf"
	if resp.ContentType != nil && strings.TrimSpace(*resp.ContentType) != "" {
		contentType = *resp.ContentType
	}
	reader, err := newSeekableReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to load resume file: %w", err)
	}
	return &AnnotatedFile{
		Reader:      reader,
		Size:        derefInt64(resp.ContentLength),
		ContentType: contentType,
		Filename:    filepath.Base(key),
		CloseFunc:   reader.Close,
	}, nil
}

func (s *ResumeService) normalizeToPDF(doc *models.ResumeDocument, workDir string) (string, string, error) {
	if doc.StoredPath == "" {
		return "", "", errors.New("document path not found")
	}
	localPath, err := s.resolveLocalPath(doc, workDir)
	if err != nil {
		return "", "", err
	}
	ext := strings.ToLower(filepath.Ext(localPath))
	if ext == ".pdf" {
		storedPath, err := s.uploadToS3(context.Background(), doc, localPath, "normalized.pdf")
		if err != nil {
			return "", "", err
		}
		return localPath, storedPath, nil
	}

	outputDir := filepath.Dir(localPath)
	cmd := exec.Command("soffice", "--headless", "--convert-to", "pdf", "--outdir", outputDir, localPath)
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("failed to convert to pdf: %w", err)
	}

	pdfPath := strings.TrimSuffix(localPath, ext) + ".pdf"
	if _, err := os.Stat(pdfPath); err != nil {
		return "", "", fmt.Errorf("converted pdf not found: %w", err)
	}
	storedPath, err := s.uploadToS3(context.Background(), doc, pdfPath, "normalized.pdf")
	if err != nil {
		return "", "", err
	}
	return pdfPath, storedPath, nil
}

type ocrPayload struct {
	Pages []struct {
		PageNumber int `json:"page_number"`
		Width      int `json:"width"`
		Height     int `json:"height"`
		Blocks     []struct {
			BlockIndex int       `json:"block_index"`
			Text       string    `json:"text"`
			BBox       []float64 `json:"bbox"`
			// Confidence は PaddleOCR の行スコア。無い行は不明（書き換えを禁止しない）。
			Confidence *float64 `json:"confidence"`
		} `json:"blocks"`
	} `json:"pages"`
}

func (s *ResumeService) extractTextBlocks(doc *models.ResumeDocument, pdfPath string) ([]models.ResumeTextBlock, error) {
	scriptPath := filepath.Join("scripts", "ocr_extract.py")
	cmd := exec.Command("python3", scriptPath, "--input", pdfPath)
	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// stderr（スタックトレース含む）はサーバー側ログにのみ記録し、クライアントには漏らさない
		log.Printf("ocr script error: %v\nstderr:\n%s", err, stderr.String())
		return nil, fmt.Errorf("ocr failed: %w", err)
	}

	var payload ocrPayload
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		return nil, fmt.Errorf("failed to parse ocr result: %w", err)
	}

	var blocks []models.ResumeTextBlock
	for _, page := range payload.Pages {
		for _, block := range page.Blocks {
			bbox, _ := json.Marshal(map[string]any{
				"bbox":        block.BBox,
				"page_width":  page.Width,
				"page_height": page.Height,
			})
			blocks = append(blocks, models.ResumeTextBlock{
				DocumentID: doc.ID,
				PageNumber: page.PageNumber,
				BlockIndex: block.BlockIndex,
				Text:       block.Text,
				BBox:       string(bbox),
				Confidence: normalizeOCRScorePtr(block.Confidence),
			})
		}
	}
	return blocks, nil
}

func (s *ResumeService) annotatePDF(inputPath string, doc *models.ResumeDocument, review *models.ResumeReview, items []models.ResumeReviewItem) (string, string, error) {
	if len(items) == 0 {
		storedPath, err := s.uploadToS3(context.Background(), doc, inputPath, "annotated.pdf")
		if err != nil {
			return "", "", err
		}
		return inputPath, storedPath, nil
	}
	payload := annotationPayload(items)

	itemsPath := filepath.Join(filepath.Dir(inputPath), fmt.Sprintf("review_items_%d.json", review.ID))
	data, _ := json.Marshal(payload)
	if err := os.WriteFile(itemsPath, data, 0o644); err != nil {
		return "", "", err
	}

	if err := copyFile(inputPath, filepath.Join(filepath.Dir(inputPath), "original_copy.pdf")); err != nil {
		return "", "", err
	}
	if s.s3.isEnabled() {
		_, err := s.uploadToS3(context.Background(), doc, filepath.Join(filepath.Dir(inputPath), "original_copy.pdf"), "original_copy.pdf")
		if err != nil {
			return "", "", err
		}
	}

	outputPath := filepath.Join(filepath.Dir(inputPath), "annotated.pdf")
	scriptPath := filepath.Join("scripts", "annotate_pdf.py")
	cmd := exec.Command("python3", scriptPath, "--input", inputPath, "--output", outputPath, "--items", itemsPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		log.Printf("annotate script error: %v\nstderr:\n%s", err, stderr.String())
		return "", "", errors.New("document processing failed")
	}
	storedPath, err := s.uploadToS3(context.Background(), doc, outputPath, filepath.Base(outputPath))
	if err != nil {
		return "", "", err
	}
	return outputPath, storedPath, nil
}

// annotationPayload は注釈PDFへ渡す指摘。原文と置き換え文を落とすと、
// 画面には出るのにPDFの一覧が説明文だけになる（#1942）。
func annotationPayload(items []models.ResumeReviewItem) []map[string]any {
	payload := make([]map[string]any, 0, len(items))
	for _, item := range items {
		bboxInfo := decodeBBoxInfo(item.BBox)
		payload = append(payload, map[string]any{
			"page_number":      item.PageNumber,
			"bbox":             bboxInfo.BBox,
			"page_width":       bboxInfo.PageWidth,
			"page_height":      bboxInfo.PageHeight,
			"severity":         item.Severity,
			"message":          item.Message,
			"suggestion":       item.Suggestion,
			"quote":            item.Quote,
			"rewrite":          item.Rewrite,
			"rewrite_withheld": item.RewriteWithheld,
		})
	}
	return payload
}

// normalizeOCRScorePtr は JSON の認識スコアを 0〜1 に限る。範囲外は不明。
func normalizeOCRScorePtr(score *float64) *float64 {
	if score == nil {
		return nil
	}
	return normalizeOCRScore(*score)
}

type bboxInfo struct {
	BBox       []float64
	PageWidth  float64
	PageHeight float64
}

func decodeBBoxInfo(raw string) bboxInfo {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return bboxInfo{}
	}
	var bbox []float64
	if err := json.Unmarshal([]byte(raw), &bbox); err == nil {
		return bboxInfo{BBox: bbox}
	}
	var payload struct {
		BBox       []float64 `json:"bbox"`
		PageWidth  float64   `json:"page_width"`
		PageHeight float64   `json:"page_height"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		return bboxInfo{
			BBox:       payload.BBox,
			PageWidth:  payload.PageWidth,
			PageHeight: payload.PageHeight,
		}
	}
	return bboxInfo{}
}
