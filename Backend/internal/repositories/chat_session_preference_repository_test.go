package repositories

import (
	"context"
	"slices"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"Backend/internal/models"
)

var chatPrefCols = []string{"session_id", "user_id", "industries", "prefectures", "asking", "created_at", "updated_at"}

func TestChatSessionPreferenceFind_無ければnil(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\? AND user_id = \\?").
		WithArgs("s1", 7, 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols))
	got, err := NewChatSessionPreferenceRepository(db).Find(context.Background(), 7, "s1")
	if err != nil || got != nil {
		t.Fatalf("未保存は nil, nil: %v %v", got, err)
	}
}

// 推薦が読む希望。職種は会話コンテキスト、分野・勤務地は希望の行から。「こだわらない」は条件にしない。
func TestJobPreferenceSessionPreference_希望を組み立てる(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\? AND user_id = \\?").
		WithArgs("s1", 7, 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols).AddRow("s1", 7, "IT・ソフトウェア,金融・保険", "*", "", nil, nil))
	mock.ExpectQuery("SELECT \\* FROM `conversation_contexts` WHERE session_id = \\?").
		WithArgs("s1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "session_id", "job_category_ids"}).AddRow(1, 7, "s1", "[3]"))
	mock.ExpectQuery("SELECT name FROM `job_categories` WHERE id = \\?").
		WithArgs(3, 1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Webエンジニア"))

	got, err := NewJobPreferenceRepository(db).SessionPreference(context.Background(), 7, "s1")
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
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\? AND user_id = \\?").
		WithArgs("s1", 7, 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols))
	got, err := NewJobPreferenceRepository(db).SessionPreference(context.Background(), 7, "s1")
	if err != nil || got.Specified() {
		t.Fatalf("%+v %v", got, err)
	}
}

// 保存は本人の行だけを更新する。更新が0行（同じミリ秒の再保存）で本人の行が既にあれば、作らない。
func TestChatSessionPreferenceSave_本人の行だけ更新する(t *testing.T) {
	db, mock := newExpiredDeleteTestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `chat_session_preferences` SET .* WHERE session_id = \\? AND user_id = \\?").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\? AND user_id = \\?").
		WithArgs("s1", 7, 1).
		WillReturnRows(sqlmock.NewRows(chatPrefCols).AddRow("s1", 7, "", "", "industry", nil, nil))
	err := NewChatSessionPreferenceRepository(db).Save(context.Background(), &models.ChatSessionPreference{SessionID: "s1", UserID: 7, Asking: "industry"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 確認する前の希望（自由入力「東京のIT企業」から拾っただけ）は、推薦の段に使わない（職種も含めて空）。
func TestJobPreferenceSessionPreference_確認前は空(t *testing.T) {
	for _, asking := range []string{"confirm", "confirm_job", "confirm_industry", "confirm_location"} {
		t.Run(asking, func(t *testing.T) {
			db, mock := newExpiredDeleteTestDB(t)
			mock.ExpectQuery("SELECT \\* FROM `chat_session_preferences` WHERE session_id = \\? AND user_id = \\?").
				WithArgs("s1", 7, 1).
				WillReturnRows(sqlmock.NewRows(chatPrefCols).AddRow("s1", 7, "IT・ソフトウェア", "東京都", asking, nil, nil))
			got, err := NewJobPreferenceRepository(db).SessionPreference(context.Background(), 7, "s1")
			if err != nil || got.Specified() || got.JobCategoryID != 0 {
				t.Fatalf("確認前は段にしない: %+v %v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
