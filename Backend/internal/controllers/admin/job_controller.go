package admin

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/companyportal"
	"Backend/internal/services/graduate"
	"Backend/internal/services/interfaces"
	"Backend/internal/services/school"
	"Backend/internal/services/shared"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

type AdminJobController struct {
	companyRepo  repository.CompanyRepository
	jobCategory  repository.JobCategoryRepository
	graduateRepo repository.GraduateEmploymentRepository
	audit        interfaces.AuditLogService
	schools      *school.SchoolService
}

// SetSchoolAccess は担当校スコープ検証に使うサービスを注入する(#1157)。
// 未設定のまま単体取得/更新を呼ぶと fail-closed で拒否する。
func (c *AdminJobController) SetSchoolAccess(schools *school.SchoolService) {
	c.schools = schools
}

func NewAdminJobController(companyRepo repository.CompanyRepository, jobCategory repository.JobCategoryRepository, graduateRepo repository.GraduateEmploymentRepository, audit interfaces.AuditLogService) *AdminJobController {
	return &AdminJobController{
		companyRepo:  companyRepo,
		jobCategory:  jobCategory,
		graduateRepo: graduateRepo,
		audit:        audit,
	}
}

// JobCategories GET /api/admin/job-categories
func (c *AdminJobController) JobCategories(ctx echo.Context) error {
	categories, err := c.jobCategory.FindAll(ctx.Request().Context())
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to fetch job categories")
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"job_categories": categories,
	})
}

// JobPositions GET /api/admin/job-positions
func (c *AdminJobController) JobPositions(ctx echo.Context) error {
	var companyID *uint
	if idStr := strings.TrimSpace(ctx.QueryParam("company_id")); idStr != "" {
		if id, err := strconv.ParseUint(idStr, 10, 32); err == nil {
			value := uint(id)
			companyID = &value
		}
	}
	limit := httpapi.LimitQuery(ctx, "limit", 50)
	// 1リクエストの上限は 100（SOCAIAGENT-739）。続きは offset で取る。
	offset := httpapi.IntQuery(ctx, "offset", 0)
	if offset > httpapi.MaxListPage*httpapi.MaxListLimit {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid offset")
	}
	// 求人カタログは共有のため school_id は「承認済み企業の求人だけ見る」任意の絞り込み(閲覧制限ではない)。
	var jobSchoolID *uint
	if raw := strings.TrimSpace(ctx.QueryParam("school_id")); raw != "" {
		if id, err := strconv.ParseUint(raw, 10, 64); err == nil {
			v := uint(id)
			jobSchoolID = &v
		}
	}
	// 1件多く取り、続きの有無を返す。画面は limit を増やしても上限で切れるため、件数比較では続きが分からない。
	rows, err := c.companyRepo.ListJobPositionsPage(ctx.Request().Context(), companyID, jobSchoolID, limit+1, offset)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to fetch job positions")
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"positions": rows,
		"has_more":  hasMore,
	})
}

