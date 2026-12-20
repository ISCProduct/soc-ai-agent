package queue

import "github.com/hibiken/asynq"

// HandleMatchingRecalcForTest はハンドラ単体のテスト用。
func HandleMatchingRecalcForTest(m MatchingRecalculator) asynq.HandlerFunc {
	return handleMatchingRecalc(m, nil)
}

// UserEmailHandlerForTest は学生向けメールのハンドラ単体のテスト用（SOCAIAGENT-969）。
func UserEmailHandlerForTest(taskType string, d UserEmailDeliverer) asynq.HandlerFunc {
	switch taskType {
	case TaskEmailVerification:
		return handleUserEmail(taskType, d.DeliverVerificationEmail, nil)
	case TaskEmailReVerification:
		return handleUserEmail(taskType, d.DeliverReVerificationEmail, nil)
	case TaskEmailPasswordReset:
		return handleUserEmail(taskType, d.DeliverPasswordResetEmail, d.DeliverLegacyPasswordResetEmail)
	default:
		return handleRegistrationEmail(d)
	}
}

// HandleDiagnosisQualityForTest は品質評価のハンドラ単体のテスト用（SOCAIAGENT-974）。
func HandleDiagnosisQualityForTest(r DiagnosisQualityRunner) asynq.HandlerFunc {
	return handleDiagnosisQuality(r)
}

// CompanyEmailHandlerForTest は企業向けメールのハンドラ単体のテスト用。
func CompanyEmailHandlerForTest(taskType string, company CompanyEmailDeliverer, scout ScoutOfferDeliverer) asynq.HandlerFunc {
	switch taskType {
	case TaskEmailCompanyInvite:
		return handleCompanyEmail(taskType, company.DeliverCompanyInvite)
	case TaskEmailCompanyPasswordReset:
		return handleCompanyEmail(taskType, company.DeliverCompanyPasswordReset)
	default:
		return handleScoutOffer(scout)
	}
}
