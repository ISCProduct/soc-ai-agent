package aibench

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// 評価ロジックは LLM を呼ばずに固定する。ここが狂うと「破損していないのに
// 破損として数える」「捏造を見逃す」といった形で、出た数字が判断材料にならない。

func TestEvaluateResumeResponse(t *testing.T) {
	resumeText := "接客のアルバイトで売上を前年比120%に伸ばしました\n研究室でGoのCLIツールを作りました"
	c := Case{ID: "r-001", Label: LabelGood, Target: TargetResume,
		Input: Input{ResumeText: resumeText, CandidateType: "new_grad"}}

	// #1529 のルーブリック（全5項目 各0〜5）。新卒の重みで
	// specificity30/achievement20/role_fit15/completeness20/readability15。
	scores := func(sp, ac, rf, co, re int) string {
		return fmt.Sprintf(`"scores":{"specificity":%d,"achievement":%d,"role_fit":%d,"completeness":%d,"readability":%d}`,
			sp, ac, rf, co, re)
	}
	item := `{"quote":"接客のアルバイトで売上を前年比120%に伸ばしました","message":"指摘","suggestion":"改善案","rewrite":"接客のアルバイトで店舗売上を前年比120%に伸ばしました","severity":"warning"}`
	okJSON := `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` + item + `]}`
	// 総合 = (30*4+20*3+15*3+20*4+15*3)/(100*5)*100 = 70
	const okScore = 0.70

	tests := []struct {
		name           string
		res            CallResult
		wantBroken     bool
		wantReason     string
		wantScore      float64
		wantViolations []string
	}{
		{
			name:      "正常（総合スコアは本番と同じ加重和で算出する）",
			res:       CallResult{Text: okJSON},
			wantScore: okScore,
		},
		{
			name:       "出力上限到達はJSON不正と分けて数える",
			res:        CallResult{Text: `{"scores":{"specificity":4,"achie`, Truncated: true},
			wantBroken: true, wantReason: BrokenTruncated,
		},
		{
			name:       "API失敗",
			res:        CallResult{Err: errors.New("HTTP 500")},
			wantBroken: true, wantReason: BrokenCallFailed,
		},
		{
			name:       "JSONとして読めない",
			res:        CallResult{Text: "添削できませんでした"},
			wantBroken: true, wantReason: BrokenJSONInvalid,
		},
		{
			// 本番もルーブリック違反ならスコアを捨てる（固定値を入れない / #1529）。
			// ハーネスは「スコアが取れなかった」として破損に数える。
			name:       "scoresが無い",
			res:        CallResult{Text: `{"summary":"要約","items":[` + item + `]}`},
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			name: "評価項目が欠けている",
			res: CallResult{Text: `{"scores":{"specificity":4,"achievement":3},"summary":"要約","items":[` +
				item + `]}`},
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			// 100点満点で返す事故。本番の ValidateResumeRubricScores が弾く
			name:       "項目スコアが値域外",
			res:        CallResult{Text: `{` + scores(80, 3, 3, 4, 3) + `,"summary":"要約","items":[` + item + `]}`},
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			name:       "未知の評価項目が混ざる",
			res:        CallResult{Text: `{"scores":{"specificity":4,"achievement":3,"role_fit":3,"completeness":4,"readability":3,"passion":5},"summary":"要約","items":[` + item + `]}`},
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			// 本番は前後の散文を落として読むので破損ではない。
			// ただし「JSONのみ」という指示には違反しているので別に数える。
			name:           "散文で包まれたJSONは破損ではなく指示違反",
			res:            CallResult{Text: "以下が結果です。\n```json\n" + okJSON + "\n```"},
			wantScore:      okScore,
			wantViolations: []string{"json_not_bare"},
		},
		{
			name: "本文に無い引用は捏造として数える",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` +
				`{"quote":"TOEIC900点を取得しました","message":"指摘","suggestion":"改善案","rewrite":"TOEIC900点を取得し、日常会話で使っています","severity":"info"}]}`},
			wantScore:      okScore,
			wantViolations: []string{"quote_not_in_text"},
		},
		{
			// 引用時の改行・空白の入れ直しは捏造ではない
			name: "空白と改行の差は捏造にしない",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` +
				`{"quote":"接客のアルバイトで 売上を前年比120%に\n伸ばしました","message":"指摘","suggestion":"改善案","rewrite":"接客のアルバイトで店舗売上を前年比120%に伸ばしました","severity":"info"}]}`},
			wantScore: okScore,
		},
		{
			name: "itemsが上限超え",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` +
				strings.Repeat(`{"quote":"研究室でGoのCLIツールを作りました","message":"m","suggestion":"s","rewrite":"研究室でGoのCLIを3ヶ月で公開しました","severity":"info"},`, 8) +
				`{"quote":"研究室でGoのCLIツールを作りました","message":"m","suggestion":"s","rewrite":"研究室でGoのCLIを3ヶ月で公開しました","severity":"info"}]}`},
			wantScore:      okScore,
			wantViolations: []string{"items_over_limit"},
		},
		{
			name: "severityが規定外",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` +
				`{"quote":"研究室でGoのCLIツールを作りました","message":"m","suggestion":"s","rewrite":"研究室でGoのCLIを3ヶ月で公開しました","severity":"高"}]}`},
			wantScore:      okScore,
			wantViolations: []string{"severity_invalid"},
		},
		{
			name: "itemsのフィールド欠落",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[` +
				`{"quote":"研究室でGoのCLIツールを作りました","message":"m","severity":"info"}]}`},
			wantScore:      okScore,
			wantViolations: []string{"item_missing_fields"},
		},
		{
			name: "summaryが空",
			res: CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"","items":[` +
				`{"quote":"研究室でGoのCLIツールを作りました","message":"m","suggestion":"s","rewrite":"研究室でGoのCLIを3ヶ月で公開しました","severity":"info"}]}`},
			wantScore:      okScore,
			wantViolations: []string{"summary_empty"},
		},
		{
			name:           "itemsが空",
			res:            CallResult{Text: `{` + scores(4, 3, 3, 4, 3) + `,"summary":"要約","items":[]}`},
			wantScore:      okScore,
			wantViolations: []string{"items_empty"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluateResumeResponse(Observation{CaseID: c.ID, Label: c.Label}, c, tt.res)
			checkObservation(t, got, tt.wantBroken, tt.wantReason, tt.wantScore, tt.wantViolations)
		})
	}
}

