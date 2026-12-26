package interview

import (
	"testing"
)

func TestRealtimeMaxOutputTokensDefault(t *testing.T) {
	t.Setenv("OPENAI_REALTIME_MAX_OUTPUT_TOKENS", "")
	if got := realtimeMaxOutputTokens(); got != 2000 {
		t.Fatalf("default = %d, want 2000", got)
	}
}
