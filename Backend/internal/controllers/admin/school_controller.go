package admin

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
)

// AdminSchoolController はプラットフォーム管理者向けの個別校CRUD、担当管理者割当、
// 企業掲載承認リストを扱う。
type AdminSchoolController struct {
	schools *school.SchoolService
	// orgs は学校のメールのドメイン・契約の保存に使う（SOCAIAGENT-989）。学園の保存と同じロックを使うため学園側のサービスが持つ。
	orgs *organization.OrganizationService
}

// SetOrganizationService は学校のメールのドメイン・契約の保存に使うサービスを設定する（SOCAIAGENT-989）。
func (c *AdminSchoolController) SetOrganizationService(orgs *organization.OrganizationService) {
	c.orgs = orgs
}

func NewAdminSchoolController(schools *school.SchoolService) *AdminSchoolController {
	return &AdminSchoolController{schools: schools}
}

type createSchoolRequest struct {
	OrganizationID uint   `json:"organization_id"`
	Name           string `json:"name"`
}

// updateSchoolRequest は名前・メールのドメイン・契約を受け付ける。organization_id・status などは読まない
// （学園をまたぐ付け替えや状態変更をこの API でさせない, SOCAIAGENT-984）。
// 送られなかった項目は変えない。plan・契約日は null か空文字で未設定（plan は学園を引き継ぐ）に戻せるので、
// 「送られていない」と「null」を区別するために RawMessage で受ける。
type updateSchoolRequest struct {
	Name              *string         `json:"name"`
	EmailDomains      *[]string       `json:"email_domains"`
	Plan              json.RawMessage `json:"plan"`
	ContractStartDate json.RawMessage `json:"contract_start_date"`
	ContractEndDate   json.RawMessage `json:"contract_end_date"`
}

// optionalString は RawMessage の文字列を取り出す。無ければ nil（変えない）、null は空文字（未設定に戻す）。
func optionalString(raw json.RawMessage, field string) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v *string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, field+" must be a string or null")
	}
	if v == nil {
		v = new(string)
	}
	return v, nil
}

type addSchoolMemberRequest struct {
	UserID uint `json:"user_id"`
}

type addCompanyApprovalRequest struct {
	CompanyID uint `json:"company_id"`
}

// List GET /api/admin/schools?organization_id=&limit=&offset=
func (c *AdminSchoolController) List(ctx echo.Context) error {
	var organizationID *uint
	if raw := ctx.QueryParam("organization_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "organization_id は正の整数で指定してください")
		}
		v := uint(id)
		organizationID = &v
	}
	// limit は 100 で頭打ち（未指定・0・数値以外は既定値）。100 を超えたら既定値に戻していたのを他の一覧と揃えた（SOCAIAGENT-973）
	limit := httpapi.LimitQuery(ctx, "limit", 25)
	offset := 0
	if o, err := strconv.Atoi(ctx.QueryParam("offset")); err == nil && o >= 0 {
		offset = o
	}
	schools, total, err := c.schools.List(organizationID, limit, offset)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"schools": schools,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
	})
}

// Create POST /api/admin/schools
func (c *AdminSchoolController) Create(ctx echo.Context) error {
	var req createSchoolRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	created, err := c.schools.Create(ctx.Request().Context(), school.CreateSchoolInput{OrganizationID: req.OrganizationID, Name: req.Name})
	if err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusCreated, created)
}

// Update PUT /api/admin/schools/:id
// 名前・メールのドメイン・契約（プラン・契約期間）の変更。ルートで platform（システム管理者）に限る。
// 担当の先生・職員はルートで 403 になる。
func (c *AdminSchoolController) Update(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req updateSchoolRequest
	if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	contract := organization.UpdateSchoolInput{EmailDomains: req.EmailDomains}
	if contract.Plan, err = optionalString(req.Plan, "plan"); err != nil {
		return err
	}
	if contract.ContractStartDate, err = optionalString(req.ContractStartDate, "contract_start_date"); err != nil {
		return err
	}
	if contract.ContractEndDate, err = optionalString(req.ContractEndDate, "contract_end_date"); err != nil {
		return err
	}
	hasContract := contract.EmailDomains != nil || contract.Plan != nil || contract.ContractStartDate != nil || contract.ContractEndDate != nil
	if hasContract && c.orgs == nil {
		return httpapi.InternalError(errors.New("organization service is not configured"))
	}
	var updated any
	// 契約は検証と重複の確認で失敗しやすいので先に保存する（失敗しても名前だけ変わった状態にしない）。
	// 名前の保存は別のロックなので、確認と保存の間に割り込まれたときだけ、契約が先に保存済みになる（ponytail: 1トランザクションに統合は必要になったら）
	// 名前も同時に変えるときは、契約を保存する前に名前が通るかを確かめる（契約だけ保存された状態を避ける）
	if hasContract && req.Name != nil {
		if err = c.schools.CheckName(ctx.Request().Context(), id, *req.Name); err != nil {
			return mapSchoolError(err)
		}
	}
	if hasContract {
		if updated, err = c.orgs.UpdateSchool(ctx.Request().Context(), id, contract); err != nil {
			return mapSchoolError(err)
		}
	}
	// 名前を送らず契約だけを変えるときは名前に触れない。何も送らないときは従来どおり名前の必須で 400
	if req.Name != nil || !hasContract {
		name := ""
		if req.Name != nil {
			name = *req.Name
		}
		if updated, err = c.schools.UpdateName(ctx.Request().Context(), id, name); err != nil {
			return mapSchoolError(err)
		}
	}
	return ctx.JSON(http.StatusOK, updated)
}

