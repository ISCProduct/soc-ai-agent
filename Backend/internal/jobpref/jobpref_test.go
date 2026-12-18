package jobpref

import (
	"Backend/internal/services/company"
	"maps"
	"slices"
	"testing"
)

func TestExtractPrefectures(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"都の付かない東京", "バックエンドの仕事がしたいです。東京で働きたいです。", []string{"東京都"}},
		{"東京都は京都府と取り違えない", "東京都で働きたい", []string{"東京都"}},
		{"京都", "京都で働きたい", []string{"京都府"}},
		{"複数", "大阪か兵庫県が希望", []string{"大阪府", "兵庫県"}},
		{"北海道", "北海道に戻りたい", []string{"北海道"}},
		{"なし", "まだ決めていない", nil},
		// 否定の後ろ文脈が付いた語は拾わない（レビュー指摘）
		{"以外", "東京以外", nil},
		{"嫌", "大阪は嫌、東京がいい", []string{"東京都"}},
		{"ではなく", "東京ではなく大阪", []string{"大阪府"}},
		{"希望しない", "東京都は希望しない。大阪がいい", []string{"大阪府"}},
		{"興味がありません", "東京都には興味がありません", nil},
		{"希望するは拾う", "東京都を希望する", []string{"東京都"}},
		// 大学名・名字は勤務地ではない
		{"大学名", "千葉大学に通っています", nil},
		{"京都大学", "京都大学の学生です", nil},
		{"先生", "山口先生に相談した", nil},
		{"さん", "石川さんの紹介", nil},
		{"県名ありは拾う", "千葉県で働きたい", []string{"千葉県"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractPrefectures(tt.text)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ExtractPrefectures(%q)=%v want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestExtractIndustries(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"SaaS は IT・ソフトウェア", "自社SaaSを作る会社がいい", []string{"IT・ソフトウェア"}},
		{"Web", "Webサービスの会社", []string{"IT・ソフトウェア"}},
		{"金融", "銀行や証券に興味", []string{"金融・保険"}},
		{"なし", "バックエンドの仕事", nil},
		{"福利厚生の社会保険は分野でない", "社会保険が手厚い会社", nil},
		{"人材育成は分野でない", "人材育成に興味", nil},
		{"否定", "金融以外", nil},
		{"職種の回答の Web は分野にしない（呼び出し側で除く）", "金融は苦手、ゲームがいい", []string{"IT・ソフトウェア"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractIndustries(tt.text)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ExtractIndustries(%q)=%v want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestExtractJobCode(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{"バックエンドの仕事がしたいです", "ENG-WEB"},
		{"データ分析の基盤を作りたい", "ENG-DATA"},
		{"プログラミングが好きでエンジニアになりたい", "ENG"},
		{"法人営業", "SALES-B2B"},
		{"営業職", "SALES"},
		{"就活の進め方がわからない", ""},
		{"バックエンドエンジニアになりたい", "ENG-WEB"},
		// 否定の後ろ文脈
		{"営業は向いていない。事務がいい", ""},
		{"エンジニアにはなりたくない", ""},
		// 複数の職種の系統に当たるものは確定させない（従来の職種の質問に回す）
		{"商品開発の営業", ""},
	}
	for _, tt := range tests {
		if got := ExtractJobCode(tt.text); got != tt.want {
			t.Errorf("ExtractJobCode(%q)=%q want %q", tt.text, got, tt.want)
		}
	}
}

func TestIsNoPreference(t *testing.T) {
	for _, s := range []string{"こだわらない", "特にない", "どこでもいい", "まだ決めていない"} {
		if !IsNoPreference(s) {
			t.Errorf("IsNoPreference(%q)=false", s)
		}
	}
	if IsNoPreference("東京ならどこでも") && len(ExtractPrefectures("東京ならどこでも")) == 0 {
		t.Error("前提: 抽出できる語がある")
	}
	if IsNoPreference("東京都") {
		t.Error("東京都 をこだわらないと読んだ")
	}
}

func TestPrefectureOf(t *testing.T) {
	tests := map[string]string{
		"東京都渋谷区": "東京都",
		"京都府京都市": "京都府",
		"大阪市北区":  "大阪府",
		"":       "",
		"本社: 未定": "",
	}
	for in, want := range tests {
		if got := PrefectureOf(in); got != want {
			t.Errorf("PrefectureOf(%q)=%q want %q", in, got, want)
		}
	}
}

func TestEvaluate(t *testing.T) {
	want := Preference{JobCategoryID: 3, Industries: []string{"IT・ソフトウェア"}, Prefectures: []string{"東京都"}}
	tests := []struct {
		name      string
		pref      Preference
		industry  string
		location  string
		hiring    bool
		wantTier  Tier
		wantCheck string
	}{
		{"全部満たす", want, "IT・ソフトウェア", "東京都港区", true, TierMet, "job=met,industry=met,location=met"},
		{"募集が見つからない職種は不明", want, "IT・ソフトウェア", "東京都港区", false, TierUnknown, "job=unknown,industry=met,location=met"},
		{"業界が空は不明", want, "", "東京都港区", true, TierUnknown, "job=met,industry=unknown,location=met"},
		{"その他は不明", want, "その他", "東京都港区", true, TierUnknown, "job=met,industry=unknown,location=met"},
		{"勤務地が違えば条件外（不明より優先）", want, "", "大阪府大阪市", true, TierUnmet, "job=met,industry=unknown,location=unmet"},
		{"業界が違えば条件外", want, "製造業", "東京都", true, TierUnmet, "job=met,industry=unmet,location=met"},
		// 選択肢にない表記（正規化されていない古いデータ）は、違うと断定せず「確かめられない」
		{"選択肢にない業種は不明", want, "情報・通信業", "東京都", true, TierUnknown, "job=met,industry=unknown,location=met"},
		{"選択肢にない業種は不明（部分一致もしない）", want, "IT・ソフトウェア開発", "東京都", true, TierUnknown, "job=met,industry=unknown,location=met"},
		{"希望なしは段を付けない", Preference{}, "製造業", "大阪府", false, TierNone, ""},
		// 分野・勤務地が「こだわらない」なら、職種だけでは段を付けない（従来の志向の近さ＋職種の加点）
		{"職種だけの希望は段を付けない", Preference{JobCategoryID: 3}, "製造業", "大阪府", true, TierNone, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tier, checks := Evaluate(tt.pref, tt.industry, tt.location, tt.hiring)
			if tier != tt.wantTier {
				t.Errorf("tier=%d want %d", tier, tt.wantTier)
			}
			if got := EncodeChecks(checks); got != tt.wantCheck {
				t.Errorf("checks=%q want %q", got, tt.wantCheck)
			}
		})
	}
}

func TestDecodeChecksRoundTrip(t *testing.T) {
	in := []Check{{Item: ItemJob, Status: Met}, {Item: ItemLocation, Status: Unmet}}
	got := DecodeChecks(EncodeChecks(in))
	if !slices.Equal(got, in) {
		t.Fatalf("round trip=%v want %v", got, in)
	}
	if DecodeChecks("") != nil {
		t.Fatal("空は nil")
	}
	// 壊れた値は捨てる（表示に出さない）
	if got := DecodeChecks("job=met,x=y,industry"); !slices.Equal(got, []Check{{Item: ItemJob, Status: Met}}) {
		t.Fatalf("壊れた値=%v", got)
	}
}

// 判定に使った職種 ID・業種・都道府県を、判定と一緒に保存できる形にする（SOCAIAGENT-977）。
func TestEncodeBasis(t *testing.T) {
	both := Preference{JobCategoryID: 12, Industries: []string{"IT・ソフトウェア"}, Prefectures: []string{"東京都"}}
	tests := []struct {
		name     string
		pref     Preference
		industry string
		location string
		want     string
	}{
		{"合う", both, "IT・ソフトウェア", "東京都港区", "job=12,industry=IT・ソフトウェア,location=東京都"},
		{"合わない値も残す", both, "金融・保険", "大阪府大阪市", "job=12,industry=金融・保険,location=大阪府"},
		{"確かめられない項目は値が空", both, "よくわからない業種", "", "job=12,industry=,location="},
		{"職種なしは job=0", Preference{Prefectures: []string{"東京都"}}, "IT・ソフトウェア", "東京都", "job=0,location=東京都"},
		{"段で並べないときは空", Preference{JobCategoryID: 12}, "IT・ソフトウェア", "東京都", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, checks := Evaluate(tt.pref, tt.industry, tt.location, true)
			if got := EncodeBasis(tt.pref, checks); got != tt.want {
				t.Fatalf("basis=%q want %q", got, tt.want)
			}
		})
	}
}

func TestDecodeBasis(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want map[Item]string
	}{
		{"空は nil", "", nil},
		{"往復", "job=12,industry=IT・ソフトウェア,location=東京都", map[Item]string{ItemJob: "12", ItemIndustry: "IT・ソフトウェア", ItemLocation: "東京都"}},
		{"空の値", "job=0,location=", map[Item]string{ItemJob: "0", ItemLocation: ""}},
		{"壊れた要素は捨てる", "job=3,x=y,industry", map[Item]string{ItemJob: "3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecodeBasis(tt.in)
			if (tt.want == nil) != (got == nil) || !maps.Equal(got, tt.want) {
				t.Fatalf("%v want %v", got, tt.want)
			}
		})
	}
}

