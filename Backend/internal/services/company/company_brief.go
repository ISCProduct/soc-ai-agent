package company

import (
	"Backend/internal/models"
	"encoding/json"
	"fmt"
	"strings"
)

// BuildCompanyBrief は共有キャッシュ（companies + weight profile）から
// 壁打ち/面接/レビュー用の短いスナップショット文を組み立てる。
// Search / LLM 調査は行わない。
func BuildCompanyBrief(company *models.Company, profile *models.CompanyWeightProfile) string {
	return BuildCompanyBriefForJob(company, profile, nil)
}

// IsBriefVisible は企業行を brief・面接の質問計画に使ってよいか（未審査のゲスト投稿でないか）を返す。
func IsBriefVisible(c *models.Company) bool {
	return c != nil && briefVisible(c)
}

// BuildCompanyBriefForJob は BuildCompanyBrief に、応募職種の求人要件
// （required_skills / preferred_skills）を足す（#2274）。
// 求人は公開済み（data_status=published かつ is_active）のものだけ載せる。
// 未公開の求人文面は審査前の自由記述が入り得るため、brief には入れない。
func BuildCompanyBriefForJob(company *models.Company, profile *models.CompanyWeightProfile, job *models.CompanyJobPosition) string {
	if company == nil || !briefVisible(company) {
		return ""
	}
	// 法人番号が未解決の企業は AI 補完の説明を brief に入れない（SOCAIAGENT-827）。
	// 面接ヒント・面接・職務経歴書レビューの3経路がすべてここを通る。
	view := models.PublicView(*company)
	company = &view
	var b strings.Builder
	name := strings.TrimSpace(company.Name)
	if name != "" {
		fmt.Fprintf(&b, "企業名: %s\n", name)
	}
	if industry := strings.TrimSpace(company.Industry); industry != "" {
		fmt.Fprintf(&b, "業種: %s\n", industry)
	}
	if loc := strings.TrimSpace(company.Location); loc != "" {
		fmt.Fprintf(&b, "所在地: %s\n", loc)
	}
	business := strings.TrimSpace(company.MainBusiness)
	if business == "" {
		business = strings.TrimSpace(company.Description)
	}
	if business != "" {
		fmt.Fprintf(&b, "事業: %s\n", trimRunes(business, 200))
	}
	if culture := strings.TrimSpace(company.Culture); culture != "" {
		fmt.Fprintf(&b, "文化: %s\n", trimRunes(culture, 120))
	}
	if work := strings.TrimSpace(company.WorkStyle); work != "" {
		fmt.Fprintf(&b, "働き方: %s\n", work)
	}
	if tech := strings.TrimSpace(company.TechStack); tech != "" && tech != "null" && tech != "[]" {
		fmt.Fprintf(&b, "技術スタック: %s\n", trimRunes(tech, 120))
	}
	if profile != nil {
		top := topWeightLabels(profile, 3)
		if len(top) > 0 {
			fmt.Fprintf(&b, "重視傾向: %s\n", strings.Join(top, "、"))
		}
	}
	if job != nil && job.DataStatus == "published" && job.IsActive {
		if req := skillList(job.RequiredSkills); req != "" {
			fmt.Fprintf(&b, "求人の必須スキル: %s\n", req)
		}
		if pref := skillList(job.PreferredSkills); pref != "" {
			fmt.Fprintf(&b, "求人の歓迎スキル: %s\n", pref)
		}
	}
	return strings.TrimSpace(b.String())
}

// skillList は required_skills / preferred_skills（JSON 配列の文字列。そうでなければ生の文字列）を
// 読点区切りの短い文にする。空・null・[] は空文字。
func skillList(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return ""
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err == nil {
		kept := items[:0]
		for _, it := range items {
			if it = strings.TrimSpace(it); it != "" {
				kept = append(kept, it)
			}
		}
		raw = strings.Join(kept, "、")
	}
	return trimRunes(raw, 120)
}

