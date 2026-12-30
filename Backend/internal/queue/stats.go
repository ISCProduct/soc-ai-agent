package queue

import (
	"errors"
	"slices"
	"time"

	"Backend/internal/logsafe"

	"github.com/hibiken/asynq"
)

// SOCAIAGENT-1087: 運用者がキューの滞留・失敗を確かめるための読み取り専用の集計。
//
// ElastiCache Serverless では KEYS・MEMORY が使えないため、Inspector.GetQueueInfo（内部で MEMORY USAGE）は使わず、
// List*Tasks（SISMEMBER と、キュー内のキーだけを読む Lua の LRANGE/ZRANGE + HMGET）をページ送りして数える。
// 書き込み系（Delete / Run / Archive など）は呼ばない。

// SnapshotStates は Snapshot が数える状態。completed は成功したタスクで、確認の対象にしない。
var SnapshotStates = []string{"pending", "active", "scheduled", "retry", "archived"}

const (
	snapshotPageSize = 500
	maxLastErrRunes  = 200
)

// Stats はキュー×状態の件数と、失敗したタスクの明細。ペイロード・ヘッダは持たない。
type Stats struct {
	Counts   map[string]map[string]int            `json:"counts"`   // キュー → 状態 → 件数
	ByType   map[string]map[string]map[string]int `json:"by_type"`  // キュー → 状態 → 種別 → 件数
	Failures []FailedTask                         `json:"failures"` // retry・archived の最新 N 件（最終失敗時刻の新しい順）
}

// FailedTask は retry・archived のタスクの明細。LastErr はメールアドレスを伏せ、200 文字までに切る。
type FailedTask struct {
	Queue        string    `json:"queue"`
	State        string    `json:"state"`
	Type         string    `json:"type"`
	Retried      int       `json:"retried"`
	MaxRetry     int       `json:"max_retry"`
	LastFailedAt time.Time `json:"last_failed_at"`
	LastErr      string    `json:"last_err"`
}

// Snapshot は queues の各状態のタスクを数え、retry・archived の最新 maxDetails 件を明細にする。
// 一度も使われていないキュー（asynq:queues に無い）は 0 件として扱う。
func Snapshot(insp *asynq.Inspector, queues []string, maxDetails int) (*Stats, error) {
	list := map[string]func(string, ...asynq.ListOption) ([]*asynq.TaskInfo, error){
		"pending":   insp.ListPendingTasks,
		"active":    insp.ListActiveTasks,
		"scheduled": insp.ListScheduledTasks,
		"retry":     insp.ListRetryTasks,
		"archived":  insp.ListArchivedTasks,
	}
	st := &Stats{
		Counts:   map[string]map[string]int{},
		ByType:   map[string]map[string]map[string]int{},
		Failures: []FailedTask{},
	}
	for _, q := range queues {
		st.Counts[q] = map[string]int{}
		st.ByType[q] = map[string]map[string]int{}
		for _, state := range SnapshotStates {
			byType := map[string]int{}
			for page := 1; ; page++ {
				tasks, err := list[state](q, asynq.PageSize(snapshotPageSize), asynq.Page(page))
				if errors.Is(err, asynq.ErrQueueNotFound) {
					break
				}
				if err != nil {
					return nil, err
				}
				for _, t := range tasks {
					byType[t.Type]++
					if state == "retry" || state == "archived" {
						st.Failures = append(st.Failures, FailedTask{
							Queue: q, State: state, Type: t.Type,
							Retried: t.Retried, MaxRetry: t.MaxRetry, LastFailedAt: t.LastFailedAt,
							LastErr: truncateRunes(logsafe.RedactEmails(t.LastErr), maxLastErrRunes),
						})
					}
				}
				st.Counts[q][state] += len(tasks)
				if len(tasks) < snapshotPageSize {
					break
				}
			}
			st.ByType[q][state] = byType
		}
	}
	// ponytail: 明細のために失敗を全件メモリに載せる。数十万件規模になったら上位 N 件のヒープにする。
	slices.SortStableFunc(st.Failures, func(a, b FailedTask) int { return b.LastFailedAt.Compare(a.LastFailedAt) })
	st.Failures = st.Failures[:min(len(st.Failures), max(maxDetails, 0))]
	return st, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	return string(r[:min(len(r), n)])
}