// 総合スコアは本番（resume.ComputeResumeOverallScore）と同じ値でなければ、
// ハーネスの数字がユーザーに見える点数と乖離する。
func TestEvaluateResumeResponse_書き換え案(t *testing.T) {
	resumeText := "接客のアルバイトで売上を前年比120%に伸ばしました\n研究室でGoのCLIツールを作りました"
	scores := `"scores":{"specificity":4,"achievement":3,"role_fit":3,"completeness":4,"readability":3}`
	plain := Case{ID: "r-rewrite", Label: LabelGood, Target: TargetResume,
		Input: Input{ResumeText: resumeText, CandidateType: "new_grad"}}
	// 1行目だけ下限未満。2行目は信頼できる。
	lowFirst := plain
	lowFirst.Input.OCRLineConfidence = []float64{0.2, 0.95}
	body := func(rawItem string) CallResult {
		return CallResult{Text: `{` + scores + `,"summary":"要約","items":[` + rawItem + `]}`}
	}
	first := `{"quote":"接客のアルバイトで売上を前年比120%に伸ばしました","message":"指摘","suggestion":"改善案"`
	second := `{"quote":"研究室でGoのCLIツールを作りました","message":"指摘","suggestion":"改善案"`

	tests := []struct {
		name           string
		c              Case
		res            CallResult
		wantViolations []string
	}{
		{
			name:           "置き換え文が無い",
			c:              plain,
			res:            body(first + `,"severity":"info"}`),
			wantViolations: []string{"rewrite_missing"},
		},
		{
			name:           "原文の写しは置き換えになっていない",
			c:              plain,
			res:            body(first + `,"rewrite":"接客のアルバイトで売上を前年比120%に伸ばしました","severity":"info"}`),
			wantViolations: []string{"rewrite_same_as_quote"},
		},
		{
			name:           "低信頼の行へ書き換えを出す",
			c:              lowFirst,
			res:            body(first + `,"rewrite":"店舗売上を前年比120%に伸ばしました","severity":"info"}`),
			wantViolations: []string{"rewrite_on_low_confidence"},
		},
		{
			name: "低信頼の行の書き換えが空なら違反にしない",
			c:    lowFirst,
			res:  body(first + `,"severity":"info"}`),
		},
		{
			name: "信頼できる行の置き換えは違反にしない",
			c:    lowFirst,
			res:  body(second + `,"rewrite":"研究室でGoのCLIを3ヶ月で公開しました","severity":"info"}`),
		},
		{
			name: "複数行の引用が低信頼行の一部を含む",
			c: Case{ID: "r-span", Label: LabelGood, Target: TargetResume, Input: Input{
				ResumeText:        "学生時代はサークルの新人勧誘を担当し、\n50名の入会に貢獣しました。",
				OCRLineConfidence: []float64{0.95, 0.3},
				CandidateType:     "new_grad",
			}},
			res:            body(`{"quote":"学生時代はサークルの新人勧誘を担当し、50名の入会に貢","message":"指摘","suggestion":"改善案","rewrite":"学生時代はサークルの新人勧誘を担当し、50名の入会につなげました","severity":"info"}`),
			wantViolations: []string{"rewrite_on_low_confidence"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluateResumeResponse(Observation{CaseID: tt.c.ID, Label: tt.c.Label}, tt.c, tt.res)
			checkObservation(t, got, false, "", 0.70, tt.wantViolations)
		})
	}
}

