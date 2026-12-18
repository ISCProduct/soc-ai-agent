package diagnosis

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// orderStubMatchRepo は、希望の段の並び（推薦一覧）と段なしの並びで別の企業を返す。
type orderStubMatchRepo struct {
	repository.UserCompanyMatchRepository
}

func (orderStubMatchRepo) FindTopMatchesByScore(context.Context, uint, string, int) ([]*models.UserCompanyMatch, error) {
	return []*models.UserCompanyMatch{{CompanyID: 111, MatchScore: 80, MatchedAxisCount: 6}}, nil
}

func (orderStubMatchRepo) FindTopMatchesByUserAndSession(uint, string, int) ([]*models.UserCompanyMatch, error) {
	return []*models.UserCompanyMatch{{CompanyID: 222, MatchScore: 60, MatchedAxisCount: 6}}, nil
}

type qualityScoreRepo struct {
	repository.UserWeightScoreRepository
}

func (qualityScoreRepo) FindByUserAndSession(uint, string) ([]models.UserWeightScore, error) {
	return []models.UserWeightScore{{WeightCategory: "技術志向", Score: 60}}, nil
}

type qualityChatRepo struct {
	repository.ChatMessageRepository
}

func (qualityChatRepo) FindRecentBySessionIDForUser(string, uint, int) ([]models.ChatMessage, error) {
	return []models.ChatMessage{{Role: "user", Content: "チーム開発で調整役をしました"}}, nil
}

// 品質チェックは、希望の段を入れない志向の近さの順（FindTopMatchesByScore）で上位を読む（SOCAIAGENT-850）。
func TestRunDiagnosisQuality_UsesMatchesByScore(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"confidence\":70,\"flags\":[],\"summary\":\"ok\"}"}}]}`))
	}))
	defer srv.Close()

	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `diagnosis_quality_reports`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	svc := NewQualityService(repositories.NewDiagnosisQualityRepository(db), qualityScoreRepo{}, qualityChatRepo{}, orderStubMatchRepo{}, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
	if err := svc.RunDiagnosisQuality(context.Background(), 1, "s1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("LLM 呼び出し = %d", len(bodies))
	}
	if !strings.Contains(bodies[0], "company_id=111") || strings.Contains(bodies[0], "company_id=222") {
		t.Fatalf("段なしの並びで読むはず: %s", bodies[0])
	}
}
