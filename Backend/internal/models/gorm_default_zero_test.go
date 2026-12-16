package models

import (
	"reflect"
	"strings"
	"testing"
)

// SOCAIAGENT-959・960: false・0 が正当な値の列に GORM の default タグを付けると、
// Create のときゼロ値が既定値に置き換わり、指定した値で保存されない。タグを付け直さないよう固定する。
// 実際に保存して確かめるテストは repositories/gorm_default_zero_mysql_test.go。
func TestGormDefaultTag_ゼロ値が正当な列に付けない(t *testing.T) {
	cases := []struct {
		model  any
		fields []string
	}{
		{Company{}, []string{"IsActive", "IsProvisional"}},
		{CrawlSource{}, []string{"IsActive", "ScheduleDay"}},
		{CompanyWeightProfile{}, []string{
			"TechnicalOrientation", "TeamworkOrientation", "LeadershipOrientation", "CreativityOrientation", "StabilityOrientation",
			"GrowthOrientation", "WorkLifeBalance", "ChallengeSeeking", "DetailOrientation", "CommunicationSkill",
		}},
	}
	for _, c := range cases {
		typ := reflect.TypeOf(c.model)
		for _, name := range c.fields {
			f, ok := typ.FieldByName(name)
			if !ok {
				t.Errorf("%s.%s がない（名前を変えたら、このテストも直すこと）", typ.Name(), name)
				continue
			}
			if strings.Contains(f.Tag.Get("gorm"), "default:") {
				t.Errorf("%s.%s に GORM の default タグがある（%q）。false・0 で作っても既定値で保存されてしまう", typ.Name(), name, f.Tag.Get("gorm"))
			}
		}
	}
}
