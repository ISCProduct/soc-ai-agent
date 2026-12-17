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
	// FieldSrcPortal は企業が企業ポータルで変えた公式サイトURLに付けていた値（SOCAIAGENT-1002）。
	// 今は企業の自己申告を company で記録するので新しくは書かないが、すでに記録された値を守るため表に残す。
	// 公的な裏付けにはならない（IR の取り込みは読まない）。
	FieldSrcPortal = "portal"
	// FieldSrcManualConfirm は管理の「確定して保存」（職員も呼べる）で変えた値（SOCAIAGENT-1002）。
	// 人が確かめた値なので、管理画面の手入力（出所なし）と同じく AI・サイト抽出・求人サイト・gBiz 再同期では置き換えない。
	// ただし職員の操作は公的な裏付けにならないので、IR の取り込みは読まない（platform 管理者の PUT は出所を消す）。
	FieldSrcManualConfirm = "manual_confirm"
	// FieldSrcJobSite は求人サイト（クロール・管理のグラフ取込）から得た値（SOCAIAGENT-1002）。
	// 企業が求人サイトに書いた値なので、公的な裏付けにはならない（IR の取り込みは読まない）。
	FieldSrcJobSite = "job_site"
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
	// 法人番号・EDINET は gBizINFO と同じ公的な出所（IR の取り込みが読む）。表に無いと置き換えを許してしまう（SOCAIAGENT-1002）
	FieldWebsiteURL:     {FieldSrcCompany, FieldSrcPortal, FieldSrcManualConfirm, FieldSrcGBiz, FieldSrcHoujin, FieldSrcEDINET, FieldSrcSite, FieldSrcJobSite, FieldSrcAI},
	FieldDescription:    {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldIndustry:       {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldMainBusiness:   {FieldSrcCompany, FieldSrcGBiz, FieldSrcEDINET, FieldSrcSite, FieldSrcAI},
	FieldCulture:        {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
	FieldWorkStyle:      {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
	FieldTechStack:      {FieldSrcSite, FieldSrcAI},
	FieldWelfareDetails: {FieldSrcCompany, FieldSrcSite, FieldSrcAI},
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

// TakeFieldSource は field を src の値で置き換えてよいかを判定し、よければ出所を src にした sources を返す。
// curEmpty は今の値が空か。出所の無い既存の値（管理者の手入力・旧データ）は、出所のある値では置き換えない
// （企業情報の保存 applyCompanyInfoResult と同じ）。sources が nil なら作って返す。
func TakeFieldSource(sources map[string]string, field, src string, curEmpty bool) (map[string]string, bool) {
	cur := sources[field]
	if (!curEmpty && cur == "") || !FieldSourceMayReplace(field, cur, src) {
		return sources, false
	}
	if sources == nil {
		sources = map[string]string{}
	}
	sources[field] = src
	return sources, true
}

// FieldSourcesFor は新しく作る企業の出所の記録を返す。値が空なら nil。
func FieldSourcesFor(field, src, value string) map[string]string {
	if value == "" {
		return nil
	}
	return map[string]string{field: src}
}
