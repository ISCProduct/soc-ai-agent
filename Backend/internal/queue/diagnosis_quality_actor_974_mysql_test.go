package queue_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/hibiken/asynq"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/queue"
	"Backend/internal/repositories"
	"Backend/internal/services/costs"
	"Backend/internal/services/diagnosis"
)

// SOCAIAGENT-974: 診断の品質評価ジョブは、費用を利用者・学校に計上し、利用者の AI 予算の上限を効かせる。
// asynq のハンドラに main.go と同じ入口（diagnosis.NewWorkerRunner）を渡し、
// 実際の MySQL の api_call_logs に user_id・school_id が入ること、予算超過なら LLM を呼ばずに保存することを確かめる。

type dqScoreRepo struct {
	repository.UserWeightScoreRepository
}

func (dqScoreRepo) FindByUserAndSession(uint, string) ([]models.UserWeightScore, error) {
	return []models.UserWeightScore{{WeightCategory: "技術志向", Score: 60}}, nil
}

type dqChatRepo struct {
	repository.ChatMessageRepository
}

func (dqChatRepo) FindRecentBySessionIDForUser(string, uint, int) ([]models.ChatMessage, error) {
	return []models.ChatMessage{{Role: "user", Content: "チーム開発で調整役をしました"}}, nil
}

type dqMatchRepo struct {
	repository.UserCompanyMatchRepository
}

func (dqMatchRepo) FindTopMatchesByScore(context.Context, uint, string, int) ([]*models.UserCompanyMatch, error) {
	return []*models.UserCompanyMatch{{CompanyID: 1, MatchScore: 80, MatchedAxisCount: 6}}, nil
}

// budgetStub は利用者の AI 予算の状態を返す。
type budgetStub struct{ allowed bool }

func (b budgetStub) Status(context.Context, uint) (costs.AIBudgetStatus, error) {
	return costs.AIBudgetStatus{Allowed: b.allowed}, nil
}

func openDiagnosisQualityMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("dq_actor_974_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.User{}, &models.APICallLog{}, &models.DiagnosisQualityReport{}); err != nil {
		t.Fatalf("表の作成: %v", err)
	}
	return db
}

func TestDiagnosisQualityJob_ChargesUserAndRespectsBudgetMySQL(t *testing.T) {
	db := openDiagnosisQualityMySQL(t)
	schoolID := uint(7)
	student := models.User{OrganizationID: 1, Email: "student@example.com", Name: "学生", SchoolID: &schoolID}
	if err := db.Create(&student).Error; err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name      string
		allowed   bool
		wantCalls int32
	}{
		{"予算内なら LLM を呼び、費用を利用者・学校に計上する", true, 1},
		{"予算超過なら LLM を呼ばず、簡易判定で保存する", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db.Exec("DELETE FROM api_call_logs")
			db.Exec("DELETE FROM diagnosis_quality_reports")
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"confidence\":70,\"flags\":[],\"summary\":\"LLM の要約\"}"}}],` +
					`"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}`))
			}))
			defer srv.Close()

			ai := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
			apiCost := costs.NewAPICostService(repositories.NewAPICallLogRepository(db))
			ai.OnUsage = apiCost.LogUsage // main.go と同じ配線
			svc := diagnosis.NewQualityService(repositories.NewDiagnosisQualityRepository(db), dqScoreRepo{}, dqChatRepo{}, dqMatchRepo{}, ai)

			payload, _ := json.Marshal(queue.DiagnosisQualityPayload{UserID: student.ID, SessionID: "s1"})
			handler := queue.HandleDiagnosisQualityForTest(diagnosis.NewWorkerRunner(svc, budgetStub{allowed: tc.allowed}))
			if err := handler(context.Background(), asynq.NewTask(queue.TaskDiagnosisQuality, payload)); err != nil {
				t.Fatalf("ジョブの失敗: %v", err)
			}

			if got := calls.Load(); got != tc.wantCalls {
				t.Fatalf("LLM の呼び出し = %d, want %d", got, tc.wantCalls)
			}
			var report models.DiagnosisQualityReport
			if err := db.Where("user_id = ? AND session_id = ?", student.ID, "s1").First(&report).Error; err != nil {
				t.Fatalf("品質評価が保存されていない: %v", err)
			}
			if !tc.allowed {
				if report.Summary == "LLM の要約" {
					t.Errorf("予算超過なのに LLM の結果で保存した")
				}
				return
			}
			// 費用の記録は非同期（LogUsage）なので、書かれるまで待つ
			var log models.APICallLog
			deadline := time.Now().Add(5 * time.Second)
			for {
				if err := db.Order("id desc").First(&log).Error; err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("api_call_logs に記録されていない")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if log.UserID == nil || *log.UserID != student.ID {
				t.Errorf("api_call_logs.user_id = %v, want %d", log.UserID, student.ID)
			}
			if log.SchoolID == nil || *log.SchoolID != schoolID {
				t.Errorf("api_call_logs.school_id = %v, want %d", log.SchoolID, schoolID)
			}
			if log.Feature != "diagnosis_quality" {
				t.Errorf("feature = %q", log.Feature)
			}
		})
	}
}
