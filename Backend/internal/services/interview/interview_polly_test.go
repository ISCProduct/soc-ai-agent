package interview

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/costs"
	"Backend/internal/usagectx"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/polly"
	"github.com/aws/aws-sdk-go-v2/service/polly/types"
)

// SOCAIAGENT-999: 読み上げを Amazon Polly のニューラル音声に切り替える。

func TestPollyVoiceFor(t *testing.T) {
	tests := []struct {
		name, gender, lang string
		want               types.VoiceId
		wantOK             bool
	}{
		{name: "日本語・女性", gender: "female", lang: "ja", want: types.VoiceIdKazuha, wantOK: true},
		{name: "日本語・男性", gender: "male", lang: "ja", want: types.VoiceIdTakumi, wantOK: true},
		{name: "性別の無い旧セッションは女性", gender: "", lang: "ja", want: types.VoiceIdKazuha, wantOK: true},
		{name: "male 以外の性別は女性", gender: "other", lang: "ja", want: types.VoiceIdKazuha, wantOK: true},
		{name: "英語・女性", gender: "female", lang: "en", want: types.VoiceIdJoanna, wantOK: true},
		{name: "英語・男性", gender: "male", lang: "en", want: types.VoiceIdMatthew, wantOK: true},
		// 中国語・韓国語は男性のニューラル音声が無いので、男性の面接官でも女性の声
		{name: "中国語・女性", gender: "female", lang: "zh", want: types.VoiceIdZhiyu, wantOK: true},
		{name: "中国語・男性も女性の声", gender: "male", lang: "zh", want: types.VoiceIdZhiyu, wantOK: true},
		{name: "韓国語・女性", gender: "female", lang: "ko", want: types.VoiceIdSeoyeon, wantOK: true},
		{name: "韓国語・男性も女性の声", gender: "male", lang: "ko", want: types.VoiceIdSeoyeon, wantOK: true},
		{name: "声の無い言語は Polly を使わない", gender: "female", lang: "fr", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := pollyVoiceFor(tt.gender, tt.lang)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("pollyVoiceFor(%q, %q) = %q, %v, want %q, %v", tt.gender, tt.lang, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestNewPollyFromEnv(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		want     bool
	}{
		{name: "未設定なら OpenAI のまま", provider: "", want: false},
		{name: "openai なら OpenAI のまま", provider: "openai", want: false},
		{name: "polly で Polly を使う", provider: "polly", want: true},
		{name: "大文字・前後の空白はそろえる", provider: " Polly ", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 手元の AWS の設定に左右されないようにする（認証情報は呼び出すまで読まない）
			none := filepath.Join(t.TempDir(), "none")
			t.Setenv("AWS_CONFIG_FILE", none)
			t.Setenv("AWS_SHARED_CREDENTIALS_FILE", none)
			t.Setenv("AWS_PROFILE", "")
			t.Setenv("AWS_REGION", "ap-northeast-1")
			t.Setenv("TTS_PROVIDER", tt.provider)
			if got := newPollyFromEnv() != nil; got != tt.want {
				t.Fatalf("newPollyFromEnv() != nil = %v, want %v", got, tt.want)
			}
		})
	}
}

// pollyRequest は偽の Polly が受け取った要求の本文。
type pollyRequest struct {
	Engine       string
	OutputFormat string
	Text         string
	VoiceId      string
}

// newPollyTestServer は Amazon Polly（SynthesizeSpeech）の偽物。status が 200 以外ならエラーを返す。
func newPollyTestServer(t *testing.T, status int, requestChars string) (*polly.Client, func() []pollyRequest) {
	t.Helper()
	var mu sync.Mutex
	var reqs []pollyRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req pollyRequest
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/speech" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		if status != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"service unavailable"}`))
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		if requestChars != "" {
			w.Header().Set("x-amzn-RequestCharacters", requestChars)
		}
		_, _ = w.Write([]byte("ID3polly"))
	}))
	t.Cleanup(server.Close)
	client := polly.New(polly.Options{
		Region:           "ap-northeast-1",
		BaseEndpoint:     aws.String(server.URL),
		Credentials:      aws.AnonymousCredentials{},
		RetryMaxAttempts: 1,
	})
	return client, func() []pollyRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]pollyRequest(nil), reqs...)
	}
}

// newOpenAITTSServer は OpenAI の読み上げの偽物。呼ばれた回数を返す。
func newOpenAITTSServer(t *testing.T) (*openai.Client, func() int) {
	t.Helper()
	var mu sync.Mutex
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/speech" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		calls++
		mu.Unlock()
		_, _ = w.Write([]byte("ID3openai"))
	}))
	t.Cleanup(server.Close)
	return openai.NewWithBaseURL(server.URL, "gpt-4o-mini"), func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
}

