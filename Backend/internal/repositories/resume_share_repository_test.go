package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newResumeShareRepo(t *testing.T) (*ResumeShareRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	return NewResumeShareRepository(db), mock
}

func TestResumeShareCreateReloadsExistingShare(t *testing.T) {
	repo, mock := newResumeShareRepo(t)
	appID := uint(6)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `resume_shares`.*ON DUPLICATE KEY UPDATE").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT .* FROM `resume_shares` WHERE company_id = \\? AND application_id = \\?").
		WithArgs(8, 6, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resume_document_id", "revoked_at"}).AddRow(9, 7, time.Now()))
	share, err := repo.Create(context.Background(), models.ResumeShare{
		CompanyID: 8, ApplicationID: &appID, ResumeDocumentID: 10, UserID: 3,
	})
	require.NoError(t, err)
	require.Equal(t, uint(7), share.ResumeDocumentID)
	require.NotNil(t, share.RevokedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestResumeShareRevokeIsIdempotent(t *testing.T) {
	repo, mock := newResumeShareRepo(t)
	for _, affected := range []int64{1, 0} {
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE `resume_shares` SET `revoked_at`=\\? WHERE .*id = \\? AND user_id = \\?.*revoked_at IS NULL").
			WithArgs(sqlmock.AnyArg(), 9, 3).WillReturnResult(sqlmock.NewResult(0, affected))
		mock.ExpectCommit()
		if affected == 0 {
			mock.ExpectQuery("SELECT .* FROM `resume_shares` WHERE id = \\? AND user_id = \\?").
				WithArgs(9, 3, 1).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
		}
		require.NoError(t, repo.Revoke(context.Background(), 3, 9))
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestResumeShareForStudentUsesOwnAcceptedScout(t *testing.T) {
	repo, mock := newResumeShareRepo(t)
	mock.ExpectQuery("SELECT s\\.\\* FROM resume_shares AS s JOIN scouts AS sc ON sc.id = s.scout_id AND sc.company_id = s.company_id AND sc.user_id = s.user_id WHERE .*sc.status = \\?.*ORDER BY s.revoked_at IS NULL DESC, s.id DESC").
		WithArgs(8, 3, models.ScoutStatusAccepted, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow(9, 3))
	share, err := repo.ForStudent(context.Background(), 8, 3)
	require.NoError(t, err)
	require.Equal(t, uint(9), share.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestResumeShareViewLocksAndRechecksAuthorization(t *testing.T) {
	const query = "(?s)SELECT .*FROM `resume_shares` WHERE .*revoked_at IS NULL.*allow_scout_visibility.*withdrawn_at IS NULL.*scout_company_blocks.*user_application_statuses.*a.applied_at IS NOT NULL.*scouts sc.*sc.status = \\?.*FOR UPDATE"
	for _, allowed := range []bool{true, false} {
		t.Run(map[bool]string{true: "有効", false: "無効"}[allowed], func(t *testing.T) {
			repo, mock := newResumeShareRepo(t)
			mock.ExpectBegin()
			rows := sqlmock.NewRows([]string{"id", "user_id", "company_id"})
			if allowed {
				rows.AddRow(9, 3, 8)
			}
			mock.ExpectQuery(query).
				WithArgs(9, 8, true, "student", false, 8, models.ScoutStatusAccepted, 1).
				WillReturnRows(rows)
			if allowed {
				mock.ExpectExec("INSERT INTO `resume_share_views`").
					WithArgs(9, 7, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			_, err := repo.View(context.Background(), 8, 7, 9)
			if allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// 実MySQLで、発行後に公開条件や共有元の状態が変わったときも同じ共有IDを拒否することを確かめる。
func TestResumeShareVisibilityMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "resume_share_visibility")
	for _, stmt := range []string{
		`CREATE TABLE users (id BIGINT UNSIGNED PRIMARY KEY, role VARCHAR(32), allow_scout_visibility BOOL, is_guest BOOL, withdrawn_at DATETIME NULL)`,
		`CREATE TABLE scout_company_blocks (user_id BIGINT UNSIGNED, company_id BIGINT UNSIGNED)`,
		`CREATE TABLE scouts (id BIGINT UNSIGNED PRIMARY KEY, user_id BIGINT UNSIGNED, company_id BIGINT UNSIGNED, status VARCHAR(32))`,
		`CREATE TABLE user_application_statuses (id BIGINT UNSIGNED PRIMARY KEY, user_id BIGINT UNSIGNED, company_id BIGINT UNSIGNED, applied_at DATETIME NULL, status VARCHAR(32), result_disclose_at DATETIME NULL)`,
		`CREATE TABLE resume_shares (id BIGINT UNSIGNED PRIMARY KEY, user_id BIGINT UNSIGNED, company_id BIGINT UNSIGNED, resume_document_id BIGINT UNSIGNED, application_id BIGINT UNSIGNED NULL, scout_id BIGINT UNSIGNED NULL, shared_at DATETIME, revoked_at DATETIME NULL)`,
		`CREATE TABLE resume_share_views (id BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT, resume_share_id BIGINT UNSIGNED, company_user_id BIGINT UNSIGNED, viewed_at DATETIME)`,
		`INSERT INTO users VALUES (3, 'student', TRUE, FALSE, NULL)`,
		`INSERT INTO scouts VALUES (4, 3, 8, 'accepted'), (5, 3, 8, 'accepted')`,
		`INSERT INTO user_application_statuses VALUES (6, 3, 8, NOW(), 'applied', NULL)`,
		`INSERT INTO resume_shares VALUES (9, 3, 8, 7, NULL, 4, NOW(), NULL), (10, 3, 8, 7, 6, NULL, NOW(), NULL)`,
	} {
		require.NoError(t, db.Exec(stmt).Error)
	}
	repo := NewResumeShareRepository(db)
	ctx := context.Background()
	for _, tc := range []struct {
		name          string
		update        string
		reset         string
		scoutOK       bool
		applicationOK bool
	}{
		{"公開中", "", "", true, true},
		{"公開オフ", "UPDATE users SET allow_scout_visibility = FALSE", "UPDATE users SET allow_scout_visibility = TRUE", false, false},
		{"自社をブロック", "INSERT INTO scout_company_blocks VALUES (3, 8)", "DELETE FROM scout_company_blocks", false, false},
		{"他社をブロック", "INSERT INTO scout_company_blocks VALUES (3, 20)", "DELETE FROM scout_company_blocks", true, true},
		{"退会済み", "UPDATE users SET withdrawn_at = NOW()", "UPDATE users SET withdrawn_at = NULL", false, false},
		{"ゲスト", "UPDATE users SET is_guest = TRUE", "UPDATE users SET is_guest = FALSE", false, false},
		{"学生以外", "UPDATE users SET role = 'teacher'", "UPDATE users SET role = 'student'", false, false},
		{"共有元のスカウトを辞退（別の承諾・応募は有効）", "UPDATE scouts SET status = 'declined' WHERE id = 4", "UPDATE scouts SET status = 'accepted' WHERE id = 4", false, true},
		{"辞退後", "UPDATE user_application_statuses SET status = 'withdrawn'", "UPDATE user_application_statuses SET status = 'applied'", true, false},
		{"不採用後", "UPDATE user_application_statuses SET status = 'rejected'", "UPDATE user_application_statuses SET status = 'applied'", true, false},
		{"内定承諾後", "UPDATE user_application_statuses SET status = 'accepted'", "UPDATE user_application_statuses SET status = 'applied'", true, false},
		{"応募前", "UPDATE user_application_statuses SET applied_at = NULL", "UPDATE user_application_statuses SET applied_at = NOW()", true, false},
		{"共有の取り消し", "UPDATE resume_shares SET revoked_at = NOW() WHERE id = 9", "UPDATE resume_shares SET revoked_at = NULL WHERE id = 9", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.update != "" {
				require.NoError(t, db.Exec(tc.update).Error)
				t.Cleanup(func() { require.NoError(t, db.Exec(tc.reset).Error) })
			}
			for _, test := range []struct {
				id      uint
				allowed bool
			}{{9, tc.scoutOK}, {10, tc.applicationOK}} {
				var before, after int64
				require.NoError(t, db.Model(&models.ResumeShareView{}).Count(&before).Error)
				_, issueErr := repo.ForView(ctx, 8, test.id)
				_, viewErr := repo.View(ctx, 8, 7, test.id)
				require.NoError(t, db.Model(&models.ResumeShareView{}).Count(&after).Error)
				if test.allowed {
					require.NoError(t, issueErr)
					require.NoError(t, viewErr)
					require.Equal(t, before+1, after)
				} else {
					require.ErrorIs(t, issueErr, gorm.ErrRecordNotFound)
					require.ErrorIs(t, viewErr, gorm.ErrRecordNotFound)
					require.Equal(t, before, after)
				}
			}
		})
	}
	// 公開前の不採用を学生向けの同意作成の可否から推測できないようにする。
	require.NoError(t, db.Exec("UPDATE user_application_statuses SET status = 'rejected', result_disclose_at = ? WHERE id = 6", time.Now().UTC().Add(time.Hour)).Error)
	studentID, err := repo.ApplicationStudentForConsent(ctx, 8, 6)
	require.NoError(t, err)
	require.Equal(t, uint(3), studentID)
	_, err = repo.ApplicationStudent(ctx, 8, 6)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = repo.ForView(ctx, 8, 10)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.NoError(t, db.Exec("UPDATE user_application_statuses SET result_disclose_at = ? WHERE id = 6", time.Now().UTC().Add(-time.Hour)).Error)
	_, err = repo.ApplicationStudentForConsent(ctx, 8, 6)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	// 新しい共有だけ取り消した場合、古い有効な共有を優先する。
	require.NoError(t, db.Exec("INSERT INTO resume_shares VALUES (11, 3, 8, 7, NULL, 5, NOW(), NOW())").Error)
	share, err := repo.ForStudent(ctx, 8, 3)
	require.NoError(t, err)
	require.Equal(t, uint(9), share.ID)
	_, err = repo.ForView(ctx, 20, 9)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
