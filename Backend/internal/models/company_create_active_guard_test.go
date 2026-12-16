package models_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// 企業を作る箇所（企業名を入れた models.Company のリテラル）が、IsActive を明示していることを確かめる（SOCAIAGENT-959）。
//
// IsActive の gorm の default タグを外したので、書き忘れると Go のゼロ値（false）のまま保存され、
// クロールや gBizINFO で見つけた企業が、エラーも出ずに一覧・検索から消える。
// 無効で作るのが正しい箇所は、IsActive: false と明示する。
func TestCompanyLiteralsWithNameSetIsActive(t *testing.T) {
	root := ".." // internal/
	fset := token.NewFileSet()
	var missing []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || !isCompanyType(lit.Type) {
				return true
			}
			keys := map[string]bool{}
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						keys[id.Name] = true
					}
				}
			}
			if keys["Name"] && !keys["IsActive"] {
				missing = append(missing, fset.Position(lit.Pos()).String())
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range missing {
		t.Errorf("企業名を入れた models.Company のリテラルに IsActive がない（書き忘れると無効の企業で作られる）: %s", m)
	}
}

// isCompanyType は models.Company（models パッケージの中では Company）を指す型の式かを返す。
func isCompanyType(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		return ok && pkg.Name == "models" && t.Sel.Name == "Company"
	case *ast.Ident:
		return t.Name == "Company"
	}
	return false
}
