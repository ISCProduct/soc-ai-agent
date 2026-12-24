# 障害時の初動チェックリスト

本番（ECS on Fargate）で異常に気づいたときに、最初の15分で見るものを症状ごとにまとめる。
原因の深掘りや恒久対策は [運用手順書](./operations.md) と各 wiki に任せ、ここには **止血の判断に必要な確認** だけを書く。

- アラームの Runbook はこのページの各見出しへのリンクで指す。**見出しとアンカー（`<a name>`）は変えない**。変えるときはアラーム側の Runbook URL も同時に直す。
- ここに書くコマンドはすべて読み取り（describe / get / tail / curl）。本番に効く操作（`update-service`・`migrate down`・RDS の起動停止・SSM の変更）は、該当する手順書へのリンクだけを置く。実行は指揮役が判断する。
- 秘密値（Secrets Manager / SSM の SecureString / `.env`）は表示しない。見るのはキー名と、変わったかどうかだけ。
- staging（`stg.shukatsu-ai.jp`、EC2 上の docker compose）は末尾の「[staging で同じことを見る](#staging)」を使う。`staging.shukatsu-ai.jp` は常時 503 の別ホストなので見ない。

<a name="common"></a>
## 共通の初動（最初の5分）

1. **役割を決める**: 指揮（判断する。手を動かさない）/ 実作業 / 記録（時刻・実行したコマンド・結果を残す）。1人なら記録だけは必ず残す。
2. **今日は稼働日か**: 本番は稼働日だけ起動する。停止中なら、サイトの 503 とメンテナンス表示は正常。

   ```sh
   aws ssm get-parameter --name /soc-app/prod-uptime-override --query Parameter.Value --output text
   # on / on:<YYYY-MM-DD> = 常時起動、off = 停止、auto = 日付リストどおり
   aws ecs describe-services --cluster soc-app --services backend frontend rag-review chroma \
     --query 'services[].{n:serviceName,d:desiredCount,r:runningCount}' --output text
   ```

3. **外から見える症状を確かめる**

   ```sh
   curl -s -o /dev/null -w '%{http_code}\n' https://shukatsu-ai.jp               # frontend
   curl -s -o /dev/null -w '%{http_code}\n' https://api.shukatsu-ai.jp/health    # 生存のみ（DB は見ない）
   curl -s -o /dev/null -w '%{http_code}\n' https://api.shukatsu-ai.jp/ready     # DB まで見る（失敗で 503）
   ```

4. **鳴っているアラームを確かめる**

   ```sh
   aws cloudwatch describe-alarms --alarm-name-prefix soc-app- --state-value ALARM \
     --query 'MetricAlarms[].[AlarmName,StateUpdatedTimestamp]' --output text
   ```

5. **直前の変更を疑う**: デプロイ・terraform apply・起動停止スケジューラ。相関は原因ではないが、疑うのは変更から。

   ```sh
   gh run list --workflow deployment.yml --branch main --limit 3
   gh run list --workflow terraform-prod.yml --limit 3
   gh run list --workflow prod-uptime-scheduler.yml --limit 3
   aws ecs describe-services --cluster soc-app --services backend \
     --query 'services[0].events[:5].[createdAt,message]' --output text
   ```

6. **止血の候補を先に決める**（原因が分からなくても決める）: 直前のデプロイが怪しければロールバック（[operations.md「デプロイのロールバック」](./operations.md#デプロイのロールバック618)）。戻す前に、戻し先のイメージが ECR に残っているかを必ず確かめる。

<a name="site-down"></a>
## サイトが開かない（メンテナンス表示・503）

frontend は CloudFront 経由なので、ALB が 5xx を返すと S3 のメンテナンス表示に差し替わる。画面だけ見ても原因は分からない。

1. [共通の初動](#common) の 2 で稼働日か確かめる。停止日の 503 は正常で、ここで終わり。
2. 稼働日なのに `runningCount` が 0、または `desired` と合わない:

   ```sh
   # 止まったタスクの理由（CannotPullContainerError / ヘルスチェック失敗 / 秘密値の参照失敗など）
   aws ecs list-tasks --cluster soc-app --service-name backend --desired-status STOPPED \
     --query 'taskArns[:3]' --output text
   aws ecs describe-tasks --cluster soc-app --tasks <上の ARN> \
     --query 'tasks[].{stopped:stoppedReason,containers:containers[].reason}'
   ```

   - `CannotPullContainerError`: 指しているイメージが ECR から消えている。[operations.md「ロールバック先の健全性」](./operations.md#ロールバック先の健全性)
   - 起動ジョブが動いていない: GitHub の schedule は遅れる・抜ける。[operations.md 3.3](./operations.md#33-稼働日の前日チェックリスト-1388)
3. タスクは動いているのに 503: `/ready` が 503 なら DB 側（[DB の異常](#rds)）。

<a name="target-5xx"></a>
## API が 5xx を返す（target-5xx）

アラーム `soc-app-target-5xx` はアプリが返した 5xx を数える（ALB 自身の 5xx は数えない）。

1. 直前のデプロイと時刻が重なるか（[共通の初動](#common) の 5）。重なればロールバックを第一候補にする。
2. どのパスで出ているかを Backend のログで見る（リクエストログは JSON の `msg="http request"` 行）:

   ```sh
   aws logs tail /ecs/soc-app/backend --since 30m --format short \
     --filter-pattern '{ $.status >= 500 }'
   aws logs tail /ecs/soc-app/backend --since 30m --format short --filter-pattern panic
   ```

   利用者から `X-Request-ID` を聞けたときは、その値で全サービスを引く:

   ```sh
   RID=<X-Request-ID の値>
   for g in backend rag-review frontend; do
     aws logs tail "/ecs/soc-app/$g" --since 2h --format short --filter-pattern "\"$RID\""
   done
   ```

3. Sentry の Issues で同じ時刻の例外を見る（DSN が入っている環境のみ）。
4. ALB のアクセスログ（`s3://soc-app-alb-logs`）で `target_status_code` と処理時間を見る。読み方は [operations.md「ES添削が結果を返さない」の切り分け](./operations.md#es添削が結果を返さない--504-になる1556)。

<a name="target-latency"></a>
## 応答が遅い（target-latency）

アラーム `soc-app-target-latency` は p95 の応答時間を見る。

- **AI 面接の1応答 5〜7 秒は仕様**。`/turn` がアクセスログで status 0 になるのも失敗ではない（[interview-concurrency.md](./interview-concurrency.md)）。
- 遅いのが AI を呼ぶ経路だけか、全体かで分ける。全体なら DB（[DB の異常](#rds)）か、タスクの CPU・メモリ（ECS の CloudWatch メトリクス `CPUUtilization` / `MemoryUtilization`）を見る。
- AI 経路だけなら外部 API 側の遅延を疑う。切り替えは [ai-failover.md](./ai-failover.md)。

<a name="rds"></a>
<a name="rds-cpu"></a>
<a name="rds-connections"></a>
<a name="rds-free-storage"></a>
## DB の異常（rds-cpu / rds-connections / rds-free-storage）

```sh
aws rds describe-db-instances --db-instance-identifier soc-app-mysql \
  --query 'DBInstances[0].{status:DBInstanceStatus,class:DBInstanceClass}' --output text
curl -s -o /dev/null -w '%{http_code}\n' https://api.shukatsu-ai.jp/ready   # 503 なら DB に繋がっていない
```

- `stopped` / `stopping`: 停止スケジューラかデプロイの後片付けが止めた。稼働日なら起動の手順は [operations.md 3.3](./operations.md#33-稼働日の前日チェックリスト-1388)。
- `rds-connections`: タスクごとの上限は `DB_MAX_OPEN_CONNS`（既定30）。タスク数 × 上限が RDS の上限に近づいていないかを見る（[operations.md「AI利用予算」の DB 接続](./operations.md#ai利用予算利用者学校単位)）。
- `rds-free-storage`: 増え方を CloudWatch の `FreeStorageSpace` で見る。容量の見積もりは [capacity-plan.md](./capacity-plan.md)。
- 復旧に PITR が要るときは [operations.md「バックアップ・DR体制」](./operations.md#バックアップdr体制620)。元のインスタンスは触らず、一時インスタンスへ復元する。

<a name="valkey"></a>
<a name="valkey-storage"></a>
<a name="valkey-ecpu"></a>
## Redis（Valkey）の異常（valkey-storage / valkey-ecpu）

本番の Redis は ElastiCache Serverless（Valkey）。Redis が落ちてもアプリは止まらず、レート制限はタスクのメモリ、ジョブは channel に切り替わる（[redis-jobs.md「フォールバック」](./redis-jobs.md#フォールバック)）。

```sh
aws logs tail /ecs/soc-app/backend --since 30m --format short \
  --filter-pattern '?"[redis]" ?"Redis に繋がらない" ?"[queue] task failed"'
```

- `valkey-storage`（保存容量が上限の75%）: asynq のキューは TTL を持たないので、溜まり続けると書き込みが OOM で拒否される。失敗が積もっていないかを `[queue] task failed` のログで見る。
- **`asynq dash` と `asynq queue inspect` は Serverless では使えない**（内部で `MEMORY USAGE` を呼ぶため）。また SG は backend タスクからの 6379 だけを通すので、手元からは繋がらない（[redis-jobs.md](./redis-jobs.md)）。

<a name="interview-report"></a>
## 面接レポートが生成されない

1. ワーカーの失敗をログで見る:

   ```sh
   aws logs tail /ecs/soc-app/backend --since 1h --format short \
     --filter-pattern '?"[Interview] Report generation failed" ?"[queue] task failed"'
   ```

2. 失敗が OpenAI 側（キー失効・429・タイムアウト）なら [ai-failover.md](./ai-failover.md)。
3. 回復は利用者のレポート画面の「再試行」（`POST /api/interviews/:id/report/regenerate`）。運営が代わりに叩く経路は無い。仕組みは [redis-jobs.md「未生成レポートの再生成」](./redis-jobs.md#未生成レポートの再生成1476)。

<a name="rag"></a>
## 職務経歴書レビュー・ES添削・RAG が失敗する

```sh
aws ecs describe-services --cluster soc-app --services rag-review chroma \
  --query 'services[].{n:serviceName,d:desiredCount,r:runningCount}' --output text
aws logs tail /ecs/soc-app/rag-review --since 30m --format short
aws logs tail /ecs/soc-app/chroma --since 30m --format short
```

- 稼働日なのに `rag-review` / `chroma` だけ 0: 起動ジョブから漏れている。4サービスとも上がっているかを必ず見る（[operations.md 3.3](./operations.md#33-稼働日の前日チェックリスト-1388)）。
- ES添削の 504・タイムアウトは経路のタイムアウトの順番で決まる。[operations.md「ES添削が結果を返さない」](./operations.md#es添削が結果を返さない--504-になる1556)。
- Chroma のデータを失ったときは [chroma-migration.md](./chroma-migration.md) で再インデックスする。

<a name="deploy-failure"></a>
## デプロイ後に起動しない・デプロイが失敗した

```sh
gh run list --workflow deployment.yml --branch main --limit 3
gh run view <run-id> --log-failed | tail -50
```

- マイグレーションで失敗したときは、サービスは新イメージへ切り替わっていない（旧リビジョンのまま）。
- サーキットブレーカーが旧リビジョンへ戻したときは、戻し先のイメージが ECR に残っているかを見る（[operations.md「ロールバック先の健全性」](./operations.md#ロールバック先の健全性)）。
- 手で戻すときは [operations.md「デプロイのロールバック」](./operations.md#デプロイのロールバック618)。**リビジョン番号を省略した `update-service` はしない**（[operations.md「本番タスク定義へ反映する」](./operations.md#本番タスク定義へ反映する)）。
- terraform の apply が絡むときは [terraform-apply-runbook.md](./terraform-apply-runbook.md)。

<a name="staging"></a>
## staging で同じことを見る

staging は EC2（ASG）上の docker compose。ECS クラスタは無い。起動停止は SSM `/soc-app/staging-uptime`。

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://stg.shukatsu-ai.jp
curl -s -o /dev/null -w '%{http_code}\n' https://api-stg.shukatsu-ai.jp/health
aws ssm get-parameter --name /soc-app/staging-uptime --query Parameter.Value --output text
aws cloudwatch describe-alarms --alarm-name-prefix soc-stg- --state-value ALARM \
  --query 'MetricAlarms[].[AlarmName,StateUpdatedTimestamp]' --output text

# インスタンス上（/opt/app）。サービス名は backend / frontend / edge / rag-review / chroma / redis
docker compose ps
docker compose logs --tail 100 backend
```

- デプロイ中の 502 は正常（コンテナの入れ替え中）。
- `.env` の中身は表示しない。値の一致を確かめるときはハッシュの先頭だけを比べる（[operations.md「staging の既存インスタンスへ反映する」](./operations.md#staging-の既存インスタンスへ反映する)）。
