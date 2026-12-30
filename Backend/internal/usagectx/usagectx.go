// Package usagectx は AI 利用量の配賦軸（機能名・実行主体）をリクエストスコープで運ぶ（#1294）。
//
// 呼び出し元（サービス層）と記録層（internal/openai）の間には SDK ラッパーが挟まるため、
// 引数で通すと全メソッドのシグネチャを変えることになる。context で運ぶ。
//
// middleware と openai の両方から参照するため、依存を持たない独立パッケージに置く。
// internal/openai から internal/middleware を参照すると
// openai → middleware → repositories → companyfetch → openai で循環する。
package usagectx

import (
	"context"
	"errors"
)

// FeatureUnknown は機能名が渡されなかった呼び出しの既定値。
// この件数が「まだ計測できていない経路」の指標になる（DesignDoc §8）。
const FeatureUnknown = "unknown"

var (
	ErrAIBudgetExceeded    = errors.New("AI budget exceeded")
	ErrAIBudgetUnavailable = errors.New("AI budget check unavailable")
)

// 機能名の定数。api_call_logs.feature に入り、機能別のコスト集計軸になる。
// LLM に分類させず、呼び出し元が定数で渡す（DesignDoc §3.5）。
//
// 値を変えると過去データと突き合わせられなくなるため、リネームは避ける。
const (
	FeatureESReview          = "es_review"
	FeatureESRewrite         = "es_rewrite"
	FeatureResumeReview      = "resume_review"
	FeatureChatAnswerEval    = "chat_answer_eval"
	FeatureChatAnswerCheck   = "chat_answer_check"
	FeatureChatSummary       = "chat_summary"
	FeatureChatQuestion      = "chat_question"
	FeatureInterviewTurn     = "interview_turn"
	FeatureInterviewReport   = "interview_report"
	FeatureInterviewRealtime = "interview_realtime"
	FeatureInterviewSTT      = "interview_stt"
	FeatureInterviewTTS      = "interview_tts"
	FeatureCompanySearch     = "company_search"
	FeatureCompanyParse      = "company_parse"
	FeatureCompanyCrawl      = "company_crawl"
	FeatureCompanyJobFetch   = "company_job_fetch"
	// FeatureCompanyResearchOnDemandFill は企業研究 AI の材料不足のときの検索（材料の補充）。
	FeatureCompanyResearchOnDemandFill = "company_research_ondemand_fill"
	// FeatureCompanyVectorReembed は管理画面からの企業情報のベクトルの取り直し（RAG 経由）。
	// 管理者の手動の操作で、企業 Search の月次予算の判定を通らないので、企業検索（company_search）とは分ける。
	FeatureCompanyVectorReembed = "company_vector_reembed"
	// 以下は RAG 経由で、以前は使用量を返していなかった経路（SOCAIAGENT-1082）。
	// FeatureInterviewHints は面接の企業ヒント（/company/hints）の構造化・Web Search。
	FeatureInterviewHints = "interview_hints"
	// FeatureCompanyContextEmbed は取得した求人・人物像の RAG 登録（/company/context）の埋め込み。
	FeatureCompanyContextEmbed = "company_context_embed"
	// FeatureStudentSearch は企業の学生検索（/student-search/query）の検索文の埋め込み。
	FeatureStudentSearch = "student_search"
	// FeatureStudentIndex は学生プロフィールの検索用の登録（/student-search/index）の埋め込み。
	FeatureStudentIndex     = "student_index"
	FeatureMatchingReason   = "matching_reason"
	FeatureDiagnosisQuality = "diagnosis_quality"
	FeatureGitHubSummary    = "github_summary"
	FeatureReleaseNote      = "release_note"
	FeatureEmbedding        = "embedding"
)

type featureKey struct{}
type promptVersionKey struct{}
type actorKey struct{}
type budgetCheckKey struct{}

type budgetCheck func(context.Context) error

