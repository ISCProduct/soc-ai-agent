package technology

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateItems(t *testing.T) {
	tooMany := make([]Item, MaxUserTechnologies+1)
	for i := range tooMany {
		tooMany[i] = Item{TechnologyID: uint(i + 1), Level: 1}
	}
	atMax := tooMany[:MaxUserTechnologies]

	tests := []struct {
		name    string
		items   []Item
		wantErr string // 空なら成功
	}{
		{"空は全削除として通す", nil, ""},
		{"レベル1〜3は通す", []Item{{1, 1}, {2, 2}, {3, 3}}, ""},
		{"上限ちょうどは通す", atMax, ""},
		{"レベル0は弾く", []Item{{1, 0}}, "レベル"},
		{"レベル4は弾く", []Item{{1, 4}}, "レベル"},
		{"レベル負数は弾く", []Item{{1, -1}}, "レベル"},
		{"技術IDが0は弾く", []Item{{0, 2}}, "技術"},
		{"同じ技術の重複は弾く", []Item{{5, 1}, {5, 2}}, "重複"},
		{"上限を超えたら弾く", tooMany, "まで"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateItems(tt.items)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("エラーにならないはず: %v", err)
				}
				return
			}
			var ve ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError を返すはず: %v", err)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %q, %q を含むはず", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestClampLimit(t *testing.T) {
	tests := []struct {
		name string
		in   int
		want int
	}{
		{"未指定(0)は既定値", 0, DefaultSearchLimit},
		{"負数は既定値", -3, DefaultSearchLimit},
		{"範囲内はそのまま", 7, 7},
		{"上限ちょうどはそのまま", MaxSearchLimit, MaxSearchLimit},
		{"上限超えは上限に丸める", MaxSearchLimit + 1, MaxSearchLimit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClampLimit(tt.in); got != tt.want {
				t.Errorf("ClampLimit(%d) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}
