// bind-org-email-domains は、既定組織にいる、学園のメールのドメインの確認済みの利用者を学園へ移す（SOCAIAGENT-988 / J7）。
// 既定は dry-run（件数を出すだけで何も変えない）。-apply を付けたときだけ移す。
// 出力は学園ごとの件数だけ。メールアドレスは出さない。
//
//	go run ./cmd/bind-org-email-domains          # dry-run
//	go run ./cmd/bind-org-email-domains -apply   # 実行
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"Backend/internal/repositories"
	"Backend/internal/services/organization"
	"Backend/internal/services/tenantbinding"

	"github.com/joho/godotenv"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	apply := flag.Bool("apply", false, "実際に移す（付けなければ dry-run）")
	flag.Parse()

	loadEnv()
	db, err := connectDB()
	if err != nil {
		log.Fatalf("DB接続失敗: %v", err)
	}
	binder := tenantbinding.NewBinder(
		organization.NewOrganizationService(repositories.NewOrganizationRepository(db)),
		repositories.NewSchoolRepository(db),
	)
	sum, err := binder.BindDefaultUsers(context.Background(), !*apply)
	printSummary(sum, *apply)
	if err != nil {
		log.Fatalf("途中で止まりました（それまでに移した利用者はそのままです。もう一度走らせると続きから移します）: %v", err)
	}
}

func printSummary(sum tenantbinding.Summary, apply bool) {
	mode := "dry-run（何も変えていません）"
	if apply {
		mode = "実行"
	}
	fmt.Printf("モード: %s\n", mode)
	for _, s := range slices.Sorted(maps.Keys(sum.BySlug)) {
		fmt.Printf("  学園 %s: %d 件\n", s, sum.BySlug[s])
	}
	fmt.Printf("どの学園のドメインでもない: %d 件\n", sum.Skipped)
	fmt.Println("付け替える関連データ（表ごと）:")
	if len(sum.Related) == 0 {
		fmt.Println("  なし")
	}
	for _, table := range slices.Sorted(maps.Keys(sum.Related)) {
		fmt.Printf("  %s: %d 件\n", table, sum.Related[table])
	}
	// api_call_log_daily は24ヶ月より古い明細を畳んで消した合計で、利用者を持たない。付け替えでは触らない
	fmt.Println("作り直す日次集計（api_call_log_daily）: 0 件（畳んだ分は利用者が分からないため元の組織のまま）")
	if apply {
		fmt.Printf("移した: %d 件\n", sum.Moved)
	}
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
	host := getenv("DB_HOST", "localhost")
	port := getenv("DB_PORT", "3306")
	user := os.Getenv("DB_USER")
	dbname := os.Getenv("DB_NAME")
	if user == "" || dbname == "" {
		log.Fatal("DB_USER と DB_NAME を設定してください")
	}
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		user, os.Getenv("DB_PASSWORD"), host, port, dbname)
	return gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
