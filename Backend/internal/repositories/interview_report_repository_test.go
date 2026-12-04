package repositories

import (
	"Backend/internal/models"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestInterviewReportRepository_UpsertPreservesScoresAppliedAt(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	repo := NewInterviewReportRepository(db)
	appliedAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	report := &models.InterviewReport{
		SessionID:         7,
		SummaryText:       "summary",
		ScoresJSON:        `{"logic":4}`,
		ScoresAppliedAt:   &appliedAt,
		StrengthsJSON:     `["a"]`,
		ImprovementsJSON:  `["b"]`,
		TeacherReportJSON: `{}`,
	}

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `interview_reports`").
		WithArgs(
			report.SummaryText,
			report.ScoresJSON,
			report.EvidenceJSON,
			report.EvidenceUtteranceIDsJSON,
			report.StrengthsJSON,
			report.ImprovementsJSON,
			report.TeacherReportJSON,
			report.CategoryBreakdownJSON,
			report.ScoresAppliedAt,
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			report.SessionID,
		).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := repo.Upsert(report); err != nil {
		t.Fatalf("Upsert err: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
