package company

import (
	"Backend/internal/models"
	"strings"
	"testing"
)

// validateCrawlSource でも source_url を公開宛に限定する(#2489 / SOCAIAGENT-901)。
// 取得側の checkFetchURL と同じ検査を登録時に掛ける。
func TestValidateCrawlSource_非公開URLを拒否する(t *testing.T) {
	base := &models.CrawlSource{
		Name:         "ssrf-test",
		TargetType:   "job_listing",
		ScheduleType: "daily",
		ScheduleTime: "03:00",
	}
	internalURLs := []string{
		"http://127.0.0.1/job",
		"http://localhost/job",
		"http://10.0.0.1/job",
		"http://169.254.169.254/latest/meta-data/",
		"ftp://example.com/job",
	}
	for _, raw := range internalURLs {
		t.Run(raw, func(t *testing.T) {
			src := *base
			src.SourceURL = raw
			err := validateCrawlSource(&src)
			if err == nil {
				t.Fatalf("拒否されるべき: %s", raw)
			}
			if !strings.Contains(err.Error(), "not allowed") && !strings.Contains(err.Error(), "only http/https") {
				t.Fatalf("想定の検査で止まっていない: %v", err)
			}
		})
	}
}

func TestValidateCrawlSource_公開HTTPSは許可する(t *testing.T) {
	src := &models.CrawlSource{
		Name:         "公開先",
		TargetType:   "openwork_company",
		SourceURL:    "https://www.openwork.jp/company.php?co_no=test",
		ScheduleType: "weekly",
		ScheduleDay:  1,
		ScheduleTime: "02:00",
	}
	if err := validateCrawlSource(src); err != nil {
		t.Fatalf("公開 HTTPS は許可されるべき: %v", err)
	}
}
