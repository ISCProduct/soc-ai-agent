package companyfetch

import "testing"

// SOCAIAGENT-1002: 企業が自分で入れた公式サイトURL（以前の記録の portal）は、AI・サイト抽出・gBiz で置き換えない。
func TestFieldSourceMayReplace_ポータルのURLは置き換えない(t *testing.T) {
	for _, src := range []string{FieldSrcGBiz, FieldSrcSite, FieldSrcAI} {
		if FieldSourceMayReplace(FieldWebsiteURL, FieldSrcPortal, src) {
			t.Errorf("%s がポータルのURLを置き換えられる", src)
		}
	}
}

// SOCAIAGENT-1002: 求人サイト由来の公式サイトURL（job_site）は、空・AI 推定・前回の求人サイトの値だけを置き換える。
// 出所の無い既存の値（管理者の手入力・旧データ）とポータル・公的ソースの値は置き換えない。
func TestTakeFieldSource_求人サイトのURL(t *testing.T) {
	tests := []struct {
		name     string
		cur      string
		curEmpty bool
		want     bool
	}{
		{"値が空", "", true, true},
		{"AI 推定", FieldSrcAI, false, true},
		{"前回の求人サイト", FieldSrcJobSite, false, true},
		{"出所の無い既存の値", "", false, false},
		{"企業の自己申告", FieldSrcCompany, false, false},
		{"ポータル（以前の記録）", FieldSrcPortal, false, false},
		{"職員の確定保存", FieldSrcManualConfirm, false, false},
		{"gBizINFO", FieldSrcGBiz, false, false},
		{"公式サイトから抽出", FieldSrcSite, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sources := map[string]string{}
			if tt.cur != "" {
				sources[FieldWebsiteURL] = tt.cur
			}
			got, ok := TakeFieldSource(sources, FieldWebsiteURL, FieldSrcJobSite, tt.curEmpty)
			if ok != tt.want {
				t.Fatalf("ok = %v, want %v", ok, tt.want)
			}
			want := tt.cur
			if tt.want {
				want = FieldSrcJobSite
			}
			if got[FieldWebsiteURL] != want {
				t.Errorf("出所 = %q, want %q", got[FieldWebsiteURL], want)
			}
		})
	}
	if got, ok := TakeFieldSource(nil, FieldWebsiteURL, FieldSrcJobSite, true); !ok || got[FieldWebsiteURL] != FieldSrcJobSite {
		t.Errorf("出所の記録が無い会社に入れられない: %v %v", got, ok)
	}
}

// 職員の確定保存の公式サイトURL（manual_confirm）は、AI・サイト抽出・求人サイトで置き換えない（管理画面の手入力と同じ強さ）。
func TestFieldSourceMayReplace_確定保存のURLは置き換えない(t *testing.T) {
	for _, src := range []string{FieldSrcGBiz, FieldSrcSite, FieldSrcJobSite, FieldSrcAI} {
		if FieldSourceMayReplace(FieldWebsiteURL, FieldSrcManualConfirm, src) {
			t.Errorf("%s が確定保存のURLを置き換えられる", src)
		}
	}
}

// 法人番号・EDINET 由来の公式サイトURLも gBizINFO と同じく、サイト抽出・求人サイト・AI では置き換えない
// （IR の取り込みは両者を公的な出所とみなす。表に無いと「表に無い出所」として置き換えを許してしまう）。
func TestFieldSourceMayReplace_法人番号とEDINETのURLは置き換えない(t *testing.T) {
	for _, cur := range []string{FieldSrcHoujin, FieldSrcEDINET} {
		for _, src := range []string{FieldSrcSite, FieldSrcJobSite, FieldSrcAI} {
			if FieldSourceMayReplace(FieldWebsiteURL, cur, src) {
				t.Errorf("%s が %s のURLを置き換えられる", src, cur)
			}
		}
		if _, ok := TakeFieldSource(map[string]string{FieldWebsiteURL: cur}, FieldWebsiteURL, FieldSrcJobSite, false); ok {
			t.Errorf("求人サイトが %s のURLを置き換えられる", cur)
		}
	}
}
