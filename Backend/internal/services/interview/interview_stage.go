package interview

import (
	"context"
	"strings"
)

// InterviewStage は面接の段階（一次・二次・最終）。SOCAIAGENT-853。
//
// コード上の「フェーズ」は分析フェーズ（analysis_phases）を指すので、面接の段階は stage と呼んで区別する。
// 空は「指定なし」で、従来どおりの質問になる。
type InterviewStage string

const (
	InterviewStageFirst  InterviewStage = "first"
	InterviewStageSecond InterviewStage = "second"
	InterviewStageFinal  InterviewStage = "final"
)

// interviewStageGuidance は段階ごとの標準の型。企業ごとの実データ（先輩の受験報告など。SOCAIAGENT-857）が
// 無い会社でも練習できるよう、一般的な傾向だけを静的に持つ。AI の呼び出しは増やさない。
// ponytail: 静的な辞書。受験報告・求人票の選考方法が入ったら、それを優先する経路を足す。
var interviewStageGuidance = map[InterviewStage]struct{ label, focus string }{
	InterviewStageFirst: {
		label: "一次面接",
		focus: "人柄・コミュニケーション・志望動機の基本を中心に聞く。回答の分かりやすさや、話の筋が通っているかを確かめる",
	},
	InterviewStageSecond: {
		label: "二次面接",
		focus: "専門性と経験を深掘りする。学業・制作物・アルバイト・サークルなどの具体的な経験について、自分の役割・判断・結果を確かめる",
	},
	InterviewStageFinal: {
		label: "最終面接",
		focus: "入社意欲と、入社後に取り組みたいこと・将来のキャリアの考えを中心に聞く。仕事への考え方が具体的かを確かめる",
	},
}

// ParseInterviewStage は列挙値だけを受ける。不明な値・空は「指定なし」にして拒否しない（旧クライアント互換）。
// 自由文字列をプロンプトへ入れないため、ここを通った値だけを使う。
func ParseInterviewStage(raw string) InterviewStage {
	stage := InterviewStage(strings.TrimSpace(raw))
	if _, ok := interviewStageGuidance[stage]; ok {
		return stage
	}
	return ""
}

type interviewStageContextKey struct{}

// WithInterviewStage は面接の段階を context に載せる（WithCompanyQuestionHints と同じ渡し方）。
func WithInterviewStage(ctx context.Context, stage InterviewStage) context.Context {
	return context.WithValue(ctx, interviewStageContextKey{}, ParseInterviewStage(string(stage)))
}

// InterviewStageFromContext は context の段階を返す。未設定は「指定なし」。
func InterviewStageFromContext(ctx context.Context) InterviewStage {
	stage, _ := ctx.Value(interviewStageContextKey{}).(InterviewStage)
	return stage
}

// interviewStageSection は面接官のプロンプトに足す【面接の段階】の節。指定なしなら空。
func interviewStageSection(stage InterviewStage) string {
	g, ok := interviewStageGuidance[stage]
	if !ok {
		return ""
	}
	return "\n\n【面接の段階】\n応募者は" + g.label + "の練習をしています。\n" +
		"- 質問の選び方の方針: " + g.focus + "\n" +
		"- これは一般的な" + g.label + "の傾向です。この企業の実際の選考内容として断定しない（「弊社の" + g.label + "では」と言わない）\n" +
		"- トピックの順番・質問の数は変えず、各トピックの中で何を重点的に聞くかだけに使う\n" +
		"- 家族構成・出身地・本籍・宗教・支持政党・思想など、応募者の適性・能力と関係のない事項は段階によらず質問しない"
}
