package models

import "time"

type ResumeShare struct {
	ID               uint       `json:"id"`
	UserID           uint       `json:"-"`
	ResumeDocumentID uint       `json:"resume_document_id"`
	CompanyID        uint       `json:"company_id"`
	ApplicationID    *uint      `json:"application_id,omitempty"`
	ScoutID          *uint      `json:"scout_id,omitempty"`
	SharedAt         time.Time  `json:"shared_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
}

type ResumeShareView struct {
	ID            uint
	ResumeShareID uint
	CompanyUserID uint
	ViewedAt      time.Time
}
