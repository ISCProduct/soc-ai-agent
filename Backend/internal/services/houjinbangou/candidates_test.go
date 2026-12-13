package houjinbangou

import (
	"slices"
	"testing"
)

func TestRankCandidates(t *testing.T) {
	mk := func(num, pref, city, closed string) Corporation {
		return Corporation{CorporateNumber: num, Name: "合成社", PrefectureName: pref, CityName: city, CloseDate: closed}
	}
	var many []Corporation
	var manyWant []string
	for i := range 15 {
		num := string(rune('a' + i))
		many = append(many, mk(num, "東京都", "", ""))
		if i < MaxCandidates {
			manyWant = append(manyWant, num)
		}
	}
	tests := []struct {
		name     string
		in       []Corporation
		location string
		want     []string
	}{
		{
			name: "所在地の一致度で並べ閉鎖は除く",
			in: []Corporation{
				mk("1", "大阪府", "大阪市", ""),
				mk("2", "東京都", "渋谷区", ""),
				mk("3", "東京都", "品川区", ""),
				mk("4", "東京都", "渋谷区", "2020-01-01"),
			},
			location: "東京都渋谷区道玄坂1-1",
			want:     []string{"2", "3", "1"},
		},
		{
			name:     "所在地未登録なら API の順のまま",
			in:       []Corporation{mk("1", "大阪府", "", ""), mk("2", "東京都", "", "")},
			location: "",
			want:     []string{"1", "2"},
		},
		{name: "最大10件で先頭から", in: many, location: "", want: manyWant},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, c := range RankCandidates(tt.in, tt.location) {
				got = append(got, c.CorporateNumber)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}
