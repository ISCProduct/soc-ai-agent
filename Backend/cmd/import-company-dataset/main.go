// import-company-dataset は、出典付きの企業・関係CSVを環境別DBへ取り込む。
// 既定はdry-run。--apply、バックアップ、本番確認を付けたときだけ書き込む。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"Backend/internal/importbackup"
	"Backend/internal/models"

	mysqldrv "github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

func main() {
	companiesPath := flag.String("companies", "", "企業CSVのパス")
	relationsPath := flag.String("relations", "", "関係CSVのパス")
	target := flag.String("target", "local", "接続先の区分: local | staging | production")
	envFile := flag.String("env-file", "", "環境変数ファイル（staging EC2 host 実行時のみ明示）")
	apply := flag.Bool("apply", false, "DBへ書き込む（省略時はdry-run）")
	backupPath := flag.String("backup", "", "適用前の状態を保存する新規JSONファイル（--apply時に必須）")
	backupS3Key := flag.String("backup-s3-key", "", "適用前backupをS3へ保存する一意なkey（company-data-import-backups/<target>/ 配下）")
	restorePath := flag.String("restore", "", "import backup を条件付きで復元する")
	restoreS3Key := flag.String("restore-s3-key", "", "同じ環境のS3 backup keyから条件付きで復元する")
	allowRemote := flag.Bool("allow-remote", false, "非loopback DBへの書き込みを許可する")
	confirmProduction := flag.Bool("confirm-production", false, "本番DBへの書き込みを明示的に確認する")
	validateOnly := flag.Bool("validate-only", false, "CSV形式だけ確認しDBへ接続しない")
	flag.Parse()
	targetSpecified := false
	flag.Visit(func(parsed *flag.Flag) {
		if parsed.Name == "target" {
			targetSpecified = true
		}
	})
	*target = strings.ToLower(strings.TrimSpace(*target))

	if (*companiesPath == "" && *relationsPath == "" && *restorePath == "" && *restoreS3Key == "") || (*apply && (*restorePath != "" || *restoreS3Key != "")) || ((*restorePath != "" || *restoreS3Key != "") && *apply) {
		log.Fatal("--companies または --relations を指定してください。--apply と --restore は同時に指定できません")
	}
	if *apply && strings.TrimSpace(*backupPath) == "" {
		log.Fatal("--apply には --backup <新しいファイル> が必要です")
	}
	if *apply && (*target == "staging" || *target == "production") && strings.TrimSpace(*backupS3Key) == "" {
		log.Fatal("staging / production の --apply には --backup-s3-key <環境別の一意なkey> が必要です")
	}
	if (*apply || *restorePath != "" || *restoreS3Key != "") && !targetSpecified {
		log.Fatal("書き込み/復元時は --target local|staging|production を明示してください")
	}
	if (*restorePath != "" || *restoreS3Key != "") && (strings.TrimSpace(*backupPath) != "" || strings.TrimSpace(*backupS3Key) != "") {
		log.Fatal("--restore と --backup は同時に指定できません")
	}
	if *restorePath != "" && *restoreS3Key != "" {
		log.Fatal("--restore と --restore-s3-key はどちらか一方だけ指定してください")
	}
	if strings.TrimSpace(*backupS3Key) != "" && !*apply {
		log.Fatal("--backup-s3-key は --apply と同時に指定してください")
	}
	if *validateOnly && (*restorePath != "" || *restoreS3Key != "") {
		log.Fatal("--validate-only と --restore は同時に指定できません")
	}
	if strings.TrimSpace(*envFile) != "" {
		if err := godotenv.Load(*envFile); err != nil {
			log.Fatalf("環境設定ファイルを読み込めません: %v", err)
		}
	} else {
		loadEnv()
	}

	companies, err := loadCompanies(*companiesPath)
	if err != nil {
		log.Fatalf("企業CSV: %v", err)
	}
	relations, skippedRelations, err := loadRelations(*relationsPath)
	if err != nil {
		log.Fatalf("関係CSV: %v", err)
	}
	if *validateOnly {
		fmt.Printf("CSV検証完了: 企業 %d 行 / 確認済み関係 %d 行 / 未確認関係スキップ %d 行\n", len(companies), len(relations), skippedRelations)
		return
	}
	if err := validateTargetEnvironment(*target, os.Getenv("APP_ENV")); err != nil {
		log.Fatal(err)
	}
	if *apply || *restorePath != "" || *restoreS3Key != "" {
		if err := writeTargetAllowed(*target, os.Getenv("APP_ENV"), dbHost(), *allowRemote, *confirmProduction); err != nil {
			log.Fatal(err)
		}
	}
	db, err := connectDB()
	if err != nil {
		log.Fatalf("DB接続失敗: %v", err)
	}
	fmt.Printf("接続先: target=%s host=%s port=%s database=%s APP_ENV=%s\n", *target, dbHost(), dbPort(), os.Getenv("DB_NAME"), os.Getenv("APP_ENV"))
	if *restorePath != "" || *restoreS3Key != "" {
		path := *restorePath
		cleanup := func() {}
		if *restoreS3Key != "" {
			var err error
			path, cleanup, err = importbackup.Download(*restoreS3Key, *target)
			if err != nil {
				log.Fatalf("S3 backupの取得に失敗: %v", err)
			}
		}
		defer cleanup()
		if err := restoreImport(db, path, *target); err != nil {
			cleanup()
			log.Fatalf("復元失敗: %v", err)
		}
		cleanup()
		return
	}

	importID, err := datasetImportID(*target, *companiesPath, *relationsPath)
	if err != nil {
		log.Fatalf("取込データの識別子を作成できません: %v", err)
	}
	plan, err := prepareImport(db, companies, relations, importID)
	if err != nil {
		log.Fatalf("取込計画の作成失敗: %v", err)
	}
	printImportPlan(plan, skippedRelations)
	if !*apply {
		fmt.Println("dry-run のためDBは変更していません。適用する場合は --apply --backup <新しいJSONファイル> を指定してください。")
		return
	}
	if plan.Errors > 0 {
		log.Fatalf("矛盾・不足データが %d 件あるため、全件の適用を中止しました", plan.Errors)
	}
	if len(plan.CompanyCreates)+len(plan.CompanyUpdates)+len(plan.RelationCreates)+len(plan.RelationUpdates) == 0 {
		fmt.Println("変更対象がないため、DBとbackupは変更していません。")
		return
	}
	backup := makeBackup(*target, plan, importID)
	if err := writeNewBackup(*backupPath, backup); err != nil {
		log.Fatalf("backupを書き込めません。DBは変更していません: %v", err)
	}
	if *backupS3Key != "" {
		if err := importbackup.Upload(*backupPath, *backupS3Key, *target); err != nil {
			log.Fatalf("S3へbackupを保存できません。DBは変更していません: %v", err)
		}
	}
	if err := applyImport(db, plan, importID); err != nil {
		log.Fatalf("DB書き込み失敗（トランザクションをロールバックしました）。backup: %s: %v", *backupPath, err)
	}
	fmt.Printf("取込完了: backup=%s\n", *backupPath)
	if *backupS3Key != "" {
		fmt.Printf("S3 backup: s3://%s/%s\n", os.Getenv("AWS_S3_BUCKET"), *backupS3Key)
	}
}