// PromptVersion は工程と版を表す利用量記録用メタデータ。
// Group は A/B で割り当てた版。A/B の対象外なら空（#1976）。
type PromptVersion struct {
	Stage   string
	Version string
	Group   string
}

// actor は実行主体と配賦先。どちらも解決できないことがあるためポインタで持つ。
type actor struct {
	UserID         *uint
	OrganizationID *uint
}

// WithFeature は以降の AI 呼び出しに機能名を付与する。
//
//	ctx = usagectx.WithFeature(ctx, usagectx.FeatureESReview)
func WithFeature(ctx context.Context, feature string) context.Context {
	if ctx == nil || feature == "" {
		return ctx
	}
	return context.WithValue(ctx, featureKey{}, feature)
}

// WithDefaultFeature は機能名が未設定のときだけ載せる。共通の下位関数（リトライ付きの呼び出しなど）が
// 既定の機能名を付けるのに使う。呼び出し元が付けた機能名は上書きしない（#1993）。
func WithDefaultFeature(ctx context.Context, feature string) context.Context {
	if Feature(ctx) != FeatureUnknown {
		return ctx
	}
	return WithFeature(ctx, feature)
}

// Feature は機能名を取り出す。未設定なら FeatureUnknown。
func Feature(ctx context.Context) string {
	if ctx == nil {
		return FeatureUnknown
	}
	if f, ok := ctx.Value(featureKey{}).(string); ok && f != "" {
		return f
	}
	return FeatureUnknown
}

// WithPromptVersion はAI呼び出しの工程別プロンプト版を記録用contextに載せる。
func WithPromptVersion(ctx context.Context, stage, version string) context.Context {
	return WithPromptAssignment(ctx, stage, version, "")
}

// WithPromptAssignment は版と A/B の群を記録用 context に載せる。group は A/B の対象外なら空。
func WithPromptAssignment(ctx context.Context, stage, version, group string) context.Context {
	if ctx == nil || stage == "" || version == "" {
		return ctx
	}
	return context.WithValue(ctx, promptVersionKey{}, PromptVersion{Stage: stage, Version: version, Group: group})
}

// PromptVersionFromContext は工程別プロンプト版を取り出す。未設定ならゼロ値を返す。
func PromptVersionFromContext(ctx context.Context) PromptVersion {
	if ctx == nil {
		return PromptVersion{}
	}
	version, _ := ctx.Value(promptVersionKey{}).(PromptVersion)
	return version
}

// WithActor は実行主体と配賦先を載せる。HTTP 経路では認証ミドルウェアが一度だけ呼ぶ。
// バッチ経路は主体を持たないため、呼ばなければ NULL で記録される。
func WithActor(ctx context.Context, userID, organizationID uint) context.Context {
	if ctx == nil {
		return ctx
	}
	a := actor{}
	if userID > 0 {
		a.UserID = &userID
	}
	if organizationID > 0 {
		a.OrganizationID = &organizationID
	}
	if a.UserID == nil && a.OrganizationID == nil {
		return ctx
	}
	return context.WithValue(ctx, actorKey{}, a)
}

// Actor は実行主体と配賦先を取り出す。未設定なら nil。
func Actor(ctx context.Context) (userID, organizationID *uint) {
	if ctx == nil {
		return nil, nil
	}
	a, ok := ctx.Value(actorKey{}).(actor)
	if !ok {
		return nil, nil
	}
	return a.UserID, a.OrganizationID
}

// WithAIBudgetCheck は AI を呼ぶ直前に実行する予算判定を載せる。
func WithAIBudgetCheck(ctx context.Context, check func(context.Context) error) context.Context {
	if ctx == nil || check == nil {
		return ctx
	}
	return context.WithValue(ctx, budgetCheckKey{}, budgetCheck(check))
}

// CheckAIBudget は載っている予算判定を実行する。載っていなければ何もしない
// （未ログインの利用者やバッチは予算の対象ではない）。
func CheckAIBudget(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	check, ok := ctx.Value(budgetCheckKey{}).(budgetCheck)
	if !ok {
		return nil
	}
	return check(ctx)
}