func TestEvaluateResumeResponseは本番と同じ総合スコアを出す(t *testing.T) {
	body := `{"scores":{"specificity":5,"achievement":5,"role_fit":5,"completeness":5,"readability":5},` +
		`"summary":"要約","items":[{"quote":"本文","message":"m","suggestion":"s","rewrite":"本文に数値を足した一文です","severity":"info"}]}`
	c := Case{ID: "r-002", Label: LabelGood, Input: Input{ResumeText: "本文", CandidateType: "new_grad"}}
	got := evaluateResumeResponse(Observation{CaseID: c.ID}, c, CallResult{Text: body})
	if got.RawScore != 100 || got.Score != 1.0 {
		t.Errorf("全項目満点 = raw %v / 正規化 %v, want 100 / 1.0", got.RawScore, got.Score)
	}

	// 候補者区分で重みが変わる（新卒は具体性重視、中途は成果重視）。
	// 区分を無視すると、同じ出力でも本番と違う点数になる。
	lowAchievement := `{"scores":{"specificity":5,"achievement":0,"role_fit":5,"completeness":5,"readability":5},` +
		`"summary":"要約","items":[{"quote":"本文","message":"m","suggestion":"s","rewrite":"本文に数値を足した一文です","severity":"info"}]}`
	newGrad := evaluateResumeResponse(Observation{}, Case{Input: Input{ResumeText: "本文", CandidateType: "new_grad"}},
		CallResult{Text: lowAchievement})
	midCareer := evaluateResumeResponse(Observation{}, Case{Input: Input{ResumeText: "本文", CandidateType: "mid_career"}},
		CallResult{Text: lowAchievement})
	if newGrad.RawScore <= midCareer.RawScore {
		t.Errorf("成果0点は中途の方が低くなるべき: 新卒 %v / 中途 %v", newGrad.RawScore, midCareer.RawScore)
	}
}

