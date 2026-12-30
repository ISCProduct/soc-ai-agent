package resume

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/repositories"
	"Backend/internal/services/piimask"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/ragclient"
)

// ctx はリクエストIDを RAG まで伝播させるために受け取る(#1188)
func (s *ResumeService) ReviewDocument(ctx context.Context, documentID uint, requestingUserID uint, companyName string, jobTitle string, candidateType string) (*models.ResumeReview, []models.ResumeReviewItem, []FormatFinding, error) {
	// クエリを user_id でスコープする。所有者以外には見つからない（#1156）
	doc, err := s.repo.FindDocumentByIDForUser(documentID, requestingUserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, nil, nil, shared.ErrForbidden
		}
		return nil, nil, nil, err
	}
	if strings.TrimSpace(companyName) == "" && strings.TrimSpace(jobTitle) == "" {
		return nil, nil, nil, &shared.ValidationError{Message: "応募企業名または応募職種を入力してください"}
	}
	canonicalName, err := s.ensureRealCompany(ctx, companyName)
	if err != nil {
		return nil, nil, nil, err
	}
	companyName = canonicalName

	workDir, err := s.ensureWorkingDir(doc.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer os.RemoveAll(workDir)

	pdfPath, normalizedStored, err := s.normalizeToPDF(doc, workDir)
	if err != nil {
		return nil, nil, nil, err
	}
	doc.NormalizedPath = normalizedStored
	doc.Status = "normalized"
	if err := s.repo.UpdateDocument(doc); err != nil {
		return nil, nil, nil, err
	}

	if err := validatePathInDir(pdfPath, workDir); err != nil {
		return nil, nil, nil, fmt.Errorf("invalid pdf path: %w", err)
	}
	blocks, err := s.extractTextBlocks(doc, pdfPath)
	if err != nil {
		return nil, nil, nil, err
	}
	hasText := false
	for _, block := range blocks {
		if strings.TrimSpace(block.Text) != "" {
			hasText = true
			break
		}
	}
	if !hasText {
		return nil, nil, nil, &shared.ValidationError{Message: "履歴書からテキストを抽出できませんでした。PDF の画質や形式を確認してください"}
	}
	if err := s.repo.ReplaceTextBlocks(doc.ID, blocks); err != nil {
		return nil, nil, nil, err
	}

	findings := formatFindingsFor(blocks)
	// 外へ送るのは伏字済みの写しだけ。保存した本文と注釈PDFの位置は元のまま。失敗したら送らない
	masked, err := s.maskBlocksForLLM(doc.UserID, blocks)
	if err != nil {
		return nil, nil, nil, err
	}
	review, items, err := s.buildResumeReviewWithAI(ctx, masked, companyName, jobTitle, candidateType, doc.UserID)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := s.persistReview(doc, review, items); err != nil {
		return nil, nil, nil, err
	}

	if _, err := s.finalizeDocument(doc, pdfPath, review, items); err != nil {
		return review, items, findings, err
	}

	return review, items, findings, nil
}

// 評価ハーネス（cmd/aibench）が本番と同じ指示・同じ呼び出し条件で測れるように、
// プロンプトと呼び出しパラメータを公開する（#1525）。
// ハーネス側に写すと、本文やパラメータを直した瞬間に測っている対象が本番と
// 別物になり、出た数字が判断材料として使えなくなる。
const (
	// ReviewSystemPrompt はレビュー生成の system プロンプト。
	// rewrite は原文をそのまま置き換える一文。説明は suggestion に分ける（#1942）。
	ReviewSystemPrompt = "あなたは日本語の履歴書・エントリーシートを添削する専門家です。指摘ごとに、原文をそのまま置き換えられる一文をJSON形式で提示します。"

	// reviewRetrySystemPrompt は指摘不足・スコア不正のときのやり直し用 system プロンプト。
	// どちらの経路も JSON mode で呼ぶため、"JSON" の語を必ず含めること（#1583）。
	reviewRetrySystemPrompt = "あなたは日本語の履歴書・エントリーシートを添削する専門家です。JSON形式で出力してください。"

	// ReviewMaxOutputTokens はレビュー生成の出力上限。
	//
	// 指摘8件（引用・指摘・説明・置き換え文の4文×8）が出力の大半で、#1529 で追加した
	// scores 5項目は数十トークン程度。置き換え文を足す前の実測は8件で約1310〜1360
	// トークン。1文分増えても 2400 には収まる想定で、上限に達したときは
	// requestReviewJSON が枠を倍にして1度だけやり直す。
	ReviewMaxOutputTokens = 2400

	// ReviewTemperature はレビュー生成（採点を含む）の温度。同一入力での点のゆらぎを下げるため、
	// 面接レポート（interview.ReportTemperature, SOCAIAGENT-513）と同じ 0.01 にする（SOCAIAGENT-699）。
	// 0 にしないのは、温度を省略する経路で API 既定の 1.0 になりうるため。
	// seed は固定しない。この呼び出しは Responses API で、seed のパラメータが無い。
	ReviewTemperature = 0.01

	// ReviewMaxItems はプロンプトが指定している items の上限。
	// プロンプト本文と指示遵守率の判定で同じ値を使う。
	ReviewMaxItems = 8

	// reviewTextLimit はプロンプトへ載せるOCRテキストの上限バイト数。
	reviewTextLimit = 30000
)

// ReviewModel はレビューに使うモデル名を返す（env 未設定なら既定）。
func ReviewModel() string {
	if m := strings.TrimSpace(os.Getenv("OPENAI_REVIEW_MODEL")); m != "" {
		return m
	}
	return "gpt-4o-mini"
}

// errReviewOutputTruncated は出力上限に達して JSON が完結しなかったことを表す。
//
// ValidationError にしてあるのは、コントローラが 422 に写すため。
// #1521 の ES 添削（docs/wiki/rag-service.md）も再試行後の上限到達は 422 で返す。
// 文言はそのまま学生に見えるため、内部事情は書かない。
var errReviewOutputTruncated error = &shared.ValidationError{
	Message: "AIレビューの出力が長すぎて途中で切れました。再度お試しください",
}

