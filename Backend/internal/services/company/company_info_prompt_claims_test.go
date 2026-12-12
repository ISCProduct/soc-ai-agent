package company

import (
	"strings"
	"testing"
)

// SOCAIAGENT-828: 企業プロフィールの AI 取得経路は EDINET に接続していないので、
// プロンプトで「有報（有価証券報告書）に基づく」と断定してはならない。
// 有報の数字は EDINET 取り込み（company_facts, source_type=edinet）経由でのみ扱う。
func TestCompanyInfoPrompts_NoSecuritiesReportClaim(t *testing.T) {
	search, parse := buildCompanyInfoSearchPrompts("テスト社", "")
	for name, p := range map[string]string{"検索": search, "抽出": parse, "スキーマ": companyInfoJSONSchema} {
		t.Run(name, func(t *testing.T) {
			// 否定形（「有報に基づくとは断定しない」）は検索プロンプトの注意書きだけ許す。
			text := strings.ReplaceAll(p, "有価証券報告書に基づくとは断定しないでください（有報の数字は EDINET の取り込み経由でのみ扱います）。", "")
			for _, w := range []string{"有価証券報告書", "有報", "EDINET"} {
				if strings.Contains(text, w) {
					t.Errorf("%q を根拠として要求している:\n%s", w, p)
				}
			}
		})
	}
	if !strings.Contains(search, "断定しないでください") {
		t.Error("検索プロンプトに有報断定の禁止が無い")
	}
}
