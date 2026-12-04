package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var corporateNumberPattern = regexp.MustCompile(`^[0-9]{13}$`)

type companyRow struct {
	CorporateNumber  string
	Name             string
	Description      string
	MainBusiness     string
	Location         string
	Industry         string
	WebsiteURL       string
	RegistryClosedOn *time.Time
	IsActive         *bool
	SourceType       string
	SourceURL        string
	AsOf             time.Time
	FetchedAt        time.Time
}

type relationRow struct {
	RelationType  string
	ParentNumber  string
	ChildNumber   string
	FromNumber    string
	ToNumber      string
	Description   string
	Ratio         string
	SourceType    string
	SourceTitle   string
	SourceURL     string
	SourceLocator string
	SourceExcerpt string
	AsOf          time.Time
	FetchedAt     time.Time
}

type csvRecord struct {
	Fields map[string]string
	Line   int
}

func parseCompanyCSV(input io.Reader) ([]companyRow, error) {
	rows, err := readCSV(input, []string{"corporate_number", "name", "source_type", "source_url", "as_of", "fetched_at"})
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	result := make([]companyRow, 0, len(rows))
	for _, record := range rows {
		row, line := record.Fields, record.Line
		corp := strings.TrimSpace(row["corporate_number"])
		name := strings.TrimSpace(row["name"])
		sourceType := strings.ToLower(strings.TrimSpace(row["source_type"]))
		sourceURL := strings.TrimSpace(row["source_url"])
		asOf, err := parseAsOf(row["as_of"])
		if err != nil {
			return nil, fmt.Errorf("companies.csv line %d: %w", line, err)
		}
		fetchedAt, err := parseFetchedAt(row["fetched_at"])
		if err != nil {
			return nil, fmt.Errorf("companies.csv line %d: %w", line, err)
		}
		if !corporateNumberPattern.MatchString(corp) {
			return nil, fmt.Errorf("companies.csv line %d: corporate_number must contain 13 digits", line)
		}
		if name == "" || len([]rune(name)) > 255 {
			return nil, fmt.Errorf("companies.csv line %d: name is required and must be at most 255 characters", line)
		}
		if len([]rune(strings.TrimSpace(row["location"]))) > 255 || len([]rune(strings.TrimSpace(row["industry"]))) > 100 || len([]rune(strings.TrimSpace(row["website_url"]))) > 500 {
			return nil, fmt.Errorf("companies.csv line %d: location, industry, or website_url exceeds the database column limit", line)
		}
		if sourceType == "" || len([]rune(sourceType)) > 32 {
			return nil, fmt.Errorf("companies.csv line %d: source_type is required and must be at most 32 characters", line)
		}
		if err := validateSourceURL(sourceURL); err != nil {
			return nil, fmt.Errorf("companies.csv line %d: %w", line, err)
		}
		if website := strings.TrimSpace(row["website_url"]); website != "" {
			if err := validateSourceURL(website); err != nil {
				return nil, fmt.Errorf("companies.csv line %d: invalid website_url: %w", line, err)
			}
		}
		var registryClosedOn *time.Time
		if raw := strings.TrimSpace(row["registry_closed_on"]); raw != "" {
			closedAt, err := parseFlexibleDate(raw)
			if err != nil {
				return nil, fmt.Errorf("companies.csv line %d: registry_closed_on must be a date", line)
			}
			registryClosedOn = &closedAt
		}
		var isActive *bool
		if raw := strings.TrimSpace(row["is_active"]); raw != "" {
			value, err := strconv.ParseBool(strings.ToLower(raw))
			if err != nil {
				return nil, fmt.Errorf("companies.csv line %d: is_active must be true or false", line)
			}
			isActive = &value
		} else if registryClosedOn != nil {
			value := false
			isActive = &value
		}
		if _, exists := seen[corp]; exists {
			return nil, fmt.Errorf("companies.csv line %d: duplicate corporate_number", line)
		}
		seen[corp] = struct{}{}
		result = append(result, companyRow{
			CorporateNumber:  corp,
			Name:             name,
			Description:      strings.TrimSpace(row["description"]),
			MainBusiness:     strings.TrimSpace(row["main_business"]),
			Location:         strings.TrimSpace(row["location"]),
			Industry:         strings.TrimSpace(row["industry"]),
			WebsiteURL:       strings.TrimSpace(row["website_url"]),
			RegistryClosedOn: registryClosedOn,
			IsActive:         isActive,
			SourceType:       sourceType,
			SourceURL:        sourceURL,
			AsOf:             asOf,
			FetchedAt:        fetchedAt,
		})
	}
	return result, nil
}