func TestSpeakReply_Polly(t *testing.T) {
	tests := []struct {
		name         string
		pollyStatus  int
		requestChars string
		gender, lang string
		wantAudio    string
		wantVoice    string // Polly に頼んだ声（呼ばないなら空）
		wantOpenAI   int
		wantUsage    openai.Usage
	}{
		{
			name: "Polly で読み上げ、OpenAI は呼ばない", pollyStatus: http.StatusOK, requestChars: "7",
			gender: "male", lang: "ja", wantAudio: "ID3polly", wantVoice: "Takumi", wantOpenAI: 0,
			// 課金される文字数（x-amzn-RequestCharacters）で記録する
			wantUsage: openai.Usage{Provider: costs.PollyProvider, Model: costs.PollyNeuralModel, Characters: 7},
		},
		{
			name: "課金の文字数が返らなければ文字数を数える", pollyStatus: http.StatusOK, requestChars: "",
			gender: "female", lang: "en", wantAudio: "ID3polly", wantVoice: "Joanna", wantOpenAI: 0,
			wantUsage: openai.Usage{Provider: costs.PollyProvider, Model: costs.PollyNeuralModel, Characters: 6},
		},
		{
			name: "Polly が失敗したら OpenAI で読み上げる", pollyStatus: http.StatusInternalServerError,
			gender: "female", lang: "ja", wantAudio: "ID3openai", wantVoice: "Kazuha", wantOpenAI: 1,
			// Polly の失敗は課金されないので、記録は OpenAI の1件だけ
			wantUsage: openai.Usage{Provider: "openai", Model: openai.DefaultTTSModel, Characters: 6},
		},
		{
			name: "韓国語は男性の面接官でも女性の声で読み上げる", pollyStatus: http.StatusOK, requestChars: "6",
			gender: "male", lang: "ko", wantAudio: "ID3polly", wantVoice: "Seoyeon", wantOpenAI: 0,
			wantUsage: openai.Usage{Provider: costs.PollyProvider, Model: costs.PollyNeuralModel, Characters: 6},
		},
		{
			name: "Polly の声が無い言語は OpenAI で読み上げる", pollyStatus: http.StatusOK,
			gender: "female", lang: "fr", wantAudio: "ID3openai", wantVoice: "", wantOpenAI: 1,
			wantUsage: openai.Usage{Provider: "openai", Model: openai.DefaultTTSModel, Characters: 6},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("OPENAI_TTS_MODEL", "")
			cli, openaiCalls := newOpenAITTSServer(t)
			var usages []openai.Usage
			cli.OnUsage = func(u openai.Usage) { usages = append(usages, u) }
			svc := NewInterviewService(nil, nil, nil, nil, nil, cli, nil)
			pollyClient, pollyReqs := newPollyTestServer(t, tt.pollyStatus, tt.requestChars)
			svc.polly = pollyClient

			session := &models.InterviewSession{InterviewerGender: tt.gender, Language: tt.lang}
			audio, _ := svc.speakReply(context.Background(), session, "次の質問です", "", "")

			if string(audio) != tt.wantAudio {
				t.Fatalf("audio = %q, want %q", audio, tt.wantAudio)
			}
			if got := openaiCalls(); got != tt.wantOpenAI {
				t.Fatalf("OpenAI の呼び出し = %d, want %d", got, tt.wantOpenAI)
			}
			reqs := pollyReqs()
			if tt.wantVoice == "" {
				if len(reqs) != 0 {
					t.Fatalf("Polly を呼んだ: %+v", reqs)
				}
			} else {
				want := pollyRequest{Engine: "neural", OutputFormat: "mp3", Text: "次の質問です", VoiceId: tt.wantVoice}
				if len(reqs) != 1 || reqs[0] != want {
					t.Fatalf("Polly への要求 = %+v, want [%+v]", reqs, want)
				}
			}
			if len(usages) != 1 {
				t.Fatalf("利用量の記録 = %+v, want 1件", usages)
			}
			got := usages[0]
			if got.Provider != tt.wantUsage.Provider || got.Model != tt.wantUsage.Model || got.Characters != tt.wantUsage.Characters {
				t.Fatalf("記録 = provider %q model %q chars %d, want %q %q %d",
					got.Provider, got.Model, got.Characters, tt.wantUsage.Provider, tt.wantUsage.Model, tt.wantUsage.Characters)
			}
			if got.Feature != usagectx.FeatureInterviewTTS {
				t.Fatalf("Feature = %q, want %q", got.Feature, usagectx.FeatureInterviewTTS)
			}
		})
	}
}

// Polly の声が無い言語は、Polly を呼ばずに「使わなかった」と返す（エラーにしない。ログに失敗を出さない）。
func TestSpeakPolly_声が無い言語はエラーにしない(t *testing.T) {
	svc := &InterviewService{}
	pollyClient, pollyReqs := newPollyTestServer(t, http.StatusOK, "")
	svc.polly = pollyClient
	audio, used, err := svc.speakPolly(context.Background(), "Bonjour", "female", "fr")
	if audio != nil || used || err != nil {
		t.Fatalf("speakPolly = %q, %v, %v, want nil, false, nil", audio, used, err)
	}
	if len(pollyReqs()) != 0 {
		t.Fatal("Polly を呼んだ")
	}
}

// 合成が成功した後に音声の読み取りが途中で切れても、Polly は課金済みなので利用量を記録する（費用の過少計上を防ぐ）。
func TestSpeakPolly_読み取りに失敗しても利用量を記録する(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("x-amzn-RequestCharacters", "7")
		// 宣言より短い本文で接続を切り、読み取りを途中で失敗させる
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("ID3"))
	}))
	t.Cleanup(server.Close)
	cli := openai.NewWithBaseURL(server.URL, "gpt-4o-mini")
	var usages []openai.Usage
	cli.OnUsage = func(u openai.Usage) { usages = append(usages, u) }
	svc := &InterviewService{openaiClient: cli}
	svc.polly = polly.New(polly.Options{
		Region:           "ap-northeast-1",
		BaseEndpoint:     aws.String(server.URL),
		Credentials:      aws.AnonymousCredentials{},
		RetryMaxAttempts: 1,
	})

	audio, used, err := svc.speakPolly(context.Background(), "次の質問です", "female", "ja")
	if audio != nil || !used || err == nil {
		t.Fatalf("speakPolly = %q, %v, %v, want nil, true, エラー", audio, used, err)
	}
	if len(usages) != 1 || usages[0].Provider != costs.PollyProvider || usages[0].Characters != 7 {
		t.Fatalf("利用量の記録 = %+v, want Polly の7文字を1件", usages)
	}
}
