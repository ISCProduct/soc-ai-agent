package queue

import "Backend/internal/services/shared"

// EnqueuerAdapter は queue.Client を shared.JobEnqueuer に適合させる（#617）。
type EnqueuerAdapter struct {
	Client *Client
}

func (a *EnqueuerAdapter) EnqueueEmailVerification(userID uint, token string) error {
	return a.Client.EnqueueEmailVerification(userID, token)
}

func (a *EnqueuerAdapter) EnqueueEmailReVerification(userID uint, token string) error {
	return a.Client.EnqueueEmailReVerification(userID, token)
}

func (a *EnqueuerAdapter) EnqueueEmailRegistration(token string) error {
	return a.Client.EnqueueEmailRegistration(token)
}

func (a *EnqueuerAdapter) EnqueueEmailPasswordReset(userID uint, token string) error {
	return a.Client.EnqueueEmailPasswordReset(userID, token)
}

func (a *EnqueuerAdapter) EnqueueInterviewReport(sessionID uint) error {
	return a.Client.EnqueueInterviewReport(sessionID)
}

func (a *EnqueuerAdapter) EnqueueDiagnosisQuality(userID uint, sessionID string) error {
	return a.Client.EnqueueDiagnosisQuality(userID, sessionID)
}

func (a *EnqueuerAdapter) EnqueueMatchingRecalc(userID, orgID uint, sessionID string) error {
	return a.Client.EnqueueMatchingRecalc(userID, orgID, sessionID)
}

func (a *EnqueuerAdapter) EnqueueChatMatchingRecalc(userID, orgID uint, sessionID string) error {
	return a.Client.EnqueueChatMatchingRecalc(userID, orgID, sessionID)
}

// コンパイル時チェック
var _ shared.JobEnqueuer = (*EnqueuerAdapter)(nil)
