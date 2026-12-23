package admin

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/entitlement"
	"Backend/internal/middleware"
	"Backend/internal/models"
	ifaces "Backend/internal/services/interfaces"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// AdminDashboardController provides admin endpoints for the user score dashboard.
type AdminDashboardController struct {
	userRepo    repository.UserRepository
	sessionRepo ifaces.DashboardSessionRepo
	reportRepo  ifaces.DashboardReportRepo
	schools     *school.SchoolService
	orgs        *organization.OrganizationService
	funnel      FunnelSource
}

func NewAdminDashboardController(
	userRepo repository.UserRepository,
	sessionRepo ifaces.DashboardSessionRepo,
	reportRepo ifaces.DashboardReportRepo,
) *AdminDashboardController {
	return &AdminDashboardController{
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		reportRepo:  reportRepo,
	}
}

// SetSchoolService は担当校スコープの検証に使うサービスを設定する(#984)
func (c *AdminDashboardController) SetSchoolService(schools *school.SchoolService) {
	c.schools = schools
}

// SetOrganizationService はプラン判定(組織ごとのplan/contract_end_date)に使うサービスを設定する(#985)
func (c *AdminDashboardController) SetOrganizationService(orgs *organization.OrganizationService) {
	c.orgs = orgs
}

// currentAdminPlan は呼び出し元adminが所属する組織の契約プランを返す(#985)。
// グローバル環境変数DEFAULT_PLAN基準だと、契約が切れた/標準プランの組織でも
// pro相当の機能(CSVエクスポート等)が使え続けてしまっていた。
// 組織未所属(ErrOrganizationNotFound、プラットフォーム管理者)はCurrentPlan()(DEFAULT_PLAN)に
// フォールバックするが、それ以外のエラー経路(DB障害等)はfail-closed(PlanFree)にする。
// CurrentPlan()はDEFAULT_PLAN未設定時にPlanProを返すため、エラー経路でも
// CurrentPlan()にフォールバックすると、組織解決の一時的な失敗でPro機能が
// 素通りしてしまう(#985の意図を回避する経路になる)。
func (c *AdminDashboardController) currentAdminPlan(ctx echo.Context) entitlement.PlanID {
	if c.orgs == nil {
		return entitlement.CurrentPlan()
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return entitlement.PlanFree
	}
	orgID, err := c.orgs.ResolveOrganizationID(adminUserID)
	if errors.Is(err, organization.ErrOrganizationNotFound) {
		// 担当組織が無いプラットフォーム管理者は、既存動作どおりグローバル既定プランで判定する。
		return entitlement.CurrentPlan()
	}
	if err != nil {
		return entitlement.PlanFree
	}
	org, err := c.orgs.Get(orgID)
	if err != nil || org == nil {
		return entitlement.PlanFree
	}
	// 担当校があれば、担当校のうち最も高い有効なプランで判定する（SOCAIAGENT-989）。
	// 担当校の有効プラン = 学校の有効な契約 → 学園 → free。担当校が0件（システム管理者）は学園の契約。
	// 担当校を取れないときは fail-closed（free）。
	if c.schools == nil {
		return organization.EffectivePlan(nil, org)
	}
	schools, err := c.schools.ListAdminSchools(adminUserID)
	if err != nil {
		return entitlement.PlanFree
	}
	if len(schools) == 0 {
		return organization.EffectivePlan(nil, org)
	}
	best := entitlement.PlanFree
	for i := range schools {
		if schools[i].OrganizationID != org.ID {
			// 担当校は学園をまたげない（#1675）が、またいでいたら学園の契約では判定せず free 扱いにする
			continue
		}
		best = entitlement.HigherPlan(best, organization.EffectivePlan(&schools[i], org))
	}
	return best
}

