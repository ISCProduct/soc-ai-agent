// Command queue-stats は永続キュー（asynq）のキュー×状態の件数と、失敗したタスクの明細を出す（SOCAIAGENT-1087）。
//
// 読み取り専用。ペイロード・接続情報は出さず、最終エラーのメールアドレスは伏せる。
// 本番では backend のタスク定義で ecs run-task のコマンドを上書きして実行し、CloudWatch Logs で読む
// （手順は docs/wiki/redis-jobs.md）。
//
//	REDIS_URL=redis://localhost:6379/0 go run ./cmd/queue-stats [-queues default,critical,matching] [-details 20]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// quietLogger は go-redis の内部ログ（接続先のアドレスを含む）を捨てる。
type quietLogger struct{}

func (quietLogger) Printf(context.Context, string, ...any) {}

func main() {
	redis.SetLogger(quietLogger{})
	os.Exit(run(os.Args[1:], os.Getenv("REDIS_URL"), os.Stdout, os.Stderr))
}

func run(args []string, redisURL string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("queue-stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	queues := fs.String("queues", strings.Join([]string{queue.QueueDefault, queue.QueueCritical, queue.QueueMatching}, ","), "数えるキュー（カンマ区切り）")
	details := fs.Int("details", 20, "retry・archived の明細を最新何件まで出すか")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if redisURL == "" {
		fmt.Fprintln(stderr, "REDIS_URL が未設定")
		return 1
	}
	// 接続 URL にはパスワードが入るので、以降のエラーにも URL を出さない。
	opt, err := redisx.ParseOptions(redisURL)
	if err != nil {
		fmt.Fprintln(stderr, "REDIS_URL を解釈できない")
		return 1
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		fmt.Fprintln(stderr, "Redis に接続できない（SG・TLS・認証を確認）")
		return 1
	}

	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer insp.Close()
	var names []string
	for q := range strings.SplitSeq(*queues, ",") {
		if q = strings.TrimSpace(q); q != "" {
			names = append(names, q)
		}
	}
	st, err := queue.Snapshot(insp, names, *details)
	if err != nil {
		fmt.Fprintf(stderr, "集計に失敗: %v\n", err)
		return 1
	}

	line, err := json.Marshal(st)
	if err != nil {
		fmt.Fprintf(stderr, "JSON に変換できない: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(line))

	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "QUEUE\t"+strings.Join(queue.SnapshotStates, "\t"))
	for _, q := range names {
		row := []string{q}
		for _, s := range queue.SnapshotStates {
			row = append(row, fmt.Sprint(st.Counts[q][s]))
		}
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "QUEUE\tSTATE\tTYPE\tRETRIED\tLAST_FAILED_AT\tLAST_ERR")
	for _, f := range st.Failures {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d/%d\t%s\t%s\n", f.Queue, f.State, f.Type, f.Retried, f.MaxRetry,
			f.LastFailedAt.Format(time.RFC3339), strings.ReplaceAll(f.LastErr, "\n", " "))
	}
	w.Flush()
	return 0
}
