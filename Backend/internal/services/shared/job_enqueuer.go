package shared

// JobEnqueuer は永続ジョブキューへの投入面（#617）。未設定時は従来どおり同期/go func。
// auth・interview 双方から利用される共有インターフェース。
type JobEnqueuer interface {
	// 学生向けメールは ID とトークンだけを渡す。宛先・氏名・リンク先はワーカーが DB と設定から読む（SOCAIAGENT-969）。
	EnqueueEmailVerification(userID uint, token string) error
	EnqueueEmailReVerification(userID uint, token string) error
	// EnqueueEmailRegistration は仮登録のメール。宛先はワーカーがトークンで仮登録を引いて読む。
	EnqueueEmailRegistration(token string) error
	EnqueueEmailPasswordReset(userID uint, token string) error
	EnqueueInterviewReport(sessionID uint) error
	EnqueueDiagnosisQuality(userID uint, sessionID string) error
	EnqueueMatchingRecalc(userID, orgID uint, sessionID string) error
	// EnqueueChatMatchingRecalc はチャット後の再マッチング。計算が成功したら品質評価も1回投入する（SOCAIAGENT-954）。
	EnqueueChatMatchingRecalc(userID, orgID uint, sessionID string) error
}
