package queue

import (
	"context"

	"github.com/hibiken/asynq"
)

// HandleMatchingRecalcForTest はハンドラ単体のテスト用。
func HandleMatchingRecalcForTest(m MatchingRecalculator) asynq.HandlerFunc {
	return handleMatchingRecalc(m, nil, nil)
}

// HandleMatchingRecalcWithNotifyForTest は最終的な失敗の通知を確かめる用（SOCAIAGENT-954）。
func HandleMatchingRecalcWithNotifyForTest(m MatchingRecalculator, notify MatchingFailureNotifier) asynq.HandlerFunc {
	return handleMatchingRecalc(m, nil, notify)
}

// SetMatchingRecalcBeforeReturnForTest は、再マッチングのハンドラが成功して返る直前（ジョブはまだ active）に
// 呼ぶ関数を差し替え、元に戻す関数を返す（SOCAIAGENT-954）。
func SetMatchingRecalcBeforeReturnForTest(f func()) (restore func()) {
	old := matchingRecalcBeforeReturn
	matchingRecalcBeforeReturn = f
	return func() { matchingRecalcBeforeReturn = old }
}

// SetAttemptInfoForTest はリトライの回数と上限の読み取りを差し替え、元に戻す関数を返す。
func SetAttemptInfoForTest(f func(ctx context.Context) (retried, maxRetry int, ok bool)) (restore func()) {
	old := attemptInfo
	attemptInfo = f
	return func() { attemptInfo = old }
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