func parseRelationCSV(input io.Reader) ([]relationRow, int, error) {
	rows, err := readCSV(input, []string{
		"relation_type", "parent_corporate_number", "child_corporate_number", "from_corporate_number",
		"to_corporate_number", "source_type", "source_url", "source_locator", "source_excerpt", "as_of", "fetched_at", "verification_status",
	})
	if err != nil {
		return nil, 0, err
	}
	result := make([]relationRow, 0, len(rows))
	skipped := 0
	seen := map[string]struct{}{}
	for _, record := range rows {
		row, line := record.Fields, record.Line
		status := strings.ToLower(strings.TrimSpace(row["verification_status"]))
		if status == "candidate" || status == "pending" || status == "unverified" {
			skipped++
			continue
		}
		if status != "verified" {
			return nil, skipped, fmt.Errorf("relations.csv line %d: verification_status must be verified, candidate, pending, or unverified", line)
		}
		typeName := strings.ToLower(strings.TrimSpace(row["relation_type"]))
		capital := strings.HasPrefix(typeName, "capital_")
		if typeName != "capital_subsidiary" && typeName != "capital_affiliate" && typeName != "business_partner" {
			return nil, skipped, fmt.Errorf("relations.csv line %d: unsupported relation_type", line)
		}
		parent := strings.TrimSpace(row["parent_corporate_number"])
		child := strings.TrimSpace(row["child_corporate_number"])
		from := strings.TrimSpace(row["from_corporate_number"])
		to := strings.TrimSpace(row["to_corporate_number"])
		if capital && (parent == "" || child == "" || from != "" || to != "") {
			return nil, skipped, fmt.Errorf("relations.csv line %d: capital relations require only parent/child corporate numbers", line)
		}
		if !capital && (from == "" || to == "" || parent != "" || child != "") {
			return nil, skipped, fmt.Errorf("relations.csv line %d: business relations require only from/to corporate numbers", line)
		}
		first, second := parent, child
		if !capital {
			first, second = from, to
		}
		if !corporateNumberPattern.MatchString(first) || !corporateNumberPattern.MatchString(second) || first == second {
			return nil, skipped, fmt.Errorf("relations.csv line %d: relation endpoints must be two different 13-digit corporate numbers", line)
		}
		sourceURL := strings.TrimSpace(row["source_url"])
		ratio := strings.TrimSpace(row["ratio"])
		if err := validateSourceURL(sourceURL); err != nil {
			return nil, skipped, fmt.Errorf("relations.csv line %d: %w", line, err)
		}
		if ratio != "" {
			value, err := strconv.ParseFloat(ratio, 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
				return nil, skipped, fmt.Errorf("relations.csv line %d: ratio must be a percentage from 0 to 100", line)
			}
		}
		sourceType := strings.ToLower(strings.TrimSpace(row["source_type"]))
		sourceTitle := strings.TrimSpace(row["source_title"])
		sourceLocator := strings.TrimSpace(row["source_locator"])
		sourceExcerpt := strings.TrimSpace(row["source_excerpt"])
		if sourceType == "" || len([]rune(sourceType)) > 32 || sourceTitle == "" || len([]rune(sourceTitle)) > 255 {
			return nil, skipped, fmt.Errorf("relations.csv line %d: source_type and source_title are required and must fit database columns", line)
		}
		if sourceLocator == "" || len([]rune(sourceLocator)) > 255 || sourceExcerpt == "" || len([]rune(sourceExcerpt)) > 2000 {
			return nil, skipped, fmt.Errorf("relations.csv line %d: verified relations require source_locator and source_excerpt (max 255 and 2000 characters)", line)
		}
		asOf, err := parseAsOf(row["as_of"])
		if err != nil {
			return nil, skipped, fmt.Errorf("relations.csv line %d: %w", line, err)
		}
		fetchedAt, err := parseFetchedAt(row["fetched_at"])
		if err != nil {
			return nil, skipped, fmt.Errorf("relations.csv line %d: %w", line, err)
		}
		key := strings.Join([]string{typeName, first, second}, ":")
		if _, exists := seen[key]; exists {
			return nil, skipped, fmt.Errorf("relations.csv line %d: duplicate relation", line)
		}
		seen[key] = struct{}{}
		result = append(result, relationRow{
			RelationType:  typeName,
			ParentNumber:  parent,
			ChildNumber:   child,
			FromNumber:    from,
			ToNumber:      to,
			Description:   strings.TrimSpace(row["description"]),
			Ratio:         strings.TrimSpace(row["ratio"]),
			SourceType:    sourceType,
			SourceTitle:   sourceTitle,
			SourceURL:     sourceURL,
			SourceLocator: sourceLocator,
			SourceExcerpt: sourceExcerpt,
			AsOf:          asOf,
			FetchedAt:     fetchedAt,
		})
	}
	return result, skipped, nil
}

