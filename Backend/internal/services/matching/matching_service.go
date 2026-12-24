package matching

import (
	"Backend/domain/repository"
	"Backend/domain/valueobject"
	"Backend/internal/aimodel"
	"Backend/internal/config"
	"Backend/internal/jobpref"
	"Backend/internal/matchrank"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/assessment"
	"Backend/internal/services/prompts"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"
)

type MatchingService struct {
	userWeightScoreRepo repository.UserWeightScoreRepository
	companyRepo         repository.CompanyRepository
	matchRepo           repository.UserCompanyMatchRepository
	aiClient            *openai.Client
	// 適性検査の結果（#1678）。未注入なら合流しない。
	assessmentScores AssessmentScoreReader
	// キャリブレーション重み（#203）。未注入・未アクティブなら全軸 1.0。
	calibration CalibrationWeightReader
	// 本人が選んだ職種の希望（SOCAIAGENT-670）。未注入なら加点しない。
	jobPref JobPreferenceReader
	// 本人の希望（分野・勤務地。SOCAIAGENT-850）。未注入なら段で並べない。
	preference PreferenceReader
}

// AssessmentScoreReader は最新の標準適性検査のカテゴリ別スコアを返す。未受検なら nil。
type AssessmentScoreReader interface {
	LatestStandardScores(userID uint) (map[string]float64, error)
}

// CalibrationWeightReader は有効なカテゴリ重みを返す（#203）。
type CalibrationWeightReader interface {
	GetLatestCalibrationWeights() ([]models.ScoreCalibrationWeight, error)
}

// SetAssessmentScoreReader は適性検査スコアの合流を有効にする（#1678、オプション）。
func (s *MatchingService) SetAssessmentScoreReader(r AssessmentScoreReader) {
	s.assessmentScores = r
}

// SetCalibrationWeightReader は #203 のキャリブレーション重み適用を有効にする。
func (s *MatchingService) SetCalibrationWeightReader(r CalibrationWeightReader) {
	s.calibration = r
}

func NewMatchingService(
	userWeightScoreRepo repository.UserWeightScoreRepository,
	companyRepo repository.CompanyRepository,
	matchRepo repository.UserCompanyMatchRepository,
	aiClient *openai.Client,
) *MatchingService {
	return &MatchingService{
		userWeightScoreRepo: userWeightScoreRepo,
		companyRepo:         companyRepo,
		matchRepo:           matchRepo,
		aiClient:            aiClient,
	}
}

