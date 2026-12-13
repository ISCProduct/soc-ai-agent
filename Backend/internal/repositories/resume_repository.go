package repositories

import (
	"context"
	"errors"
	"strings"

	"Backend/internal/models"

	"gorm.io/gorm"
)

type ResumeRepository struct {
	db *gorm.DB
}

func NewResumeRepository(db *gorm.DB) *ResumeRepository {
	return &ResumeRepository{db: db}
}

func (r *ResumeRepository) CreateDocument(doc *models.ResumeDocument) error {
	if err := fillOrganizationID(r.db, doc.UserID, &doc.OrganizationID); err != nil {
		return err
	}
	return r.db.Create(doc).Error
}

func (r *ResumeRepository) UpdateDocument(doc *models.ResumeDocument) error {
	return r.db.Save(doc).Error
}

// FindDocumentByIDForUser は所有者の職務経歴書だけを返す（#1156）。
//
// FindDocumentByID は主キーだけで引くため、他ユーザーの document_id を渡されたときに
// 他人の文書が返る。防御を呼び出し側の比較に委ねず、クエリ自体をスコープする（多層防御）。
func (r *ResumeRepository) FindDocumentByIDForUser(id, userID uint) (*models.ResumeDocument, error) {
	var doc models.ResumeDocument
	if err := r.db.Where("id = ? AND user_id = ?", id, userID).First(&doc).Error; err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *ResumeRepository) ReplaceTextBlocks(documentID uint, blocks []models.ResumeTextBlock) error {
	if err := r.db.Where("document_id = ?", documentID).Delete(&models.ResumeTextBlock{}).Error; err != nil {
		return err
	}
	if len(blocks) == 0 {
		return nil
	}
	return r.db.Create(&blocks).Error
}

func (r *ResumeRepository) CreateReview(review *models.ResumeReview) error {
	return r.db.Create(review).Error
}

func (r *ResumeRepository) ReplaceReviewItems(reviewID uint, items []models.ResumeReviewItem) error {
	if err := r.db.Where("review_id = ?", reviewID).Delete(&models.ResumeReviewItem{}).Error; err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	return r.db.Create(&items).Error
}

func (r *ResumeRepository) FindDocumentsByUserID(userID uint) ([]models.ResumeDocument, error) {
	var docs []models.ResumeDocument
	if err := r.db.Where("user_id = ?", userID).Find(&docs).Error; err != nil {
		return nil, err
	}
	return docs, nil
}

// FindLatestDocumentWithReview はユーザーの最新 ResumeDocument と、それに紐づく最新 ResumeReview を返す。
// 「最新」は作成日時の降順とし、同一時刻の場合は ID の降順で決める(#1030)。
//
// 戻り値の組み合わせは3通り。
//   - (nil, nil, nil): 履歴書を一度もアップロードしていない
//   - (doc, nil, nil): アップロード済みだがレビューが未生成(処理中)
//   - (doc, review, nil): レビュー済み
func (r *ResumeRepository) FindLatestDocumentWithReview(userID uint) (*models.ResumeDocument, *models.ResumeReview, error) {
	var doc models.ResumeDocument
	err := r.db.Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").
		First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	var review models.ResumeReview
	err = r.db.Where("document_id = ?", doc.ID).
		Order("created_at DESC, id DESC").
		First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &doc, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &doc, &review, nil
}

// FindLatestResumeFactsByUsers は複数ユーザーの最新履歴書有無とスコアをまとめて返す（#1030）。
//
// 教員向け一覧は生徒ごとに FindLatestDocumentWithReview を回すと N+1 になるため、
// ウィンドウ関数でユーザーごと最新ドキュメント→その最新レビューを1クエリで取る。
// 戻り値に無い user_id は未提出。
func (r *ResumeRepository) FindLatestResumeFactsByUsers(userIDs []uint) (map[uint]models.ResumeLatestFact, error) {
	result := map[uint]models.ResumeLatestFact{}
	if len(userIDs) == 0 {
		return result, nil
	}

	type row struct {
		UserID uint
		Score  *int
	}
	var rows []row

	const q = `
WITH latest_docs AS (
  SELECT id, user_id,
         ROW_NUMBER() OVER (
           PARTITION BY user_id
           ORDER BY created_at DESC, id DESC
         ) AS rn
  FROM resume_documents
  WHERE user_id IN (?)
),
latest_reviews AS (
  SELECT document_id, score,
         ROW_NUMBER() OVER (
           PARTITION BY document_id
           ORDER BY created_at DESC, id DESC
         ) AS rn
  FROM resume_reviews
  WHERE document_id IN (SELECT id FROM latest_docs WHERE rn = 1)
)
SELECT d.user_id, r.score
FROM latest_docs d
LEFT JOIN latest_reviews r ON r.document_id = d.id AND r.rn = 1
WHERE d.rn = 1`

	if err := r.db.Raw(q, userIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		fact := models.ResumeLatestFact{HasDocument: true}
		if x.Score != nil {
			score := *x.Score
			fact.LatestScore = &score
		}
		result[x.UserID] = fact
	}
	return result, nil
}

// maxResumeTextCandidates は本文を探すときに新しい順に見る履歴書の最大数。
const maxResumeTextCandidates = 10

// FindLatestResumeText は本人の最新の履歴書の本文（テキストブロックを頁・行順に改行で結合）を返す（#2274）。
// 空でないテキストブロックがあるドキュメントのうち最新を選ぶ（空白だけなら古いものにフォールバック）。
// user_id と organization_id の両方で絞り、他人・他組織の履歴書は読めない。
// 履歴書が無い、またはテキストが無いときは空文字。
func (r *ResumeRepository) FindLatestResumeText(ctx context.Context, userID, organizationID uint) (string, error) {
	var docs []models.ResumeDocument
	db := r.db.WithContext(ctx)
	// 本文の無い文書（レビュー前のアップロード）が新しい順に並んでも本文のある文書に届くよう、先に絞ってから件数を切る。
	// TRIM で落ちない空白（全角・改行）だけのブロックは、下のループで飛ばす
	if err := db.Where("user_id = ? AND organization_id = ?", userID, organizationID).
		Where("EXISTS (SELECT 1 FROM resume_text_blocks b WHERE b.document_id = resume_documents.id AND TRIM(b.text) <> '')").
		Order("created_at DESC, id DESC").
		Limit(maxResumeTextCandidates).
		Find(&docs).Error; err != nil {
		return "", err
	}
	for _, doc := range docs {
		var blocks []models.ResumeTextBlock
		if err := db.Where("document_id = ?", doc.ID).
			Order("page_number ASC, block_index ASC").
			Find(&blocks).Error; err != nil {
			return "", err
		}
		lines := make([]string, 0, len(blocks))
		for _, b := range blocks {
			if t := strings.TrimSpace(b.Text); t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) > 0 {
			return strings.Join(lines, "\n"), nil
		}
	}
	return "", nil
}
