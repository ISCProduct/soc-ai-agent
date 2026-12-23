package analysis

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"context"
	"math"
	"strings"
)

type AnalysisScores struct {
	JobScore      float64 `json:"job_score"`
	InterestScore float64 `json:"interest_score"`
	AptitudeScore float64 `json:"aptitude_score"`
	FutureScore   float64 `json:"future_score"`
	FinalScore    float64 `json:"final_score"`
}

type AnalysisProgress struct {
	Job      float64 `json:"job"`
	Interest float64 `json:"interest"`
	Aptitude float64 `json:"aptitude"`
	Future   float64 `json:"future"`
	Overall  float64 `json:"overall"`
}

type AxisScore struct {
	Axis  string  `json:"axis"`
	Score float64 `json:"score"`
}

type CategoryRecommendation struct {
	Category string  `json:"category"`
	Score    float64 `json:"score"`
}

type CompanyRecommendation struct {
	ID    uint    `json:"id"`
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

type AnalysisRecommendations struct {
	TopCategories []CategoryRecommendation `json:"top_categories"`
	TopCompanies  []CompanyRecommendation  `json:"top_companies"`
}

type JobSuitabilityRole struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

type AnalysisSummary struct {
	Scores                AnalysisScores          `json:"scores"`
	Progress              AnalysisProgress        `json:"progress"`
	AptitudeAxes          []AxisScore             `json:"aptitude_axes"`
	FutureSignals         []string                `json:"future_signals,omitempty"`
	Recommendations       AnalysisRecommendations `json:"recommendations"`
	JobSuitabilityComment string                  `json:"job_suitability_comment,omitempty"`
	SuggestedRoles        []JobSuitabilityRole    `json:"suggested_roles,omitempty"`
	ScoreComment          string                  `json:"score_comment,omitempty"`
}

type FutureAnalyzer interface {
	Score(messages []models.ChatMessage) (float64, []string)
}

type RuleBasedFutureAnalyzer struct {
	keywords  []string
	threshold int
}

func NewRuleBasedFutureAnalyzer() *RuleBasedFutureAnalyzer {
	return &RuleBasedFutureAnalyzer{
		keywords: []string{
			"成長", "挑戦", "将来", "キャリア", "スキル", "学び", "伸ば", "向上",
			"リーダー", "マネジメント", "起業", "海外", "グローバル", "研究", "開発",
		},
		threshold: 5,
	}
}

func (a *RuleBasedFutureAnalyzer) Score(messages []models.ChatMessage) (float64, []string) {
	if len(messages) == 0 {
		return 0, nil
	}

	found := make(map[string]bool)
	for _, msg := range messages {
		if msg.Role != "user" {
			continue
		}
		text := strings.ToLower(msg.Content)
		for _, keyword := range a.keywords {
			if strings.Contains(text, strings.ToLower(keyword)) {
				found[keyword] = true
			}
		}
	}

	if len(found) == 0 {
		return 0, nil
	}

	matched := make([]string, 0, len(found))
	for keyword := range found {
		matched = append(matched, keyword)
	}

	score := math.Min(1, float64(len(found))/float64(a.threshold))
	return score, matched
}

type AnalysisScoringService struct {
	userWeightScoreRepo     repository.UserWeightScoreRepository
	chatMessageRepo         repository.ChatMessageRepository
	progressRepo            repository.UserAnalysisProgressRepository
	conversationContextRepo repository.ConversationContextRepository
	userEmbeddingRepo       repository.UserEmbeddingRepository
	jobEmbeddingRepo        repository.JobCategoryEmbeddingRepository
	matchRepo               repository.UserCompanyMatchRepository
	futureAnalyzer          FutureAnalyzer
}

func NewAnalysisScoringService(
	userWeightScoreRepo repository.UserWeightScoreRepository,
	chatMessageRepo repository.ChatMessageRepository,
	progressRepo repository.UserAnalysisProgressRepository,
	conversationContextRepo repository.ConversationContextRepository,
	userEmbeddingRepo repository.UserEmbeddingRepository,
	jobEmbeddingRepo repository.JobCategoryEmbeddingRepository,
	matchRepo repository.UserCompanyMatchRepository,
	// 分析では AI を呼ばない（使われていない要約を作らない。SOCAIAGENT-1031）。DI を変えないため引数だけ残す。
	_ *openai.Client,
	futureAnalyzer FutureAnalyzer,
) *AnalysisScoringService {
	if futureAnalyzer == nil {
		futureAnalyzer = NewRuleBasedFutureAnalyzer()
	}
	return &AnalysisScoringService{
		userWeightScoreRepo:     userWeightScoreRepo,
		chatMessageRepo:         chatMessageRepo,
		progressRepo:            progressRepo,
		conversationContextRepo: conversationContextRepo,
		userEmbeddingRepo:       userEmbeddingRepo,
		jobEmbeddingRepo:        jobEmbeddingRepo,
		matchRepo:               matchRepo,
		futureAnalyzer:          futureAnalyzer,
	}
}

func (s *AnalysisScoringService) BuildAnalysisSummary(ctx context.Context, userID uint, sessionID string) (*AnalysisSummary, error) {
	jobScore, err := s.calculateJobScore(userID, sessionID)
	if err != nil {
		return nil, err
	}
	interestScore := s.calculateInterestScore(userID, sessionID)
	aptitudeScore, axes := s.calculateAptitudeScore(userID, sessionID)
	futureScore, signals := s.calculateFutureScore(userID, sessionID)

	finalScore := (jobScore * 0.4) + (interestScore * 0.25) + (aptitudeScore * 0.2) + (futureScore * 0.15)

	progress := s.calculateProgress(userID, sessionID)
	recommendations := s.buildRecommendations(userID, sessionID)

	scores, _ := s.userWeightScoreRepo.FindByUserAndSession(userID, sessionID)
	jobSuitabilityComment, suggestedRoles := buildJobSuitabilityComment(scores)

	allScores := AnalysisScores{
		JobScore:      jobScore,
		InterestScore: interestScore,
		AptitudeScore: aptitudeScore,
		FutureScore:   futureScore,
		FinalScore:    finalScore,
	}
	scoreComment := buildScoreComment(allScores)

	summary := &AnalysisSummary{
		Scores:                allScores,
		Progress:              progress,
		AptitudeAxes:          axes,
		FutureSignals:         signals,
		Recommendations:       recommendations,
		JobSuitabilityComment: jobSuitabilityComment,
		SuggestedRoles:        suggestedRoles,
		ScoreComment:          scoreComment,
	}

	return summary, nil
}