// CalculateMatching ユーザーと企業のマッチングを計算
func (s *MatchingService) CalculateMatching(ctx context.Context, userID uint, sessionID string) error {
	log.Printf("[CalculateMatching] Starting matching calculation for user %d, session %s\n", userID, sessionID)

	// 1. ユーザーのスコアを取得
	userScores, err := s.userWeightScoreRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return fmt.Errorf("failed to get user scores: %w", err)
	}

	if len(userScores) == 0 {
		log.Printf("[CalculateMatching] No user scores found for user %d, session %s\n", userID, sessionID)
		return nil
	}

	// スコアをマップに変換
	scoreMap := make(map[string]float64)
	for _, score := range userScores {
		scoreMap[score.WeightCategory] = score.Score
	}

	log.Printf("[CalculateMatching] User scores: %v\n", scoreMap)

	// 適性検査の合流（#1678）。合流前のスコアは分布の記録用に残す。
	chatOnly := scoreMap
	scoreMap = s.mergeAssessmentScores(userID, scoreMap)
	merged := len(scoreMap) != len(chatOnly) || !sameScores(scoreMap, chatOnly)
	var before, after []float64

	// 2. 公開済み企業のプロファイルを取得（ダミー企業を除外）。ページングで全件走査する（#1063）
	companies, err := s.loadAllPublishedCompanies()
	if err != nil {
		return err
	}

	log.Printf("[CalculateMatching] Found %d published companies (paginated)\n", len(companies))

	companyIDs := make([]uint, len(companies))
	for i := range companies {
		companyIDs[i] = companies[i].ID
	}
	profiles, err := s.companyRepo.GetWeightProfilesByCompanyIDs(companyIDs)
	if err != nil {
		return fmt.Errorf("failed to get weight profiles: %w", err)
	}
	log.Printf("[CalculateMatching] Loaded %d weight profiles\n", len(profiles))

	// 未検証（AI 推定のみ）の企業は根拠から外す（SOCAIAGENT-829）。軸のばらつきの集計にも入れない。
	// 除外後の候補が下限未満なら除外しない（安全弁。PlanExclusion）。
	plan := PlanExclusion(companies, profiles, excludeUnverifiedEnabled())
	logExclusionPlan(plan)
	unverified := plan.ExcludedIDs
	profileList := make([]*models.CompanyWeightProfile, 0, len(profiles))
	for id, p := range profiles {
		if p != nil && !unverified[id] {
			profileList = append(profileList, p)
		}
	}
	informative := InformativeAxes(profileList)

	// 希望（分野・勤務地）があれば段で並べる。職種の加点は段に吸収する（SOCAIAGENT-850）
	pref, tiered := s.SessionPreference(ctx, userID, sessionID)
	// 本人が選んだ職種の募集がある企業（取得に失敗しても推薦は続ける）。
	// 段で並べるときは、希望と一緒に読んだ職種 ID で引く。職種を読み直すと、その間に職種が変わったとき
	// 募集の判定と basis（保存する職種 ID）が別の職種になる（SOCAIAGENT-977）。
	var hiring map[uint]bool
	if tiered {
		hiring = s.companiesHiring(companyIDs, pref.JobCategoryID)
	} else {
		hiring = s.companiesHiringSelectedJob(sessionID, companyIDs)
	}

	axisWeights := s.loadCalibrationAxisWeights()
	if len(axisWeights) > 0 {
		log.Printf("[CalculateMatching] applying calibration axis weights (%d categories)\n", len(axisWeights))
	}

	// 3. 各企業とのマッチングを計算（プロファイルはメモリ上で参照）
	pending := make([]*models.UserCompanyMatch, 0, len(companies))
	skippedNoProfile := 0
	skippedUnverified := 0
	for i := range companies {
		company := &companies[i]
		profile, ok := profiles[company.ID]
		if !ok || profile == nil {
			// プロファイルが無い企業はマッチング対象から外す（#1380）。
			//
			// 以前は全軸50のデフォルトで埋めていたが、全軸50は「取りうる中で
			// 最も平坦なプロファイル」で、マッチ度が 100-|差| である以上、
			// スコアが50付近の平均的な学生に対して各軸100点になる。
			// 情報が無い企業ほど上位に来るという逆のインセンティブになり、
			// 学生にも「なぜ1位なのか」を説明できない。
			//
			// 根拠が無いなら勧めない。件数は CountPublishedWithoutWeightProfile
			// （GetDiagnostics の companies_without_profile）で集計できる。
			skippedNoProfile++
			continue
		}

		if unverified[company.ID] {
			// 根拠が AI 推定だけの企業は勧めない（プロファイル無しと同じ扱い。#1380 と同じ理由）。
			// 企業詳細での表示は変えない。課金状態は判定にも計算にも使わない。
			skippedUnverified++
			continue
		}

		match := s.calculateMatchScoreFor(scoreMap, profile, axisWeights, &informative)
		if hiring[company.ID] {
			match.JobMatched = true
			if jobBonusEnabled() && !tiered {
				match.MatchScore = applyJobBonus(match.MatchScore)
			}
		}
		if tiered {
			tier, checks := jobpref.Evaluate(pref, company.Industry, company.Location, hiring[company.ID])
			match.PreferenceTier = int(tier)
			match.PreferenceChecks = jobpref.EncodeChecks(checks)
			match.PreferenceBasis = jobpref.EncodeBasis(pref, checks)
		}
		if merged {
			before = append(before, s.calculateMatchScoreFor(chatOnly, profile, axisWeights, &informative).MatchScore)
			after = append(after, match.MatchScore)
		}
		match.UserID = userID
		match.SessionID = sessionID
		match.CompanyID = company.ID
		match.Company = *company

		// テンプレ理由はここでは作らない。
		//
		// 以前は全公開企業ぶん BuildMatchReason を回して match_reason に保存していた。
		// だが表示されるのは match_score 降順の上位10件だけで、読み出し側
		// (chat_controller の推薦一覧・メールレポート) はどちらも BuildMatchReason を
		// 呼び直す。保存済みが空ならその場で同じ文面が作られるため結果は変わらない。
		//
		// 実測: BuildMatchReason は 16.7KB/回。本番想定の4,000社では1回の診断で
		// 67MB を確保し、うち表示されるのは10件ぶんだけだった（CalculateMatching
		// 全体の確保メモリの96%）。あわせて TEXT 列を4,000行ぶん書いていた。
		//
		// AI 生成の理由は高価なので上位N件だけ保存する（applyAIReasonsToTopMatches）。
		pending = append(pending, match)
	}

	if merged {
		// 合流で分布がどう動いたかを残す。これが無いとマッチングの劣化に気づけない。
		log.Printf("[CalculateMatching] assessment merge user=%d companies=%d before(mean=%.1f p50=%.1f) after(mean=%.1f p50=%.1f)\n",
			userID, len(after), meanOf(before), medianOf(before), meanOf(after), medianOf(after))
	}

	logPreferenceTiers(userID, tiered, pending)

	if skippedNoProfile > 0 {
		log.Printf("[CalculateMatching] Skipped %d of %d published companies without weight profile\n",
			skippedNoProfile, len(companies))
	}

	if skippedUnverified > 0 {
		log.Printf("[CalculateMatching] Skipped %d of %d published companies with unverified (AI-estimated) profile\n",
			skippedUnverified, len(companies))
	}

	// 4. 表示されるのは match_score 降順の上位のみ（FindTopMatchesByUserAndSession）。
	//    AI 理由の生成もその範囲に限定する（#1061 / #588 のコスト・レイテンシ懸念）
	reasonScores := userScores
	if merged {
		reasonScores = scoresFromMap(userID, sessionID, scoreMap)
	}
	s.applyAIReasonsToTopMatches(ctx, pending, reasonScores)

	matchCount, err := s.matchRepo.CreateOrUpdateBatch(userID, sessionID, pending)
	if err != nil {
		return fmt.Errorf("failed to save matches: %w", err)
	}

	log.Printf("[CalculateMatching] Completed: %d matches created for user %d, session %s\n", matchCount, userID, sessionID)
	return nil
}

