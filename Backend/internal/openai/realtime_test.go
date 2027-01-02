package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateRealtimeClientSecretUsesCurrentEndpoint(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("request json: %v", err)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization missing")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"ek_test","expires_at":1}`))
	}))
	defer srv.Close()

	prev := realtimeClientSecretsURL
	realtimeClientSecretsURL = srv.URL + "/v1/realtime/client_secrets"
	t.Cleanup(func() { realtimeClientSecretsURL = prev })

	cli := &Client{apiKey: "test-key", audioProvider: providerOpenAI}
	resp, err := cli.CreateRealtimeClientSecret(context.Background(), RealtimeSessionRequest{
		Model:           "gpt-realtime-2.1-mini",
		Voice:           "shimmer",
		Instructions:    "面接官",
		TranscribeModel: "gpt-transcribe",
		TranscribeLang:  "ja",
		ManualTurn:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Value != "ek_test" {
		t.Fatalf("value = %q", resp.Value)
	}
	if gotPath != "/v1/realtime/client_secrets" {
		t.Fatalf("path = %q", gotPath)
	}
	session, _ := gotBody["session"].(map[string]any)
	if session["model"] != "gpt-realtime-2.1-mini" {
		t.Fatalf("model = %v", session["model"])
	}
	if session["type"] != "realtime" {
		t.Fatalf("type = %v", session["type"])
	}
	audio, _ := session["audio"].(map[string]any)
	input, _ := audio["input"].(map[string]any)
	if input["turn_detection"] != nil {
		t.Fatalf("manual turn must disable vad: %v", input["turn_detection"])
	}
	if session["max_output_tokens"] != float64(2000) {
		t.Fatalf("max_output_tokens = %v, want 2000", session["max_output_tokens"])
	}
}

func TestExchangeRealtimeSDPRejectsNonSDP(t *testing.T) {
	cli := &Client{apiKey: "test-key", audioProvider: providerOpenAI}
	if _, err := cli.ExchangeRealtimeSDP(context.Background(), "ek_test", "not-sdp"); err == nil {
		t.Fatal("expected error")
	}
}

func TestExchangeRealtimeSDPPostsOffer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.HasPrefix(string(raw), "v=0") {
			t.Errorf("offer = %q", raw)
		}
		if r.Header.Get("Content-Type") != "application/sdp" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		_, _ = w.Write([]byte("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\n"))
	}))
	defer srv.Close()
	prev := realtimeCallsURL
	realtimeCallsURL = srv.URL
	t.Cleanup(func() { realtimeCallsURL = prev })

	cli := &Client{apiKey: "test-key", audioProvider: providerOpenAI}
	answer, err := cli.ExchangeRealtimeSDP(context.Background(), "ek_test", "v=0\r\noffer")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(answer, "v=0") {
		t.Fatalf("answer = %q", answer)
	}
	if !strings.HasSuffix(answer, "\r\n") {
		t.Fatalf("answer must keep trailing CRLF, got %q", answer)
	}
}