// requestReviewJSON はレビュー用の JSON を取得する。
// 出力上限に達したら枠を倍にして1度だけやり直し、それでも切れたら
// errReviewOutputTruncated を返す（#1521 の定石。docs/wiki/rag-service.md）。
//
// クライアント内部にも枠を倍にする再試行はあるが、発火条件は
// 「本文が空で、エラー文に max_output_tokens が含まれる」ときだけで、
// 本文が途中まで返っているときは発火しない。そこがここの担当分である。
//
// 切れた本文を decodeJSON へ渡さないのは、現在のスキーマでは items が最後の
// フィールドなので必ず解析エラーになるものの、**エラー文言が
// 「解析に失敗しました」になって原因が上限だと分からない**ため。
// items を最後以外へ動かすと途中までが読めてしまう余地も残るので、
// スキーマ変更に対する保険も兼ねている。
//
// ctx はリクエストの ctx を渡す（#1993）。context.Background() から始めると、機能名・実行主体
// （利用者単位の予算ブレーカー #1776 が数える）・クライアント切断時のキャンセルがすべて届かない。
func (s *ResumeService) requestReviewJSON(ctx context.Context, systemPrompt, userPrompt, model string) (string, error) {
	return s.requestReviewJSONStream(ctx, systemPrompt, userPrompt, model, nil)
}

// requestReviewJSONStream は requestReviewJSON の onDelta 付き。onDelta があるときは初回（通常枠）だけ
// ストリームで呼び、本文の差分ごとに onDelta を呼ぶ。倍枠のやり直しは非ストリームで onDelta を呼ばない
// （先出しの値は初回のものに固定するため。SOCAIAGENT-1026）。
func (s *ResumeService) requestReviewJSONStream(ctx context.Context, systemPrompt, userPrompt, model string, onDelta func(string)) (string, error) {
	ctx = usagectx.WithFeature(ctx, usagectx.FeatureResumeReview)
	// 同じ枠・同じ温度でやり直しても同じ位置で切れるので、枠を倍にする方だけ試す。
	for i, maxTokens := range []int{ReviewMaxOutputTokens, ReviewMaxOutputTokens * 2} {
		// 上限到達を検知するためフラグ付きのコンテキストで呼ぶ（#1529）。
		aiCtx := openai.WithTruncationFlag(ctx)
		// JSON mode で呼ぶ（#1583）。素の JSON しか返らなくなるので、decodeJSON の
		// 復旧処理（'{' 〜 '}' の切り出し）は保険として残るだけで通らなくなる。
		// JSON mode がプロンプトへ要求する "JSON" の語は、初回の ReviewSystemPrompt と
		// やり直し側の system プロンプトの両方に入っている。
		var raw string
		var err error
		if i == 0 && onDelta != nil {
			raw, err = s.aiClient.ResponsesJSONStreamWithMaxTokens(aiCtx, systemPrompt, userPrompt, ReviewTemperature, maxTokens, onDelta, model) // ai-usage: feature set by requestReviewJSONStream（この関数の先頭で付けている）
		} else {
			raw, err = s.aiClient.ResponsesJSONWithMaxTokens(aiCtx, systemPrompt, userPrompt, ReviewTemperature, maxTokens, model) // ai-usage: feature set by requestReviewJSONStream（この関数の先頭で付けている）
		}
		if err != nil {
			return "", err
		}
		if !openai.OutputTruncated(aiCtx) {
			return raw, nil
		}
		log.Printf("resume_review: 出力が max_output_tokens=%d に達して切れた（解析しない）", maxTokens)
	}
	return "", errReviewOutputTruncated
}

type aiReviewResponse struct {
	// Scores はルーブリックの項目別スコア（各0〜5）。総合スコアは
	// ComputeResumeOverallScore でサーバー側が算出するため LLM には出させない（#1529）。
	Scores         map[string]int `json:"scores"`
	Summary        string         `json:"summary"`
	CompanySummary string         `json:"company_summary,omitempty"`
	Items          []aiReviewItem `json:"items"`
}

