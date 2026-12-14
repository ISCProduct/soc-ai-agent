package queue

import "github.com/hibiken/asynq"

// HandleMatchingRecalcForTest はハンドラ単体のテスト用。
func HandleMatchingRecalcForTest(m MatchingRecalculator) asynq.HandlerFunc {
	return handleMatchingRecalc(m, nil)
}

// HandleDiagnosisQualityForTest は品質評価のハンドラ単体のテスト用（SOCAIAGENT-974）。
func HandleDiagnosisQualityForTest(r DiagnosisQualityRunner) asynq.HandlerFunc {
	return handleDiagnosisQuality(r)
}
