// matching-exclusion-report は、未検証（AI 推定のみ）企業の除外（SOCAIAGENT-829）が、
// 有効化したときに何件を推薦から外すかを、件数だけで出す。
//
// 読み取り専用（セッションを READ ONLY にして接続する）。企業名・ID は出さない。
// 接続先は DB_HOST / DB_PORT / DB_USER / DB_PASSWORD / DB_NAME（SSM のポートフォワード越しでよい）。
//
//	cd Backend && go run ./cmd/matching-exclusion-report
//
// 出力の数字だけを共有する。パスワードや接続の値は共有しない。
package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	mysqldrv "github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"Backend/internal/models"
	"Backend/internal/services/matching"
)

func main() {
	loadEnv()
	db, err := connectDB()
	if err != nil {
		log.Fatalf("接続できません: %v", err)
	}
	host := os.Getenv("DB_HOST")
	if host == "" {
		host = "localhost"
	}
	fmt.Printf("接続先: host=%s db=%s（読み取り専用）\n", host, os.Getenv("DB_NAME"))

	var plan matching.ExclusionPlan
	err = db.Connection(func(tx *gorm.DB) error {
		if err := tx.Exec("SET SESSION TRANSACTION READ ONLY").Error; err != nil {
			return fmt.Errorf("読み取り専用にできません: %w", err)
		}
		// マッチング本体（FindAllPublished）と同じ公開条件
		var companies []models.Company
		if err := tx.Select("id", "source_type", "registry_status").
			Where("is_active = ? AND data_status = ?", true, "published").Find(&companies).Error; err != nil {
			return err
		}
		var ids []uint
		if err := tx.Raw(`SELECT DISTINCT company_id FROM company_weight_profiles WHERE job_position_id IS NULL`).Scan(&ids).Error; err != nil {
			return err
		}
		profiles := make(map[uint]*models.CompanyWeightProfile, len(ids))
		for _, id := range ids {
			profiles[id] = &models.CompanyWeightProfile{CompanyID: id}
		}
		// 有効かどうかによらず見積もるため enabled=true で計算する
		plan = matching.PlanExclusion(companies, profiles, true)
		return nil
	})
	if err != nil {
		log.Fatalf("集計に失敗しました: %v", err)
	}
	printReport(plan)
}

func printReport(p matching.ExclusionPlan) {
	pct := func(n, d int) float64 {
		if d == 0 {
			return 0
		}
		return float64(n) / float64(d) * 100
	}
	fmt.Printf("公開企業: %d 件（プロファイルあり %d 件）\n", p.Total, p.WithProfile)
	fmt.Printf("除外対象（未検証）: %d 件（公開企業の %.1f%%）\n", p.Unverified, pct(p.Unverified, p.Total))
	fmt.Printf("  うちプロファイルあり（= 推薦から外れる）: %d 件（プロファイルあり企業の %.1f%%）\n",
		p.UnverifiedWithProfile, pct(p.UnverifiedWithProfile, p.WithProfile))
	// source_type は最後の取得元で上書きされるので、公的な情報から取り込んだ企業も補完で未検証になる（SOCAIAGENT-1037）
	fmt.Printf("  うち登記照合済み（registry_status = verified）: %d 件\n", p.UnverifiedRegistryVerified)
	fmt.Printf("除外後に残る推薦候補: %d 件\n", p.CandidatesAfter)
	fmt.Println("除外対象の source_type 別内訳:")
	keys := make([]string, 0, len(p.BySource))
	for k := range p.BySource {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Printf("  %-24s %d 件\n", k, p.BySource[k])
	}
	if p.Applied {
		fmt.Println("判定: 有効化すると除外が適用される（安全弁の下限を満たす）")
	} else {
		fmt.Println("判定: 残る候補が安全弁の下限未満のため、有効にしても除外は適用されない（従来どおり）")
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
	user, dbname := os.Getenv("DB_USER"), os.Getenv("DB_NAME")
	if user == "" || dbname == "" {
		return nil, errors.New("DB_USER / DB_NAME が設定されていません")
	}
	host, port := os.Getenv("DB_HOST"), os.Getenv("DB_PORT")
	if host == "" {
		host = "localhost"
	}
	if port == "" {
		port = "3306"
	}
	cfg := mysqldrv.NewConfig()
	cfg.User, cfg.Passwd = user, os.Getenv("DB_PASSWORD")
	cfg.Net, cfg.Addr, cfg.DBName = "tcp", net.JoinHostPort(host, port), dbname
	cfg.ParseTime, cfg.Loc = true, time.Local
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	return gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{})
}
