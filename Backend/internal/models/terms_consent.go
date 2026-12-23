package models

import "time"

const (
	TermsSubjectUser        = "user"
	TermsSubjectCompanyUser = "company_user"
)

type TermsConsent struct {
	ID           uint
	SubjectType  string
	SubjectID    uint
	DocumentType string
	Version      string
	ConsentedAt  time.Time
}
