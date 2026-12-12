package models

import "strings"

// IsCorporateNumberResolved は法人番号が確定しているか（13桁の数字）を返す。
// 空・桁違い・数字以外は「未解決」とみなす。検査用数字の検証は houjinbangou.ValidateNumber の役割で、
// ここは「同名・未特定の企業を AI の説明つきで公開しない」ゲートの入口判定だけを持つ。
// 課金企業かどうかなど他の条件は一切見ない（公平性）。
func IsCorporateNumberResolved(corporateNumber string) bool {
	n := strings.TrimSpace(corporateNumber)
	if len(n) != 13 {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// PublicView は学生・教員向けの公開 API に返す企業を作る（SOCAIAGENT-827）。
// 法人番号が未解決なら basic-only にする。社名・所在地・公式サイト・ロゴ・業界・出どころ・
// 法人番号など確認できる範囲だけを残し、AI 補完の説明文・文化・技術・数値・取得メタは空にして BasicOnly=true を立てる。
// 引数は変更しない。企業ポータル（企業自身の編集画面）や管理画面には使わない。
func PublicView(c Company) Company {
	if IsCorporateNumberResolved(c.CorporateNumber) {
		return c
	}
	c.BasicOnly = true
	c.Description = ""
	c.EmployeeCount = 0
	c.EmployeeCountBasis = ""
	c.FoundedYear = 0
	c.Culture = ""
	c.WorkStyle = ""
	c.WelfareDetails = ""
	c.TechStack = ""
	c.InfraStack = ""
	c.CicdTools = ""
	c.DevelopmentStyle = ""
	c.MainBusiness = ""
	c.AverageAge = 0
	c.FemaleRatio = 0
	c.LastModelUsed = ""
	c.LastFetchConfidence = ""
	c.InfoPromptVersion = ""
	return c
}

// PublicViews は PublicView を一覧に適用する。
func PublicViews(cs []Company) []Company {
	out := make([]Company, len(cs))
	for i, c := range cs {
		out[i] = PublicView(c)
	}
	return out
}
