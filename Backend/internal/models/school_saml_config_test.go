package models

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

// GORM が作る列名が、マイグレーションの列名と一致すること。
// IdP のように大文字小文字が混ざる名前は、既定の変換だと id_p_… になり、読み取りでは空、保存では
// 「列が無い」エラーになる。DB を模擬するテストでは見つからないので、スキーマの変換を直接確かめる。
func TestSchoolSAMLConfig_ColumnNamesMatchMigration(t *testing.T) {
	s, err := schema.Parse(&SchoolSAMLConfig{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob("../../migrations/*create_school_saml_configs.up.sql")
	if err != nil || len(matches) != 1 {
		t.Fatalf("マイグレーションが1つ見つかりません: %v %v", matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	ddl := string(raw)
	for _, f := range s.Fields {
		if !strings.Contains(ddl, "  "+f.DBName+" ") {
			t.Errorf("フィールド %s の列 %q がマイグレーションにありません", f.Name, f.DBName)
		}
	}
}