// adminJobPositionBody は管理画面の求人作成で受け取る値（SOCAIAGENT-956）。
// 受け取るのは企業と求人の中身だけ。id・公開状態・掲載中かどうか・日時は受けない。
type adminJobPositionBody struct {
	CompanyID       uint   `json:"company_id"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	JobURL          string `json:"job_url"`
	JobCategoryID   uint   `json:"job_category_id"`
	MinSalary       int    `json:"min_salary"`
	MaxSalary       int    `json:"max_salary"`
	EmploymentType  string `json:"employment_type"`
	WorkLocation    string `json:"work_location"`
	RemoteOption    bool   `json:"remote_option"`
	RequiredSkills  string `json:"required_skills"`
	PreferredSkills string `json:"preferred_skills"`
}

func (b adminJobPositionBody) toInput() companyportal.JobInput {
	return companyportal.JobInput{
		Title:           b.Title,
		Description:     b.Description,
		JobURL:          b.JobURL,
		JobCategoryID:   b.JobCategoryID,
		MinSalary:       b.MinSalary,
		MaxSalary:       b.MaxSalary,
		EmploymentType:  b.EmploymentType,
		WorkLocation:    b.WorkLocation,
		RemoteOption:    b.RemoteOption,
		RequiredSkills:  b.RequiredSkills,
		PreferredSkills: b.PreferredSkills,
	}
}

// CreateJobPosition POST /api/admin/job-positions
// システム管理者専用（ルートで platform を付けている）。入力は企業ポータルの求人作成と同じ検証を通す（SOCAIAGENT-956）。
func (c *AdminJobController) CreateJobPosition(ctx echo.Context) error {
	var body adminJobPositionBody
	if err := ctx.Bind(&body); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid payload")
	}
	if body.CompanyID == 0 || strings.TrimSpace(body.Title) == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company_id and title are required")
	}
	if body.JobCategoryID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "job_category_id is required")
	}
	in := body.toInput()
	if err := in.Validate(); err != nil {
		var ve *shared.ValidationError
		if errors.As(err, &ve) {
			return echo.NewHTTPError(http.StatusBadRequest, ve.Message)
		}
		return httpapi.InternalError(err)
	}
	payload := models.CompanyJobPosition{CompanyID: body.CompanyID}
	in.ApplyTo(&payload)
	payload.IsActive = true
	// 求人の公開状態は所属企業に合わせる。
	// DBデフォルトの draft のままだと、公開済み企業に管理者が求人を足しても
	// 学生側のクエリ(data_status='published')に乗らず、別途 publish 操作が要る（#1074）。
	//
	// エラーを握り潰すと継承がスキップされて draft で作られ、
	// 「公開済み企業に足したのに学生に出ない」が無言で再発する。
	company, err := c.companyRepo.FindByID(payload.CompanyID)
	if err != nil || company == nil {
		return echo.NewHTTPError(http.StatusBadRequest, "company not found")
	}
	payload.DataStatus = company.DataStatus
	if err := c.companyRepo.CreateJobPosition(&payload); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to create job position")
	}
	actor := ctx.Request().Header.Get("X-Admin-Email")
	c.audit.Record(actor, "job_position.create", "company_job_position", payload.ID, map[string]any{
		"company_id": payload.CompanyID,
		"title":      payload.Title,
	})
	return ctx.JSON(http.StatusOK, payload)
}

// JobPositionAction PATCH /api/admin/job-positions/:id/:action
func (c *AdminJobController) JobPositionAction(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	action := ctx.Param("action")

	position, err := c.companyRepo.FindJobPositionByID(uint(id))
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "job position not found")
	}

	actor := ctx.Request().Header.Get("X-Admin-Email")
	switch action {
	case "publish":
		// 企業が未公開のまま求人を publish しても、ここでは止めない。
		// 63031830 で「FE が警告したうえで通す」という製品判断が既に入っており
		// （job-positions/page-content.tsx の確認ダイアログ）、サーバ側だけ 409 に
		// すると「続行しますか？」に OK しても必ず失敗する死んだ UI になるため。
		//
		// ただし「学生側クエリで弾かれるので実害なし」は誤り。
		// GetJobPositionsByCompany のガード(guestEntryVisibilityGuard)は
		// company_entry_submissions に行があるゲスト投稿企業にしか効かず、
		// 通常経路で作られた draft 企業の求人はそのまま学生に出る。
		// この操作をシステム管理者に限定しているのはそのため。
		position.DataStatus = "published"
		position.IsActive = true
	case "reject":
		position.DataStatus = "rejected"
		position.IsActive = false
	default:
		return echo.NewHTTPError(http.StatusBadRequest, "unknown action")
	}
	if err := c.companyRepo.UpdateJobPosition(position); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to update job position")
	}
	c.audit.Record(actor, "job_position."+action, "company_job_position", position.ID, map[string]any{
		"data_status": position.DataStatus,
	})
	return ctx.JSON(http.StatusOK, position)
}

// GraduateEmployments GET /api/admin/graduate-employments
func (c *AdminJobController) GraduateEmployments(ctx echo.Context) error {
	var companyID *uint
	if idStr := strings.TrimSpace(ctx.QueryParam("company_id")); idStr != "" {
		if id, err := strconv.ParseUint(idStr, 10, 32); err == nil {
			value := uint(id)
			companyID = &value
		}
	}
	limit := httpapi.LimitQuery(ctx, "limit", 50)
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}
	entries, err := c.graduateRepo.List(companyID, schoolID, limit)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to fetch graduate employments")
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"entries": entries,
	})
}

// GraduateEmploymentSummary GET /api/admin/graduate-employments/summary
// 氏名は返さない。内定率は卒業生全体の人数が無いので計算しない。
func (c *AdminJobController) GraduateEmploymentSummary(ctx echo.Context) error {
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}
	rows, err := c.graduateRepo.PlacementFacts(ctx.Request().Context(), schoolID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to summarize graduate employments")
	}
	facts := make([]graduate.Placement, len(rows))
	for i, row := range rows {
		facts[i] = graduate.Placement{
			GraduationYear: row.GraduationYear,
			SchoolName:     row.SchoolName,
			Industry:       row.Industry,
		}
	}
	return ctx.JSON(http.StatusOK, graduate.Summarize(facts))
}

// resolveGraduateSchoolID は作成する卒業生就職情報に紐づける学校IDを決める(#1157)。
//
//   - 担当校を持つ管理者(先生): 指定が無ければ担当校が1校ならそれを使い、複数なら school_id を要求する。
//     指定があれば担当校に含まれることを検証する。
//   - 無制限管理者(担当校0件): 指定をそのまま使う。未指定(nil)も許容する(学校に紐づかない全体データ)。
func (c *AdminJobController) resolveGraduateSchoolID(ctx echo.Context, requested *uint) (*uint, error) {
	if c.schools == nil {
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return nil, echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	restricted, allowed, err := c.schools.ResolveAccess(isPlatform, adminUserID)
	if err != nil {
		return nil, httpapi.InternalError(err)
	}
	if !restricted {
		return requested, nil
	}
	if requested == nil {
		if len(allowed) == 1 {
			return &allowed[0], nil
		}
		return nil, echo.NewHTTPError(http.StatusBadRequest, "school_id is required")
	}
	if err := httpapi.EnsureAdminSchoolAccess(ctx, c.schools, requested); err != nil {
		return nil, err
	}
	return requested, nil
}

// hiredAtFormatMessage は就職日の形式が正しくないときの 400 の文言（教員に見える）。
const hiredAtFormatMessage = "hired_at は YYYY-MM-DD で指定してください"

// parseHiredAt は卒業生就職の就職日（YYYY-MM-DD）を読む。
// 前後の空白を除き、空なら「未設定」として (nil, nil)。読めなければ 400 を返す（SOCAIAGENT-778）。
// 以前は読めない日付を黙って捨て、200 で保存していた（登録は就職日なし、編集は前の就職日のまま）。
// 月日が1桁（2026-4-1）・区切り違い（2026/04/01）・存在しない日付（2026-13-40）はすべて 400。
func parseHiredAt(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, hiredAtFormatMessage)
	}
	return &parsed, nil
}

// CreateGraduateEmployment POST /api/admin/graduate-employments
func (c *AdminJobController) CreateGraduateEmployment(ctx echo.Context) error {
	type payloadRequest struct {
		CompanyID      uint   `json:"company_id"`
		JobPositionID  *uint  `json:"job_position_id"`
		GraduateName   string `json:"graduate_name"`
		GraduationYear int    `json:"graduation_year"`
		SchoolName     string `json:"school_name"`
		SchoolID       *uint  `json:"school_id"`
		Department     string `json:"department"`
		HiredAt        string `json:"hired_at"`
		Note           string `json:"note"`
	}
	var payload payloadRequest
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid payload")
	}
	if payload.CompanyID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "company_id is required")
	}
	// 担当校の解決（DB を読む）より前に、入力だけで分かる誤りを返す
	hiredAt, err := parseHiredAt(payload.HiredAt)
	if err != nil {
		return err
	}
	// school_id を入れないと、一覧(WHERE school_id = ?)も単体取得(httpapi.EnsureAdminSchoolAccess)も
	// 担当校を持つ管理者から見えなくなる。作成者自身が見られない行が増えるのを防ぐ(#1157)
	schoolID, err := c.resolveGraduateSchoolID(ctx, payload.SchoolID)
	if err != nil {
		return err
	}

	entry := &models.GraduateEmployment{
		CompanyID:      payload.CompanyID,
		SchoolID:       schoolID,
		JobPositionID:  payload.JobPositionID,
		GraduateName:   strings.TrimSpace(payload.GraduateName),
		GraduationYear: payload.GraduationYear,
		SchoolName:     strings.TrimSpace(payload.SchoolName),
		Department:     strings.TrimSpace(payload.Department),
		HiredAt:        hiredAt,
		Note:           strings.TrimSpace(payload.Note),
	}
	if err := c.graduateRepo.Create(entry); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to create graduate employment")
	}
	actor := ctx.Request().Header.Get("X-Admin-Email")
	c.audit.Record(actor, "graduate_employment.create", "graduate_employment", entry.ID, map[string]any{
		"company_id": entry.CompanyID,
	})
	return ctx.JSON(http.StatusOK, entry)
}

// GetGraduateEmployment GET /api/admin/graduate-employments/:id
func (c *AdminJobController) GetGraduateEmployment(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	entry, err := c.graduateRepo.FindByID(uint(id))
	if err != nil || entry == nil {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	// 一覧(GraduateEmployments)は担当校で絞り込まれるが、単体取得は素通りだった(#1157)
	if err := httpapi.EnsureAdminSchoolAccess(ctx, c.schools, entry.SchoolID); err != nil {
		return err
	}
	return ctx.JSON(http.StatusOK, entry)
}

// UpdateGraduateEmployment PUT /api/admin/graduate-employments/:id
func (c *AdminJobController) UpdateGraduateEmployment(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	entry, err := c.graduateRepo.FindByID(uint(id))
	if err != nil || entry == nil {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	// 他校の卒業生就職情報を書き換えられないようにする(#1157)
	if err := httpapi.EnsureAdminSchoolAccess(ctx, c.schools, entry.SchoolID); err != nil {
		return err
	}
	type updateRequest struct {
		CompanyID      uint   `json:"company_id"`
		JobPositionID  *uint  `json:"job_position_id"`
		GraduateName   string `json:"graduate_name"`
		GraduationYear int    `json:"graduation_year"`
		SchoolName     string `json:"school_name"`
		Department     string `json:"department"`
		HiredAt        string `json:"hired_at"`
		Note           string `json:"note"`
	}
	var payload updateRequest
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid payload")
	}
	// 項目を書き換える前に読む。400 のときは何も変えず、保存もしない
	hiredAt, err := parseHiredAt(payload.HiredAt)
	if err != nil {
		return err
	}
	if payload.CompanyID != 0 {
		entry.CompanyID = payload.CompanyID
	}
	entry.JobPositionID = payload.JobPositionID
	entry.GraduateName = strings.TrimSpace(payload.GraduateName)
	entry.GraduationYear = payload.GraduationYear
	entry.SchoolName = strings.TrimSpace(payload.SchoolName)
	entry.Department = strings.TrimSpace(payload.Department)
	entry.Note = strings.TrimSpace(payload.Note)
	entry.HiredAt = hiredAt // 空・空白だけは nil（未設定に戻す。今までと同じ）
	if err := c.graduateRepo.Update(entry); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to update")
	}
	actor := ctx.Request().Header.Get("X-Admin-Email")
	c.audit.Record(actor, "graduate_employment.update", "graduate_employment", entry.ID, map[string]any{
		"company_id": entry.CompanyID,
	})
	return ctx.JSON(http.StatusOK, entry)
}