// Get GET /api/admin/schools/:id
func (c *AdminSchoolController) Get(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if err := c.ensureSchoolAccess(ctx, id); err != nil {
		return err
	}
	found, err := c.schools.Get(id)
	if err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusOK, found)
}

// UpdateInterviewVideoRetention PUT /api/admin/schools/:id/interview-video-retention
// days は 30 / 90 / 180。null は期限なし。職員はルート側で拒否する。
func (c *AdminSchoolController) UpdateInterviewVideoRetention(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if err := c.ensureSchoolAccess(ctx, id); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(ctx.Request().Body).Decode(&raw); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	encoded, ok := raw["days"]
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, "days is required")
	}
	var days *int
	if string(encoded) != "null" {
		var value int
		if err := json.Unmarshal(encoded, &value); err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "days must be 30, 90, 180, or null")
		}
		days = &value
	}
	updated, err := c.schools.UpdateInterviewVideoRetention(id, days)
	if err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"days":      updated.InterviewVideoRetentionDays,
		"unlimited": updated.InterviewVideoRetentionDays == nil,
	})
}

// AddMember POST /api/admin/schools/:id/members
func (c *AdminSchoolController) AddMember(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req addSchoolMemberRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	if req.UserID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "user_id is required")
	}
	// 担当校を持つ管理者が任意の学校へ自分を追加できると、他校の生徒データを
	// 「正規の担当」として閲覧できてしまう(#1157)
	if err := c.ensureSchoolAccess(ctx, id); err != nil {
		return err
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	callerRestricted, _, err := c.schools.ResolveAdminAccess(adminUserID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if callerRestricted {
		// 担当校を持たないユーザー（無制限管理者・新任の先生・一般ユーザー）の追加は
		// 無制限管理者に限る。無制限管理者を自校の担当に追加すると担当校1件の制限adminへ
		// 降格し、最後の担当校は制限adminからは外せないため（下記 RemoveMember のガード）、
		// 無制限管理者を恒久的に自校へ閉じ込められてしまう(#1157)。
		targetRestricted, _, err := c.schools.ResolveAdminAccess(req.UserID)
		if err != nil {
			return httpapi.InternalError(err)
		}
		if !targetRestricted {
			return echo.NewHTTPError(http.StatusForbidden,
				"担当校をまだ持たないユーザーの追加は無制限管理者のみ可能です")
		}
	} else if req.UserID == adminUserID {
		// 無制限管理者が自分を担当に追加すると制限adminへ降格し、
		// 最後の担当校は自分では外せない（他に無制限管理者が居なければ手SQL以外で戻せない）
		return echo.NewHTTPError(http.StatusForbidden,
			"自分自身を担当校へ追加できません（無制限管理者の権限を失い、自力で戻せなくなります）")
	}
	if err := c.schools.AddMember(req.UserID, id); err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusCreated, map[string]string{"message": "member added"})
}

// RemoveMember DELETE /api/admin/schools/:id/members/:user_id
func (c *AdminSchoolController) RemoveMember(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	userID, err := httpapi.UintParam(ctx, "user_id")
	if err != nil {
		return err
	}
	if err := c.ensureSchoolAccess(ctx, id); err != nil {
		return err
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	// 担当校が0件になる削除を、担当校を持つ管理者(制限admin)には禁止する(#1157)。
	//
	// ResolveAdminAccess は担当校0件を「無制限のプラットフォーム管理者」として扱うため、
	// 最後の担当校を外すと権限剥奪のつもりが全校アクセスへの昇格になる。
	// 一方で無制限管理者まで止めると、退職した先生の担当を外す正当な運用が
	// API から行えなくなる（ResolveAdminAccess は is_admin を見ないため、
	// is_admin を落としても担当校ありのままで、回避手順が存在しない）。
	// 昇格が成立するのは制限adminが実行する場合だけなので、そこだけを拒否する。
	callerRestricted, _, err := c.schools.ResolveAdminAccess(adminUserID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if callerRestricted {
		targetRestricted, targetSchools, err := c.schools.ResolveAdminAccess(userID)
		if err != nil {
			return httpapi.InternalError(err)
		}
		if targetRestricted && len(targetSchools) == 1 && targetSchools[0] == id {
			return echo.NewHTTPError(http.StatusForbidden,
				"最後の担当校は解除できません（担当校0件は無制限管理者として扱われます）。無制限管理者に依頼してください")
		}
	}
	if err := c.schools.RemoveMember(userID, id); err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"message": "member removed"})
}

