package houjinbangou

import "testing"

func TestRankCandidates(t *testing.T) {
	mk := func(num, pref, city, closed string) Corporation {
		return Corporation{CorporateNumber: num, Name: "合成社", PrefectureName: pref, CityName: city, CloseDate: closed}
	}
	t.Run("所在地の一致度で並べ閉鎖は除く", func(t *testing.T) {
		got := RankCandidates([]Corporation{
			mk("1", "大阪府", "大阪市", ""),
			mk("2", "東京都", "渋谷区", ""),
			mk("3", "東京都", "品川区", ""),
			mk("4", "東京都", "渋谷区", "2020-01-01"),
		}, "東京都渋谷区道玄坂1-1")
		want := []string{"2", "3", "1"}
		if len(got) != len(want) {
			t.Fatalf("len=%d want %d", len(got), len(want))
		}
		for i, w := range want {
			if got[i].CorporateNumber != w {
				t.Fatalf("[%d]=%s want %s", i, got[i].CorporateNumber, w)
			}
		}
	})
	t.Run("所在地未登録なら API の順のまま", func(t *testing.T) {
		got := RankCandidates([]Corporation{mk("1", "大阪府", "", ""), mk("2", "東京都", "", "")}, "")
		if got[0].CorporateNumber != "1" || got[1].CorporateNumber != "2" {
			t.Fatalf("順序が変わった: %+v", got)
		}
	})
	t.Run("最大10件", func(t *testing.T) {
		var in []Corporation
		for range 15 {
			in = append(in, mk("1", "東京都", "", ""))
		}
		if n := len(RankCandidates(in, "")); n != MaxCandidates {
			t.Fatalf("len=%d", n)
		}
	})
}
