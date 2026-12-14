package companyfetch

import "slices"

// 企業フィールドごとの「許可ソースと優先順位」(SOCAIAGENT-825)。
//
// 公的 API で埋まる項目を AI 検索で上書きしないための表。ここが唯一の定義で、
// 取得結果のマージ(company.mergeCompanyInfoFrom)・保存(applyCompanyInfoResult)・
// gBiz 再同期(gbizinfo.applyGBizProfile)が参照する。課金企業かどうかでは変えない。
//
// 取得元の値(companies.field_sources の値)。
const (
	FieldSrcGBiz   = "gbizinfo"
	FieldSrcHoujin = "houjin_bangou"
	FieldSrcEDINET = "edinet"
	FieldSrcSite   = "website"
	FieldSrcAI     = "ai" // web_search + LLM。公式値が無い項目に入れる「推定」
	// FieldSrcCompany は企業が企業ポータルの自社プロフィールで書いた値（企業の自己申告、SOCAIAGENT-957）。
	// 企業が書ける項目ではいちばん強く、取得（gBiz・AI など）では上書きしない。
	FieldSrcCompany = "company"
)

// フィールド名(companies.field_sources のキー)。
const (
	FieldCorporateNumber = "corporate_number"
	FieldLocation        = "location"
	FieldEmployeeCount   = "employee_count"
	FieldFoundedYear     = "founded_year"
	FieldWebsiteURL      = "website_url"
	FieldDescription     = "description"
	FieldIndustry        = "industry"
	FieldMainBusiness    = "main_business"
	FieldCulture         = "culture"
	FieldWorkStyle       = "work_style"
	FieldTechStack       = "tech_stack"
	FieldWelfareDetails  = "welfare_details"
)

// fieldSourcePolicy はフィールド→許可ソース。先頭ほど優先(強い)。
// 表に無いソースはそのフィールドへ書けない。法人番号・所在地は公的 API 固定で AI は入れない。
// 企業の自己申告（company）は、企業が自社プロフィールで書ける項目の先頭に置く（SOCAIAGENT-957）。
// 法人番号は企業が変えられない（本人確認の根拠）ので入れない。技術スタックは自社プロフィールに無い。
var fieldSourcePolicy = map[string][]string{
	FieldCorporateNumber: {FieldSrcHoujin, FieldSrcGBiz},
	FieldLocation:        {FieldSrcCompany, FieldSrcHoujin, FieldSrcGBiz},
	FieldEmployeeCount:   {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldFoundedYear:     {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldWebsiteURL:      {FieldSrcCompany, FieldSrcGBiz, FieldSrcSite, FieldSrcAI},
	FieldDescription:     {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldIndustry:        {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldMainBusiness:    {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldCulture:         {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
	FieldWorkStyle:       {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
	FieldTechStack:       {FieldSrcSite, FieldSrcAI},
	FieldWelfareDetails:  {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
}

// FieldSourceAllowed は src が field に書いてよいソースかを返す。
func FieldSourceAllowed(field, src string) bool {
	return slices.Contains(fieldSourcePolicy[field], src)
}

// FieldSourceMayReplace は、既存の取得元 cur の値を src の値で置き換えてよいかを返す。
//   - cur が company（企業の自己申告）なら、src も company のときだけ置換可（取得元不明の src でも不可）
//   - src が空(取得元不明。旧データ由来の持ち回り)なら、それ以外は置換可
//   - src がこのフィールドの表に無ければ不可
//   - cur が空(未記録)、または cur がこのフィールドの表に無い値なら置換可（表に無い値は最も弱いとみなす）
//   - それ以外は、src が cur と同じか強い(表で前にある)ときだけ置換可
func FieldSourceMayReplace(field, cur, src string) bool {
	if cur == FieldSrcCompany && src != FieldSrcCompany {
		return false
	}
	if src == "" {
		return true
	}
	order := fieldSourcePolicy[field]
	n := slices.Index(order, src)
	if n < 0 {
		return false
	}
	c := slices.Index(order, cur)
	return c < 0 || n <= c
}