// briefVisible は brief に文面を出してよい企業行かを判定する（#1600）。
//
// /company-entry は無認証（honeypot とレート制限のみ）で投稿でき、
// data_status='draft' / is_provisional=true / is_guest_entry=true の企業行が
// 即座に出来上がる（company_entry_service.go）。審査前のその文面が
// 面接・履歴書レビューのプロンプトへ入ると、任意の指示文を仕込めてしまう。
//
// ここは SQL ガード guestEntryVisibilityGuard（company_query_repository.go）と
// 同等ではない。SQL 側は
//
//	(data_status <> 'published' OR is_active = false)
//	AND (is_guest_entry = true OR EXISTS (company_entry_submissions ...))
//
// の第2項に company_entry_submissions の行の有無も OR で持っているが、
// models.Company から submissions は見えないため、ここは is_guest_entry しか見られない。
// 残差は「is_guest_entry=0 だが company_entry_submissions に行がある未公開企業」で、
// SQL ガードは弾くがここは通す。SQL 側がその第2項を残しているのは
// 「マイグレーションの埋め漏れや、フラグを立てない経路が後から増えたときに、
// 片方だけで素通りさせない」ためで（同ファイルのコメント参照）、
// その保険はこちらには無い。
//
// したがってこれは SQL ガードの代わりではなく、それより弱い多層防御の2枚目。
// 唯一の防壁は読み出し口のリポジトリ側で、BuildCompanyBrief の本番呼び出し元3箇所
// （interview_company_context.go / resume_service.go / relation_controller.go）は
// すべて SQL ガード付き（CompanyPublicRepository / CompanyQueryRepository）を経由する。
// ここを置く理由は、brief の読み出し口が shared.CompanyBriefReader インターフェース
// 越しで、フィルタ無しの CompanyRepository を注入しても型が通るため。
//
// data_status='published' を全企業に必須にはしない。draft は自動収集した企業の
// 既定状態でもあり、published だけに絞ると面接の企業選択・履歴書レビューの
// 企業ブリーフがほぼ空になる（guestEntryVisibilityGuard のコメント参照）。
// ゲスト投稿由来かどうかで分けるのが #1203 / #1409 で決めた線。
//
// 停止中（is_active=false）の企業は、ゲスト投稿かどうかに関わらず出さない（SOCAIAGENT-694）。
func briefVisible(c *models.Company) bool {
	if !c.IsActive {
		return false
	}
	if !c.IsGuestEntry {
		return true
	}
	// 管理者が公開したものは出す。
	return c.DataStatus == "published"
}

func trimRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func topWeightLabels(profile *models.CompanyWeightProfile, n int) []string {
	type item struct {
		label string
		score int
	}
	items := []item{
		{"技術志向", profile.TechnicalOrientation},
		{"チームワーク", profile.TeamworkOrientation},
		{"リーダーシップ", profile.LeadershipOrientation},
		{"創造性", profile.CreativityOrientation},
		{"安定志向", profile.StabilityOrientation},
		{"成長志向", profile.GrowthOrientation},
		{"ワークライフバランス", profile.WorkLifeBalance},
		{"チャレンジ", profile.ChallengeSeeking},
		{"細部志向", profile.DetailOrientation},
		{"コミュニケーション", profile.CommunicationSkill},
	}
	// 単純選択ソートで上位 n
	for i := 0; i < len(items); i++ {
		maxIdx := i
		for j := i + 1; j < len(items); j++ {
			if items[j].score > items[maxIdx].score {
				maxIdx = j
			}
		}
		items[i], items[maxIdx] = items[maxIdx], items[i]
	}
	out := make([]string, 0, n)
	for i := 0; i < len(items) && len(out) < n; i++ {
		if items[i].score <= 50 {
			continue
		}
		out = append(out, fmt.Sprintf("%s(%d)", items[i].label, items[i].score))
	}
	return out
}
