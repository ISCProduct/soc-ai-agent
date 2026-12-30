package es

import (
	"Backend/internal/config"
	"Backend/internal/openai"
	"Backend/internal/ragclient"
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
	"strings"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
)

const errESImproveFailed = "改善文の作成に失敗しました。評価結果はそのままご利用いただけます。時間をおいて再度お試しください。"

// ReviewStream POST /api/es/review/stream — 評価を先に流し、改善文は後から追う（SOCAIAGENT-1041）。
func (c *ESReviewController) ReviewStream(ctx echo.Context) error {
	var req esReviewRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	rawText := req.ESText
	req.ESText = strings.TrimSpace(req.ESText)
	if req.ESText == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "es_text is required")
	}
	if req.QuestionType == "" {
		req.QuestionType = "その他"
	}

	log.Printf("es_review_stream: rag request question_type=%q company=%q char_limit=%v", req.QuestionType, req.CompanyName, req.CharLimit)

	w := ctx.Response().Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	started := time.Now()
	if err := c.streamESReviewFromRAG(ctx, req, rawText, w, started); err != nil {
		log.Printf("es_review_stream: failed: %v", err)
	}
	return nil
}

func (c *ESReviewController) streamESReviewFromRAG(ctx echo.Context, req esReviewRequest, rawText string, w http.ResponseWriter, started time.Time) error {
	ragBody, err := fetchESReviewRAGStream(ctx, esReviewRAGRequest{
		ESText:               req.ESText,
		QuestionType:         req.QuestionType,
		CompanyName:          req.CompanyName,
		CharLimit:            req.CharLimit,
		CharLimitMode:        req.CharLimitMode,
		IncludeFeedbackItems: true,
	})
	if err != nil {
		msg := errESReviewRAGUnavailable
		var he *echo.HTTPError
		if errors.As(err, &he) {
			if m, ok := he.Message.(string); ok && strings.TrimSpace(m) != "" {
				msg = m
			}
		}
		writeESSSE(w, map[string]string{"type": "error", "message": msg})
		return err
	}
	defer ragBody.Close()

	findings := formatFindings(rawText, req.CharLimit, req.CharLimitMode)
	return relayESReviewRAGStream(ctx, c, req, findings, w, ragBody, started)
}

func fetchESReviewRAGStream(ctx echo.Context, payload esReviewRAGRequest) (io.ReadCloser, error) {
	masked, err := maskESForLLM(ctx, payload.ESText)
	if err != nil {
		log.Printf("es_review_stream: mask failed: %v", err)
		return nil, echo.NewHTTPError(http.StatusServiceUnavailable, errESMaskUnavailable)
	}
	payload.ESText = masked

	ragURL := config.RAGReviewURL()
	if ragURL == "" {
		return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "RAG_REVIEW_URL is not configured")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "Failed to encode request")
	}

	url := strings.TrimRight(ragURL, "/") + "/es/review/stream"
	// ponytail: 職務経歴書ストリームと同じ無通信・全体上限を流用（別途要れば env で分離）
	streamCtx, cancel := context.WithTimeout(ctx.Request().Context(), config.ResumeRAGStreamTimeout())
	idle := newESStreamIdleCanceler(config.ResumeRAGStreamIdleTimeout(), cancel)
	httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		idle.stop()
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	ragclient.SetAuthHeader(httpReq)

	resp, err := (&http.Client{}).Do(httpReq)
	if err != nil {
		idle.stop()
		return nil, idle.wrap(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		idle.stop()
		return nil, fmt.Errorf("rag es review stream failed: status %d", resp.StatusCode)
	}
	return &esStreamIdleBody{ReadCloser: resp.Body, idle: idle}, nil
}

type esStreamIdleCanceler struct {
	idle     time.Duration
	cancel   context.CancelFunc
	timer    *time.Timer
	timedOut atomic.Bool
}

func newESStreamIdleCanceler(idle time.Duration, cancel context.CancelFunc) *esStreamIdleCanceler {
	c := &esStreamIdleCanceler{idle: idle, cancel: cancel}
	c.timer = time.AfterFunc(idle, func() {
		c.timedOut.Store(true)
		cancel()
	})
	return c
}

func (c *esStreamIdleCanceler) touch() { c.timer.Reset(c.idle) }

func (c *esStreamIdleCanceler) stop() {
	c.timer.Stop()
	c.cancel()
}

