package repositories_test

import (
	"database/sql/driver"
	"slices"
	"testing"

	"Backend/internal/models"
	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newFlywheelTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	db, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db, mock
}

func TestGetPassedApplicantScores_UsesStudentScoresNotMatchDegree(t *testing.T) {
	db, mock := newFlywheelTestDB(t)
	repo := repositories.NewProfileRecalculationRepository(db)

	args := []driver.Value{uint(7)}
	for _, s := range models.FlywheelPassedStatusFilter() {
		args = append(args, s)
	}

	cols := []string{"id", "user_id", "session_id", "score_snapshot"}
	mock.ExpectQuery("(?i)FROM user_application_statuses").
		WithArgs(args...).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(
			1,
			3,
			"diag-1",
			`{"version":2,"categories":{"技術志向":80,"チームワーク志向":60},"axis_match":{"技術志向":10}}`,
		).AddRow(
			2,
			4,
			"diag-2",
			`{"version":2,"categories":{"技術志向":0,"安定志向":0},"axis_match":{"技術志向":99,"創造性志向":1}}`,
		))

	got, err := repo.GetPassedApplicantScores(7)
	require.NoError(t, err)
	assert.Equal(t, uint(7), got.CompanyID)
	assert.Equal(t, 2, got.SampleCount)
	assert.InDelta(t, 40, got.Averages["技術志向"], 0.001)
	assert.InDelta(t, 60, got.Averages["チームワーク志向"], 0.001)
	assert.Contains(t, got.Averages, "安定志向")
	assert.Zero(t, got.Averages["安定志向"])
	_, hasCreativity := got.Averages["創造性志向"]
	assert.False(t, hasCreativity, "未計測の軸を 0 平均してはいけない")
	_, hasAxisMatchLeak := got.Averages[""]
	assert.False(t, hasAxisMatchLeak)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGetPassedApplicantScores_FallsBackToUserWeightScores(t *testing.T) {
	db, mock := newFlywheelTestDB(t)
	repo := repositories.NewProfileRecalculationRepository(db)

	args := []driver.Value{uint(7)}
	for _, s := range models.FlywheelPassedStatusFilter() {
		args = append(args, s)
	}
	mock.ExpectQuery("(?i)FROM user_application_statuses").
		WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "session_id", "score_snapshot"}).
			AddRow(1, 3, "diag-1", ""))

	mock.ExpectQuery("SELECT \\* FROM `user_weight_scores` WHERE user_id = \\? AND session_id = \\?\\z").
		WithArgs(uint(3), "diag-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "session_id", "weight_category", "score"}).
			AddRow(1, 3, "diag-1", "技術志向", 88).
			AddRow(2, 3, "diag-1", "創造性志向", 0))

	got, err := repo.GetPassedApplicantScores(7)
	require.NoError(t, err)
	assert.Equal(t, map[string]float64{"技術志向": 88, "創造性志向": 0}, got.Averages)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGetCategoryPassRateCorrelation_SQLIncludesInterviewInProgress(t *testing.T) {
	db, mock := newFlywheelTestDB(t)
	repo := repositories.NewScoreValidationRepository(db)

	cols := []string{"category", "score_band", "total_count", "pass_count", "avg_score"}
	mock.ExpectQuery("interview_in_progress").
		WillReturnRows(sqlmock.NewRows(cols).AddRow("技術志向", 4, 10, 3, 80))

	rows, err := repo.GetCategoryPassRateCorrelation()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 3, rows[0].PassCount)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestFlywheelPassCount_InterviewInProgressIncrements_WithdrawnDoesNot(t *testing.T) {
	filter := models.FlywheelPassedStatusFilter()
	passCount := func(statuses []string) int {
		n := 0
		for _, s := range statuses {
			if slices.Contains(filter, s) {
				n++
			}
		}
		return n
	}

	base := []string{"applied", "rejected"}
	assert.Equal(t, 0, passCount(base))
	assert.Equal(t, 1, passCount(append(base, "interview_in_progress")))
	assert.Equal(t, 1, passCount(append(base, "document_passed")))
	assert.Equal(t, 1, passCount(append(base, "offered")))
	assert.Equal(t, 1, passCount(append(base, "accepted")))
	assert.Equal(t, 1, passCount(append(base, "interview")))
	assert.Equal(t, 0, passCount(append(base, "withdrawn")))
	assert.Equal(t, 0, passCount(append(base, "rejected")))
}