type companyChange struct {
	CorporateNumber     string           `json:"corporate_number"`
	PreserveFingerprint string           `json:"preserve_fingerprint,omitempty"`
	Before              *companySnapshot `json:"before,omitempty"`
	After               companySnapshot  `json:"after"`
	Create              bool             `json:"create"`
}

type companySnapshot struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	Location         string `json:"location"`
	Industry         string `json:"industry"`
	WebsiteURL       string `json:"website_url"`
	MainBusiness     string `json:"main_business"`
	RegistryClosedOn string `json:"registry_closed_on"`
	SourceType       string `json:"source_type"`
	SourceURL        string `json:"source_url"`
	SourceFetchedAt  string `json:"source_fetched_at"`
	IsActive         bool   `json:"is_active"`
	IsProvisional    bool   `json:"is_provisional"`
	DataStatus       string `json:"data_status"`
}

type relationKey struct {
	RelationType string `json:"relation_type"`
	ParentNumber string `json:"parent_corporate_number,omitempty"`
	ChildNumber  string `json:"child_corporate_number,omitempty"`
	FromNumber   string `json:"from_corporate_number,omitempty"`
	ToNumber     string `json:"to_corporate_number,omitempty"`
}

type relationSnapshot struct {
	Description        string `json:"description"`
	Ratio              string `json:"ratio"`
	SourceType         string `json:"source_type"`
	SourceURL          string `json:"source_url"`
	SourceTitle        string `json:"source_title"`
	SourceLocator      string `json:"source_locator"`
	SourceExcerpt      string `json:"source_excerpt"`
	SourceAsOf         string `json:"source_as_of"`
	SourceFetchedAt    string `json:"source_fetched_at"`
	VerificationStatus string `json:"verification_status"`
	IsActive           bool   `json:"is_active"`
}

