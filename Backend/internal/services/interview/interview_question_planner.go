package interview

import (
	"Backend/internal/models"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	questionSourceCustom     = "custom"      // 手動登録
	questionSourceGenerated  = "generated"   // 自動生成。採点とは別
	questionSourceAIResearch = "ai_research" // Web 調査。面接中には検索しない
	questionSourceTopic      = "topic"
	questionSourceFollowUp   = "follow_up"
	questionSourceAxis       = "axis" // 企業の人物像の軸を行動事象型で聞く質問スロット（#2274）

	questionStatusPending     = "pending"
	questionStatusAsked       = "asked"
	questionStatusAnswered    = "answered"
	maxGeneratedQuestionHints = 5
	maxGeneratedQuestionRunes = 300

	// maxFollowUpDepth は1トピックあたりの深掘り回数の上限。
	// 元は2（合計3ターン）だったが、体感が長すぎるという報告(#910)を受けて1に短縮した。
	maxFollowUpDepth  = 1
	minDeepeningRunes = 40
)

// strongSignalPattern はそれだけで回答の具体性を裏付ける強いシグナル
// （数値・固有の取り組み内容）。
var strongSignalPattern = regexp.MustCompile(`\d|[％%]|万円|プロジェクト|実装|リリース`)

// weakSignalPattern は「開発に興味がある」「業務改善に貢献したい」のように
// 決意表明・抽象的な志望動機でも使われがちな動詞的シグナル。
// 単独では具体性の裏付けにならず、複数含まれる場合のみ具体的とみなす（#882）。
var weakSignalPattern = regexp.MustCompile(`担当|開発|改善`)

// numberedCountPattern は数字（半角・全角・漢数字）直後の「件」「人」のみを
// 数量表現として検出する。「案件」「個人」等への部分一致誤検知を避けるため、
// 単独の「件」「人」はシグナルに含めない（#881/#882）。
var numberedCountPattern = regexp.MustCompile(`[0-9０-９一二三四五六七八九十百千万]+\s*(件|人)`)

type questionDirective struct {
	Text           string
	Source         string
	Category       string
	IsDeepening    bool
	TotalQuestions int
	// CompanyQuestionID は元の企業別カスタム質問（評価したい観点の引き先）。標準トピックでは nil
	CompanyQuestionID *uint
	// DeepeningFocus は深掘りで引き出したい STAR の要素の指示。欠けている要素が無ければ空
	DeepeningFocus string
	// DeepeningOf は深掘りの元の質問。Text（定型文）は学生の回答の一部を含むのでプロンプトに入れず、こちらを渡す
	DeepeningOf string
	// followUpState は深掘りで作った状態行。面接官の実際の発話で質問文を上書きするのに使う
	followUpState *models.InterviewQuestionState
	// TargetAxis は軸スロット（とその深掘り）が狙う人物像の軸キー。それ以外は空
	TargetAxis string
	// Plan は実際のキュー順のトピック名。軸スロットを含むキューのときだけ入る（空なら標準5トピック）
	Plan []string
	// PlanPosition は Plan の中でこの質問が何番目か（1始まり）
	PlanPosition int
	// PendingQuestions はこの質問のあとに残る未実施の質問数（Plan があるときだけ）
	PendingQuestions int
	// state は今回出す質問の状態行（深掘り以外）。差別質問の差し替えで実際に聞いた文へ更新する
	state *models.InterviewQuestionState
	// afterReverseQuestion は直前に聞いた質問が逆質問か（このターンの返答は学生の質問への答えを含む）
	afterReverseQuestion bool
}

type companyQuestionHintsContextKey struct{}

// WithCompanyQuestionHints はRAGが調査した質問候補を面接計画のcontextに設定する。
func WithCompanyQuestionHints(ctx context.Context, hints []string) context.Context {
	return context.WithValue(ctx, companyQuestionHintsContextKey{}, normalizeCompanyQuestionHints(hints))
}

func companyQuestionHintsFromContext(ctx context.Context) []string {
	hints, _ := ctx.Value(companyQuestionHintsContextKey{}).([]string)
	return hints
}

func normalizeCompanyQuestionHints(hints []string) []string {
	normalized := make([]string, 0, min(len(hints), maxGeneratedQuestionHints))
	seen := make(map[string]struct{}, len(hints))
	for _, hint := range hints {
		hint = strings.TrimSpace(hint)
		if hint == "" {
			continue
		}
		runes := []rune(hint)
		if len(runes) > maxGeneratedQuestionRunes {
			hint = string(runes[:maxGeneratedQuestionRunes])
		}
		key := strings.ToLower(hint)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, hint)
		if len(normalized) == maxGeneratedQuestionHints {
			break
		}
	}
	return normalized
}

