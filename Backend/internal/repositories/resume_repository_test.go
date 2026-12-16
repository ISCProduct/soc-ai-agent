package repositories

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func newResumeMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{})
	require.NoError(t, err)
	return db, mock
}

// TestFindLatestDocumentWithReview_OrdersByNewest は「最新」の定義（#1030 境界値）を検証する。
// 最新ドキュメントを作成日時降順で1件選び、そのドキュメントに紐づくレビューをさらに降順で1件選ぶ。
func TestFindLatestDocumentWithReview_OrdersByNewest(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	// 1本目: user_id で絞り、created_at DESC, id DESC の順に1件。
	mock.ExpectQuery("SELECT.*resume_documents.*user_id.*ORDER BY created_at DESC, id DESC.*LIMIT").
		WithArgs(uint(7), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow(20, 7))

	// 2本目: 直前で選んだ document_id に紐づくレビューを同じ順序で1件。
	mock.ExpectQuery("SELECT.*resume_reviews.*document_id.*ORDER BY created_at DESC, id DESC.*LIMIT").
		WithArgs(uint(20), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "document_id", "score"}).AddRow(99, 20, 45))

	doc, review, err := repo.FindLatestDocumentWithReview(7)
	require.NoError(t, err)
	require.NotNil(t, doc)
	require.NotNil(t, review)
	require.Equal(t, uint(20), doc.ID, "最新のドキュメントが選ばれること")
	require.Equal(t, uint(99), review.ID, "そのドキュメントの最新レビューが選ばれること")
	require.NotNil(t, review.Score)
	require.Equal(t, 45, *review.Score)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFindLatestDocumentWithReview_NoDocument は未提出のユーザーで (nil, nil, nil) が返ることを検証する。
// エラーにしないのは、未提出が正常な状態だから。
func TestFindLatestDocumentWithReview_NoDocument(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	mock.ExpectQuery("SELECT.*resume_documents").
		WillReturnError(gorm.ErrRecordNotFound)

	doc, review, err := repo.FindLatestDocumentWithReview(7)
	require.NoError(t, err)
	require.Nil(t, doc)
	require.Nil(t, review)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFindLatestDocumentWithReview_DocumentWithoutReview はレビュー未生成（処理中）の状態を検証する。
// 未提出と区別する必要があるため、ドキュメントだけ返る。
func TestFindLatestDocumentWithReview_DocumentWithoutReview(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	mock.ExpectQuery("SELECT.*resume_documents").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow(20, 7))
	mock.ExpectQuery("SELECT.*resume_reviews").
		WillReturnError(gorm.ErrRecordNotFound)

	doc, review, err := repo.FindLatestDocumentWithReview(7)
	require.NoError(t, err)
	require.NotNil(t, doc)
	require.Nil(t, review, "レビュー未生成なら nil を返し、未提出と区別できること")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFindLatestDocumentWithReview_PropagatesError はDBエラーを握り潰さないことを検証する。
func TestFindLatestDocumentWithReview_PropagatesError(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	wantErr := errors.New("connection refused")
	mock.ExpectQuery("SELECT.*resume_documents").WillReturnError(wantErr)

	_, _, err := repo.FindLatestDocumentWithReview(7)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFindLatestResumeFactsByUsers_EmptyInput は空入力でクエリを飛ばさないことを検証する。
func TestFindLatestResumeFactsByUsers_EmptyInput(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	got, err := repo.FindLatestResumeFactsByUsers(nil)
	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFindLatestResumeFactsByUsers_MapsScoreAndMissingReview はバッチ結果の形を検証する。
func TestFindLatestResumeFactsByUsers_MapsScoreAndMissingReview(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	score := 45
	mock.ExpectQuery("WITH latest_docs").
		WithArgs(uint(1), uint(2)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "score"}).
			AddRow(1, score).
			AddRow(2, nil))

	got, err := repo.FindLatestResumeFactsByUsers([]uint{1, 2})
	require.NoError(t, err)
	require.True(t, got[1].HasDocument)
	require.NotNil(t, got[1].LatestScore)
	require.Equal(t, 45, *got[1].LatestScore)
	require.True(t, got[2].HasDocument)
	require.Nil(t, got[2].LatestScore, "レビュー無しは score=nil")
	_, ok := got[3]
	require.False(t, ok, "未提出ユーザーは map に載らない")
	require.NoError(t, mock.ExpectationsWereMet())
}

// #2274: 経歴型の面接は本人の履歴書だけを読む。user_id と organization_id の両方で絞る。
// テキストブロックがあるドキュメントのうち最新を選ぶ（最新が本文空なら古いものにフォールバック）。
func TestFindLatestResumeText_ScopesByUserAndOrganization(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	// 本文の無い新しいアップロードが多くても古い本文に届くよう、本文のある文書に絞ってから件数を切る
	mock.ExpectQuery("SELECT.*resume_documents.*user_id = \\? AND organization_id = \\?.*EXISTS.*resume_text_blocks.*ORDER BY created_at DESC, id DESC.*LIMIT").
		WithArgs(uint(7), uint(3), maxResumeTextCandidates).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "organization_id"}).AddRow(21, 7, 3).AddRow(20, 7, 3))
	// 最新(21)は本文が空 -> 古い(20)にフォールバック
	mock.ExpectQuery("SELECT.*resume_text_blocks.*document_id.*ORDER BY page_number ASC, block_index ASC").
		WithArgs(uint(21)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "document_id", "text"}).AddRow(9, 21, "  "))
	mock.ExpectQuery("SELECT.*resume_text_blocks.*document_id.*ORDER BY page_number ASC, block_index ASC").
		WithArgs(uint(20)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "document_id", "text"}).
			AddRow(1, 20, "職務経歴").AddRow(2, 20, "  ").AddRow(3, 20, "ゼミ代表"))

	got, err := repo.FindLatestResumeText(context.Background(), 7, 3)
	require.NoError(t, err)
	require.Equal(t, "職務経歴\nゼミ代表", got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestFindLatestResumeText_NoDocumentReturnsEmpty(t *testing.T) {
	db, mock := newResumeMockDB(t)
	repo := NewResumeRepository(db)

	mock.ExpectQuery("SELECT.*resume_documents.*user_id = \\? AND organization_id = \\?").
		WithArgs(uint(7), uint(4), maxResumeTextCandidates).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	got, err := repo.FindLatestResumeText(context.Background(), 7, 4)
	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
