package repositories

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"Backend/internal/models"
)

// 技術マスターの検索と学生の技術の入れ替えを、実際のマイグレーションを当てた MySQL で流す（SOCAIAGENT-920）。
// sqlmock は SQL を解釈しないため、並び順の CASE・ESCAPE・CHECK 制約はここでしか確かめられない。
func TestTechnologyRepositoryMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "technology_repo_test")
	if err := db.Exec("CREATE TABLE users (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY) ENGINE=InnoDB").Error; err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"20261214130000_create_technologies.up.sql",
		"20261214130100_create_user_technologies.up.sql",
	} {
		sql, err := os.ReadFile("../../migrations/" + f)
		if err != nil {
			t.Fatal(err)
		}
		// golang-migrate は複数文をまとめて流すが、テストの接続は1文ずつしか受けないので分けて流す。
		for _, stmt := range strings.Split(string(sql), ";\n") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if err := db.Exec(stmt).Error; err != nil {
				t.Fatalf("%s の適用に失敗: %v", f, err)
			}
		}
	}
	if err := db.Exec("INSERT INTO users (id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}
	repo := NewTechnologyRepository(db)
	ctx := context.Background()

	names := func(ts []models.Technology) []string {
		out := make([]string, len(ts))
		for i, tc := range ts {
			out[i] = tc.Name
		}
		return out
	}

	t.Run("完全一致 → 前方一致 → 部分一致の順に並べる", func(t *testing.T) {
		got, err := repo.Search(ctx, "go", 10)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"Go", "Google Cloud", "Django", "MongoDB"}
		if !slices.Equal(names(got), want) {
			t.Fatalf("並び = %v, want %v", names(got), want)
		}
	})
	t.Run("完全一致は名前順より先に出す", func(t *testing.T) {
		got, err := repo.Search(ctx, "C", 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 || got[0].Name != "C" {
			t.Fatalf("先頭が C でない: %v", names(got))
		}
	})
	t.Run("別名でも見つかる", func(t *testing.T) {
		got, err := repo.Search(ctx, "golang", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "Go" {
			t.Fatalf("golang で Go だけが返らない: %v", names(got))
		}
	})
	t.Run("記号を含む名前を区別して返す", func(t *testing.T) {
		got, err := repo.Search(ctx, "C#", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "C#" {
			t.Fatalf("C# だけが返らない: %v", names(got))
		}
	})
	t.Run("ワイルドカードは文字どおりに扱う", func(t *testing.T) {
		got, err := repo.Search(ctx, "%", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("%% で全件一致した: %v", names(got))
		}
	})
	t.Run("limit を守る", func(t *testing.T) {
		got, err := repo.Search(ctx, "", 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("件数 = %d, want 3", len(got))
		}
	})

	var goID, pyID uint
	db.Raw("SELECT id FROM technologies WHERE name = 'Go'").Scan(&goID)
	db.Raw("SELECT id FROM technologies WHERE name = 'Python'").Scan(&pyID)

	t.Run("入れ替えると前の登録は残らず、他の学生の登録には触れない", func(t *testing.T) {
		if err := repo.ReplaceForUser(ctx, 2, []models.UserTechnology{{UserID: 2, TechnologyID: goID, Level: 3}}); err != nil {
			t.Fatal(err)
		}
		if err := repo.ReplaceForUser(ctx, 1, []models.UserTechnology{{UserID: 1, TechnologyID: goID, Level: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := repo.ReplaceForUser(ctx, 1, []models.UserTechnology{{UserID: 1, TechnologyID: pyID, Level: 2}}); err != nil {
			t.Fatal(err)
		}
		mine, err := repo.ListForUser(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(mine) != 1 || mine[0].Name != "Python" || mine[0].Level != 2 || mine[0].Category != "language" {
			t.Fatalf("学生1の登録 = %+v", mine)
		}
		other, err := repo.ListForUser(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(other) != 1 || other[0].Name != "Go" || other[0].Level != 3 {
			t.Fatalf("学生2の登録が変わった: %+v", other)
		}
	})
	t.Run("レベルが1〜3以外は DB でも拒否する", func(t *testing.T) {
		err := repo.ReplaceForUser(ctx, 1, []models.UserTechnology{{UserID: 1, TechnologyID: goID, Level: 4}})
		if err == nil {
			t.Fatal("レベル4が保存できた")
		}
		mine, _ := repo.ListForUser(ctx, 1)
		if len(mine) != 1 || mine[0].Name != "Python" {
			t.Fatalf("失敗した入れ替えで前の登録が消えた: %+v", mine)
		}
	})
	t.Run("マスターに無い技術IDは数えない", func(t *testing.T) {
		n, err := repo.CountByIDs(ctx, []uint{goID, 999999})
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("n = %d, want 1", n)
		}
	})
}
