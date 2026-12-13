// encrypt-github-tokens は git_hub_profiles.access_token に残った平文の GitHub トークンを、
// TOKEN_ENCRYPTION_KEY で暗号化する移行コマンド（SOCAIAGENT-903）。
//
// 既定は件数の確認だけ（書き込まない）。書き込むには --apply を付ける。
// 平文かどうかは GitHub トークンの接頭辞で判定する。暗号化済みの値は base64 で `_` を含まないため、二重に暗号化しない。
// 1 回のトランザクションで更新し、何度実行しても安全。
//
// 手順（本番の TOKEN_ENCRYPTION_KEY と DB 接続情報を環境変数に入れて実行）:
//
//	go run ./cmd/encrypt-github-tokens           # 件数の確認
//	go run ./cmd/encrypt-github-tokens --apply   # 暗号化して保存
//
// 暗号化できなかった行（接頭辞に合わない値）は件数として表示される。その利用者は GitHub を再連携すれば直る。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"Backend/internal/config"
	"Backend/internal/crypto"

	"github.com/joho/godotenv"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const profileTable = "git_hub_profiles"

// GitHub のトークン接頭辞（gho_ は OAuth、ghu_ は GitHub App ユーザー、github_pat_ などは PAT）。
// base64 の文字集合に `_` は無いので、暗号化済みの値はこの接頭辞に一致しない。
var plaintextTokenPrefixes = []string{"gho_", "ghu_", "ghp_", "ghs_", "ghr_", "github_pat_"}

func isPlaintextGitHubToken(v string) bool {
	for _, p := range plaintextTokenPrefixes {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return false
}

// encryptPlaintextTokens は平文の行を暗号化する。apply が false なら対象の件数を数えるだけ。
// 戻り値は対象（平文）の件数、実際に書いた件数、判定できず触らなかった件数。
// 読んだ後に再連携などで値が変わった行は、読んだ平文を条件にした UPDATE で書かれないため、written に入らない。
func encryptPlaintextTokens(db *gorm.DB, key string, apply bool) (target, written, unknown int, err error) {
	var rows []struct {
		ID          uint
		AccessToken string
	}
	if err := db.Table(profileTable).Select("id", "access_token").Find(&rows).Error; err != nil {
		return 0, 0, 0, fmt.Errorf("トークン一覧の取得に失敗: %w", err)
	}

	type update struct {
		id       uint
		old, enc string
	}
	var updates []update
	for _, r := range rows {
		if !isPlaintextGitHubToken(r.AccessToken) {
			unknown++
			continue
		}
		target++
		if !apply {
			continue
		}
		enc, err := crypto.EncryptToken(r.AccessToken, key)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("暗号化に失敗: id=%d: %w", r.ID, err)
		}
		updates = append(updates, update{id: r.ID, old: r.AccessToken, enc: enc})
	}
	if !apply || len(updates) == 0 {
		return target, 0, unknown, nil
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		for _, u := range updates {
			res := tx.Table(profileTable).Where("id = ? AND access_token = ?", u.id, u.old).Update("access_token", u.enc)
			if res.Error != nil {
				return fmt.Errorf("更新に失敗: id=%d: %w", u.id, res.Error)
			}
			written += int(res.RowsAffected)
		}
		return nil
	})
	if err != nil {
		return 0, 0, 0, err
	}
	return target, written, unknown, nil
}

func main() {
	apply := flag.Bool("apply", false, "指定したときだけ暗号化して保存する（既定は件数の確認のみ）")
	flag.Parse()

	loadEnv()

	key := config.TokenEncryptionKey()
	if key == "" {
		log.Fatal("TOKEN_ENCRYPTION_KEY が未設定です。暗号化の鍵が無いまま実行しません")
	}

	db, err := connectDB()
	if err != nil {
		log.Fatalf("DB接続失敗: %v", err)
	}

	target, written, unknown, err := encryptPlaintextTokens(db, key, *apply)
	if err != nil {
		log.Fatal(err)
	}
	if *apply {
		fmt.Printf("✓ 平文の %d 件のうち %d 件を暗号化しました（読んだ後に再連携・削除などで変わっていたため未変更: %d 件、判定できず未変更: %d 件）\n",
			target, written, target-written, unknown)
		return
	}
	fmt.Printf("平文の %d 件が対象です（判定できず未変更: %d 件）。保存するには --apply を付けてください\n", target, unknown)
}

func loadEnv() {
	if os.Getenv("APP_ENV") == "production" {
		return
	}
	for _, p := range []string{".env", "../.env", "../../.env"} {
		abs, _ := filepath.Abs(p)
		if _, err := os.Stat(abs); err == nil {
			_ = godotenv.Load(abs)
			return
		}
	}
}

func connectDB() (*gorm.DB, error) {
	host := os.Getenv("DB_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "3306"
	}
	user := os.Getenv("DB_USER")
	if user == "" {
		return nil, fmt.Errorf("DB_USER が設定されていません")
	}
	dbname := os.Getenv("DB_NAME")
	if dbname == "" {
		return nil, fmt.Errorf("DB_NAME が設定されていません")
	}
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		user, os.Getenv("DB_PASSWORD"), host, port, dbname)
	// WHERE に平文トークンを入れるため、遅い・失敗した SQL をログに出すときも値は ? のままにする（既定のロガーは値を展開して出す）
	logger := gormlogger.New(log.New(os.Stderr, "\r\n", log.LstdFlags), gormlogger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             gormlogger.Warn,
		ParameterizedQueries: true,
	})
	return gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger})
}
