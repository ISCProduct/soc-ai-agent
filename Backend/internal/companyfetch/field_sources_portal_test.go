package companyfetch

import "testing"

// SOCAIAGENT-1002: 企業が自分で入れた公式サイトURL（portal）は、AI・サイト抽出・gBiz で置き換えない。
func TestFieldSourceMayReplace_ポータルのURLは置き換えない(t *testing.T) {
	for _, src := range []string{FieldSrcGBiz, FieldSrcSite, FieldSrcAI} {
		if FieldSourceMayReplace(FieldWebsiteURL, FieldSrcPortal, src) {
			t.Errorf("%s がポータルのURLを置き換えられる", src)
		}
	}
}
