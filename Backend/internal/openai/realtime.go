package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultRealtimeMaxOutputTokens は音声出力を含む1応答の上限。
// OpenAI の範囲は 1〜4096。400 では面接官の発話が文の途中で切れた。
const DefaultRealtimeMaxOutputTokens = 2000

// テストから差し替える。本番は OpenAI の現行 URL。
var (
	realtimeClientSecretsURL = "https://api.openai.com/v1/realtime/client_secrets"
	realtimeCallsURL         = "https://api.openai.com/v1/realtime/calls"
)

// RealtimeSessionRequest は POST /v1/realtime/client_secrets の session に載せる設定。
// 旧 POST /v1/realtime/sessions の平たい本文ではない。
type RealtimeSessionRequest struct {
	Model           string
	Voice           string
	Instructions    string
	TranscribeModel string
	TranscribeLang  string
	MaxOutputTokens int
	ManualTurn      bool
}

type realtimeClientSecretRequest struct {
	ExpiresAfter *realtimeExpiresAfter `json:"expires_after,omitempty"`
	Session      realtimeSessionConfig `json:"session"`
}

type realtimeExpiresAfter struct {
	Anchor  string `json:"anchor"`
	Seconds int    `json:"seconds"`
}

type realtimeSessionConfig struct {
	Type             string              `json:"type"`
	Model            string              `json:"model"`
	Instructions     string              `json:"instructions,omitempty"`
	OutputModalities []string            `json:"output_modalities,omitempty"`
	MaxOutputTokens  int                 `json:"max_output_tokens,omitempty"`
	Audio            realtimeAudioConfig `json:"audio"`
}

type realtimeAudioConfig struct {
	Input  realtimeAudioInput  `json:"input"`
	Output realtimeAudioOutput `json:"output"`
}

type realtimeAudioInput struct {
	Transcription *realtimeTranscription `json:"transcription,omitempty"`
	TurnDetection any                    `json:"turn_detection"`
}

type realtimeTranscription struct {
	Model     string   `json:"model"`
	Languages []string `json:"languages,omitempty"`
}

type realtimeAudioOutput struct {
	Voice string `json:"voice,omitempty"`
}

// RealtimeSessionResponse は client_secrets の応答。鍵は value。
type RealtimeSessionResponse struct {
	Value     string `json:"value"`
	ExpiresAt int64  `json:"expires_at"`
}

func (req RealtimeSessionRequest) payload() realtimeClientSecretRequest {
	lang := strings.TrimSpace(req.TranscribeLang)
	if lang == "" {
		lang = "ja"
	}
	model := strings.TrimSpace(req.TranscribeModel)
	if model == "" {
		model = "gpt-transcribe"
	}
	var turn any
	if !req.ManualTurn {
		turn = map[string]any{"type": "server_vad", "create_response": true}
	}
	maxTokens := req.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = DefaultRealtimeMaxOutputTokens
	}
	if maxTokens > 4096 {
		maxTokens = 4096
	}
	return realtimeClientSecretRequest{
		ExpiresAfter: &realtimeExpiresAfter{Anchor: "created_at", Seconds: 600},
		Session: realtimeSessionConfig{
			Type:             "realtime",
			Model:            req.Model,
			Instructions:     req.Instructions,
			OutputModalities: []string{"audio"},
			MaxOutputTokens:  maxTokens,
			Audio: realtimeAudioConfig{
				Input: realtimeAudioInput{
					Transcription: &realtimeTranscription{Model: model, Languages: []string{lang}},
					TurnDetection: turn,
				},
				Output: realtimeAudioOutput{Voice: req.Voice},
			},
		},
	}
}

func (cli *Client) CreateRealtimeClientSecret(ctx context.Context, session RealtimeSessionRequest) (*RealtimeSessionResponse, error) {
	// Realtime は OpenAI 固有 API。ローカル音声構成では縮退する（#1293）
	if err := cli.ensureRealtime(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(session.payload())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, realtimeClientSecretsURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cli.apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("realtime client secret request failed")
	}

	var parsed RealtimeSessionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	if parsed.Value == "" {
		return nil, errors.New("missing value in realtime client secret response")
	}
	return &parsed, nil
}

// ExchangeRealtimeSDP はブラウザの SDP offer を ephemeral key で OpenAI へ渡し、answer を返す。
// 鍵も SDP も呼び出し側のログへ出さない。
func (cli *Client) ExchangeRealtimeSDP(ctx context.Context, ephemeralKey, offerSDP string) (string, error) {
	if err := cli.ensureRealtime(); err != nil {
		return "", err
	}
	if strings.TrimSpace(ephemeralKey) == "" || !strings.HasPrefix(strings.TrimSpace(offerSDP), "v=0") {
		return "", errors.New("invalid realtime sdp exchange")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, realtimeCallsURL, strings.NewReader(offerSDP))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+ephemeralKey)
	req.Header.Set("Content-Type", "application/sdp")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errors.New("realtime sdp exchange failed")
	}
	// TrimSpace すると末尾 CRLF が落ち、ブラウザの setRemoteDescription が ice-pwd 行を拒否する。
	answer := string(respBody)
	if !strings.HasPrefix(strings.TrimSpace(answer), "v=0") {
		return "", errors.New("realtime sdp answer missing")
	}
	return answer, nil
}