type UserScoreSummary struct {
	UserID        uint       `json:"user_id"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Role          string     `json:"role"`
	RegisteredAt  time.Time  `json:"registered_at"`
	SessionCount  int64      `json:"session_count"`
	LastSessionAt *time.Time `json:"last_session_at,omitempty"`
	AvgScore      *float64   `json:"avg_score,omitempty"`
}

type SessionScoreEntry struct {
	SessionID uint               `json:"session_id"`
	EndedAt   *time.Time         `json:"ended_at,omitempty"`
	AvgScore  *float64           `json:"avg_score,omitempty"`
	Scores    map[string]float64 `json:"scores,omitempty"`
}

// avgScoresJSON parses ScoresJSON like {"logic":5,"specificity":4,...} and returns the mean.
func avgScoresJSON(scoresJSON string) (map[string]float64, *float64) {
	if scoresJSON == "" {
		return nil, nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(scoresJSON), &raw); err != nil {
		return nil, nil
	}
	scores := make(map[string]float64, len(raw))
	var sum float64
	var count int
	for k, v := range raw {
		switch val := v.(type) {
		case float64:
			scores[k] = val
			sum += val
			count++
		}
	}
	if count == 0 {
		return scores, nil
	}
	avg := sum / float64(count)
	return scores, &avg
}

// avgScoreBatchSize は IN 句に載せる ID 数の上限(MySQL のプレースホルダ上限 65535 を超えないため)。
const avgScoreBatchSize = 1000

// userAvgScores はユーザーごとの終了済みセッションの平均スコアを返す(スコアのあるユーザーのみ)。
// ID を avgScoreBatchSize 件ずつ分けて取得する。失敗した範囲はスコア無しとして飛ばし、成功した範囲の平均は返す。
// セッションID取得の失敗は該当なしとして扱い(従来動作)、レポート取得の失敗のみ最初のエラーを返す。
func (c *AdminDashboardController) userAvgScores(ctx context.Context, userIDs []uint) (map[uint]float64, error) {
	sessionToUser := map[uint]uint{}
	var allSessionIDs []uint
	for chunk := range slices.Chunk(userIDs, avgScoreBatchSize) {
		idsByUser, err := c.sessionRepo.ListFinishedSessionIDsByUsers(ctx, chunk)
		if err != nil {
			// この範囲のユーザーはスコア無しになる。気づけるようログに残す。
			log.Printf("[AdminDashboard] finished session ids batch fetch failed (users=%d): %v", len(chunk), err)
			continue
		}
		for _, uid := range chunk {
			for _, id := range idsByUser[uid] {
				allSessionIDs = append(allSessionIDs, id)
				sessionToUser[id] = uid
			}
		}
	}
	sum := map[uint]float64{}
	cnt := map[uint]int{}
	var firstErr error
	for chunk := range slices.Chunk(allSessionIDs, avgScoreBatchSize) {
		reports, err := c.reportRepo.FindBySessionIDs(chunk)
		if err != nil {
			log.Printf("[AdminDashboard] reports batch fetch failed (sessions=%d): %v", len(chunk), err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, rep := range reports {
			if _, avg := avgScoresJSON(rep.ScoresJSON); avg != nil {
				uid := sessionToUser[rep.SessionID]
				sum[uid] += *avg
				cnt[uid]++
			}
		}
	}
	result := make(map[uint]float64, len(cnt))
	for uid, n := range cnt {
		result[uid] = sum[uid] / float64(n)
	}
	return result, firstErr
}

// ListUsers handles GET /api/admin/dashboard/users
func (c *AdminDashboardController) ListUsers(ctx echo.Context) error {
	limit := httpapi.LimitQuery(ctx, "limit", 25)
	page, err := httpapi.PageQuery(ctx, "page", 1)
	if err != nil {
		return err
	}
	offset := (page - 1) * limit
	query := ctx.QueryParam("query")
	// 並び替えは絞り込み後の全員を対象に SQL で行う（SOCAIAGENT-955）。1ページ分だけ並べ替えると、
	// 平均スコア順にしても2ページ目以降に高い人が残る。未指定は登録日の新しい順。
	sort := repository.DashboardUserSort(ctx.QueryParam("sort"))
	if sort == "" {
		sort = repository.DashboardUserSortRegisteredDesc
	}
	if !sort.Valid() {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError,
			"sort は registered_desc / avg_score_desc / avg_score_asc / session_count_desc のいずれかを指定してください")
	}
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}

	users, total, err := c.userRepo.ListDashboardUsers(ctx.Request().Context(), sort, limit, offset, query, schoolID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	userIDs := make([]uint, len(users))
	for i, u := range users {
		userIDs[i] = u.ID
	}

	statMap, err := c.sessionRepo.GetUserStatsBatch(userIDs)
	if err != nil {
		return httpapi.InternalError(err)
	}

	userAvg, err := c.userAvgScores(ctx.Request().Context(), userIDs)
	if err != nil {
		return httpapi.InternalError(err)
	}

	summaries := make([]UserScoreSummary, 0, len(users))
	for _, u := range users {
		stat := statMap[u.ID]
		var avgScore *float64
		if v, ok := userAvg[u.ID]; ok {
			avgScore = &v
		}
		summaries = append(summaries, UserScoreSummary{
			UserID:        u.ID,
			Name:          u.Name,
			Email:         u.Email,
			Role:          u.TargetLevel,
			RegisteredAt:  u.CreatedAt,
			SessionCount:  stat.SessionCount,
			LastSessionAt: stat.LastSessionAt,
			AvgScore:      avgScore,
		})
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"users": summaries,
		"total": total,
	})
}

// UserSessions handles GET /api/admin/dashboard/users/:id/sessions
func (c *AdminDashboardController) UserSessions(ctx echo.Context) error {
	var userID uint
	if _, err := fmt.Sscanf(ctx.Param("id"), "%d", &userID); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid user id")
	}

	target, err := c.userRepo.GetUserByID(userID)
	if err != nil {
		// 見つからないときは (nil, nil) が返るので、err は DB 障害。404 にせず 500 にする（SOCAIAGENT-967）
		return httpapi.InternalError(err)
	}
	if target == nil {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	if err := httpapi.EnsureAdminSchoolAccessForUser(ctx, c.schools, target.OrganizationID, target.SchoolID); err != nil {
		return err
	}

	sessionIDs, err := c.sessionRepo.ListFinishedSessionIDsByUser(userID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	reports, err := c.reportRepo.FindBySessionIDs(sessionIDs)
	if err != nil {
		return httpapi.InternalError(err)
	}
	reportBySession := map[uint]*models.InterviewReport{}
	for i := range reports {
		reportBySession[reports[i].SessionID] = &reports[i]
	}

	sessions, err := c.sessionRepo.ListFinishedByUser(userID, 0)
	if err != nil {
		return httpapi.InternalError(err)
	}

	entries := make([]SessionScoreEntry, 0, len(sessions))
	for _, s := range sessions {
		entry := SessionScoreEntry{SessionID: s.ID, EndedAt: s.EndedAt}
		if rep, ok := reportBySession[s.ID]; ok {
			scores, avg := avgScoresJSON(rep.ScoresJSON)
			entry.Scores = scores
			entry.AvgScore = avg
		}
		entries = append(entries, entry)
	}

	return ctx.JSON(http.StatusOK, map[string]any{"sessions": entries})
}

// ExportCSV handles GET /api/admin/dashboard/export/csv
func (c *AdminDashboardController) ExportCSV(ctx echo.Context) error {
	if !entitlement.Can(c.currentAdminPlan(ctx), entitlement.FeatureExport) {
		return echo.NewHTTPError(http.StatusForbidden, "plan_feature_required")
	}
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}
	users, total, err := c.userRepo.ListUsersPaged(csvExportMaxUsers, 0, "", schoolID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	// 上限を超えた分を黙って欠けさせない
	if total > csvExportMaxUsers {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "出力対象が多すぎます。絞り込んで出力してください")
	}
	userIDs := make([]uint, len(users))
	for i, u := range users {
		userIDs[i] = u.ID
	}

	statMap, err := c.sessionRepo.GetUserStatsBatch(userIDs)
	if err != nil {
		return httpapi.InternalError(err)
	}

	// 取得失敗時は平均スコア空欄で出力を続ける(従来動作)
	userAvg, _ := c.userAvgScores(ctx.Request().Context(), userIDs)

	w := ctx.Response().Writer
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"user_scores.csv\"")

	fmt.Fprint(w, "\xef\xbb\xbf") // Excel用BOM
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"ユーザーID", "名前", "メール", "ロール", "登録日", "練習回数", "最終練習日", "平均スコア"}); err != nil {
		return err
	}
	for _, u := range users {
		stat := statMap[u.ID]
		avgScore := ""
		if v, ok := userAvg[u.ID]; ok {
			avgScore = fmt.Sprintf("%.2f", v)
		}
		// CSV は教員が日本時間で読む。DB の日時はコンテナの TZ（UTC）の値なので、整形の前に日本時間へ変える（SOCAIAGENT-779）
		lastSession := ""
		if stat.LastSessionAt != nil {
			lastSession = stat.LastSessionAt.In(jstLocation).Format("2006-01-02 15:04")
		}
		if err := cw.Write([]string{
			strconv.FormatUint(uint64(u.ID), 10),
			sanitizeCSVCell(u.Name),
			sanitizeCSVCell(u.Email),
			sanitizeCSVCell(u.TargetLevel),
			u.CreatedAt.In(jstLocation).Format("2006-01-02"),
			strconv.FormatInt(stat.SessionCount, 10),
			lastSession,
			avgScore,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvExportMaxUsers は CSV 出力の対象人数の上限。超える場合は 413 を返す
const csvExportMaxUsers = 10000

// sanitizeCSVCell は表計算ソフトで式として解釈される先頭文字の値に ' を前置する
func sanitizeCSVCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