func TestEnabled(t *testing.T) {
	t.Setenv("MATCHING_PREFERENCE_TIER", "")
	if !Enabled() {
		t.Fatal("既定は有効")
	}
	t.Setenv("MATCHING_PREFERENCE_TIER", "off")
	if Enabled() {
		t.Fatal("off で無効")
	}
}

func TestStoredValues(t *testing.T) {
	if got := JoinStored(nil); got != Any {
		t.Fatalf("空は こだわらない: %q", got)
	}
	if got := SplitStored(Any); got != nil {
		t.Fatalf("こだわらない は指定なし: %v", got)
	}
	if got := SplitStored(JoinStored([]string{"東京都", "大阪府"})); !slices.Equal(got, []string{"東京都", "大阪府"}) {
		t.Fatalf("往復=%v", got)
	}
}

// 分野は companies.industry の選択肢で判定する。選択肢が変わったら、ここも合わせる。
func TestIndustriesAreCompanyIndustryOptions(t *testing.T) {
	for _, ind := range Industries {
		if !slices.Contains(company.IndustryOptions, ind) {
			t.Errorf("%q は companies.industry の選択肢に無い", ind)
		}
	}
	for _, opt := range company.IndustryOptions {
		if opt != "その他" && !slices.Contains(Industries, opt) {
			t.Errorf("選択肢 %q が分野に無い", opt)
		}
	}
}
