package houjinbangou

import (
	"sort"
	"strings"
)

// MaxCandidates は管理画面に返す法人番号候補の上限。
const MaxCandidates = 10

// RankCandidates は法人番号の候補を所在地の一致度で並べ、閉鎖済みを除いて最大 MaxCandidates 件に絞る。
// 自動確定には使わない（同名企業の取り違え防止のため、選ぶのは運営）。
// 一致度は 2=都道府県と市区町村が一致 / 1=都道府県のみ一致 / 0=不一致または所在地未登録。
// 同じ一致度では API が返した順（検索の関連順）を保つ。
func RankCandidates(corps []Corporation, locationHint string) []Corporation {
	hint := strings.TrimSpace(locationHint)
	score := func(c Corporation) int {
		if hint == "" {
			return 0
		}
		s := 0
		if p := strings.TrimSpace(c.PrefectureName); p != "" && strings.Contains(hint, p) {
			s = 1
			if city := strings.TrimSpace(c.CityName); city != "" && strings.Contains(hint, city) {
				s = 2
			}
		}
		return s
	}
	var alive []Corporation
	for _, c := range corps {
		if !c.IsClosed() {
			alive = append(alive, c)
		}
	}
	sort.SliceStable(alive, func(i, j int) bool { return score(alive[i]) > score(alive[j]) })
	if len(alive) > MaxCandidates {
		alive = alive[:MaxCandidates]
	}
	return alive
}