// BuildQuestionQueue は必須質問→企業別候補→標準トピック→推奨質問の順でキューを構築する。
// 保存済み質問がある場合は、生成候補を追加しない。
func BuildQuestionQueue(sessionID uint, customQuestions []models.InterviewCompanyQuestion, hintSource string, generatedHints ...string) []models.InterviewQuestionState {
	return BuildQuestionQueueWithAxes(sessionID, customQuestions, nil, hintSource, generatedHints)
}

// BuildQuestionQueueWithAxes は BuildQuestionQueue に人物像の軸スロットを加える（#2274）。
// axes があるときは、冒頭（自己紹介・志望動機）と末尾（逆質問）の標準トピックを残し、
// 中間の標準トピックを軸の数だけ後ろから置き換える。axes が空なら従来と同じキュー。
// 必須カスタム質問は引き続き最優先。
func BuildQuestionQueueWithAxes(sessionID uint, customQuestions []models.InterviewCompanyQuestion, axes []personaAxis, hintSource string, generatedHints []string) []models.InterviewQuestionState {
	states := make([]models.InterviewQuestionState, 0)
	order := 0

	appendCustom := func(required bool) {
		for _, q := range customQuestions {
			if q.IsRequired != required {
				continue
			}
			qid := q.ID
			states = append(states, models.InterviewQuestionState{
				SessionID:         sessionID,
				CompanyQuestionID: &qid,
				Source:            questionSourceCustom,
				Category:          q.Category,
				QuestionText:      q.QuestionText,
				Status:            questionStatusPending,
				SortOrder:         order,
				IsRequired:        q.IsRequired,
			})
			order++
		}
	}

	appendCustom(true)
	if len(customQuestions) == 0 {
		if hintSource != questionSourceGenerated {
			hintSource = questionSourceAIResearch
		}
		for _, hint := range normalizeCompanyQuestionHints(generatedHints) {
			states = append(states, models.InterviewQuestionState{
				SessionID:    sessionID,
				Source:       hintSource,
				Category:     "企業別質問",
				QuestionText: hint,
				Status:       questionStatusPending,
				SortOrder:    order,
			})
			order++
		}
	}
	appendTopic := func(topic string) {
		states = append(states, models.InterviewQuestionState{
			SessionID:    sessionID,
			Source:       questionSourceTopic,
			Category:     topic,
			QuestionText: topic,
			Status:       questionStatusPending,
			SortOrder:    order,
		})
		order++
	}
	if len(axes) == 0 {
		for _, topic := range interviewTopics {
			appendTopic(topic)
		}
	} else {
		// 先頭=自己紹介・志望動機、末尾=逆質問、その間が置き換え対象
		middle := interviewTopics[1 : len(interviewTopics)-1]
		axes = axes[:min(len(axes), len(middle))]
		appendTopic(interviewTopics[0])
		for _, topic := range middle[:len(middle)-len(axes)] {
			appendTopic(topic)
		}
		for _, axis := range axes {
			key := axis.Key
			states = append(states, models.InterviewQuestionState{
				SessionID:    sessionID,
				Source:       questionSourceAxis,
				Category:     axis.CategoryLabel(),
				QuestionText: axis.Question,
				TargetAxis:   &key,
				Status:       questionStatusPending,
				SortOrder:    order,
			})
			order++
		}
		appendTopic(interviewTopics[len(interviewTopics)-1])
	}
	appendCustom(false)
	return states
}

// NeedsDeepening は回答が抽象的すぎて追質問が必要かを判定する。
// 十分な長さがあり具体性シグナルを含む回答は深掘りせず、次の質問へ進む。
func NeedsDeepening(answer string, depth int) bool {
	if depth >= maxFollowUpDepth {
		return false
	}
	trimmed := strings.TrimSpace(answer)
	if trimmed == "" || trimmed == "（聞き取れませんでした）" {
		return true
	}
	if utf8.RuneCountInString(trimmed) < minDeepeningRunes {
		return true
	}
	return isAbstractOnlyAnswer(trimmed)
}

// isAbstractOnlyAnswer は回答が具体性シグナル（数値・固有の取り組み内容）を
// 一つも含まないかを判定する。
// #881: 従来は限定的な8キーワード（頑張・チームワーク等）に一致した場合のみ
// 抽象回答とみなしていたため、これらの語を含まない曖昧な回答（例:
// 「御社のビジョンに共感し貢献したい」等の定型文）が深掘りされずに素通りしていた。
// 特定キーワードへの一致に頼らず、具体性シグナルの欠如そのものを判定基準にする。
//
// #882: ただし「担当」「開発」「改善」等は「業務改善に貢献したい」のような
// 抽象的な決意表明にも使われる弱いシグナルのため、これらの単独一致だけでは
// 具体的と判定しない（強いシグナルとの併用、または弱いシグナルが複数ある
// 場合のみ具体的とみなす）。数量表現は「案件」「個人」等との部分一致を
// 避けるため、数字直後の「件」「人」のみを検出する。
func isAbstractOnlyAnswer(answer string) bool {
	if strongSignalPattern.MatchString(answer) {
		return false
	}
	if numberedCountPattern.MatchString(answer) {
		return false
	}
	if len(weakSignalPattern.FindAllString(answer, -1)) >= 2 {
		return false
	}
	return true
}

