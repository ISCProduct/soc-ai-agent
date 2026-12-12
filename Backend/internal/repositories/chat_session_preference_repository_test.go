package repositories

import (
	"context"
	"slices"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

var chatPrefCols = []string{"session_id", "user_id", "industries", "prefectures", "asking", "created_at", "updated_at"}

func TestChatSessionPreferenceFind_無ければnil(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\?").
		WithArgs("s1", 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols))
	got, err := NewChatSessionPreferenceRepository(db).Find(context.Background(), "s1")
	if err != nil || got != nil {
		t.Fatalf("未保存は nil, nil: %v %v", got, err)
	}
}

// 推薦が読む希望。職種は会話コンテキスト、分野・勤務地は希望の行から。「こだわらない」は条件にしない。
func TestJobPreferenceSessionPreference_希望を組み立てる(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\?").
		WithArgs("s1", 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols).AddRow("s1", 7, "IT・ソフトウェア,金融・保険", "*", "", nil, nil))
	mock.ExpectQuery("SELECT \\* FROM `conversation_contexts` WHERE session_id = \\?").
		WithArgs("s1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "session_id", "job_category_ids"}).AddRow(1, 7, "s1", "[3]"))
	mock.ExpectQuery("SELECT name FROM `job_categories` WHERE id = \\?").
		WithArgs(3, 1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Webエンジニア"))

	got, err := NewJobPreferenceRepository(db).SessionPreference(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if got.JobCategoryID != 3 || got.JobName != "Webエンジニア" ||
		!slices.Equal(got.Industries, []string{"IT・ソフトウェア", "金融・保険"}) || got.Prefectures != nil {
		t.Fatalf("%+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 希望の行が無いセッション（機能を入れる前・職種が決まらなかった）は、空の希望（段で並べない）。
func TestJobPreferenceSessionPreference_行が無ければ空(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\?").
		WithArgs("s1", 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols))
	got, err := NewJobPreferenceRepository(db).SessionPreference(context.Background(), "s1")
	if err != nil || got.Specified() {
		t.Fatalf("%+v %v", got, err)
	}
}
