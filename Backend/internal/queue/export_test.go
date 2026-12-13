package queue

import "github.com/hibiken/asynq"

// HandleMatchingRecalcForTest はハンドラ単体のテスト用。
func HandleMatchingRecalcForTest(m MatchingRecalculator) asynq.HandlerFunc {
	return handleMatchingRecalc(m, nil)
}

// CompanyEmailHandlerForTest は企業向けメールのハンドラ単体のテスト用。
func CompanyEmailHandlerForTest(taskType string, company CompanyEmailDeliverer, scout ScoutOfferDeliverer) asynq.HandlerFunc {
	switch taskType {
	case TaskEmailCompanyInvite:
		return handleCompanyEmail(company.DeliverCompanyInvite)
	case TaskEmailCompanyPasswordReset:
		return handleCompanyEmail(company.DeliverCompanyPasswordReset)
	default:
		return handleScoutOffer(scout)
	}
}