// BuildFollowUpQuestionText は深掘り追質問のテンプレート文を返す。
//
// まず STAR（状況・課題・行動・成果）のうち欠けている要素を狙う（#794）。
// ハッシュによるバリエーション選択は回答内容と無関係なので、
// 「成果が語られていない回答に、きっかけを聞き返す」ことが起きていた。
//
// STAR が揃っている回答には、従来どおりハッシュでバリエーションを選び、
// きっかけ・継続力の観点も一定確率で含める（#1093）。
func BuildFollowUpQuestionText(originalQuestion, userAnswer string) string {
	if q, _ := STARFollowUpQuestion(userAnswer); q != "" {
		return q
	}
	snippet := strings.TrimSpace(userAnswer)
	if utf8.RuneCountInString(snippet) > 40 {
		snippet = string([]rune(snippet)[:40]) + "…"
	}
	if snippet == "" {
		snippet = "先ほどのお話"
	}

	switch followUpVariantIndex(userAnswer) {
	case 1:
		if strings.TrimSpace(originalQuestion) != "" {
			return "「" + snippet + "」について、もう少し具体的にお聞きします。" + originalQuestion + " の中で、なぜその取り組みを始めたのか（きっかけ）を教えてください。"
		}
		return "「" + snippet + "」について、なぜその取り組みを始めたのか（きっかけ）を教えてください。"
	case 2:
		if strings.TrimSpace(originalQuestion) != "" {
			return "「" + snippet + "」について、もう少し具体的にお聞きします。" + originalQuestion + " の中で、困難な時期も含めてどう継続したかを教えてください。"
		}
		return "「" + snippet + "」について、困難な時期も含めてどう継続したかを教えてください。"
	default:
		if strings.TrimSpace(originalQuestion) != "" {
			return "「" + snippet + "」について、もう少し具体的にお聞きします。" + originalQuestion + " の中で、あなた自身の役割や取った行動を教えてください。"
		}
		return "「" + snippet + "」について、具体的なエピソードやあなたの役割を教えてください。"
	}
}

func followUpVariantIndex(answer string) int {
	sum := 0
	for _, r := range answer {
		sum += int(r)
	}
	return sum % 3
}

func buildQuestionCoverage(states []models.InterviewQuestionState) map[string]any {
	requiredTotal := 0
	requiredAsked := 0
	requiredAnswered := 0
	customTotal := 0
	customAsked := 0
	deepeningCount := 0
	unaskedRequired := make([]string, 0)

	for _, st := range states {
		if st.Source == questionSourceFollowUp {
			deepeningCount++
			continue
		}
		if st.Source != questionSourceCustom {
			continue
		}
		customTotal++
		if st.Status == questionStatusAsked || st.Status == questionStatusAnswered {
			customAsked++
		}
		if !st.IsRequired {
			continue
		}
		requiredTotal++
		switch st.Status {
		case questionStatusAsked:
			requiredAsked++
		case questionStatusAnswered:
			requiredAsked++
			requiredAnswered++
		case questionStatusPending:
			unaskedRequired = append(unaskedRequired, st.QuestionText)
		}
	}

	coverageRate := 0.0
	if requiredTotal > 0 {
		coverageRate = float64(requiredAsked) / float64(requiredTotal)
	}

	return map[string]any{
		"custom_questions_coverage": map[string]any{
			"required_total":    requiredTotal,
			"required_asked":    requiredAsked,
			"required_answered": requiredAnswered,
			"required_coverage": coverageRate,
			"custom_total":      customTotal,
			"custom_asked":      customAsked,
		},
		"deepening_count":            deepeningCount,
		"unasked_required_questions": unaskedRequired,
	}
}

func mergeTeacherReportWithCoverage(teacherJSON string, coverage map[string]any) (string, error) {
	merged := map[string]any{}
	if strings.TrimSpace(teacherJSON) != "" && teacherJSON != "{}" {
		if err := json.Unmarshal([]byte(teacherJSON), &merged); err != nil {
			return teacherJSON, err
		}
	}
	for k, v := range coverage {
		merged[k] = v
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return teacherJSON, err
	}
	return string(out), nil
}