// companiesHiringSelectedJob は、本人が選んだ職種の募集がある企業。職種を選んでいない・読めないときは空。
func (s *MatchingService) companiesHiringSelectedJob(sessionID string, companyIDs []uint) map[uint]bool {
	if s.jobPref == nil {
		return nil
	}
	jobCategoryID, err := s.jobPref.SessionJobCategoryID(sessionID)
	if err != nil {
		log.Printf("[CalculateMatching] job preference unavailable: %v\n", err)
		return nil
	}
	return s.companiesHiring(companyIDs, jobCategoryID)
}

// companiesHiring は、その職種の募集がある企業。職種が 0（未選択）・読み手が未注入・取得失敗のときは空。
func (s *MatchingService) companiesHiring(companyIDs []uint, jobCategoryID uint) map[uint]bool {
	if s.jobPref == nil || jobCategoryID == 0 {
		return nil
	}
	hiring, err := s.jobPref.CompanyIDsHiringCategory(companyIDs, jobCategoryID)
	if err != nil {
		log.Printf("[CalculateMatching] job hiring lookup failed: %v\n", err)
		return nil
	}
	return hiring
}

// applyAIReasonsToTopMatches はマッチ度上位N件だけ AI 理由で上書きする（#1061）。
//
// 表示側は match_score 降順の上位しか読まない（GetTopMatches の既定10件、レポート経路は5件）。
// 全公開企業ぶん生成すると、本番想定 2,500〜4,000 社では大半が捨てられる LLM 呼び出しになり、
// #588 が既定オフにした理由（コストとレイテンシ）がそのまま戻る。
//
// AI 生成に失敗した場合 match_reason は空のままになる。読み出し側が
// BuildMatchReason でテンプレ理由を作るため、利用者から見える結果は変わらない。
// 既定オフのときは何もしない（その場合 match_reason は全件空になる）。
func (s *MatchingService) applyAIReasonsToTopMatches(
	ctx context.Context, pending []*models.UserCompanyMatch, userScores []models.UserWeightScore,
) {
	if !matchingReasonUseAI() || s.aiClient == nil {
		return
	}
	// 予算の上限ならテンプレートの理由のままにする。マッチング自体は費用がかからないので止めない。
	if err := usagectx.CheckAIBudget(ctx); err != nil {
		log.Printf("[CalculateMatching] AI reasons skipped: %v\n", err)
		return
	}

	top := topMatchesByScore(pending, config.MatchingReasonAITopN())
	log.Printf("[CalculateMatching] Generating AI reasons for top %d of %d matches\n", len(top), len(pending))

	for _, match := range top {
		// 打ち切り済みなら残りのLLM呼び出しは全て失敗するだけなので、ここで抜ける（#1167）。
		// 最も時間を使うのがこのループなので、キャンセルが実際に効くのもここ。
		if ctx.Err() != nil {
			log.Printf("[CalculateMatching] AI reason generation aborted: %v\n", ctx.Err())
			return
		}
		reason, err := s.GenerateMatchReason(ctx, match, userScores)
		if err != nil {
			log.Printf("[CalculateMatching] Warning: Failed to generate AI reason for company %d: %v\n", match.CompanyID, err)
			continue // BuildMatchReason で入れたテンプレ理由が残る
		}
		match.MatchReason = reason
	}
}

