package repository

import (
	"Backend/internal/models"
	"context"
)

// UserWeightScoreRepository はユーザースコアの永続化インターフェース。
type UserWeightScoreRepository interface {
	// SetScore は新規レコードをスコアの絶対値で作成する
	SetScore(userID uint, sessionID, category string, absoluteScore float64) error
	// AddScore は既存レコードのスコアに差分を加算する
	AddScore(userID uint, sessionID, category string, delta float64) error
	// SetScoreWithPromptVersion は SetScore に加えて、評価に使ったプロンプト版を記録する
	SetScoreWithPromptVersion(userID uint, sessionID, category string, absoluteScore float64, promptVersion string) error
	// AddScoreWithPromptVersion は AddScore に加えて、評価に使ったプロンプト版を記録する
	AddScoreWithPromptVersion(userID uint, sessionID, category string, delta float64, promptVersion string) error
	FindByUserAndSession(userID uint, sessionID string) ([]models.UserWeightScore, error)
	FindTopCategories(userID uint, sessionID string, limit int) ([]models.UserWeightScore, error)
	FindByUserSessionAndCategory(userID uint, sessionID, category string) (*models.UserWeightScore, error)
	CountByUserAndSession(userID uint, sessionID string) (int64, error)
}

// AnalysisPhaseRepository は分析フェーズ定義の永続化インターフェース。
type AnalysisPhaseRepository interface {
	FindAll() ([]models.AnalysisPhase, error)
	FindByID(id uint) (*models.AnalysisPhase, error)
	FindByName(name string) (*models.AnalysisPhase, error)
}

// UserAnalysisProgressRepository はユーザーの分析進捗の永続化インターフェース。
type UserAnalysisProgressRepository interface {
	FindByUserAndSession(userID uint, sessionID string) ([]models.UserAnalysisProgress, error)
	FindOrCreate(userID uint, sessionID string, phaseID uint) (*models.UserAnalysisProgress, error)
	Update(progress *models.UserAnalysisProgress) error
}

// UserCompanyMatchRepository はユーザーと企業のマッチング結果の永続化インターフェース。
type UserCompanyMatchRepository interface {
	CreateOrUpdate(match *models.UserCompanyMatch) error
	// CreateOrUpdateBatch は user/session のマッチ結果を一括 upsert する（既存のお気に入り等フラグは保持）。
	// 渡さなかった企業の希望の段は 0 に戻す（matches が空でも戻す）。
	CreateOrUpdateBatch(userID uint, sessionID string, matches []*models.UserCompanyMatch) (int, error)
	FindTopMatchesByUserAndSession(userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error)
	// FindTopMatchesByScore は希望の段を入れない志向の近さの順（推薦一覧以外で上位N社を読むとき。SOCAIAGENT-850）。
	FindTopMatchesByScore(ctx context.Context, userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error)
	// FindFavoritedByUser はユーザーがお気に入りにしたマッチを、更新が新しい順で返す。
	// 同じ企業の行が診断ごとに複数ある。呼び出し側で1社にまとめる。
	FindFavoritedByUser(ctx context.Context, userID uint) ([]*models.UserCompanyMatch, error)
	FindByID(id uint) (*models.UserCompanyMatch, error)
	MarkAsViewed(matchID uint) error
	ToggleFavorite(matchID uint) error
	// SetFavorite はお気に入りを指定値にする（読まずに書くので冪等。SOCAIAGENT-1074）。
	SetFavorite(ctx context.Context, matchID uint, favorited bool) error
	// UnfavoriteCompany はそのユーザーの、その企業のお気に入りを診断をまたいで外す。
	UnfavoriteCompany(ctx context.Context, userID uint, companyID uint) error
	MarkAsApplied(matchID uint) error
	GetMatchStatistics(userID uint, sessionID string) (map[string]any, error)
}