func (c *esStreamIdleCanceler) wrap(err error) error {
	if err != nil && c.timedOut.Load() {
		return fmt.Errorf("es review rag stream idle timeout (%s): %w", c.idle, err)
	}
	return err
}

type esStreamIdleBody struct {
	io.ReadCloser
	idle *esStreamIdleCanceler
}

func (b *esStreamIdleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.idle.touch()
	}
	if err != nil && !errors.Is(err, io.EOF) {
		err = b.idle.wrap(err)
	}
	return n, err
}

func (b *esStreamIdleBody) Close() error {
	b.idle.stop()
	return b.ReadCloser.Close()
}

func relayESReviewRAGStream(ctx echo.Context, c *ESReviewController, req esReviewRequest, findings []formatFinding, w http.ResponseWriter, body io.Reader, started time.Time) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, ":") {
			// RAG のハートビート（SSE コメント行）。ブラウザまでの経路（ALB/CloudFront）の無通信切断も防ぐため流す
			fmt.Fprint(w, ": keepalive\n\n")
			flushESStreamSSE(w)
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := line[6:]

		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(payload), &raw); err != nil {
			continue
		}
		var eventType string
		if t, ok := raw["type"]; ok {
			_ = json.Unmarshal(t, &eventType)
		}

		switch eventType {
		case "evaluation":
			result, err := mergeESStreamResult(raw["result"], findings)
			if err != nil {
				continue
			}
			out, err := json.Marshal(map[string]any{"type": "evaluation", "result": result})
			if err != nil {
				continue
			}
			writeESSSEBytes(w, out)
		case "complete":
			usage := decodeRAGUsage(raw["usage"])
			result, err := mergeESStreamResult(raw["result"], findings)
			if err != nil {
				return err
			}
			merged, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if usage != nil {
				var withUsage map[string]json.RawMessage
				if err := json.Unmarshal(merged, &withUsage); err == nil {
					usageRaw, err := json.Marshal(usage)
					if err == nil {
						withUsage["usage"] = usageRaw
						merged, _ = json.Marshal(withUsage)
					}
				}
			}
			cleaned := consumeRAGUsage(ctx, c.openaiClient, usagectx.FeatureESReview, merged, time.Since(started))
			withFmt, err := withFormatFindings(cleaned, findings)
			if err != nil {
				withFmt = cleaned
			}
			final := c.persist(ctx, req, withFmt)
			var finalObj map[string]any
			if err := json.Unmarshal(final, &finalObj); err != nil {
				finalObj = result
			}
			out, err := json.Marshal(map[string]any{"type": "complete", "result": finalObj})
			if err != nil {
				return err
			}
			writeESSSEBytes(w, out)
			return nil
		case "improve_error":
			var msg string
			_ = json.Unmarshal(raw["message"], &msg)
			if strings.TrimSpace(msg) == "" {
				msg = errESImproveFailed
			}
			writeESSSE(w, map[string]string{"type": "improve_error", "message": msg})
			return nil
		case "error":
			var msg string
			_ = json.Unmarshal(raw["message"], &msg)
			if strings.TrimSpace(msg) == "" {
				msg = errESReviewRAGUnavailable
			}
			writeESSSE(w, map[string]string{"type": "error", "message": msg})
			return nil
		}
	}
	return scanner.Err()
}

func mergeESStreamResult(resultRaw json.RawMessage, findings []formatFinding) (map[string]any, error) {
	if len(resultRaw) == 0 {
		return nil, fmt.Errorf("missing result")
	}
	var result map[string]any
	if err := json.Unmarshal(resultRaw, &result); err != nil {
		return nil, err
	}
	result["format_findings"] = findings
	return result, nil
}

func decodeRAGUsage(raw json.RawMessage) *openai.RAGUsage {
	if len(raw) == 0 {
		return nil
	}
	var usage openai.RAGUsage
	if err := json.Unmarshal(raw, &usage); err != nil {
		return nil
	}
	if usage.Calls == 0 {
		return nil
	}
	return &usage
}

func writeESSSE(w http.ResponseWriter, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	writeESSSEBytes(w, b)
}

func writeESSSEBytes(w http.ResponseWriter, payload []byte) {
	fmt.Fprintf(w, "data: %s\n\n", payload)
	flushESStreamSSE(w)
}

func flushESStreamSSE(w http.ResponseWriter) {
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