// topMatchesByScore は MatchScore 降順の上位 limit 件を返す。
// pending の並び順は保存順に影響するため変更せず、スライスだけ複製して並べ替える。
// 希望の段（SOCAIAGENT-850）が先で、同じ段の中は DB の FindTopMatchesByUserAndSession と同じ並び（matchrank）。
func topMatchesByScore(pending []*models.UserCompanyMatch, limit int) []*models.UserCompanyMatch {
	if limit <= 0 || len(pending) == 0 {
		return nil
	}
	sorted := make([]*models.UserCompanyMatch, len(pending))
	copy(sorted, pending)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.PreferenceTier != b.PreferenceTier {
			return a.PreferenceTier > b.PreferenceTier
		}
		return matchrank.Less(a.MatchScore, a.UserID, a.CompanyID, a.ID, b.MatchScore, b.UserID, b.CompanyID, b.ID)
	})
	if limit > len(sorted) {
		limit = len(sorted)
	}
	return sorted[:limit]
}

// matchingPublishedPageSize はマッチング対象企業の1ページあたり取得件数。
// 既存呼び出しの 10000 を踏襲する（#1063）。
const matchingPublishedPageSize = 10000

// loadAllPublishedCompanies は公開企業をページングで全件取得する。
// CountPublished で総件数を先に取り、必要なページ数だけ FindAllPublished する。
// 途中ページで失敗したら部分結果は捨ててエラーを返す。
func (s *MatchingService) loadAllPublishedCompanies() ([]models.Company, error) {
	total, err := s.companyRepo.CountPublished()
	if err != nil {
		return nil, fmt.Errorf("failed to count companies: %w", err)
	}
	var companies []models.Company
	if total > 0 {
		companies = make([]models.Company, 0, int(total))
	}
	for offset := 0; offset < int(total); offset += matchingPublishedPageSize {
		page, err := s.companyRepo.FindAllPublished(matchingPublishedPageSize, offset)
		if err != nil {
			return nil, fmt.Errorf("failed to get companies (offset=%d): %w", offset, err)
		}
		companies = append(companies, page...)
		if len(page) < matchingPublishedPageSize {
			break
		}
	}
	return companies, nil
}

// calculateMatchScore ユーザースコアと企業プロファイルからマッチングスコアを計算。
// axisWeights は #203 のカテゴリ重み（無い軸は 1.0）。総合は加重平均。
func (s *MatchingService) calculateMatchScore(
	userScores map[string]float64,
	companyProfile *models.CompanyWeightProfile,
	axisWeights map[string]float64,
) *models.UserCompanyMatch {
	return s.calculateMatchScoreFor(userScores, companyProfile, axisWeights, nil)
}

