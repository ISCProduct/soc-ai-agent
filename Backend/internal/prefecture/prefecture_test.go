package prefecture

import "testing"

func TestMatches_NormalizesPrefecture(t *testing.T) {
	if !Matches("東京都", "東京") {
		t.Fatal("東京都 と 東京 は一致するべき")
	}
	if !Matches("大阪市北区", "大阪府") {
		t.Fatal("大阪市 と 大阪府 は一致するべき")
	}
	if Matches("北海道", "東京") {
		t.Fatal("別の地域は不一致")
	}
}

func TestExtractHint(t *testing.T) {
	if got := ExtractHint("東京でWebエンジニアとして働きたい"); got != "東京都" {
		t.Fatalf("got %q", got)
	}
	if got := ExtractHint("興味はまだ決まっていない"); got != "" {
		t.Fatalf("勤務地なしなのに %q", got)
	}
	if got := ExtractHint("東京都以外で働きたい"); got != "" {
		t.Fatalf("否定の東京都を拾ってはいけない: %q", got)
	}
	if got := ExtractHint("大阪以外なら東京がいい"); got != "東京都" {
		t.Fatalf("否定されていない東京を拾う: %q", got)
	}
}