func readCSV(input io.Reader, required []string) ([]csvRecord, error) {
	reader := csv.NewReader(input)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("CSV is empty")
		}
		return nil, fmt.Errorf("CSV header line %d: %w", csvErrorLine(err), err)
	}
	columns := make(map[string]int, len(header))
	for i, name := range header {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		if _, exists := columns[key]; exists {
			return nil, fmt.Errorf("duplicate CSV column %q", key)
		}
		columns[key] = i
	}
	for _, name := range required {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("CSV is missing required column %q", name)
		}
	}
	rows := make([]csvRecord, 0)
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV line %d: %w", csvErrorLine(err), err)
		}
		line, _ := reader.FieldPos(0)
		if len(fields) > len(header) {
			return nil, fmt.Errorf("CSV line %d has more fields than header", line)
		}
		row := make(map[string]string, len(columns))
		for name, index := range columns {
			if index < len(fields) {
				row[name] = fields[index]
			}
		}
		rows = append(rows, csvRecord{Fields: row, Line: line})
	}
	return rows, nil
}

func csvErrorLine(err error) int {
	var parseErr *csv.ParseError
	if errors.As(err, &parseErr) {
		return parseErr.StartLine
	}
	return 1
}

func parseAsOf(raw string) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(raw), time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("as_of must be a date in YYYY-MM-DD format")
	}
	return parsed, nil
}

func parseFlexibleDate(raw string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", "2006/01/02", "20060102"} {
		if parsed, err := time.ParseInLocation(layout, strings.TrimSpace(raw), time.Local); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date")
}

func parseFetchedAt(raw string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("fetched_at must be an RFC3339 timestamp")
	}
	// MySQL source_fetched_at columns use DATETIME(3); normalize before
	// snapshots are built so a restore comparison uses the value actually stored.
	return parsed.Truncate(time.Millisecond), nil
}

func validateSourceURL(raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("source URL must be an absolute HTTP(S) URL")
	}
	if len(raw) > 500 {
		return fmt.Errorf("source URL must be at most 500 characters")
	}
	return nil
}

func isGbizInfoURL(raw string) bool {
	u, err := url.ParseRequestURI(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Hostname(), "info.gbiz.go.jp")
}