// calculateMatchScoreFor は calculateMatchScore に、ばらつきのある軸（InformativeAxes）を渡せる版。
// nil のときは全軸を「ずれる軸」の対象にする。
func (s *MatchingService) calculateMatchScoreFor(
	userScores map[string]float64,
	companyProfile *models.CompanyWeightProfile,
	axisWeights map[string]float64,
	informative *AxisFlags,
) *models.UserCompanyMatch {
	match := &models.UserCompanyMatch{}
	evaluatedCount := 0
	weightedTotal := 0.0
	weightSum := 0.0

	// 各カテゴリのマッチ度を計算（0-100のスケールで）
	// マッチ度 = 100 - |ユーザースコア - 企業重視度|
	match.TechnicalMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "技術志向", float64(companyProfile.TechnicalOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.TeamworkMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "チームワーク志向", float64(companyProfile.TeamworkOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.LeadershipMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "リーダーシップ志向", float64(companyProfile.LeadershipOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.CreativityMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "創造性志向", float64(companyProfile.CreativityOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.StabilityMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "安定志向", float64(companyProfile.StabilityOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.GrowthMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "成長志向", float64(companyProfile.GrowthOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.WorkLifeMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "ワークライフバランス", float64(companyProfile.WorkLifeBalance), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.ChallengeMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "チャレンジ志向", float64(companyProfile.ChallengeSeeking), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.DetailMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "細部志向", float64(companyProfile.DetailOrientation), axisWeights, evaluatedCount, weightedTotal, weightSum)
	match.CommunicationMatch, evaluatedCount, weightedTotal, weightSum = scoredMatch(userScores, "コミュニケーション力", float64(companyProfile.CommunicationSkill), axisWeights, evaluatedCount, weightedTotal, weightSum)

	// 総合マッチ度は「計測できた軸だけ」の加重平均（#1124 + #203）。
	match.MatchedAxisCount = evaluatedCount
	if weightSum > 0 {
		match.MatchScore = weightedTotal / weightSum
	} else {
		match.MatchScore = 0
	}

	// 大きくずれる軸がある企業は、その数だけ下げる（SOCAIAGENT-670。fit.go）。
	// 企業間でばらつきのある軸だけを数える（全社で同じ値の軸は、企業を区別する根拠にならない）。
	mismatch := MismatchAxes(axisMatchesOf(match), informative)
	match.FitMismatchAxes = strings.Join(mismatch, ",")
	if fitPenaltyEnabled() {
		match.MatchScore = math.Max(0, match.MatchScore-FitPenalty(len(mismatch)))
	}

	return match
}

// loadCalibrationAxisWeights は有効な #203 重みを読む。無ければ空（= 全軸1.0）。
func (s *MatchingService) loadCalibrationAxisWeights() map[string]float64 {
	out := map[string]float64{}
	if s.calibration == nil {
		return out
	}
	weights, err := s.calibration.GetLatestCalibrationWeights()
	if err != nil || len(weights) == 0 {
		if err != nil {
			log.Printf("[CalculateMatching] calibration weights unavailable: %v\n", err)
		}
		return out
	}
	for _, w := range weights {
		if !w.IsActive || w.Category == "" {
			continue
		}
		out[w.Category] = clampCalibrationWeight(w.Weight)
	}
	return out
}

func clampCalibrationWeight(w float64) float64 {
	// 暴走を防ぐ。1.0 が中立。極端な倍率はマッチングを一軸に潰す。
	if w < 0.1 {
		return 0.1
	}
	if w > 3.0 {
		return 3.0
	}
	return w
}

// scoredMatch はカテゴリ1つ分のマッチ度を返す。
//
// 未計測カテゴリは平均に含めない（#1124）。以前は中立値(50)で埋めたうえで
// 評価対象に数えていたため、企業の重視度が 45〜70 に寄っている実データでは
// 差が小さくなり、スコアを1つも持たないユーザーでも全企業と97%前後で
// 一致してしまっていた。計測できていない軸は「一致」ではなく「不明」。
func scoredMatch(
	userScores map[string]float64,
	category string,
	companyWeight float64,
	axisWeights map[string]float64,
	evaluatedCount int,
	weightedTotal, weightSum float64,
) (float64, int, float64, float64) {
	userScore, ok := userScores[category]
	if !ok {
		return 0, evaluatedCount, weightedTotal, weightSum
	}
	matchScore := CalculateCategoryMatch(userScore, companyWeight)
	w := 1.0
	if axisWeights != nil {
		if aw, ok := axisWeights[category]; ok {
			w = aw
		}
	}
	return matchScore, evaluatedCount + 1, weightedTotal + matchScore*w, weightSum + w
}

// CalculateCategoryMatch カテゴリごとのマッチ度を計算する（0-100）。
//
// ユーザースコアと企業重視度の差をそのまま減点する。
//
//	差   0 -> 100
//	差  10 -> 90
//	差  20 -> 80
//	差  30 -> 70
//	差  50 -> 50
//	差 100 -> 0
//
// 以前はロジスティック関数（k=12）でスケーリングしていたが、実際に現れる差の範囲
// （企業の重視度 35〜92、ユーザースコア 0〜80）がすべて曲線の平坦部に入り、
// 差20で97.3、差30で91.7と、ほとんど差が出なかった。
// 本番相当DBでは全90社が91〜99%（平均97%）に固まり、
// 「どの企業とも高相性」としか読めない状態だった（#1124）。
//
// 線形にしたのは、スコアの意味が読み手に伝わるようにするため。
// 「差がそのまま減点」なら結果から逆算でき、係数の調整も要らない。
func CalculateCategoryMatch(userScore, companyWeight float64) float64 {
	diff := math.Abs(userScore - companyWeight) // 0..100
	return math.Max(0.0, math.Min(100.0, 100.0-diff))
}

// GetTopMatchesByScore は希望の段を入れない志向の近さの順の上位（メールのレポート用。SOCAIAGENT-850）。
func (s *MatchingService) GetTopMatchesByScore(ctx context.Context, userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error) {
	return s.matchRepo.FindTopMatchesByScore(ctx, userID, sessionID, limit)
}

// GetTopMatches は推薦一覧の並び（希望の段 → 志向の近さ）の上位
func (s *MatchingService) GetTopMatches(ctx context.Context, userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error) {
	return s.matchRepo.FindTopMatchesByUserAndSession(userID, sessionID, limit)
}

// ToggleFavorite お気に入りをトグル（favorited 未指定の旧クライアント向けの互換経路）
// userID を検証し、マッチングレコードの所有者のみが操作できることを保証する
func (s *MatchingService) ToggleFavorite(matchID uint, userID uint) error {
	if err := s.checkMatchOwner(matchID, userID); err != nil {
		return err
	}
	return s.matchRepo.ToggleFavorite(matchID)
}

// SetFavorite お気に入りを指定値にする（冪等。SOCAIAGENT-1074）。所有者確認は ToggleFavorite と共通。
func (s *MatchingService) SetFavorite(ctx context.Context, matchID uint, userID uint, favorited bool) error {
	if err := s.checkMatchOwner(matchID, userID); err != nil {
		return err
	}
	return s.matchRepo.SetFavorite(ctx, matchID, favorited)
}

// checkMatchOwner は match が無ければ shared.ErrNotFound、他人のものなら shared.ErrForbidden を返す。
func (s *MatchingService) checkMatchOwner(matchID uint, userID uint) error {
	match, err := s.matchRepo.FindByID(matchID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return shared.ErrNotFound
		}
		return err
	}
	if match.UserID != userID {
		return shared.ErrForbidden
	}
	return nil
}

// ListFavoriteCompanies は過去の診断を含め、お気に入り企業を1社1行で返す。
// offset 社目から limit 件。total はページを切る前の社数。
// companyIDs は表示できる全社の企業IDで、ページの外のハートを付けるために使う。
// 取得そのものは全件のまま。件数の上限はページを切るときに掛ける。
func (s *MatchingService) ListFavoriteCompanies(ctx context.Context, userID uint, offset, limit int) ([]*models.UserCompanyMatch, int, []uint, error) {
	rows, err := s.matchRepo.FindFavoritedByUser(ctx, userID)
	if err != nil {
		return nil, 0, nil, err
	}
	page, total, companyIDs := PageFavorites(rows, offset, limit)
	return page, total, companyIDs, nil
}

// UnfavoriteCompany はそのユーザーの、その企業のお気に入りを診断をまたいで外す。
// 対象が無いときも成功にする。解除は何度呼んでも同じ結果になる。
func (s *MatchingService) UnfavoriteCompany(ctx context.Context, userID uint, companyID uint) error {
	if companyID == 0 {
		return nil
	}
	return s.matchRepo.UnfavoriteCompany(ctx, userID, companyID)
}

type MatchingDiagnostics struct {
	UserScoreCount     int64 `json:"user_score_count"`
	ActiveCompanyCount int64 `json:"active_company_count"`
	WeightProfileCount int64 `json:"weight_profile_count"`
	// CompaniesWithoutProfile は公開中なのに会社単位プロファイルを持たない企業数（#1380）。
	// これらはマッチング対象から外れるため、推薦が出ない原因を運用者が数えられるようにする。
	CompaniesWithoutProfile int64 `json:"companies_without_profile"`
}

func (s *MatchingService) GetDiagnostics(userID uint, sessionID string) (*MatchingDiagnostics, error) {
	userScoreCount, err := s.userWeightScoreRepo.CountByUserAndSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	activeCompanyCount, err := s.companyRepo.CountPublished()
	if err != nil {
		return nil, err
	}
	weightProfileCount, err := s.companyRepo.CountWeightProfiles()
	if err != nil {
		return nil, err
	}
	companiesWithoutProfile, err := s.companyRepo.CountPublishedWithoutWeightProfile()
	if err != nil {
		return nil, err
	}
	return &MatchingDiagnostics{
		UserScoreCount:          userScoreCount,
		ActiveCompanyCount:      activeCompanyCount,
		WeightProfileCount:      weightProfileCount,
		CompaniesWithoutProfile: companiesWithoutProfile,
	}, nil
}

// GenerateMatchReason はマッチング理由を返す。
// 既定は DB/テンプレのみ（#588）。AI 生成は MATCHING_REASON_USE_AI=true のときだけ。
func (s *MatchingService) GenerateMatchReason(ctx context.Context, match *models.UserCompanyMatch, userScores []models.UserWeightScore) (string, error) {
	if match == nil {
		return "", fmt.Errorf("match is nil")
	}
	if match.Company.ID == 0 {
		return "", fmt.Errorf("company is nil")
	}
	if !matchingReasonUseAI() || s.aiClient == nil {
		return BuildMatchReason(match, userScores), nil
	}

	// A/B は対象の利用者で割り当てる（#1976）。マッチングはチャット後・面接後のワーカーや
	// バッチから context の実行主体なしで走るので、実行主体に頼ると同じ利用者でも経路によって
	// 割当が変わり、実験の群が混ざる。
	ctx, promptVersion := prompts.WithPromptVersionFor(ctx, prompts.StageMatchingReason, prompts.UserSubject(match.UserID))
	ctx = usagectx.WithFeature(ctx, usagectx.FeatureMatchingReason)
	userPrompt := buildMatchingReasonUserPromptWithVersion(match, userScores, promptVersion)
	reason, err := s.aiClient.ResponsesWithTemperature(
		ctx,
		prompts.Body(prompts.StageMatchingReason, promptVersion, prompts.BodyMatchingReasonSystem, prompts.MatchingReasonSystemPrompt),
		userPrompt,
		MatchingReasonTemperature,
		aimodel.For(aimodel.StageMatchingReason),
	)
	if err != nil {
		log.Printf("[GenerateMatchReason] AI failed, fallback to template: %v", err)
		return BuildMatchReason(match, userScores), nil
	}

	reason = strings.TrimSpace(reason)
	if reason == "" {
		return BuildMatchReason(match, userScores), nil
	}
	if why := invalidMatchReason(reason, userPrompt); why != "" {
		// 本文は出さない
		log.Printf("[GenerateMatchReason] AI reason rejected (%s), fallback to template", why)
		return BuildMatchReason(match, userScores), nil
	}
	match.MatchReasonPromptVersion = promptVersion
	return reason, nil
}

// matchReasonMaxRunes は AI の理由文として使う上限。プロンプトの指定（120〜220字程度）に余裕を持たせた値（SOCAIAGENT-702）。
const matchReasonMaxRunes = 300

var reasonNumberPattern = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)

// invalidMatchReason は AI の理由文を使えない理由を返す（使えるなら空）。
// 長すぎる文と、入力（ユーザープロンプト）に無い数字を書いた文を弾く。年収・従業員数のように
// 渡していない事実を数字付きで書く誤りを、学生に見せないため（SOCAIAGENT-702）。
// ponytail: 事実の照合は数字だけ。数字を含まない創作（存在しない制度名など）は通る。必要になったら固有名詞の照合を足す。
func invalidMatchReason(reason, userPrompt string) string {
	if utf8.RuneCountInString(reason) > matchReasonMaxRunes {
		return "too_long"
	}
	// 入力も同じパターンで数字に分け、数字として完全に一致したものだけ通す。
	// 部分一致だと、入力の 82.5 を根拠に「従業員82名」「年収8万円」が通るため（PR #2517 のレビュー）。
	// 桁区切りのカンマはパターンに含めないので、両側とも「1」「200」に分かれ、同じ書き方どうしで一致する。
	inputNumbers := reasonNumberPattern.FindAllString(width.Narrow.String(userPrompt), -1)
	for _, n := range reasonNumberPattern.FindAllString(width.Narrow.String(reason), -1) {
		if !slices.Contains(inputNumbers, n) {
			return "number_not_in_input"
		}
	}
	return ""
}

// ReasonUsesAI はマッチング理由を AI で生成する設定かを返す。費用の見積もりに使う。
func ReasonUsesAI() bool {
	return matchingReasonUseAI()
}

// MatchingReasonTemperature は AI 理由の生成の温度（GenerateMatchReason と同じ）。
const MatchingReasonTemperature = 0.4

// MatchingReasonPrompts は GenerateMatchReason が LLM へ渡すシステム・ユーザープロンプトを返す。
// aibench（#1782）が本番と同じプロンプトで測るために公開する。
func MatchingReasonPrompts(match *models.UserCompanyMatch, userScores []models.UserWeightScore) (system, user string) {
	return prompts.MatchingReasonSystemPrompt, buildMatchingReasonUserPrompt(match, userScores)
}

func matchingReasonUseAI() bool {
	return config.MatchingReasonUseAI()
}

func buildMatchingReasonUserPrompt(match *models.UserCompanyMatch, userScores []models.UserWeightScore) string {
	return buildMatchingReasonUserPromptWithVersion(
		match, userScores, prompts.ResolvePromptVersion(prompts.StageMatchingReason),
	)
}

func buildMatchingReasonUserPromptWithVersion(match *models.UserCompanyMatch, userScores []models.UserWeightScore, version string) string {
	company := models.PublicView(match.Company) // 法人番号が未解決なら AI 補完の項目を渡さない（SOCAIAGENT-827）
	companyInfo := fmt.Sprintf(
		"- 企業名: %s\n- 業界: %s\n- 主事業: %s\n- 文化: %s\n- 働き方: %s\n- 開発スタイル: %s\n- 技術スタック: %s",
		company.Name,
		fallbackValue(company.Industry, "未設定"),
		fallbackValue(company.MainBusiness, "未設定"),
		fallbackValue(company.Culture, "未設定"),
		fallbackValue(company.WorkStyle, "未設定"),
		fallbackValue(company.DevelopmentStyle, "未設定"),
		fallbackValue(company.TechStack, "未設定"),
	)
	return fmt.Sprintf(
		prompts.MatchingReasonUserPromptTemplate,
		prompts.FormatMatchingReasonPromptVersion(version),
		shared.WrapUntrustedText(companyInfo, "企業情報"),
		formatTopUserScores(userScores),
		formatTopMatchAxes(match),
		match.MatchScore,
	)
}

func formatTopUserScores(scores []models.UserWeightScore) string {
	if len(scores) == 0 {
		return "データなし"
	}

	sorted := append([]models.UserWeightScore(nil), scores...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Score > sorted[j].Score
	})

	parts := make([]string, 0, 3)
	for i := 0; i < len(sorted) && i < 3; i++ {
		if sorted[i].Score <= 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s:%.0f", sorted[i].WeightCategory, sorted[i].Score))
	}
	if len(parts) == 0 {
		return "有効なスコアなし"
	}
	return strings.Join(parts, ", ")
}

func formatTopMatchAxes(match *models.UserCompanyMatch) string {
	axes := []struct {
		name  string
		score float64
	}{
		{name: "技術志向", score: match.TechnicalMatch},
		{name: "チームワーク志向", score: match.TeamworkMatch},
		{name: "リーダーシップ志向", score: match.LeadershipMatch},
		{name: "創造性志向", score: match.CreativityMatch},
		{name: "安定志向", score: match.StabilityMatch},
		{name: "成長志向", score: match.GrowthMatch},
		{name: "ワークライフバランス", score: match.WorkLifeMatch},
		{name: "チャレンジ志向", score: match.ChallengeMatch},
		{name: "細部志向", score: match.DetailMatch},
		{name: "コミュニケーション力", score: match.CommunicationMatch},
	}
	sort.Slice(axes, func(i, j int) bool {
		return axes[i].score > axes[j].score
	})

	parts := make([]string, 0, 3)
	for i := 0; i < len(axes) && i < 3; i++ {
		parts = append(parts, fmt.Sprintf("%s:%.1f", axes[i].name, axes[i].score))
	}
	return strings.Join(parts, ", ")
}

func fallbackValue(value, fallback string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

// Exported wrappers for testing from external packages.

func FormatTopUserScores(scores []models.UserWeightScore) string { return formatTopUserScores(scores) }

// NewMatchingServiceForTest returns a MatchingService with no AI client, suitable for unit tests.
func NewMatchingServiceForTest() *MatchingService {
	return &MatchingService{}
}

// mergeAssessmentScores はチャット由来のスコアへ最新の標準適性検査を合流させる（#1678）。
// 読み出しに失敗したときはチャットだけで計算する（検査の不調でマッチングを止めない）。
func (s *MatchingService) mergeAssessmentScores(userID uint, chat map[string]float64) map[string]float64 {
	if s.assessmentScores == nil || !config.AssessmentScoreMergeEnabled() {
		return chat
	}
	assess, err := s.assessmentScores.LatestStandardScores(userID)
	if err != nil {
		log.Printf("[CalculateMatching] assessment scores unavailable user=%d: %v\n", userID, err)
		return chat
	}
	if len(assess) == 0 {
		return chat
	}
	return assessment.MergeScores(chat, assess, assessment.ChatWeight)
}

// ReasonScores は理由文に出す学生の適性を、マッチ度の計算と同じ合流後の値にする（#1678）。
// チャットだけの値を出すと「マッチ度60」の根拠に「技術志向40」が並び、数値が食い違う。
func (s *MatchingService) ReasonScores(userID uint, scores []models.UserWeightScore) []models.UserWeightScore {
	chat := make(map[string]float64, len(scores))
	for _, sc := range scores {
		chat[sc.WeightCategory] = sc.Score
	}
	merged := s.mergeAssessmentScores(userID, chat)
	if len(merged) == len(chat) && sameScores(merged, chat) {
		return scores
	}
	sessionID := ""
	if len(scores) > 0 {
		sessionID = scores[0].SessionID
	}
	return scoresFromMap(userID, sessionID, merged)
}

func scoresFromMap(userID uint, sessionID string, m map[string]float64) []models.UserWeightScore {
	out := make([]models.UserWeightScore, 0, len(m))
	for _, c := range valueobject.AllWeightCategories() {
		if v, ok := m[string(c)]; ok {
			out = append(out, models.UserWeightScore{UserID: userID, SessionID: sessionID, WeightCategory: string(c), Score: math.Round(v*100) / 100})
		}
	}
	return out
}

func sameScores(a, b map[string]float64) bool {
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func meanOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func medianOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	return c[len(c)/2]
}
