package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func writeTargetAllowed(target, appEnv, host string, allowRemote, confirmProduction bool) error {
	target = strings.ToLower(strings.TrimSpace(target))
	appEnv = strings.ToLower(strings.TrimSpace(appEnv))
	if err := validateTargetEnvironment(target, appEnv); err != nil {
		return err
	}
	isLoopback := strings.EqualFold(host, "localhost")
	if ip := netParseIP(host); ip {
		isLoopback = true
	}
	if !isLoopback && !allowRemote {
		return fmt.Errorf("non-loopback database writes require --allow-remote")
	}
	if target == "production" && !confirmProduction {
		return fmt.Errorf("production writes require --confirm-production")
	}
	return nil
}

func validateTargetEnvironment(target, appEnv string) error {
	target = strings.ToLower(strings.TrimSpace(target))
	appEnv = strings.ToLower(strings.TrimSpace(appEnv))
	if target != "local" && target != "staging" && target != "production" {
		return fmt.Errorf("target must be local, staging, or production")
	}
	if target == "local" && (appEnv == "local" || appEnv == "development" || appEnv == "dev" || appEnv == "test") || target == appEnv {
		return nil
	}
	return fmt.Errorf("target does not match APP_ENV")
}

func datasetImportID(target, companiesPath, relationsPath string) (string, error) {
	hash := sha256.New()
	_, _ = io.WriteString(hash, strings.ToLower(strings.TrimSpace(target))+"\x00")
	for _, path := range []string{companiesPath, relationsPath} {
		if path == "" {
			_, _ = io.WriteString(hash, "\x00")
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		_, _ = io.WriteString(hash, "\x00")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func netParseIP(host string) bool {
	parsed := net.ParseIP(host)
	return parsed != nil && parsed.IsLoopback()
}

func companyFromRow(row companyRow) models.Company {
	fetched := row.FetchedAt
	isActive := true
	if row.IsActive != nil {
		isActive = *row.IsActive
	}
	return models.Company{
		Name:             row.Name,
		Description:      row.Description,
		Location:         row.Location,
		Industry:         row.Industry,
		WebsiteURL:       row.WebsiteURL,
		RegistryClosedOn: row.RegistryClosedOn,
		MainBusiness:     row.MainBusiness,
		CorporateNumber:  row.CorporateNumber,
		SourceType:       row.SourceType,
		SourceURL:        row.SourceURL,
		SourceFetchedAt:  &fetched,
		IsActive:         isActive,
		IsProvisional:    true,
		DataStatus:       "draft",
		RegistryStatus:   models.RegistryStatusUnverified,
	}
}

func mergeCompanyRow(current models.Company, row companyRow) models.Company {
	if row.Name != "" {
		current.Name = row.Name
	}
	if row.Description != "" {
		current.Description = row.Description
	}
	if row.Location != "" {
		current.Location = row.Location
	}
	if row.Industry != "" {
		current.Industry = row.Industry
	}
	if row.WebsiteURL != "" {
		current.WebsiteURL = row.WebsiteURL
	}
	if row.RegistryClosedOn != nil {
		current.RegistryClosedOn = row.RegistryClosedOn
	}
	if row.IsActive != nil {
		current.IsActive = *row.IsActive
	}
	if row.MainBusiness != "" {
		current.MainBusiness = row.MainBusiness
	}
	current.SourceType = row.SourceType
	current.SourceURL = row.SourceURL
	fetched := row.FetchedAt
	current.SourceFetchedAt = &fetched
	return current
}

func snapshotCompany(c models.Company) companySnapshot {
	return companySnapshot{
		Name:             c.Name,
		Description:      c.Description,
		Location:         c.Location,
		Industry:         c.Industry,
		WebsiteURL:       c.WebsiteURL,
		RegistryClosedOn: formatDate(c.RegistryClosedOn),
		MainBusiness:     c.MainBusiness,
		SourceType:       c.SourceType,
		SourceURL:        c.SourceURL,
		SourceFetchedAt:  formatTime(c.SourceFetchedAt),
		IsActive:         c.IsActive,
		IsProvisional:    c.IsProvisional,
		DataStatus:       c.DataStatus,
	}
}

// companyPreserveFingerprint covers every company field the CSV importer does not own.
// UpdatedAt is deliberately excluded because GORM changes it during an import write.
func companyPreserveFingerprint(c models.Company) string {
	preserved := struct {
		ID                   uint
		NameReading          string
		NameReadingSource    string
		NameReadingSourceURL string
		EmployeeCount        int
		EmployeeCountBasis   string
		FoundedYear          int
		LogoURL              string
		CorporateNumber      string
		CorporateKind        string
		RegistryCheckedAt    *time.Time
		RegistryStatus       string
		IsGuestEntry         bool
		GBizLastSyncedAt     *time.Time
		GBizSyncStatus       string
		GBizSyncMessage      string
		InfoFetchedAt        *time.Time
		JobsFetchedAt        *time.Time
		TechFetchedAt        *time.Time
		RelationsFetchedAt   *time.Time
		LastModelUsed        string
		LastFetchConfidence  string
		InfoPromptVersion    string
		Culture              string
		WorkStyle            string
		WelfareDetails       string
		TechStack            string
		InfraStack           string
		CicdTools            string
		DevelopmentStyle     string
		AverageAge           float64
		FemaleRatio          float64
		IsVerified           bool
		CreatedAt            time.Time
	}{
		ID: c.ID, NameReading: c.NameReading, NameReadingSource: c.NameReadingSource,
		NameReadingSourceURL: c.NameReadingSourceURL, EmployeeCount: c.EmployeeCount,
		EmployeeCountBasis: c.EmployeeCountBasis, FoundedYear: c.FoundedYear, LogoURL: c.LogoURL,
		CorporateNumber: c.CorporateNumber, CorporateKind: c.CorporateKind, RegistryCheckedAt: c.RegistryCheckedAt,
		RegistryStatus: c.RegistryStatus, IsGuestEntry: c.IsGuestEntry, GBizLastSyncedAt: c.GBizLastSyncedAt,
		GBizSyncStatus: c.GBizSyncStatus, GBizSyncMessage: c.GBizSyncMessage, InfoFetchedAt: c.InfoFetchedAt,
		JobsFetchedAt: c.JobsFetchedAt, TechFetchedAt: c.TechFetchedAt, RelationsFetchedAt: c.RelationsFetchedAt,
		LastModelUsed: c.LastModelUsed, LastFetchConfidence: c.LastFetchConfidence, InfoPromptVersion: c.InfoPromptVersion,
		Culture: c.Culture, WorkStyle: c.WorkStyle, WelfareDetails: c.WelfareDetails, TechStack: c.TechStack,
		InfraStack: c.InfraStack, CicdTools: c.CicdTools, DevelopmentStyle: c.DevelopmentStyle,
		AverageAge: c.AverageAge, FemaleRatio: c.FemaleRatio, IsVerified: c.IsVerified, CreatedAt: c.CreatedAt,
	}
	encoded, _ := json.Marshal(preserved)
	checksum := sha256.Sum256(encoded)
	return hex.EncodeToString(checksum[:])
}

func companyFromSnapshot(s companySnapshot) models.Company {
	return models.Company{
		Name:             s.Name,
		Description:      s.Description,
		Location:         s.Location,
		Industry:         s.Industry,
		WebsiteURL:       s.WebsiteURL,
		RegistryClosedOn: parseDatePointer(s.RegistryClosedOn),
		MainBusiness:     s.MainBusiness,
		SourceType:       s.SourceType,
		SourceURL:        s.SourceURL,
		SourceFetchedAt:  parseTimePointer(s.SourceFetchedAt),
		IsActive:         s.IsActive,
		IsProvisional:    s.IsProvisional,
		DataStatus:       s.DataStatus,
		RegistryStatus:   models.RegistryStatusUnverified,
	}
}

func applyCompanySnapshot(c *models.Company, s companySnapshot) {
	c.Name = s.Name
	c.Description = s.Description
	c.Location = s.Location
	c.Industry = s.Industry
	if c.WebsiteURL != s.WebsiteURL {
		// 管理画面の手入力と同じく、変えたURLに元の出所を残さない（IR の取り込みが公的なものとして読まないように。SOCAIAGENT-1002）
		delete(c.FieldSources, companyfetch.FieldWebsiteURL)
	}
	c.WebsiteURL = s.WebsiteURL
	c.RegistryClosedOn = parseDatePointer(s.RegistryClosedOn)
	c.MainBusiness = s.MainBusiness
	c.SourceType = s.SourceType
	c.SourceURL = s.SourceURL
	c.SourceFetchedAt = parseTimePointer(s.SourceFetchedAt)
	c.IsActive = s.IsActive
	c.IsProvisional = s.IsProvisional
	c.DataStatus = s.DataStatus
}

func relationFromRow(row relationRow) models.CompanyRelation {
	asOf, fetchedAt := row.AsOf, row.FetchedAt
	return models.CompanyRelation{
		RelationType:       row.RelationType,
		Ratio:              parseRatio(row.Ratio),
		Description:        row.Description,
		SourceType:         row.SourceType,
		SourceURL:          row.SourceURL,
		SourceTitle:        row.SourceTitle,
		SourceLocator:      row.SourceLocator,
		SourceExcerpt:      row.SourceExcerpt,
		SourceAsOf:         &asOf,
		SourceFetchedAt:    &fetchedAt,
		VerificationStatus: "verified",
		IsActive:           true,
	}
}

func mergeRelationRow(current models.CompanyRelation, row relationRow) models.CompanyRelation {
	if strings.TrimSpace(current.Description) == "" {
		current.Description = row.Description
	}
	current.SourceType = row.SourceType
	current.SourceURL = row.SourceURL
	current.SourceTitle = row.SourceTitle
	current.SourceLocator = row.SourceLocator
	current.SourceExcerpt = row.SourceExcerpt
	asOf, fetchedAt := row.AsOf, row.FetchedAt
	current.SourceAsOf = &asOf
	current.SourceFetchedAt = &fetchedAt
	current.VerificationStatus = "verified"
	current.IsActive = true
	if strings.TrimSpace(row.Ratio) != "" {
		current.Ratio = parseRatio(row.Ratio)
	}
	return current
}

func snapshotRelation(r models.CompanyRelation) relationSnapshot {
	ratio := ""
	if r.Ratio != nil {
		ratio = strconv.FormatFloat(*r.Ratio, 'g', -1, 64)
	}
	return relationSnapshot{
		Description:        r.Description,
		Ratio:              ratio,
		SourceType:         r.SourceType,
		SourceURL:          r.SourceURL,
		SourceTitle:        r.SourceTitle,
		SourceLocator:      r.SourceLocator,
		SourceExcerpt:      r.SourceExcerpt,
		SourceAsOf:         formatDate(r.SourceAsOf),
		SourceFetchedAt:    formatTime(r.SourceFetchedAt),
		VerificationStatus: r.VerificationStatus,
		IsActive:           r.IsActive,
	}
}

func relationFromSnapshot(key relationKey, s relationSnapshot, parentID, childID, fromID, toID uint) models.CompanyRelation {
	r := models.CompanyRelation{
		RelationType:       key.RelationType,
		Ratio:              parseRatio(s.Ratio),
		Description:        s.Description,
		SourceType:         s.SourceType,
		SourceURL:          s.SourceURL,
		SourceTitle:        s.SourceTitle,
		SourceLocator:      s.SourceLocator,
		SourceExcerpt:      s.SourceExcerpt,
		SourceAsOf:         parseDatePointer(s.SourceAsOf),
		SourceFetchedAt:    parseTimePointer(s.SourceFetchedAt),
		VerificationStatus: s.VerificationStatus,
		IsActive:           s.IsActive,
	}
	if parentID != 0 {
		r.ParentID, r.ChildID = &parentID, &childID
	} else {
		r.FromID, r.ToID = &fromID, &toID
	}
	return r
}

func applyRelationSnapshot(r *models.CompanyRelation, s relationSnapshot) {
	r.Ratio = parseRatio(s.Ratio)
	r.Description = s.Description
	r.SourceType = s.SourceType
	r.SourceURL = s.SourceURL
	r.SourceTitle = s.SourceTitle
	r.SourceLocator = s.SourceLocator
	r.SourceExcerpt = s.SourceExcerpt
	r.SourceAsOf = parseDatePointer(s.SourceAsOf)
	r.SourceFetchedAt = parseTimePointer(s.SourceFetchedAt)
	r.VerificationStatus = s.VerificationStatus
	r.IsActive = s.IsActive
}

func parseRatio(raw string) *float64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil
	}
	return &value
}

func keyFromRow(row relationRow) relationKey {
	return relationKey{RelationType: row.RelationType, ParentNumber: row.ParentNumber, ChildNumber: row.ChildNumber, FromNumber: row.FromNumber, ToNumber: row.ToNumber}
}

func keyFromModel(r models.CompanyRelation, numbersByID map[uint]string) relationKey {
	key := relationKey{RelationType: r.RelationType}
	if r.ParentID != nil && r.ChildID != nil {
		key.ParentNumber, key.ChildNumber = numbersByID[*r.ParentID], numbersByID[*r.ChildID]
	} else if r.FromID != nil && r.ToID != nil {
		key.FromNumber, key.ToNumber = numbersByID[*r.FromID], numbersByID[*r.ToID]
	}
	if len(relationNumbersForKey(key)) != 2 || relationNumbersForKey(key)[0] == "" || relationNumbersForKey(key)[1] == "" {
		return relationKey{}
	}
	return key
}

func relationNumbers(row relationRow) []string {
	if strings.HasPrefix(row.RelationType, "capital_") {
		return []string{row.ParentNumber, row.ChildNumber}
	}
	return []string{row.FromNumber, row.ToNumber}
}

func relationNumbersForKey(key relationKey) []string {
	if strings.HasPrefix(key.RelationType, "capital_") {
		return []string{key.ParentNumber, key.ChildNumber}
	}
	return []string{key.FromNumber, key.ToNumber}
}

func relationQuery(db *gorm.DB, key relationKey, parentID, childID, fromID, toID uint) *gorm.DB {
	if strings.HasPrefix(key.RelationType, "capital_") {
		return db.Where("relation_type = ? AND parent_id = ? AND child_id = ?", key.RelationType, parentID, childID)
	}
	return db.Where("relation_type = ? AND from_id = ? AND to_id = ?", key.RelationType, fromID, toID)
}

func resolveRelationIDs(key relationKey, ids map[string]uint) (uint, uint, uint, uint, error) {
	if strings.HasPrefix(key.RelationType, "capital_") {
		parent, child := ids[key.ParentNumber], ids[key.ChildNumber]
		if parent == 0 || child == 0 {
			return 0, 0, 0, 0, fmt.Errorf("関係の法人番号をDB企業IDへ解決できません")
		}
		return parent, child, 0, 0, nil
	}
	from, to := ids[key.FromNumber], ids[key.ToNumber]
	if from == 0 || to == 0 {
		return 0, 0, 0, 0, fmt.Errorf("関係の法人番号をDB企業IDへ解決できません")
	}
	return 0, 0, from, to, nil
}

func companyIDsForKey(tx *gorm.DB, key relationKey) ([4]uint, error) {
	var result [4]uint
	for i, number := range []string{key.ParentNumber, key.ChildNumber, key.FromNumber, key.ToNumber} {
		if number == "" {
			continue
		}
		var companies []models.Company
		if err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("corporate_number = ?", number).Limit(2).Find(&companies).Error; err != nil {
			return result, err
		}
		if len(companies) == 0 {
			return result, gorm.ErrRecordNotFound
		}
		if len(companies) > 1 {
			return result, fmt.Errorf("法人番号 %s の企業が複数あり、backupの端点を一意に復元できません", number)
		}
		result[i] = companies[0].ID
	}
	return result, nil
}

func formatTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func formatDate(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.Format("2006-01-02")
}

func parseTimePointer(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil
	}
	return &value
}

func parseDatePointer(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	value, err := time.ParseInLocation("2006-01-02", raw, time.Local)
	if err != nil {
		return nil
	}
	return &value
}

func ptrCompanySnapshot(snapshot companySnapshot) *companySnapshot    { return &snapshot }
func ptrRelationSnapshot(snapshot relationSnapshot) *relationSnapshot { return &snapshot }
