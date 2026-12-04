package flywheel

import (
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	weightScoreQuery = "SELECT .* FROM `user_weight_scores`"
	snapshotQuery    = "SELECT .* FROM `collective_insight_logs`"
)

var weightScoreColumns = []string{"id", "user_id", "session_id", "weight_category", "score"}

// TestGetCollectiveRecommendations_ErrorsAndEmpty は、集合知のおすすめで
// DB のエラーと「データなし」を分けることを見る（SOCAIAGENT-780）。
// 以前はスコア取得の DB エラーを「スコアなし」と同じ nil, nil にして隠し、API は 200 の空配列を返していた。
// データなし（診断前・似た人がいない）はエラーではないので、nil ではなく空のスライスを返す。
func TestGetCollectiveRecommendations_ErrorsAndEmpty(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(m sqlmock.Sqlmock)
		wantErr   string
		wantEmpty bool
	}{
		{
			name: "スコア取得が DB エラー",
			setup: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(weightScoreQuery).WillReturnError(errors.New("db down"))
			},
			wantErr: "db down",
		},
		{
			name: "スコア0件（診断前）",
			setup: func(m sqlmock.Sqlmock) {
				// 以降の問い合わせは無い（ExpectationsWereMet で、余計なクエリがあれば sqlmock が落とす）
				m.ExpectQuery(weightScoreQuery).WillReturnRows(sqlmock.NewRows(weightScoreColumns))
			},
			wantEmpty: true,
		},
		{
			name: "似た人がいない",
			setup: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(weightScoreQuery).WillReturnRows(sqlmock.NewRows(weightScoreColumns).AddRow(1, 7, "sess-1", "技術志向", 80))
				m.ExpectQuery(snapshotQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			},
			wantEmpty: true,
		},
		{
			name: "スナップショット取得が DB エラー（今までどおり返す）",
			setup: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(weightScoreQuery).WillReturnRows(sqlmock.NewRows(weightScoreColumns).AddRow(1, 7, "sess-1", "技術志向", 80))
				m.ExpectQuery(snapshotQuery).WillReturnError(errors.New("db down"))
			},
			wantErr: "db down",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, mock := newDedupTestService(t)
			tt.setup(mock)

			items, err := s.GetCollectiveRecommendations(7, "sess-1", nil)

			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, items)
			} else {
				require.NoError(t, err)
				// JSON で null にならないよう、nil ではなく空のスライス
				assert.NotNil(t, items)
				assert.Empty(t, items)
			}
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
