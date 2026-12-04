package application

import (
	"errors"
	"strings"
	"testing"

	"Backend/internal/repositories"
)

const appQuery = "SELECT .* FROM .user_application_statuses."

// TestFindApplication_NotFoundVsDBError は、応募が無いときだけ application_not_found を付け、
// DB 障害には付けないことを見る（SOCAIAGENT-776）。付けると controller が 404 にしてしまい、DB 障害が隠れる。
func TestFindApplication_NotFoundVsDBError(t *testing.T) {
	t.Run("存在しないは application_not_found", func(t *testing.T) {
		db, mock := newSQLMockDB(t)
		s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}
		mock.ExpectQuery(appQuery).WillReturnRows(mock.NewRows([]string{"id"}))

		_, err := s.findApplication(5)
		if err == nil || !strings.HasPrefix(err.Error(), "application_not_found:") {
			t.Fatalf("err = %v, want application_not_found", err)
		}
	})
	t.Run("DB 障害は application_not_found にしない", func(t *testing.T) {
		db, mock := newSQLMockDB(t)
		s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}
		mock.ExpectQuery(appQuery).WillReturnError(errors.New("db down"))

		_, err := s.findApplication(5)
		if err == nil || strings.HasPrefix(err.Error(), "application_not_found:") {
			t.Fatalf("err = %v, want コードの無いエラー", err)
		}
	})
}