// ListCompanyApprovals GET /api/admin/schools/:id/company-approvals
func (c *AdminSchoolController) ListCompanyApprovals(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if err := c.ensureSchoolAccess(ctx, id); err != nil {
		return err
	}
	ids, err := c.schools.ListApprovedCompanyIDs(id)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"company_ids": ids})
}

// AddCompanyApproval POST /api/admin/schools/:id/company-approvals
func (c *AdminSchoolController) AddCompanyApproval(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if forbidden := c.ensureSchoolAccess(ctx, id); forbidden != nil {
		return forbidden
	}
	var req addCompanyApprovalRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	if req.CompanyID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "company_id is required")
	}
	if err := c.schools.AddCompanyApproval(id, req.CompanyID); err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusCreated, map[string]string{"message": "company approved"})
}

// RemoveCompanyApproval DELETE /api/admin/schools/:id/company-approvals/:company_id
func (c *AdminSchoolController) RemoveCompanyApproval(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if forbidden := c.ensureSchoolAccess(ctx, id); forbidden != nil {
		return forbidden
	}
	companyID, err := httpapi.UintParam(ctx, "company_id")
	if err != nil {
		return err
	}
	if err := c.schools.RemoveCompanyApproval(id, companyID); err != nil {
		return mapSchoolError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"message": "approval removed"})
}

// ensureSchoolAccess は承認リスト操作の権限(無制限、またはその学校の担当)を検証する。
func (c *AdminSchoolController) ensureSchoolAccess(ctx echo.Context, schoolID uint) error {
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	restricted, allowedSchoolIDs, err := c.schools.ResolveAccess(isPlatform, adminUserID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !restricted {
		return nil
	}
	for _, id := range allowedSchoolIDs {
		if id == schoolID {
			return nil
		}
	}
	return echo.NewHTTPError(http.StatusForbidden, "school access denied")
}

// MySchoolAccess GET /api/admin/me/school-access
// フロントの学校フィルタUI用に、自分が選べる学校の一覧と無制限かどうかを返す。
func (c *AdminSchoolController) MySchoolAccess(ctx echo.Context) error {
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	restricted, schools, err := c.schools.ListAccessibleSchools(isPlatform, adminUserID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"restricted": restricted,
		"schools":    schools,
	})
}

func mapSchoolError(err error) error {
	switch {
	case errors.Is(err, school.ErrSchoolNotFound), errors.Is(err, organization.ErrSchoolNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, school.ErrOrganizationNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, school.ErrSchoolAlreadyAssigned), errors.Is(err, school.ErrCompanyAlreadyApproved), errors.Is(err, school.ErrSchoolNameDuplicate),
		errors.Is(err, organization.ErrEmailDomainTaken):
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	case errors.Is(err, school.ErrSchoolNameRequired), errors.Is(err, school.ErrSchoolNameTooLong),
		errors.Is(err, school.ErrSchoolOrgRequired), errors.Is(err, school.ErrInvalidVideoRetention),
		errors.Is(err, organization.ErrInvalidOrgPlan), errors.Is(err, organization.ErrInvalidContractDate),
		errors.Is(err, organization.ErrContractDateRange), errors.Is(err, organization.ErrInvalidEmailDomain),
		errors.Is(err, organization.ErrEmailDomainsTooLong):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	case errors.Is(err, school.ErrMemberNotFound), errors.Is(err, school.ErrMemberOrganizationMismatch):
		// 「存在しない」と「他学園に存在する」を同じ応答にする。打ち分けると、担当校を持つ
		// 管理者が任意の user_id を投げて他学園のユーザーの存在を判定できてしまう（#1675）。
		// 運用で切り分けたいときのために、理由はログへ残す。
		log.Printf("[Admin] school member assignment rejected: %v", err)
		return echo.NewHTTPError(http.StatusBadRequest, "指定されたユーザーをこの学校の担当にできません")
	default:
		return httpapi.InternalError(err)
	}
}
