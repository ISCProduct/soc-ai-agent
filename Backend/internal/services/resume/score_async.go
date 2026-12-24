package resume

import (
	"fmt"
	"log"

	"Backend/internal/models"
)

// scoreResult は採点の goroutine の結果。
type scoreResult struct {
	review *models.ResumeReview
	items  []models.ResumeReviewItem
	err    error
}

// goScore は採点を goroutine で始め、結果を受け取るチャネルを返す。
// チャネルは容量1なので、受け手がいなくても送信で止まらず goroutine は残らない。
// panic はプロセスを落とさないよう、エラーとして返す。
func goScore(score func() (*models.ResumeReview, []models.ResumeReviewItem, error)) <-chan scoreResult {
	ch := make(chan scoreResult, 1)
	go func() {
		var res scoreResult
		defer func() {
			if r := recover(); r != nil {
				log.Printf("resume_review_stream: score panic: %v", r)
				res = scoreResult{err: fmt.Errorf("resume review score panic: %v", r)}
			}
			ch <- res
		}()
		res.review, res.items, res.err = score()
	}()
	return ch
}
