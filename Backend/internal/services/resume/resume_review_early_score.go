package resume

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"Backend/internal/models"
	"Backend/internal/services/shared"
)

// earlyScore は、指摘の生成を待たずに先に出すスコアと総評（SOCAIAGENT-1026）。
type earlyScore struct {
	Scores  map[string]int
	Summary string
	Overall int
}

// buildEarlyScorePrompt は採点と総評だけを求める user プロンプト。指摘(items)は求めないので出力が短く、
// 本体（指摘つき）より先に返る。評価基準・応募情報の囲みは本体と同じものを使う。
func buildEarlyScorePrompt(text, companyName, jobTitle, companyInfo, candidateType string) string {
	return fmt.Sprintf(`以下は履歴書/エントリーシートのOCRテキストです。
採点と要約だけをJSONで返してください。指摘(items)は出力しないでください。

%s

%s
scoresは上の評価基準の全項目を必ず含めてください。総合点は出力しないでください（サーバー側で算出します）。
summaryは本文の内容に基づく短い総評にしてください。

出力は次のJSONのみ:
{"scores":{%s},"summary":"短い要約"}

OCRテキスト:
%s`,
		buildReviewApplicantFacts(companyName, jobTitle, companyInfo, candidateType),
		BuildResumeRubricPromptSection(), buildRubricJSONHint(),
		shared.WrapUntrustedText(text, "OCRテキスト"))
}

// requestEarlyScore は採点と総評だけを取る。失敗・解析不能・ルーブリック違反は nil（先出ししない）を返し、
// 本体の結果に任せる。
func (s *ResumeService) requestEarlyScore(ctx context.Context, blocks llmBlocks, companyName, jobTitle, candidateType, companyInfo string) *earlyScore {
	if strings.TrimSpace(companyName) != "" {
		companyInfo = prependCompanyBrief(s.lookupCompanyBriefFromCache(companyName), companyInfo)
	}
	prompt := buildEarlyScorePrompt(buildResumeText(blocks, reviewTextLimit), companyName, jobTitle, companyInfo, candidateType)
	raw, err := s.requestReviewJSON(ctx, reviewRetrySystemPrompt, prompt, ReviewModel())
	if err != nil {
		log.Printf("resume_review: 先出しの採点に失敗（本体の結果を使う）: %v", err)
		return nil
	}
	var resp aiReviewResponse
	if err := decodeJSON(raw, &resp); err != nil {
		log.Printf("resume_review: 先出しの解析に失敗（本体の結果を使う）: %v", err)
		return nil
	}
	overall, err := ComputeResumeOverallScore(resp.Scores, candidateType)
	if err != nil {
		log.Printf("resume_review: 先出しがルーブリック違反（本体の結果を使う）: %v", err)
		return nil
	}
	return &earlyScore{Scores: resp.Scores, Summary: strings.TrimSpace(resp.Summary), Overall: overall}
}

// buildReviewWithEarlyScore は buildReviewScoreItems と先出しの採点を同時に走らせ、先出しが
// 先に揃ったら onEarly（呼び出し元のゴルーチンで呼ぶ）へ渡す。出したスコア・総評は最終結果にも使い、
// 画面に出した点と保存される点がずれないようにする。
// 本体が先に終わったら先出しは打ち切り、本体の結果だけで返す。
func (s *ResumeService) buildReviewWithEarlyScore(ctx context.Context, blocks llmBlocks, companyName, jobTitle, candidateType, companyInfo string, onEarly func(*earlyScore)) (*models.ResumeReview, []models.ResumeReviewItem, error) {
	earlyCtx, cancelEarly := context.WithCancel(ctx)
	defer cancelEarly()

	earlyCh := make(chan *earlyScore, 1)
	go func() { earlyCh <- s.requestEarlyScore(earlyCtx, blocks, companyName, jobTitle, candidateType, companyInfo) }()

	type fullResult struct {
		review *models.ResumeReview
		items  []models.ResumeReviewItem
		err    error
	}
	fullCh := make(chan fullResult, 1)
	go func() {
		r, i, err := s.buildReviewScoreItems(ctx, blocks, companyName, jobTitle, candidateType, companyInfo)
		fullCh <- fullResult{r, i, err}
	}()

	var early *earlyScore
	pending := earlyCh
	for {
		select {
		case e := <-pending:
			pending = nil
			if e != nil {
				early = e
				onEarly(e)
			}
		case f := <-fullCh:
			if f.err != nil {
				return nil, nil, f.err
			}
			if early != nil {
				applyEarlyScore(f.review, early)
			}
			return f.review, f.items, nil
		}
	}
}

// applyEarlyScore は、利用者に先に見せたスコア・総評で最終のレビューを置き換える。
func applyEarlyScore(review *models.ResumeReview, e *earlyScore) {
	encoded, err := json.Marshal(e.Scores)
	if err != nil {
		return
	}
	itemScores := string(encoded)
	review.ItemScoresJSON = &itemScores
	review.Score = &e.Overall
	if e.Summary != "" {
		review.Summary = e.Summary
	}
}