type relationChange struct {
	Key            relationKey       `json:"key"`
	Before         *relationSnapshot `json:"before,omitempty"`
	After          relationSnapshot  `json:"after"`
	Create         bool              `json:"create"`
	RestoreDeleted bool              `json:"restore_deleted,omitempty"`
}

type importPlan struct {
	CompanyCreates           []companyChange
	CompanyUpdates           []companyChange
	CompanySkipped           int
	CompanyAmbiguousSkipped  []string
	CompanyDeletedSkipped    []string
	RelationCreates          []relationChange
	RelationUpdates          []relationChange
	RelationSkipped          int
	RelationAmbiguousSkipped int
	RelationUnresolved       []relationKey
	RelationConflicts        []relationKey
	Errors                   int
}

type importBackup struct {
	Version   int              `json:"version"`
	Target    string           `json:"target"`
	ImportID  string           `json:"import_id"`
	CreatedAt time.Time        `json:"created_at"`
	Companies []companyChange  `json:"companies"`
	Relations []relationChange `json:"relations"`
}

func loadCompanies(path string) ([]companyRow, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseCompanyCSV(f)
}

func loadRelations(path string) ([]relationRow, int, error) {
	if strings.TrimSpace(path) == "" {
		return nil, 0, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return parseRelationCSV(f)
}

func prepareImport(db *gorm.DB, companies []companyRow, relations []relationRow, importID string) (*importPlan, error) {
	plan := &importPlan{}
	needed := map[string]struct{}{}
	for _, row := range companies {
		needed[row.CorporateNumber] = struct{}{}
	}
	for _, row := range relations {
		for _, num := range relationNumbers(row) {
			needed[num] = struct{}{}
		}
	}
	numbers := make([]string, 0, len(needed))
	for number := range needed {
		numbers = append(numbers, number)
	}
	var existing []models.Company
	if len(numbers) > 0 {
		if err := db.Unscoped().Where("corporate_number IN ?", numbers).Find(&existing).Error; err != nil {
			return nil, err
		}
	}
	byNumber := make(map[string]models.Company, len(existing)+len(companies))
	deletedNumbers := map[string]struct{}{}
	ambiguousNumbers := duplicateCorporateNumbers(existing)
	for _, company := range existing {
		if company.CorporateNumber == "" {
			continue
		}
		if _, ambiguous := ambiguousNumbers[company.CorporateNumber]; ambiguous {
			continue
		}
		if company.DeletedAt.Valid {
			deletedNumbers[company.CorporateNumber] = struct{}{}
			continue
		}
		byNumber[company.CorporateNumber] = company
	}
	for _, row := range companies {
		if _, ambiguous := ambiguousNumbers[row.CorporateNumber]; ambiguous {
			plan.CompanySkipped++
			plan.CompanyAmbiguousSkipped = append(plan.CompanyAmbiguousSkipped, row.CorporateNumber)
			continue
		}
		if _, deleted := deletedNumbers[row.CorporateNumber]; deleted {
			plan.CompanySkipped++
			plan.CompanyDeletedSkipped = append(plan.CompanyDeletedSkipped, row.CorporateNumber)
			continue
		}
		current, found := byNumber[row.CorporateNumber]
		if !found {
			created := companyFromRow(row)
			plan.CompanyCreates = append(plan.CompanyCreates, companyChange{
				CorporateNumber: row.CorporateNumber,
				After:           snapshotCompany(created),
				Create:          true,
			})
			byNumber[row.CorporateNumber] = created
			continue
		}
		if !strings.EqualFold(current.SourceType, row.SourceType) {
			// 公式基本情報が閉鎖を明示した場合、他ソース由来のプロフィール値は保持し、
			// 登記閉鎖日とアクティブ状態だけを更新する。
			if row.IsActive != nil && !*row.IsActive &&
				strings.EqualFold(row.SourceType, "gbizinfo") &&
				isGbizInfoURL(row.SourceURL) && row.RegistryClosedOn != nil &&
				(current.SourceFetchedAt == nil || row.FetchedAt.After(*current.SourceFetchedAt)) {
				updated := current
				updated.IsActive = false
				if row.RegistryClosedOn != nil {
					updated.RegistryClosedOn = row.RegistryClosedOn
				}
				if snapshotCompany(updated) == snapshotCompany(current) {
					plan.CompanySkipped++
					continue
				}
				plan.CompanyUpdates = append(plan.CompanyUpdates, companyChange{
					CorporateNumber:     row.CorporateNumber,
					PreserveFingerprint: companyPreserveFingerprint(current),
					Before:              ptrCompanySnapshot(snapshotCompany(current)),
					After:               snapshotCompany(updated),
				})
				byNumber[row.CorporateNumber] = updated
				continue
			}
			plan.CompanySkipped++
			continue
		}
		if current.SourceFetchedAt != nil && !row.FetchedAt.After(*current.SourceFetchedAt) {
			plan.CompanySkipped++
			continue
		}
		updated := mergeCompanyRow(current, row)
		if snapshotCompany(updated) == snapshotCompany(current) {
			plan.CompanySkipped++
			continue
		}
		plan.CompanyUpdates = append(plan.CompanyUpdates, companyChange{
			CorporateNumber:     row.CorporateNumber,
			PreserveFingerprint: companyPreserveFingerprint(current),
			Before:              ptrCompanySnapshot(snapshotCompany(current)),
			After:               snapshotCompany(updated),
		})
		byNumber[row.CorporateNumber] = updated
	}

	companyIDs := map[uint]string{}
	for number, company := range byNumber {
		if company.ID != 0 {
			companyIDs[company.ID] = number
		}
	}
	var allRelations []models.CompanyRelation
	if len(relations) > 0 && len(companyIDs) > 0 {
		ids := make([]uint, 0, len(companyIDs))
		for id := range companyIDs {
			ids = append(ids, id)
		}
		// 企業候補が数万件になる場合、4列分のIDを1つのIN句へ展開すると
		// MySQLのprepared statement placeholder上限を超える。500件ずつ検索し、
		// 2社が別batchに含まれて同じ関係を複数回取得した場合はIDで重複排除する。
		seenRelationIDs := map[uint]struct{}{}
		const relationLookupBatchSize = 500
		for start := 0; start < len(ids); start += relationLookupBatchSize {
			end := start + relationLookupBatchSize
			if end > len(ids) {
				end = len(ids)
			}
			batch := ids[start:end]
			var batchRelations []models.CompanyRelation
			if err := db.Unscoped().Where("parent_id IN ? OR child_id IN ? OR from_id IN ? OR to_id IN ?", batch, batch, batch, batch).Find(&batchRelations).Error; err != nil {
				return nil, err
			}
			for _, relation := range batchRelations {
				if _, duplicate := seenRelationIDs[relation.ID]; duplicate {
					continue
				}
				seenRelationIDs[relation.ID] = struct{}{}
				allRelations = append(allRelations, relation)
			}
		}
	}
	relationsByKey := make(map[relationKey][]models.CompanyRelation)
	for _, relation := range allRelations {
		key := keyFromModel(relation, companyIDs)
		if key.RelationType != "" {
			relationsByKey[key] = append(relationsByKey[key], relation)
		}
	}
	for _, row := range relations {
		if hasAmbiguousRelationEndpoint(row, ambiguousNumbers) {
			plan.RelationSkipped++
			plan.RelationAmbiguousSkipped++
			continue
		}
		key := keyFromRow(row)
		endpointsExist := true
		for _, number := range relationNumbers(row) {
			if _, ok := byNumber[number]; !ok {
				endpointsExist = false
			}
		}
		if !endpointsExist {
			plan.RelationSkipped++
			plan.RelationUnresolved = append(plan.RelationUnresolved, key)
			continue
		}
		matches := relationsByKey[key]
		if len(matches) > 1 {
			plan.RelationSkipped++
			plan.RelationConflicts = append(plan.RelationConflicts, key)
			continue
		}
		if len(matches) == 0 {
			plan.RelationCreates = append(plan.RelationCreates, relationChange{Key: key, After: snapshotRelation(relationFromRow(row)), Create: true})
			continue
		}
		current := matches[0]
		if current.DeletedAt.Valid {
			if current.DataImportRestoreEligible && current.DataImportID == importID {
				incoming := snapshotRelation(relationFromRow(row))
				if snapshotRelation(current) == incoming {
					plan.RelationCreates = append(plan.RelationCreates, relationChange{Key: key, After: incoming, Create: true, RestoreDeleted: true})
					continue
				}
			}
			plan.RelationSkipped++
			continue
		}
		if current.SourceFetchedAt != nil && !row.FetchedAt.After(*current.SourceFetchedAt) {
			plan.RelationSkipped++
			continue
		}
		updated := mergeRelationRow(current, row)
		plan.RelationUpdates = append(plan.RelationUpdates, relationChange{
			Key:    key,
			Before: ptrRelationSnapshot(snapshotRelation(current)),
			After:  snapshotRelation(updated),
		})
	}
	return plan, nil
}

func duplicateCorporateNumbers(companies []models.Company) map[string]struct{} {
	counts := make(map[string]int, len(companies))
	for _, company := range companies {
		if company.CorporateNumber != "" {
			counts[company.CorporateNumber]++
		}
	}
	duplicates := make(map[string]struct{})
	for number, count := range counts {
		if count > 1 {
			duplicates[number] = struct{}{}
		}
	}
	return duplicates
}

func hasAmbiguousRelationEndpoint(row relationRow, ambiguous map[string]struct{}) bool {
	for _, number := range relationNumbers(row) {
		if _, found := ambiguous[number]; found {
			return true
		}
	}
	return false
}

func applyImport(db *gorm.DB, plan *importPlan, importID string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		companyIDs := map[string]uint{}
		const companyBatchSize = 500
		for start := 0; start < len(plan.CompanyCreates); start += companyBatchSize {
			end := start + companyBatchSize
			if end > len(plan.CompanyCreates) {
				end = len(plan.CompanyCreates)
			}
			changes := plan.CompanyCreates[start:end]
			numbers := make([]string, 0, len(changes))
			for _, change := range changes {
				numbers = append(numbers, change.CorporateNumber)
			}
			var matching []models.Company
			if err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("corporate_number IN ?", numbers).Find(&matching).Error; err != nil {
				return err
			}
			if len(matching) > 0 {
				return fmt.Errorf("企業 %s がdry-run後に作成されたため全件を中止", matching[0].CorporateNumber)
			}
			companies := make([]models.Company, len(changes))
			for i, change := range changes {
				companies[i] = companyFromSnapshot(change.After)
				companies[i].CorporateNumber = change.CorporateNumber
			}
			if err := tx.CreateInBatches(&companies, companyBatchSize).Error; err != nil {
				return fmt.Errorf("企業 %s-%s の一括作成に失敗: %w", changes[0].CorporateNumber, changes[len(changes)-1].CorporateNumber, err)
			}
			closedCompanyIDs := make([]uint, 0, len(changes))
			for i, change := range changes {
				companyIDs[change.CorporateNumber] = companies[i].ID
				if !change.After.IsActive {
					closedCompanyIDs = append(closedCompanyIDs, companies[i].ID)
				}
			}
			if len(closedCompanyIDs) > 0 {
				if err := tx.Model(&models.Company{}).Where("id IN ?", closedCompanyIDs).UpdateColumn("is_active", false).Error; err != nil {
					return fmt.Errorf("閉鎖企業 %d 件を非アクティブにできません: %w", len(closedCompanyIDs), err)
				}
			}
		}
		for _, change := range plan.CompanyUpdates {
			var company models.Company
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("corporate_number = ?", change.CorporateNumber).First(&company).Error; err != nil {
				return err
			}
			if snapshotCompany(company) != *change.Before || companyPreserveFingerprint(company) != change.PreserveFingerprint {
				return fmt.Errorf("企業 %s がdry-run後に変更されたため全件を中止", change.CorporateNumber)
			}
			applyCompanySnapshot(&company, change.After)
			if err := tx.Save(&company).Error; err != nil {
				return err
			}
			companyIDs[change.CorporateNumber] = company.ID
		}
		relationChanges := append(append([]relationChange{}, plan.RelationCreates...), plan.RelationUpdates...)
		neededNumbers := map[string]struct{}{}
		for _, change := range relationChanges {
			for _, number := range relationNumbersForKey(change.Key) {
				if number != "" {
					neededNumbers[number] = struct{}{}
				}
			}
		}
		numbers := make([]string, 0, len(neededNumbers))
		for number := range neededNumbers {
			numbers = append(numbers, number)
		}
		var existing []models.Company
		if len(numbers) > 0 {
			if err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("corporate_number IN ?", numbers).Find(&existing).Error; err != nil {
				return err
			}
		}
		seenNumbers := map[string]struct{}{}
		for _, company := range existing {
			if _, duplicate := seenNumbers[company.CorporateNumber]; duplicate {
				return fmt.Errorf("dry-run後に法人番号 %s の企業が複数になったため全件を中止", company.CorporateNumber)
			}
			seenNumbers[company.CorporateNumber] = struct{}{}
			if company.DeletedAt.Valid {
				return fmt.Errorf("企業 %s が論理削除済みのため関係の取込を中止", company.CorporateNumber)
			}
			if _, ok := companyIDs[company.CorporateNumber]; !ok {
				companyIDs[company.CorporateNumber] = company.ID
			}
		}
		for _, change := range relationChanges {
			parentID, childID, fromID, toID, err := resolveRelationIDs(change.Key, companyIDs)
			if err != nil {
				return err
			}
			query := relationQuery(tx.Unscoped(), change.Key, parentID, childID, fromID, toID)
			var current models.CompanyRelation
			err = query.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current).Error
			if change.RestoreDeleted {
				if err != nil {
					return fmt.Errorf("復元対象の関係 %s を再取得できません: %w", change.Key.RelationType, err)
				}
				if !current.DeletedAt.Valid || !current.DataImportRestoreEligible || current.DataImportID != importID || snapshotRelation(current) != change.After {
					return fmt.Errorf("関係 %s の復元状態がdry-run後に変わったため全件を中止", change.Key.RelationType)
				}
				applyRelationSnapshot(&current, change.After)
				current.DeletedAt = gorm.DeletedAt{}
				current.DataImportRestoreEligible = false
				if err := tx.Unscoped().Save(&current).Error; err != nil {
					return err
				}
				continue
			}
			if change.Create {
				if err == nil {
					return fmt.Errorf("関係 %s がdry-run後に作成されたため全件を中止", change.Key.RelationType)
				}
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				relation := relationFromSnapshot(change.Key, change.After, parentID, childID, fromID, toID)
				relation.DataImportID = importID
				if err := tx.Create(&relation).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if current.DeletedAt.Valid {
				return fmt.Errorf("関係 %s がdry-run後に削除されたため全件を中止", change.Key.RelationType)
			}
			if snapshotRelation(current) != *change.Before {
				return fmt.Errorf("関係 %s がdry-run後に変更されたため全件を中止", change.Key.RelationType)
			}
			applyRelationSnapshot(&current, change.After)
			if err := tx.Save(&current).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func makeBackup(target string, plan *importPlan, importID string) importBackup {
	backup := importBackup{Version: 3, Target: target, ImportID: importID, CreatedAt: time.Now().UTC()}
	backup.Companies = append(backup.Companies, plan.CompanyCreates...)
	backup.Companies = append(backup.Companies, plan.CompanyUpdates...)
	backup.Relations = append(backup.Relations, plan.RelationCreates...)
	backup.Relations = append(backup.Relations, plan.RelationUpdates...)
	return backup
}

func writeNewBackup(path string, backup importBackup) error {
	b, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > importbackup.MaxBytes {
		return fmt.Errorf("backupがサイズ上限を超えています。DBは変更していません")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(b); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func restoreImport(db *gorm.DB, path, target string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() > importbackup.MaxBytes {
		return fmt.Errorf("backupがサイズ上限を超えています")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var backup importBackup
	if err := json.NewDecoder(io.LimitReader(f, 256<<20)).Decode(&backup); err != nil {
		return err
	}
	if backup.Version != 1 && backup.Version != 2 && backup.Version != 3 {
		return fmt.Errorf("未対応のbackup versionです")
	}
	if backup.Target != target {
		return fmt.Errorf("backupの対象環境と現在の--targetが一致しません")
	}
	skippedNewCompanies := 0
	err = db.Transaction(func(tx *gorm.DB) error {
		for i := len(backup.Relations) - 1; i >= 0; i-- {
			change := backup.Relations[i]
			ids, err := companyIDsForKey(tx, change.Key)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("関係 %s の端点読み込みに失敗: %w", change.Key.RelationType, err)
			}
			query := relationQuery(tx.Unscoped(), change.Key, ids[0], ids[1], ids[2], ids[3])
			var current models.CompanyRelation
			if err := query.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("関係 %s の復元前読み込みに失敗: %w", change.Key.RelationType, err)
			}
			if current.DeletedAt.Valid || snapshotRelation(current) != change.After {
				continue
			}
			if change.Before == nil {
				if backup.Version < 3 || backup.ImportID == "" || current.DataImportID != backup.ImportID {
					continue
				}
				current.DataImportRestoreEligible = true
				if err := tx.Save(&current).Error; err != nil {
					return err
				}
				if err := tx.Delete(&current).Error; err != nil {
					return err
				}
			} else {
				applyRelationSnapshot(&current, *change.Before)
				if err := tx.Save(&current).Error; err != nil {
					return err
				}
			}
		}
		for i := len(backup.Companies) - 1; i >= 0; i-- {
			change := backup.Companies[i]
			var current models.Company
			if change.Before == nil {
				// 新規企業は取込後に募集や関係など別データが追加されることがある。
				// 企業行だけのbackupでは関連データまで含めた未変更を証明できないため削除しない。
				skippedNewCompanies++
				continue
			}
			if err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("corporate_number = ?", change.CorporateNumber).First(&current).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("企業 %s の復元前読み込みに失敗: %w", change.CorporateNumber, err)
			}
			if current.DeletedAt.Valid || snapshotCompany(current) != change.After || change.PreserveFingerprint == "" || companyPreserveFingerprint(current) != change.PreserveFingerprint {
				continue
			}
			applyCompanySnapshot(&current, *change.Before)
			if err := tx.Save(&current).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && skippedNewCompanies > 0 {
		fmt.Printf("復元で削除を見送った新規企業: %d 件（関連データ保護のため残しています）\n", skippedNewCompanies)
	}
	return err
}

func printImportPlan(plan *importPlan, skippedUnverified int) {
	fmt.Printf("取込計画: 企業 新規%d / 更新%d / スキップ%d（法人番号重複%d / 論理削除済み%d）; 関係 新規%d / 更新%d / スキップ%d（曖昧端点%d / 端点未登録%d / 既存重複%d） / 未確認スキップ%d / 企業矛盾%d\n",
		len(plan.CompanyCreates), len(plan.CompanyUpdates), plan.CompanySkipped, len(plan.CompanyAmbiguousSkipped), len(plan.CompanyDeletedSkipped),
		len(plan.RelationCreates), len(plan.RelationUpdates), plan.RelationSkipped, plan.RelationAmbiguousSkipped, len(plan.RelationUnresolved), len(plan.RelationConflicts), skippedUnverified, plan.Errors)
	for _, number := range plan.CompanyAmbiguousSkipped {
		fmt.Printf("企業行をスキップ（DBに同じ法人番号が複数）: %s\n", number)
	}
	for _, number := range plan.CompanyDeletedSkipped {
		fmt.Printf("企業行をスキップ（既存企業が論理削除済み）: %s\n", number)
	}
	for _, key := range plan.RelationUnresolved {
		first, second := key.ParentNumber, key.ChildNumber
		if first == "" {
			first, second = key.FromNumber, key.ToNumber
		}
		fmt.Printf("関係端点未登録のためスキップ: type=%s endpoints=%s -> %s\n", key.RelationType, first, second)
	}
	for _, key := range plan.RelationConflicts {
		first, second := key.ParentNumber, key.ChildNumber
		if first == "" {
			first, second = key.FromNumber, key.ToNumber
		}
		fmt.Printf("関係重複: type=%s endpoints=%s -> %s\n", key.RelationType, first, second)
	}
}

func loadEnv() {
	if os.Getenv("APP_ENV") == "production" || os.Getenv("APP_ENV") == "staging" {
		return
	}
	for _, path := range []string{".env", "../.env", "../../.env"} {
		if absolute, err := filepath.Abs(path); err == nil {
			if _, err := os.Stat(absolute); err == nil {
				_ = godotenv.Load(absolute)
				return
			}
		}
	}
}

func connectDB() (*gorm.DB, error) {
	user, dbName := os.Getenv("DB_USER"), os.Getenv("DB_NAME")
	if user == "" || dbName == "" {
		return nil, fmt.Errorf("DB_USER / DB_NAME が設定されていません")
	}
	config := mysqldrv.NewConfig()
	config.User, config.Passwd = user, os.Getenv("DB_PASSWORD")
	config.Net, config.Addr, config.DBName = "tcp", net.JoinHostPort(dbHost(), dbPort()), dbName
	config.ParseTime, config.Loc = true, time.Local
	config.Params = map[string]string{"charset": "utf8mb4"}
	return gorm.Open(mysql.Open(config.FormatDSN()), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
}

func dbHost() string {
	if host := os.Getenv("DB_HOST"); host != "" {
		return host
	}
	return "localhost"
}

func dbPort() string {
	if port := os.Getenv("DB_PORT"); port != "" {
		return port
	}
	return "3306"
}
