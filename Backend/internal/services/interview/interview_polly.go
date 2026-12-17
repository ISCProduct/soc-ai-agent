package interview

import (
	"context"
	"io"
	"log"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"Backend/internal/config"
	"Backend/internal/openai"
	"Backend/internal/services/costs"
	"Backend/internal/usagectx"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/polly"
	"github.com/aws/aws-sdk-go-v2/service/polly/types"
)

// SOCAIAGENT-999: OpenAI の tts-1 が 2027-01-06 に終わるため、読み上げを Amazon Polly のニューラル音声に切り替える。
// TTS_PROVIDER=polly のときだけ使い、失敗したら今までの経路（OpenAI → 予備の VOICEVOX）で読み上げる。

// pollyTimeout は Polly を待つ上限。Polly が応答しないときに、OpenAI へ回す時間を残す。
const pollyTimeout = 10 * time.Second

// pollyVoices は面接の言語・面接官の性別ごとの Polly の声（ニューラル）。
// 日本語の女性は Kazuha（Tomoko より落ち着いた印象で、面接官に合う）。試聴して変えるときはここだけ直す。
// 中国語（cmn-CN）・韓国語（ko-KR）は男性のニューラル音声が無いため、男性の面接官でも女性の声
// （中国語 Zhiyu、韓国語 Seoyeon）で読み上げる。載っていない言語は今までの OpenAI の経路で読み上げる。
var pollyVoices = map[string]types.VoiceId{
	"ja-female": types.VoiceIdKazuha,
	"ja-male":   types.VoiceIdTakumi,
	"en-female": types.VoiceIdJoanna,
	"en-male":   types.VoiceIdMatthew,
	"zh-female": types.VoiceIdZhiyu,
	"zh-male":   types.VoiceIdZhiyu,
	"ko-female": types.VoiceIdSeoyeon,
	"ko-male":   types.VoiceIdSeoyeon,
}

// pollyVoiceFor は面接の言語と面接官の性別から Polly の声を返す。
// 性別が male 以外（性別の無い旧セッションを含む）は女性の面接官（ttsVoiceForInterviewer と同じ扱い）。
func pollyVoiceFor(gender, lang string) (types.VoiceId, bool) {
	if gender != "male" {
		gender = "female"
	}
	v, ok := pollyVoices[lang+"-"+gender]
	return v, ok
}

// newPollyFromEnv は TTS_PROVIDER=polly のときだけ Polly のクライアントを作る。それ以外は nil（OpenAI のまま）。
// 認証は SDK の既定の経路（ECS ではタスクロール）。リージョンは他の AWS の呼び出しと同じく AWS_REGION。
func newPollyFromEnv() *polly.Client {
	if config.TTSProvider() != "polly" {
		return nil
	}
	region := strings.TrimSpace(os.Getenv("AWS_REGION"))
	if region == "" {
		region = "ap-northeast-1"
	}
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(), awsconfig.WithRegion(region))
	if err != nil {
		log.Printf("[Interview] Polly の設定を読めないため OpenAI で読み上げます: %v", err)
		return nil
	}
	return polly.NewFromConfig(cfg)
}

// speakPolly は Polly で読み上げる。今の OpenAI と同じ mp3 を返す（フロントの <audio> で再生する形式を変えない）。
// 合成が成功したら利用量を記録する（失敗した要求は課金されない）。Polly の声が無い言語は false を返す。
func (s *InterviewService) speakPolly(ctx context.Context, text, gender, lang string) ([]byte, bool, error) {
	voice, ok := pollyVoiceFor(gender, lang)
	if !ok {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, pollyTimeout)
	defer cancel()
	start := time.Now()
	out, err := s.polly.SynthesizeSpeech(ctx, &polly.SynthesizeSpeechInput{
		Engine:       types.EngineNeural,
		OutputFormat: types.OutputFormatMp3,
		Text:         aws.String(text),
		VoiceId:      voice,
	})
	if err != nil {
		return nil, true, err
	}
	defer out.AudioStream.Close()
	// 合成が成功した時点で課金されるため、音声の読み取りより先に記録する（読み取りの失敗で費用が漏れないように）。
	// 課金される文字数は Polly が返す。返らなければ文字数（rune 数）で数える
	chars := int(out.RequestCharacters)
	if chars <= 0 {
		chars = utf8.RuneCountInString(text)
	}
	// 記録の経路は OpenAI の利用量と同じ（クライアントが無い環境では記録しない）
	s.openaiClient.ReportAudioUsage(usagectx.WithFeature(ctx, usagectx.FeatureInterviewTTS), openai.AudioUsage{
		Provider:   costs.PollyProvider,
		Model:      costs.PollyNeuralModel,
		Characters: chars,
		Latency:    time.Since(start),
	})
	audio, err := io.ReadAll(out.AudioStream)
	if err != nil {
		return nil, true, err
	}
	return audio, true, nil
}
