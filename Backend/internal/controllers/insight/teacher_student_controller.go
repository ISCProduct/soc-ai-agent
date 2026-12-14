package insight

import (
	"net/http"
	"strconv"
	"strings"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/teacher"

	"github.com/labstack/echo/v4"
)

type TeacherStudentInsightController struct {
	svc *teacher.StudentInsightService
}

func NewTeacherStudentInsightController(svc *teacher.StudentInsightService) *TeacherStudentInsightController {
	return &TeacherStudentInsightController{svc: svc}
}

// TendencyAnalysis GET /api/admin/teacher/students/tendency-analysis
//
// 担当生徒の傾向タイプと向いている業界を一覧で返す（#1027）。
//
// 認可は EchoAdminAuth + EchoAdminSchoolScope に委ねる。
// 担当校を持つ管理者は school_id が必須で、範囲外は 403 で弾かれる
// （echo_adapter.go の EchoAdminSchoolScope）。担当校を持たない
// システム管理者は絞り込みなしで全生徒を見る。
//
// 「教員」を users.role で表現していないのは、role に 'teacher' を
// 書く経路がコード上に存在しないため。この製品では担当校を持つ管理者が
// 教員に相当する（models/school.go の AdminSchoolMembership のコメント）。
func (c *TeacherStudentInsightController) TendencyAnalysis(ctx echo.Context) error {
	const maxOffset = 10000 // DoS対策: 巨大オフセットのフルスキャンを防ぐ（admin_user_controller と同じ）

	// limit は 100 で頭打ち（未指定・0・数値以外は既定値）。100 を超えたら既定値に戻していたのを他の一覧と揃えた（SOCAIAGENT-973）
	limit := httpapi.LimitQuery(ctx, "limit", 25)
	offset := 0
	if o, err := strconv.Atoi(ctx.QueryParam("offset")); err == nil && o >= 0 {
		if o > maxOffset {
			o = maxOffset
		}
		offset = o
	}
	query := strings.TrimSpace(ctx.QueryParam("q"))

	// 担当校の絞り込みが解決されていなければ拒否する（fail-close）。
	// ミドルウェア(EchoAdminSchoolScope)を通っていない場合にそのまま nil を渡すと
	// 「絞り込みなし = 全校の生徒の氏名・メール・分析結果」を返してしまう。
	// ルート定義から schoolScope が外れた場合に静かに全開放されるのを防ぐ(#1157で共通化)。
	schoolID, scopeErr := httpapi.AdminSchoolFilter(ctx)
	if scopeErr != nil {
		return scopeErr
	}

	// low_match_only=true で「低マッチのまま進行中の応募がある生徒」に絞る（#1028）。
	// resume_needs_attention_only=true で「履歴書要対応」の生徒に絞る（#1030）。
	// 両方 true なら AND。不正値は false 扱いにして絞り込みが効かない方向へ倒す
	// （誤って生徒を隠さない）。
	lowMatchOnly, _ := strconv.ParseBool(ctx.QueryParam("low_match_only"))
	resumeNeedsAttentionOnly, _ := strconv.ParseBool(ctx.QueryParam("resume_needs_attention_only"))

	// inactive_days=N で「N日間活動が無い生徒」に絞る（#1573）。範囲外・不正値は絞り込みなし。
	inactiveDays := 0
	if d, err := strconv.Atoi(ctx.QueryParam("inactive_days")); err == nil && d >= 1 && d <= 365 {
		inactiveDays = d
	}

	result, err := c.svc.ListTendenciesFiltered(limit, offset, query, schoolID, teacher.TendencyFilters{
		LowMatchOnly:             lowMatchOnly,
		ResumeNeedsAttentionOnly: resumeNeedsAttentionOnly,
		InactiveDays:             inactiveDays,
	})
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, result)
}