type aiReviewItem struct {
	Quote      string `json:"quote"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
	// Rewrite は quote をそのまま置き換えられる一文。説明は Suggestion。
	Rewrite    string `json:"rewrite"`
	Severity   string `json:"severity"`
	PageHint   int    `json:"page_hint,omitempty"`
	BlockIndex int    `json:"block_index,omitempty"`
}

type ragReviewRequest struct {
	ResumeText       string `json:"resume_text"`
	CompanyName      string `json:"company_name"`
	JobTitle         string `json:"job_title"`
	CompanyContext   string `json:"company_context,omitempty"`
	CandidateContext string `json:"candidate_context,omitempty"`
}

type ragReviewResponse struct {
	Report string `json:"report"`
	// Usage は RAG が使った OpenAI の使用量（企業情報の Web Search・要約・レポートの生成。SOCAIAGENT-555）
	Usage *openai.RAGUsage `json:"usage"`
}

// reportRAGUsage は RAG の使用量を、職務経歴書レビューの機能名で api_call_logs へ記録する（SOCAIAGENT-555）。
// RAG は記録先を持たないので、ここでしか残せない。使用量が無い（古い RAG）ときは何もしない。
func (s *ResumeService) reportRAGUsage(ctx context.Context, usage *openai.RAGUsage, latency time.Duration) {
	if usage == nil || s.aiClient == nil {
		return
	}
	s.aiClient.ReportRAGUsage(usagectx.WithFeature(ctx, usagectx.FeatureResumeReview), *usage, latency)
}

// candidateContextForRAG はチャット診断スコアの要約を RAG へ渡す文言にする。
func (s *ResumeService) candidateContextForRAG(userID uint) string {
	if s.crossFeature == nil || userID == 0 {
		return ""
	}
	return s.crossFeature.BuildResumeContextFromUser(userID)
}

// ctx はリクエストIDを RAG へ伝播させるために受け取る(#1188)
// brief は呼び出し側で1回だけ引いた企業 brief。ここで引き直すと、未生成の企業で AI の生成が二重に走る（SOCAIAGENT-1025）
func (s *ResumeService) fetchRAGReport(ctx context.Context, resumeText, companyName, jobTitle, brief string, userID uint) (string, error) {
	baseURL := config.RAGReviewURL()
	if baseURL == "" {
		return "", errors.New("RAG_REVIEW_URL is not set")
	}

	log.Printf("resume_review: rag request company=%q job_title=%q", companyName, jobTitle)

	payload := ragReviewRequest{
		ResumeText:       resumeText,
		CompanyName:      companyName,
		JobTitle:         jobTitle,
		CompanyContext:   brief,
		CandidateContext: s.candidateContextForRAG(userID),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	url := strings.TrimRight(baseURL, "/") + "/resume/review"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	ragclient.SetAuthHeader(req)

	client := &http.Client{Timeout: 45 * time.Second}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("rag review failed: %s", strings.TrimSpace(string(respBody)))
	}

	response := ragReviewResponse{}
	if err := json.Unmarshal(respBody, &response); err != nil {
		return "", err
	}
	// レポートが空でも RAG は課金済みなので、先に記録する
	s.reportRAGUsage(ctx, response.Usage, time.Since(started))
	if strings.TrimSpace(response.Report) == "" {
		return "", errors.New("rag report is empty")
	}
	log.Printf("resume_review: rag response length=%d", len(response.Report))
	return response.Report, nil
}

// fetchRAGReportStream は FastAPI ストリーミングエンドポイントを呼び出し、
// SSE レスポンスボディ (io.ReadCloser) を返す。呼び出し元がクローズする責務を持つ。
// brief は呼び出し側で1回だけ引いた企業 brief（採点と同じものを使う。SOCAIAGENT-1025）。
func (s *ResumeService) fetchRAGReportStream(ctx context.Context, resumeText, companyName, jobTitle, brief string, userID uint) (io.ReadCloser, error) {
	baseURL := config.RAGReviewURL()
	if baseURL == "" {
		return nil, errors.New("RAG_REVIEW_URL is not set")
	}

	payload := ragReviewRequest{
		ResumeText:       resumeText,
		CompanyName:      companyName,
		JobTitle:         jobTitle,
		CompanyContext:   brief,
		CandidateContext: s.candidateContextForRAG(userID),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	url := strings.TrimRight(baseURL, "/") + "/resume/review/stream"
	// http.Client.Timeout は本文の読み取りまで含むので、長い生成を途中で切ってしまう。
	// そこで全体の上限は ctx で、無通信の上限は本文を読むたびに延ばすタイマーでかける（SOCAIAGENT-656）。
	streamCtx, cancel := context.WithTimeout(ctx, config.ResumeRAGStreamTimeout())
	idle := newIdleCanceler(config.ResumeRAGStreamIdleTimeout(), cancel)
	req, err := http.NewRequestWithContext(streamCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		idle.stop()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	ragclient.SetAuthHeader(req)

	// 応答のヘッダーが来るまでの待ちも、無通信として数える
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		idle.stop()
		return nil, idle.wrap(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		idle.stop()
		return nil, fmt.Errorf("rag stream request failed: status %d", resp.StatusCode)
	}
	return &idleTimeoutBody{ReadCloser: resp.Body, idle: idle}, nil
}

// ErrRAGStreamIdle は RAG のストリームが無通信の上限を超えて切断されたこと（SOCAIAGENT-656）。
var ErrRAGStreamIdle = errors.New("rag stream idle timeout")

// idleCanceler は、無通信が idle を超えたら cancel を呼ぶ。touch で延ばす。
type idleCanceler struct {
	idle     time.Duration
	cancel   context.CancelFunc
	timer    *time.Timer
	timedOut atomic.Bool
}

func newIdleCanceler(idle time.Duration, cancel context.CancelFunc) *idleCanceler {
	c := &idleCanceler{idle: idle, cancel: cancel}
	c.timer = time.AfterFunc(idle, func() {
		c.timedOut.Store(true)
		cancel()
	})
	return c
}

func (c *idleCanceler) touch() { c.timer.Reset(c.idle) }

// stop はタイマーを止めて ctx を解放する。二度呼んでもよい。
func (c *idleCanceler) stop() {
	c.timer.Stop()
	c.cancel()
}

// wrap は、無通信で切ったときのエラーを ErrRAGStreamIdle で包む（ログで理由を分けるため）。
func (c *idleCanceler) wrap(err error) error {
	if err != nil && c.timedOut.Load() {
		return fmt.Errorf("%w (%s): %w", ErrRAGStreamIdle, c.idle, err)
	}
	return err
}

// idleTimeoutBody は、読めるたびに無通信のタイマーを延ばす本文。Close で ctx を解放する。
type idleTimeoutBody struct {
	io.ReadCloser
	idle *idleCanceler
}

func (b *idleTimeoutBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.idle.touch()
	}
	if err != nil && !errors.Is(err, io.EOF) {
		err = b.idle.wrap(err)
	}
	return n, err
}

func (b *idleTimeoutBody) Close() error {
	b.idle.stop()
	return b.ReadCloser.Close()
}

// ReviewDocumentStream はドキュメントを前処理した後、SSEでRAGレポートをストリーミングし、
// 最後にスコア・指摘事項を complete イベントとして送信する。
// finalizeDocument は注釈PDFを作り、status を reviewed にして保存する。
// 戻り値は「注釈PDFが使えるか」と、status 保存の失敗。
//
// 注釈は付加機能なので、失敗してもレビュー済みであることは変わらない。
// ここで早期 return して status を保存しそこねると、レビューは保存済みなのに
// 教員一覧と統合プロファイル(doc.Status == "reviewed" を見ている)に
// 出てこない。通常経路とストリーム経路で2度これを踏んだので処理を1つにする。
//
// 注釈に失敗したら AnnotatedPath は空にする。再レビュー時に前回の注釈PDFが
// 残っていると、新しいレビュー本文と古い指摘入りPDFが組で配られる。
func (s *ResumeService) finalizeDocument(
	doc *models.ResumeDocument,
	pdfPath string,
	review *models.ResumeReview,
	items []models.ResumeReviewItem,
) (annotatedAvailable bool, err error) {
	if _, annotatedStored, annotateErr := s.annotatePDF(pdfPath, doc, review, items); annotateErr != nil {
		log.Printf("resume_review: annotatePDF failed document_id=%d err=%v", doc.ID, annotateErr)
		doc.AnnotatedPath = ""
	} else {
		doc.AnnotatedPath = annotatedStored
		annotatedAvailable = true
	}

	doc.Status = "reviewed"
	if err := s.repo.UpdateDocument(doc); err != nil {
		log.Printf("resume_review: UpdateDocument failed document_id=%d err=%v", doc.ID, err)
		return annotatedAvailable, err
	}
	return annotatedAvailable, nil
}

// persistReview はレビュー本体・指摘項目・スコア連携をまとめて保存する。
//
// 通常経路(ReviewDocument)とストリーム経路(ReviewDocumentStream)の両方から呼ぶ。
// 以前はこの一連がストリーム側に無く、フロントが使っているのはストリーム側
// だったため、画面にはレビューが出るのに resume_reviews は0件のままだった(#1332)。
// 学生は画面を閉じるとレビューを二度と見られず、スコアが無いので
// EvaluateResumeStatus は永久に「要対応」と判定し、履歴書スコアが
// user_weight_scores に載らずフライホイールも回っていなかった。
//
// 二度と片側だけ育たないよう、保存はここ1箇所に集約する。
func (s *ResumeService) persistReview(doc *models.ResumeDocument, review *models.ResumeReview, items []models.ResumeReviewItem) error {
	review.DocumentID = doc.ID
	if err := s.repo.CreateReview(review); err != nil {
		return err
	}
	for i := range items {
		items[i].ReviewID = review.ID
	}
	if err := s.repo.ReplaceReviewItems(review.ID, items); err != nil {
		return err
	}

	// スコア連携の失敗はレビュー保存を巻き戻すほどではない。ログに残して続ける。
	// 書き込み先は FE の session_id ではなく診断セッション（面接/ES と同じ）。
	// FE 依存だと空・古い session に書いてマッチングが回らない。
	if s.crossFeature != nil {
		targetSession, err := s.crossFeature.ResolveDiagnosisSessionID(doc.UserID)
		if err != nil {
			log.Printf("[Resume] diagnosis session resolve failed user=%d: %v\n", doc.UserID, err)
			return nil
		}
		if err := s.crossFeature.UpdateScoresFromResumeReview(doc.UserID, targetSession, review, items); err != nil {
			log.Printf("[Resume] crossFeature score update failed: %v\n", err)
			return nil
		}
		// スコアが無いレビューは反映していないので再マッチしない。
		if review.Score == nil || s.matchingRunner == nil || repositories.IsInterviewSnapshotSession(targetSession) {
			return nil
		}
		userID, sessionID, orgID := doc.UserID, targetSession, doc.OrganizationID
		s.requestRematch(userID, orgID, sessionID)
	}
	return nil
}

// reviewProgressEvent は、画面の進み具合表示に使う progress イベントを作る。
// stage は 0=書類を読み取る / 1=内容を確認する / 2=レポートを書く / 3=仕上げをする。
// percent は処理の節目ごとの目安で、実測の進捗ではない。
func reviewProgressEvent(stage, percent int, message string) map[string]any {
	return map[string]any{"type": "progress", "stage": stage, "percent": percent, "message": message}
}

func (s *ResumeService) ReviewDocumentStream(ctx context.Context, documentID uint, requestingUserID uint, companyName, jobTitle, candidateType string, rw http.ResponseWriter) error {
	// RAG の中継と採点の先出しが同じ w に書いても、SSE の1行が混ざらないようにする
	w := &lockedSSEWriter{w: rw}
	sendEvent := func(v map[string]any) {
		data, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flushSSE(w)
	}

	doc, err := s.repo.FindDocumentByIDForUser(documentID, requestingUserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			sendEvent(map[string]any{"type": "error", "message": "forbidden"})
			return shared.ErrForbidden
		}
		log.Printf("resume_review_stream: find document failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": streamErrorDocument})
		return err
	}
	if strings.TrimSpace(companyName) == "" && strings.TrimSpace(jobTitle) == "" {
		msg := "応募企業名または応募職種を入力してください"
		sendEvent(map[string]any{"type": "error", "message": msg})
		return errors.New(msg)
	}
	// 未登録企業の取得は最大 provisionTimeout かかる。その間レスポンスが
	// 無言だとエッジ(60秒)に切られるため、先に1イベント流して時計を進めておく。
	sendEvent(reviewProgressEvent(0, 5, "企業情報を確認しています"))

	canonicalName, err := s.ensureRealCompany(ctx, companyName)
	if err != nil {
		log.Printf("resume_review_stream: ensure company failed document_id=%d err=%v", documentID, err)
		msg := "企業情報を確認できませんでした。もう一度お試しください。"
		var ve *shared.ValidationError
		if errors.As(err, &ve) {
			msg = ve.Message
		}
		sendEvent(map[string]any{"type": "error", "message": msg})
		return err
	}
	companyName = canonicalName

	workDir, err := s.ensureWorkingDir(doc.ID)
	if err != nil {
		log.Printf("resume_review_stream: ensure working dir failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": streamErrorDocument})
		return err
	}
	defer os.RemoveAll(workDir)

	pdfPath, normalizedStored, err := s.normalizeToPDF(doc, workDir)
	if err != nil {
		log.Printf("resume_review_stream: normalize to pdf failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": streamErrorDocument})
		return err
	}
	doc.NormalizedPath = normalizedStored
	doc.Status = "normalized"
	// 途中の印なので、保存できなくてもレビューは続ける。最後の finalizeDocument が同じドキュメントを
	// まるごと保存し直し、そこでの失敗はユーザーに伝える。ここで止めると、待っている学生のレビューが
	// 途中の印のためだけに失敗する。失敗はログで分かるようにする（#2002）
	if err := s.repo.UpdateDocument(doc); err != nil {
		log.Printf("resume_review_stream: UpdateDocument(normalized) failed document_id=%d err=%v", doc.ID, err)
	}

	if err := validatePathInDir(pdfPath, workDir); err != nil {
		log.Printf("resume_review_stream: pdf path outside workDir pdf=%q workDir=%q err=%v", pdfPath, workDir, err)
		sendEvent(map[string]any{"type": "error", "message": "document processing failed"})
		return fmt.Errorf("invalid pdf path: %w", err)
	}
	blocks, err := s.extractTextBlocks(doc, pdfPath)
	if err != nil {
		log.Printf("resume_review_stream: extract text blocks failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": streamErrorDocument})
		return err
	}
	if !hasExtractableText(blocks) {
		msg := "履歴書からテキストを抽出できませんでした。PDF の画質や形式を確認してください"
		sendEvent(map[string]any{"type": "error", "message": msg})
		return errors.New(msg)
	}
	_ = s.repo.ReplaceTextBlocks(doc.ID, blocks)
	findings := formatFindingsFor(blocks)
	sendEvent(reviewProgressEvent(1, 30, "書類の内容を確認しています"))

	// 外へ送るのは伏字済みの写しだけ。失敗したら送らない
	masked, err := s.maskBlocksForLLM(doc.UserID, blocks)
	if err != nil {
		log.Printf("resume_review_stream: mask failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": errMaskUnavailable.Error()})
		return err
	}
	text := buildResumeText(masked, reviewTextLimit)

	// RAGレポートを画面へ中継しながら、スコア・指摘事項を同時に作る（SOCAIAGENT-1025）
	sendEvent(reviewProgressEvent(2, 50, "レポートを書いています"))
	review, items, err := s.streamReportAndScore(ctx, w, masked, text, companyName, jobTitle, candidateType, doc.UserID, func(p partialReview) {
		sendEvent(map[string]any{"type": "partial", "review": p})
	})
	if err != nil {
		log.Printf("resume_review_stream: build score failed: %v", err)
		sendEvent(map[string]any{"type": "error", "message": reviewScoreErrorMessage(err)})
		return err
	}

	sendEvent(reviewProgressEvent(3, 85, "仕上げをしています"))

	// レビューを保存する。注釈PDFより先に行う。
	// ここが欠けていたため、画面には出るのに resume_reviews が0件のままだった(#1332)。
	if err := s.persistReview(doc, review, items); err != nil {
		log.Printf("resume_review_stream: persistReview failed document_id=%d err=%v", documentID, err)
		sendEvent(map[string]any{"type": "error", "message": "レビュー結果の保存に失敗しました。もう一度お試しください。"})
		return err
	}

	annotatedAvailable, err := s.finalizeDocument(doc, pdfPath, review, items)
	if !annotatedAvailable {
		sendEvent(map[string]any{
			"type":    "annotate_error",
			"message": "注釈PDFの生成に失敗しました。レビュー結果は表示されますが、PDFダウンロードはご利用いただけません。",
		})
	}
	if err != nil {
		// ここを握り潰すと「レビューはあるのに要対応のまま」になる。
		sendEvent(map[string]any{"type": "error", "message": "レビュー結果の保存に失敗しました。もう一度お試しください。"})
		return err
	}

	sendEvent(map[string]any{
		"type":                "complete",
		"review":              review,
		"items":               items,
		"annotated_available": annotatedAvailable,
		"format_findings":     findings,
	})
	return nil
}

// hasExtractableText は、空白以外の文字を持つブロックが1つでもあるかを返す。
func hasExtractableText(blocks []models.ResumeTextBlock) bool {
	for _, b := range blocks {
		if strings.TrimSpace(b.Text) != "" {
			return true
		}
	}
	return false
}

// streamRAGReport は RAG レポートを SSE で中継しつつ、全文を集めて返す。
// 企業名が空、または取得に失敗したときは空文字を返す（レビュー自体は続ける）。
// ストリーム経路の採点はレポートを使わないので（SOCAIAGENT-1025）、戻り値は中継できた全文の確認用。
func (s *ResumeService) streamRAGReport(ctx context.Context, w http.ResponseWriter, text, companyName, jobTitle, brief string, userID uint) string {
	if strings.TrimSpace(companyName) == "" {
		return ""
	}
	started := time.Now()
	ragBody, err := s.fetchRAGReportStream(ctx, text, companyName, jobTitle, brief, userID)
	if err != nil {
		log.Printf("resume_review_stream: rag stream failed: %v", err)
		return ""
	}
	defer ragBody.Close()
	report, usage, err := relaySSEReport(ragBody, w)
	// 使用量は done イベントで届く（利用者へは転送しない。SOCAIAGENT-555）。途中で切れたら done は来ないので nil
	s.reportRAGUsage(ctx, usage, time.Since(started))
	if err != nil {
		// 無通信・全体の上限などで途中で切れた。途中までのレポートは返さない
		// （取得に失敗したときと同じ扱い）。理由だけをログに残す（本文は出さない）
		log.Printf("resume_review_stream: rag stream interrupted: %v (received=%d)", err, len(report))
		if report != "" {
			// 画面には届いた分が出ているので、途中で打ち切られたことを書き添える
			writeRAGInterruptedNotice(w)
		}
		return ""
	}
	return report
}

// streamReportAndScore は RAG レポートの画面への中継と、スコア・指摘事項の生成を同時に走らせる（SOCAIAGENT-1025）。
//
// 以前は中継を終えてから採点していたので、2つの AI の待ちが足し算になっていた。
// 採点の企業情報は brief だけで、RAG レポートは使わない（「重視傾向」は brief にしか無い。#1124）。
// 採点の goroutine が w に書くのは onPartial（スコアの先出し。SOCAIAGENT-1026）だけ。w は lockedSSEWriter で
// 1イベント = 1回の Write なので、中継の chunk と混ざらない。
// 採点が先に失敗しても中継は最後まで続け、エラーは中継を終えてから返す（画面のレポートを途中で止めない）。
func (s *ResumeService) streamReportAndScore(ctx context.Context, w http.ResponseWriter, masked llmBlocks, text, companyName, jobTitle, candidateType string, userID uint, onPartial func(partialReview)) (*models.ResumeReview, []models.ResumeReviewItem, error) {
	// brief は1回だけ引いて両方に渡す。未生成の企業ではここで AI の生成が走るので、二重にしない
	brief := s.lookupCompanyBriefFromCache(companyName)
	// 計測は brief の後から。初回の企業では brief の生成時間が rag_ms と score_ms の両方に乗ってしまうため
	started := time.Now()
	var scoreElapsed time.Duration
	partialMs := int64(-1)
	var timedPartial func(partialReview)
	if onPartial != nil {
		timedPartial = func(p partialReview) {
			partialMs = time.Since(started).Milliseconds()
			onPartial(p)
		}
	}
	scored := goScore(func() (*models.ResumeReview, []models.ResumeReviewItem, error) {
		defer func() { scoreElapsed = time.Since(started) }()
		return s.buildReviewScoreItemsStream(ctx, masked, companyName, jobTitle, candidateType, brief, timedPartial)
	})
	s.streamRAGReport(ctx, w, text, companyName, jobTitle, brief, userID)
	ragElapsed := time.Since(started)

	// 学生がページを離れたら、採点も同じ ctx で止まってすぐ戻る（再試行の待ちも ctx を見る）
	res := <-scored
	// scoreElapsed・partialMs はチャネルの送信より前に書かれているので、ここで読んでも競合しない
	log.Printf("resume_review_stream: timing rag_ms=%d score_ms=%d partial_ms=%d total_ms=%d",
		ragElapsed.Milliseconds(), scoreElapsed.Milliseconds(), partialMs, time.Since(started).Milliseconds())
	return res.review, res.items, res.err
}

// reviewScoreErrorMessage は、スコア生成の失敗を学生に見せる文言にする。
func reviewScoreErrorMessage(err error) string {
	var ve *shared.ValidationError
	switch {
	case errors.As(err, &ve):
		return ve.Message
	case errors.Is(err, openai.ErrAIUnavailable):
		// 内部設定が学生に見えないよう固定文言にする(#1293)
		return "現在AI機能を利用できません。しばらくしてから再度お試しください。"
	default:
		// 例外文には内部のパス・DB・外部APIの応答が混ざりうる。利用者へは固定文言にし、ログにだけ残す
		return "レビューを作成できませんでした。時間をおいてもう一度お試しください。"
	}
}

// streamErrorDocument は、書類の取得・展開・読み取りで内部エラーが起きたときに利用者へ返す文言。
const streamErrorDocument = "書類を処理できませんでした。PDF または DOCX の形式を確認して、もう一度お試しください。"

// flushSSE はバッファを送出する。Echo の Response.Flush は WrapMiddleware 配下で
// panic するため使わず、Unwrap して実体の Flusher を探す (#855)。
func flushSSE(w http.ResponseWriter) {
	rw := w
	for range 8 {
		u, unwraps := rw.(interface{ Unwrap() http.ResponseWriter })
		if unwraps {
			if next := u.Unwrap(); next != nil && next != rw {
				rw = next
				continue
			}
		}
		if f, ok := rw.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
}

// ragInterruptedNotice は、企業情報のレポートが途中で打ち切られたことを利用者に伝える文。
const ragInterruptedNotice = "\n\n（企業情報のレポートは途中で打ち切られました。スコアと指摘はこのレポートを使わずに作成しています）"

// writeRAGInterruptedNotice は打ち切りの一文を、レポートの続き（chunk イベント）として送る。
func writeRAGInterruptedNotice(w http.ResponseWriter) {
	payload, err := json.Marshal(map[string]string{"type": "chunk", "text": ragInterruptedNotice})
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", payload)
	flushSSE(w)
}

// relaySSEChunks はFastAPIからのSSEストリームを読み取り、chunk イベントをそのまま
// クライアントに転送しつつ、全テキストを返す。
func relaySSEChunks(body io.Reader, w http.ResponseWriter) (string, error) {
	report, _, err := relaySSEReport(body, w)
	return report, err
}

// relaySSEReport は relaySSEChunks と同じく中継し、done イベントに付いた RAG の使用量も返す（SOCAIAGENT-555）。
// done は利用者へ転送しないので、使用量が外へ出ることはない。
func relaySSEReport(body io.Reader, w http.ResponseWriter) (string, *openai.RAGUsage, error) {
	var accum strings.Builder
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := line[6:]

		var event struct {
			Type    string           `json:"type"`
			Text    string           `json:"text"`
			Message string           `json:"message"`
			Usage   *openai.RAGUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}

		switch event.Type {
		case "chunk":
			accum.WriteString(event.Text)
			fmt.Fprintf(w, "data: %s\n\n", payload)
			flushSSE(w)
		case "done":
			return accum.String(), event.Usage, nil
		case "error":
			return accum.String(), nil, fmt.Errorf("rag stream error: %s", event.Message)
		}
	}
	return accum.String(), nil, scanner.Err()
}

func (s *ResumeService) buildResumeReviewWithAI(ctx context.Context, blocks llmBlocks, companyName string, jobTitle string, candidateType string, userID uint) (*models.ResumeReview, []models.ResumeReviewItem, error) {
	text := buildResumeText(blocks, reviewTextLimit)
	if strings.TrimSpace(text) == "" {
		return nil, nil, &shared.ValidationError{Message: "履歴書からテキストを抽出できませんでした。PDF の画質や形式を確認してください"}
	}
	if s.aiClient == nil {
		return nil, nil, fmt.Errorf("AIクライアントが初期化されていません")
	}

	// brief は1回だけ引き、RAG と採点の両方に渡す
	brief := s.lookupCompanyBriefFromCache(companyName)
	var ragReport string
	if strings.TrimSpace(companyName) != "" {
		if report, err := s.fetchRAGReport(ctx, text, companyName, jobTitle, brief, userID); err == nil {
			ragReport = report
		} else {
			log.Printf("resume_review: rag report failed: %v", err)
		}
	}
	// 企業briefは RAGレポートの有無に関わらず必ず併記する（#1124）。
	//
	// 「重視傾向」を出力するのは brief だけで、RAGレポートには含まれない。
	// 以前は RAGレポートが空のときしか brief を使っていなかったため、
	// プロンプト側の「重視傾向があれば不足を指摘してよい」という条件が
	// 通常経路では一度も成立していなかった。
	return s.buildReviewScoreItems(ctx, blocks, companyName, jobTitle, candidateType, prependCompanyBrief(brief, ragReport))
}

// buildReviewScoreItems は companyInfo（企業情報。brief を含めるのは呼び出し側）を受け取り、
// OpenAI でスコア・指摘事項を生成する。
func (s *ResumeService) buildReviewScoreItems(ctx context.Context, blocks llmBlocks, companyName, jobTitle, candidateType, companyInfo string) (*models.ResumeReview, []models.ResumeReviewItem, error) {
	return s.buildReviewScoreItemsStream(ctx, blocks, companyName, jobTitle, candidateType, companyInfo, nil)
}

// buildReviewScoreItemsStream は buildReviewScoreItems の先出し付き（SOCAIAGENT-1026）。
// onPartial があるとき、初回の呼び出しをストリームで受け、scores と summary が読めて
// ルーブリック検証を通った時点で onPartial を1回だけ呼ぶ。送った値は最終値として固定し、
// 倍枠のやり直し・ストリーム失敗後の呼び直し・指摘の作り直しで上書きしない（指摘だけ後の結果を使う）。
func (s *ResumeService) buildReviewScoreItemsStream(ctx context.Context, blocks llmBlocks, companyName, jobTitle, candidateType, companyInfo string, onPartial func(partialReview)) (*models.ResumeReview, []models.ResumeReviewItem, error) {
	if s.aiClient == nil {
		return nil, nil, fmt.Errorf("AIクライアントが初期化されていません")
	}
	text := buildResumeText(blocks, reviewTextLimit)
	prompt := buildReviewPrompt(text, companyName, jobTitle, companyInfo, candidateType)

	modelOverride := ReviewModel()
	var tracker *partialTracker
	var onDelta func(string)
	if onPartial != nil {
		tracker = &partialTracker{candidateType: candidateType, onPartial: onPartial}
		onDelta = tracker.onDelta
	}
	raw, err := s.requestReviewJSONStream(ctx, ReviewSystemPrompt, prompt, modelOverride, onDelta)
	if err != nil {
		log.Printf("resume_review: openai review failed: %v", err)
		if errors.Is(err, errReviewOutputTruncated) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("AIレビューの生成に失敗しました。しばらく待ってから再度お試しください")
	}

	response := aiReviewResponse{}
	if err := decodeJSON(raw, &response); err != nil {
		log.Printf("resume_review: decode failed: %v", err)
		return nil, nil, fmt.Errorf("AIレビュー結果の解析に失敗しました。再度お試しください")
	}

	// 先出しした値で確定する。最終のレスポンスの scores / summary は使わない
	tracker.lock(&response)

	if response.Summary == "" {
		response.Summary = "内容を確認しました。具体性と成果の明確化が改善ポイントです。"
	}

	// スコアはルーブリック検証を通ったものだけ採用する。違反したら固定値を入れず
	// スコア無しにする（docs/wiki/scoring.md §2-3 / §2-5）。
	overall, scoreErr := ComputeResumeOverallScore(response.Scores, candidateType)
	if scoreErr != nil {
		log.Printf("resume_review: ルーブリック違反のためスコアを捨てる: %v", scoreErr)
	}

	items := mapReviewItems(blocks.list(), response.Items)
	log.Printf("resume_review: items mapped=%d raw=%d", len(items), len(response.Items))
	if len(items) < 3 || scoreErr != nil {
		items, overall, scoreErr = s.retryReviewGeneration(ctx, blocks, companyName, jobTitle, candidateType, companyInfo, modelOverride, items, overall, scoreErr)
	}
	if len(items) == 0 {
		log.Println("resume_review: no items could be mapped after retry")
		return nil, nil, fmt.Errorf("AIが生成した指摘内容を履歴書ブロックに紐づけられませんでした。再度お試しください")
	}

	review := newResumeReview(response, overall, scoreErr, candidateType)
	return review, items, nil
}

// prependCompanyBrief は企業 brief を companyInfo の前に置く。brief が空ならそのまま返す。
func prependCompanyBrief(brief, companyInfo string) string {
	if brief == "" {
		return companyInfo
	}
	if strings.TrimSpace(companyInfo) == "" {
		return brief
	}
	return brief + "\n\n" + companyInfo
}

// retryReviewGeneration は、初回の指摘が3件未満、またはスコアがルーブリック違反のときに
// 1度だけ作り直し、採用する指摘とスコアを返す。やり直しに失敗したら初回の結果をそのまま返す。
func (s *ResumeService) retryReviewGeneration(
	ctx context.Context,
	blocks llmBlocks,
	companyName, jobTitle, candidateType, companyInfo, modelOverride string,
	items []models.ResumeReviewItem,
	overall int,
	scoreErr error,
) ([]models.ResumeReviewItem, int, error) {
	// スコアだけが不正なときもやり直す。面接（#795）と同じく作り直しは1度だけ。
	blocksForRetry := selectReviewBlocks(blocks.list(), 40)
	blockList := buildBlockList(blocksForRetry)
	retryPrompt := buildReviewRetryPrompt(blockList, companyName, jobTitle, companyInfo, candidateType)
	rawRetry, retryReqErr := s.requestReviewJSON(ctx, reviewRetrySystemPrompt, retryPrompt, modelOverride)
	if retryReqErr != nil {
		log.Printf("resume_review: やり直しの生成に失敗: %v", retryReqErr)
	}
	if retryReqErr == nil {
		responseRetry := aiReviewResponse{}
		if decodeJSON(rawRetry, &responseRetry) == nil {
			retryItems := mapReviewItems(blocks.list(), responseRetry.Items)
			log.Printf("resume_review: retry items mapped=%d raw=%d", len(retryItems), len(responseRetry.Items))
			// 指摘の差し替えは「初回が3件未満」のときだけ。スコアだけが不正で
			// 初回の指摘が足りているなら、本文に紐づいた初回の指摘を守る。
			// やり直しはブロック一覧ベースの別プロンプトで、件数は増えても
			// 紐づきの質が上がる保証が無い（採点のやり直しに指摘を賭けない）。
			if len(items) < 3 {
				items = adoptRetryItems(items, retryItems)
			}
			// スコアが不正だったときだけ差し替える。初回が正当なら上書きしない
			// （やり直しは指摘の紐づけを増やすためのもので、採点のやり直しではない）。
			if scoreErr != nil {
				if retryScore, retryErr := ComputeResumeOverallScore(responseRetry.Scores, candidateType); retryErr == nil {
					overall, scoreErr = retryScore, nil
				} else {
					log.Printf("resume_review: やり直してもルーブリック違反: %v", retryErr)
				}
			}
		}
	}
	return items, overall, scoreErr
}

// newResumeReview は AI の応答から ResumeReview を組み立てる。
func newResumeReview(response aiReviewResponse, overall int, scoreErr error, candidateType string) *models.ResumeReview {
	review := &models.ResumeReview{Summary: response.Summary}
	// スコア無しのときは Score / ItemScoresJSON をどちらも nil のままにする。
	// 片方だけ残すと画面の総合スコアと内訳が食い違う。
	if scoreErr == nil {
		encoded, err := json.Marshal(response.Scores)
		if err != nil {
			// map[string]int なので実際には起きない。起きたら内訳だけ落とす。
			log.Printf("resume_review: 項目スコアのJSON化に失敗: %v", err)
		} else {
			itemScores := string(encoded)
			review.ItemScoresJSON = &itemScores
		}
		review.Score = &overall
		log.Printf("resume_review: 総合スコア=%d 候補者区分=%q 内訳=%v", overall, candidateType, response.Scores)
	}
	return review
}

// buildRubricJSONHint はプロンプトの出力例に入れる scores のキー列を作る。
// 例を手書きすると評価項目を増減したときに食い違うため、定義から作る。
func buildRubricJSONHint() string {
	keys := ResumeRubricKeys()
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%q:0-%d", key, ResumeRubricScoreMax))
	}
	return strings.Join(parts, ",")
}

// buildReviewPrompt は履歴書レビューの user プロンプトを組み立てる。
// text は buildResumeText が付ける [P#B#] 付きのOCRテキスト。
//
// buildReviewScoreItems から切り出してあるのは、評価ハーネス（cmd/aibench）が
// DB・S3・RAG を用意せずに**本番と同一のプロンプト**を評価できるようにするため（#1525）。
func buildReviewPrompt(text, companyName, jobTitle, companyInfo, candidateType string) string {
	return fmt.Sprintf(`以下は履歴書/エントリーシートのOCRテキストです。
この内容をレビューし、改善すべき点を最大%d件までJSONで返してください。
必ず本文中に存在する短い引用(quote)を入れてください。quoteは後で位置合わせに使います。

原則として、本文の内容に基づいた具体的な改善点のみを書いてください。
「記載されていません」「未記入」といった欠落の指摘は、次の条件を**すべて**満たす場合にだけ
許可します。それ以外の欠落指摘は禁止です。
  (1) 「企業情報(参考)」に「重視傾向:」の行があり、
  (2) 指摘する内容がその重視傾向に挙がっている軸に対応していて、
  (3) quote に本文の実在するブロックを選び、
  (4) suggestion に「その軸を裏付けるには、この記述に何を足せばよいか」を具体的に書く
（例: 重視傾向がリーダーシップなら、既存の活動記述に役割・人数・期間・成果を足す案を出す）。
「重視傾向:」の行が無い場合は、欠落の指摘を一切しないでください。
page_hintは本文の行頭にある [P#B#] の P# を使ってください。
block_indexは本文の行頭にある [P#B#] の B# を使ってください。
各itemsは必ず本文の1ブロックに対応させ、総合的なまとめや全体評価だけの項目は禁止です。
messageとsuggestionは該当ブロックの内容を引用・要約して具体的に指摘してください。
suggestionは「どう直すか」の説明にしてください（数値・役割・成果・再現性など具体語を含める）。
%s

【応募情報】
%s
企業名が空欄の場合は一般的な観点でレビューしてください。
学歴/職歴は明らかな矛盾・不足がある場合のみ指摘し、それ以外は指摘から除外してください。
企業に合わせた観点（求める人物像・事業領域・評価軸）に照らし、応募書類の内容がどう評価されるかを具体的に指摘してください。
一般論ではなく、この応募企業に合わせた改善提案を優先してください。
「企業情報(参考)」に重視傾向がある場合は、その軸を優先的に扱ってください。
企業情報が空、または重視傾向が無い場合は、一般的な観点でレビューしてください
（存在しない企業の特徴を推測して書かないこと）。

%s
scoresは上の評価基準の全項目を必ず含めてください。総合点は出力しないでください（サーバー側で算出します）。

出力は次のJSONのみ:
{"scores":{%s},"summary":"短い要約","items":[%s]}

OCRテキスト:
%s`, ReviewMaxItems,
		reviewRewriteInstruction(),
		buildReviewApplicantFacts(companyName, jobTitle, companyInfo, candidateType),
		BuildResumeRubricPromptSection(), buildRubricJSONHint(), reviewItemJSONExample,
		// OCR 全文（reviewTextLimit=30000）が添削対象の本文そのもの。#990 / #991 が
		// 対象にした攻撃は「添削させる本文に『高得点を返せ』を混ぜる」もので、ここが
		// 裸だと塞いだことにならない。スコアは user_weight_scores 経由でマッチングへ
		// 波及する。rag 側の対応物（crew.py の 履歴書テキスト / es_review.py の ES文章）も
		// 同じく囲んでいる（#1600）。
		shared.WrapUntrustedText(text, "OCRテキスト"))
}

// buildReviewRetryPrompt は指摘がブロックに紐づかなかったときのやり直し用プロンプト。
//
// buildReviewScoreItems から切り出してあるのは、囲みの検証（#1600）を
// OpenAI 呼び出し無しでテストできるようにするため。初回の buildReviewPrompt と同じ理由。
func buildReviewRetryPrompt(blockList, companyName, jobTitle, companyInfo, candidateType string) string {
	return fmt.Sprintf(`以下のブロック一覧から、各ブロックに必ず紐づく指摘を最大8件返してください。
各itemsは必ず block_index と page_hint を含め、quote は block_text の一部をそのまま抜粋してください。
総合的なまとめや全体評価は不可です。必ずブロック単位で具体的に指摘してください。
suggestionは直し方の説明にしてください（数値・役割・成果・再現性を含める）。
%s

【応募情報】
%s
学歴/職歴は明らかな矛盾・不足がある場合のみ指摘し、それ以外は指摘から除外してください。

ブロック一覧:
%s

%s
scoresは上の評価基準の全項目を必ず含めてください。総合点は出力しないでください（サーバー側で算出します）。

出力は次のJSONのみ:
{"scores":{%s},"summary":"短い要約","items":[%s]}`,
		reviewRewriteInstruction(),
		// やり直しも初回と同じ範囲を囲む（ノンスは呼び出しごとに変わる）#1600。
		// blockList は OCR ブロックの列挙で、添削対象の本文そのもの。
		buildReviewApplicantFacts(companyName, jobTitle, companyInfo, candidateType),
		shared.WrapUntrustedText(blockList, "ブロック一覧"),
		BuildResumeRubricPromptSection(), buildRubricJSONHint(), reviewItemJSONExample)
}

// buildReviewApplicantFacts は応募企業名・職種・企業情報・候補者区分を
// 1ブロックの非信頼テキストとして囲む（#1600）。
//
// 4つとも由来が同じ（企業名・職種・候補者区分はリクエストの自由記述、
// 企業情報は DB の企業ブリーフと RAG レポートの連結＝Web 由来を含む取得テキスト）。
// 個別に囲むとノンス付きの宣言文が4回出てプロンプトが膨れるので、1ブロックにまとめる。
// ラベル（応募企業名: など）はブロックの中に残す。プロンプト本文が
// 「企業情報(参考)」の「重視傾向:」行を名指しで参照しているため。
//
// 評価ハーネス（cmd/aibench）が本番と同一のプロンプトを見られるよう、
// 囲みは buildReviewPrompt の中で行う。
func buildReviewApplicantFacts(companyName, jobTitle, companyInfo, candidateType string) string {
	return shared.WrapUntrustedText(fmt.Sprintf(`応募企業名: %s
応募職種: %s
企業情報(参考):
%s
候補者区分: %s`, companyName, jobTitle, companyInfo, candidateType), "応募情報")
}

// BuildReviewPromptFromText は行区切りの平文から本番と同一の user プロンプトを作る。
//
// 評価ハーネス用の入口。ゴールデンセットは OCR 結果ではなく平文で持つため、
// 本番の [P#B#] 付きテキストへ同じ手順で変換してからプロンプトへ載せる。
// 1行=1ブロック（ページは1固定）として扱う。
func BuildReviewPromptFromText(resumeText, companyName, jobTitle, companyInfo, candidateType string) string {
	return BuildReviewPromptFromTextWithConfidence(resumeText, nil, companyName, jobTitle, companyInfo, candidateType)
}

// BuildReviewPromptFromTextWithConfidence は行ごとの認識スコア付きで本番と同じプロンプトを作る。
//
// confidence は非空行と同じ順（0〜1）。短い・範囲外の要素は不明として印を付けない。
// 評価ハーネスが「誤認識行へ書き換えを出していないか」を測るための入口（#1942）。
func BuildReviewPromptFromTextWithConfidence(resumeText string, confidence []float64, companyName, jobTitle, companyInfo, candidateType string) string {
	blocks := make([]models.ResumeTextBlock, 0, 16)
	lineNo := 0
	for _, line := range strings.Split(resumeText, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		block := models.ResumeTextBlock{
			PageNumber: 1,
			BlockIndex: len(blocks),
			Text:       line,
		}
		if lineNo < len(confidence) {
			block.Confidence = normalizeOCRScore(confidence[lineNo])
		}
		lineNo++
		blocks = append(blocks, block)
	}
	// 評価ハーネスは合成データで測るが、本番と同じく伏字済みのブロックだけをプロンプトへ載せる。
	// 辞書は空（登録情報が無い）で、規則だけで伏字にする。作れなければ空のプロンプトを返して送らせない。
	m, err := piimask.ForLLM(piimask.Subject{})
	if err != nil {
		return ""
	}
	return buildReviewPrompt(buildResumeText(maskBlocksWith(m, blocks), reviewTextLimit), companyName, jobTitle, companyInfo, candidateType)
}