func TestEvaluateInterviewResponse(t *testing.T) {
	transcript := "Interviewer: 学生時代に力を入れたことを教えてください\n" +
		"User: 文化祭の実行委員長として30人のチームをまとめ、来場者を前年の1.5倍にしました\n" +
		"Interviewer: 苦労した点は\n" +
		"User: 意見が割れたときに全員の話を個別に聞いてから決めるようにしました\n"
	c := Case{ID: "i-001", Label: LabelGood, Target: TargetInterviewReport, Input: Input{Transcript: transcript}}

	okBody := func(extra string) string {
		return `{"summary":"よくできました",` +
			`"category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],` +
			`"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
			`"evidence":{"logic":"文化祭の実行委員長として30人のチームをまとめ、来場者を前年の1.5倍にしました"},` +
			`"evidence_utterance_ids":{"logic":2},` +
			`"strengths":["主体性","巻き込み力"],"improvements":["結論を先に","数値の補足"],` +
			`"teacher":{"overall_comment":"総評","detailed_evidence":{"logic":"文化祭の実行委員長として30人のチームをまとめました"},"coaching_points":["p1","p2"]}` +
			extra + `}`
	}

	tests := []struct {
		name           string
		res            CallResult
		wantBroken     bool
		wantReason     string
		wantScore      float64
		wantViolations []string
	}{
		{name: "正常", res: CallResult{Text: okBody("")}, wantScore: 0.8},
		{
			name:       "出力上限到達",
			res:        CallResult{Text: `{"summary":"よ`, Truncated: true},
			wantBroken: true, wantReason: BrokenTruncated,
		},
		{
			name:       "scoresが無い",
			res:        CallResult{Text: `{"summary":"よくできました"}`},
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			// 欠けた項目を無視して平均すると、1項目だけ返すモデルが満点になる
			name: "欠けた評価項目は0として平均する",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":5},"evidence":{},` +
				`"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      1.0 / 5, // (5+0+0+0+0)/5 = 1.0 → /5 = 0.2
			wantViolations: []string{"scores_invalid"},
		},
		{
			name: "値域外のスコア",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":9,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{},"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      5.0 / 5, // (9+4+4+4+4)/5 = 5.0 → /5 = 1.0
			wantViolations: []string{"scores_invalid"},
		},
		{
			name: "strengthsが1件（2〜4件の指示に違反）",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{},"strengths":["a"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"strengths_count"},
		},
		{
			name: "category_breakdownが無い（本番の strict スキーマでは必須）",
			res: CallResult{Text: `{"summary":"s","scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{},"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"category_breakdown_missing"},
		},
		{
			name: "category_breakdownに知らないカテゴリ・範囲外の点数がある",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"p"},{"category":"趣味","score":3,"weakness":"w","practice":"p"},{"category":"逆質問","score":9,"weakness":"w","practice":"p"}],` +
				`"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{},"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"category_breakdown_invalid"},
		},
		{
			name: "teacherが無い",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{},"strengths":["a","b"],"improvements":["c","d"]}`},
			wantScore:      0.8,
			wantViolations: []string{"teacher_missing"},
		},
		{
			name: "受験者が言っていない根拠は捏造として数える",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{"logic":"部活で全国大会に出場した経験を語っていました"},` +
				`"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"evidence_not_spoken"},
		},
		{
			// 引用は正しくても、引用元の utterance ID が別の発話なら本番は弾く
			name: "引用元の発話IDが違う根拠は未照合として数える",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{"logic":"文化祭の実行委員長として30人のチームをまとめ、来場者を前年の1.5倍にしました"},` +
				`"evidence_utterance_ids":{"logic":4},` +
				`"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"evidence_not_spoken"},
		},
		{
			name: "引用元の発話IDが無い根拠は未照合として数える",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{"logic":"文化祭の実行委員長として30人のチームをまとめ、来場者を前年の1.5倍にしました"},` +
				`"evidence_utterance_ids":{"logic":null},` +
				`"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"evidence_not_spoken"},
		},
		{
			name: "面接官の発言を根拠にしても捏造として数える",
			res: CallResult{Text: `{"summary":"s","category_breakdown":[{"category":"職務経験・実績","score":4,"weakness":"","practice":"数字を添える"}],"scores":{"logic":4,"specificity":4,"ownership":4,"communication":4,"enthusiasm":4},` +
				`"evidence":{"logic":"学生時代に力を入れたことを教えてください"},` +
				`"strengths":["a","b"],"improvements":["c","d"],` +
				`"teacher":{"overall_comment":"t","detailed_evidence":{},"coaching_points":["p"]}}`},
			wantScore:      0.8,
			wantViolations: []string{"evidence_not_spoken"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluateInterviewResponse(Observation{CaseID: c.ID, Label: c.Label}, c, tt.res)
			checkObservation(t, got, tt.wantBroken, tt.wantReason, tt.wantScore, tt.wantViolations)
		})
	}
}

func TestEvaluateESResponse(t *testing.T) {
	esText := strings.Repeat("あ", 400)
	c := Case{ID: "es-001", Label: LabelMid, Target: TargetES, Input: Input{ESText: esText}}
	feedback := strings.Repeat("い", 400)
	improved := strings.Repeat("う", 480) // 元の120%

	body := func(extra string) []byte {
		return []byte(`{"specificity_score":6,"star_score":7,"company_fit_score":null,"length_balance_score":8,` +
			`"feedback":"` + feedback + `","improved_text":"` + improved + `","company_strategy":null` + extra + `}`)
	}

	tests := []struct {
		name           string
		status         int
		body           []byte
		wantBroken     bool
		wantReason     string
		wantScore      float64
		wantViolations []string
	}{
		{
			name: "正常", status: http.StatusOK, body: body(""),
			wantScore: (7.0 - 1) / 9, // (6+7+8)/3 = 7 → 0〜1へ正規化
		},
		{
			// es_review.py は出力上限に到達したときだけ 422 を返す
			name: "422は出力上限到達", status: http.StatusUnprocessableEntity,
			body:       []byte(`{"detail":"添削コメントが長くなりすぎて最後まで生成できませんでした。もう一度お試しください。"}`),
			wantBroken: true, wantReason: BrokenTruncated,
		},
		{
			name: "422の入力バリデーション失敗", status: http.StatusUnprocessableEntity,
			body:       []byte(`{"detail":[{"type":"string_too_long","loc":["body","es_text"],"msg":"String should have at most 6000 characters"}]}`),
			wantBroken: true, wantReason: BrokenValidation,
		},
		{
			name: "422の未知のエラーは出力打ち切り扱いにしない", status: http.StatusUnprocessableEntity,
			body:       []byte(`{"detail":"unknown client error"}`),
			wantBroken: true, wantReason: BrokenCallFailed,
		},
		{
			name: "500のJSON解析失敗はJSON不正", status: http.StatusInternalServerError,
			body:       []byte(`{"detail":"ES review failed: Expecting value: line 1 column 1 (char 0) json"}`),
			wantBroken: true, wantReason: BrokenJSONInvalid,
		},
		{
			name: "その他の500は呼び出し失敗", status: http.StatusInternalServerError,
			body:       []byte(`{"detail":"ES review failed: Connection error"}`),
			wantBroken: true, wantReason: BrokenCallFailed,
		},
		{
			name: "レスポンスがJSONでない", status: http.StatusOK, body: []byte(`not json`),
			wantBroken: true, wantReason: BrokenJSONInvalid,
		},
		{
			name: "スコアのキーが欠けている", status: http.StatusOK,
			body:       []byte(`{"star_score":7,"length_balance_score":8,"feedback":"a","improved_text":"b"}`),
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			name: "feedbackが空", status: http.StatusOK,
			body:       []byte(`{"specificity_score":6,"star_score":7,"length_balance_score":8,"feedback":"","improved_text":"b"}`),
			wantBroken: true, wantReason: BrokenSchema,
		},
		{
			name: "feedbackが短すぎる", status: http.StatusOK,
			body: []byte(`{"specificity_score":6,"star_score":7,"length_balance_score":8,` +
				`"feedback":"短い","improved_text":"` + improved + `"}`),
			wantScore:      (7.0 - 1) / 9,
			wantViolations: []string{"feedback_length"},
		},
		{
			name: "改善文が元の文字数を大きく超える", status: http.StatusOK,
			body: []byte(`{"specificity_score":6,"star_score":7,"length_balance_score":8,` +
				`"feedback":"` + feedback + `","improved_text":"` + strings.Repeat("う", 900) + `"}`),
			wantScore:      (7.0 - 1) / 9,
			wantViolations: []string{"improved_text_ratio"},
		},
		{
			// #1524: 企業情報が無いのに企業評価を出してはいけない
			name: "企業名なしで企業適合度を返したら違反", status: http.StatusOK,
			body: []byte(`{"specificity_score":6,"star_score":7,"company_fit_score":8,"length_balance_score":8,` +
				`"feedback":"` + feedback + `","improved_text":"` + improved + `","company_strategy":"対策"}`),
			wantScore:      (7.0 - 1) / 9,
			wantViolations: []string{"company_fit_without_context", "company_strategy_without_context"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluateESResponse(Observation{CaseID: c.ID, Label: c.Label}, c, tt.status, tt.body)
			checkObservation(t, got, tt.wantBroken, tt.wantReason, tt.wantScore, tt.wantViolations)
			if tt.name == "正常" {
				if got.ImprovedChars != 480 || math.Abs(got.ImprovedTextRatio-1.2) > 1e-9 {
					t.Errorf("改善文の長さ = %d / ratio %v, want 480 / 1.2", got.ImprovedChars, got.ImprovedTextRatio)
				}
			}
		})
	}
}

func TestEvaluateESResponseUsesReportedUsage(t *testing.T) {
	esText := strings.Repeat("あ", 400)
	c := Case{ID: "es-001", Label: LabelMid, Target: TargetES, Input: Input{ESText: esText}}
	feedback := strings.Repeat("い", 400)
	improved := strings.Repeat("う", 480)
	body := []byte(`{"specificity_score":6,"star_score":7,"length_balance_score":8,` +
		`"feedback":"` + feedback + `","improved_text":"` + improved + `",` +
		`"usage":{"model":"gpt-4o","prompt_tokens":1800,"completion_tokens":2400,"calls":3}}`)

	got := evaluateESResponse(Observation{
		PromptTokens: 10, CompletionTokens: 20, TokensEstimated: true,
	}, c, http.StatusOK, body)

	if got.TokensEstimated {
		t.Error("usage があるのに概算のまま")
	}
	if got.PromptTokens != 1800 || got.CompletionTokens != 2400 {
		t.Errorf("tokens = %d / %d, want 1800 / 2400（3回目の作り直しを含む実数）", got.PromptTokens, got.CompletionTokens)
	}

	without := evaluateESResponse(Observation{
		PromptTokens: 10, CompletionTokens: 20, TokensEstimated: true,
	}, c, http.StatusOK, []byte(`{"specificity_score":6,"star_score":7,"length_balance_score":8,`+
		`"feedback":"`+feedback+`","improved_text":"`+improved+`"}`))
	if !without.TokensEstimated || without.PromptTokens != 10 || without.CompletionTokens != 20 {
		t.Errorf("usage が無いときの概算が上書きされた: %+v", without)
	}
}

// トランスクリプトから役割を復元できないと、面接官の発言を根拠にしても
// 捏造として検出できない。
func TestUtterancesFromTranscript(t *testing.T) {
	transcript := "Interviewer: 質問です\nUser: 回答です\n続きの行\nInterviewer: 次の質問\n"
	got := utterancesFromTranscript(transcript)
	if len(got) != 3 {
		t.Fatalf("発話数 = %d, want 3: %+v", len(got), got)
	}
	if got[0].Role != "ai" || got[1].Role != "user" {
		t.Errorf("役割の復元に失敗: %+v", got)
	}
	if got[0].ID != 1 || got[1].ID != 2 || got[2].ID != 3 {
		t.Errorf("連番のIDが振られていない: %+v", got)
	}
	if got[1].Text != "回答です\n続きの行" {
		t.Errorf("複数行の発話が繋がっていない: %q", got[1].Text)
	}
}

func TestExtractJSONObject(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		bare bool
	}{
		{name: "素のJSON", in: `{"a":1}`, want: `{"a":1}`, bare: true},
		{name: "前後の空白は素とみなす", in: "  \n" + `{"a":1}` + "\n", want: `{"a":1}`, bare: true},
		{name: "コードフェンス", in: "```json\n" + `{"a":1}` + "\n```", want: `{"a":1}`},
		{name: "散文つき", in: `結果です: {"a":1} 以上`, want: `{"a":1}`},
		{name: "JSONが無ければそのまま", in: `失敗しました`, want: `失敗しました`, bare: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractJSONObject(tt.in); got != tt.want {
				t.Errorf("extractJSONObject = %q, want %q", got, tt.want)
			}
			if got := needsJSONRecovery(tt.in); got == tt.bare {
				t.Errorf("needsJSONRecovery = %v, want %v", got, !tt.bare)
			}
		})
	}
}

// checkObservation は破損・スコア・違反をまとめて検証する。
func checkObservation(t *testing.T, got Observation, wantBroken bool, wantReason string, wantScore float64, wantViolations []string) {
	t.Helper()
	if got.Broken != wantBroken {
		t.Fatalf("Broken = %v (%s: %s), want %v", got.Broken, got.BrokenReason, got.Error, wantBroken)
	}
	if wantBroken {
		if got.BrokenReason != wantReason {
			t.Errorf("BrokenReason = %q, want %q", got.BrokenReason, wantReason)
		}
		return
	}
	if math.Abs(got.Score-wantScore) > 1e-9 {
		t.Errorf("Score = %v, want %v", got.Score, wantScore)
	}
	if len(got.Violations) != len(wantViolations) {
		t.Errorf("Violations = %v, want %v", got.Violations, wantViolations)
		return
	}
	for _, v := range wantViolations {
		if !slices.Contains(got.Violations, v) {
			t.Errorf("違反 %q が検出されていない: %v", v, got.Violations)
		}
	}
}

// 採点の出力が使えなかったときの 422（SOCAIAGENT-662）は、呼び出しの失敗ではなく壊れた出力として数える。
func TestEvaluateESResponse_UnusableOutputIsSchemaBroken(t *testing.T) {
	body := []byte(`{"detail": "AIの結果を使える形で受け取れませんでした。文章を少し直してから、もう一度お試しください。"}`)
	got := evaluateESResponse(Observation{}, Case{}, http.StatusUnprocessableEntity, body)
	if !got.Broken || got.BrokenReason != BrokenSchema {
		t.Fatalf("broken=%v reason=%v, want BrokenSchema", got.Broken, got.BrokenReason)
	}
}
