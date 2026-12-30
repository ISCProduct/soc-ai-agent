# Redis / ジョブキュー運用メモ（#617）

## 環境変数

| 変数 | 説明 |
|------|------|
| `REDIS_URL` | 例 `redis://localhost:6379/0`。設定時はIP/利用者単位のレート制限（ログイン・Guest AI・面接/チャット/履歴書のAI呼び出し等）を全タスクで共有。未設定時（または URL 不正時）はインメモリレート制限 + `go func` / in-process channel。設定済みなら起動時に不通でも、復旧後は自動で Redis を使う |

## ローカル

```bash
docker compose up -d redis
# Backend/.env に REDIS_URL=redis://localhost:6379/0
```

compose の `backend` サービスは `redis` に依存し、既定で `REDIS_URL=redis://redis:6379/0`。

## 配置方針

- Redis は **Backend と別コンテナ**（同梱しない）
- 本番は共有 ElastiCache Serverless（Valkey 8。`infra/terraform/environments/prod/elasticache.tf` の `aws_elasticache_serverless_cache.valkey`）が正（SOCAIAGENT-978）。
  `REDIS_URL` は `rediss://app:<パスワード>@<serverless endpoint>:6379/0`。Serverless は AUTH トークンが使えず RBAC 必須なので、URL にユーザー名（`app`）が入る。go-redis / asynq ともユーザー名・パスワード・TLS を引き継いで接続する
  パスワード入りなので ECS タスク定義では `environment` ではなく `secrets`（Secrets Manager `soc-app/redis-url` の `redis_url` キー）で渡す
- ユーザーグループは `app`（全コマンド・全キー・全チャンネル）と、無効にした `default` の2人。パスワードは `random_password.valkey_app_a` / `_b`（英数字48文字、ユーザーは両方を受け付け、URL には `valkey_app_active` の側を入れる）で、tfstate に平文で残るため state のアクセス権で守る
- パラメータグループが無く noeviction は置けない。保存容量の上限（1GB）に達すると TTL 付きのキーだけを LRU で消し、消せなければ書き込みを OOM で拒否する。asynq のキューは TTL を持たないので黙って消えない。上限の75%で CloudWatch アラーム（`valkey-storage` / `valkey-ecpu`）が SNS に通知する
- Serverless では `KEYS`・`CLIENT LIST`・`MEMORY` などが使えない。asynq の `Inspector.GetQueueInfo`（内部で `MEMORY USAGE`）は使わないこと。今使っているのは `GetTaskInfo` / `DeleteTask` と、`queue-stats`（下の「キューの状態を確かめる」）の `List*Tasks` だけ
- 本番の同一タスク内 redis サイドカーは、下の切替で廃止した（全タスクで共有 Redis を正にするため。backend のタスク定義は `soc-backend` コンテナ1つで、`REDIS_URL` は `secrets` から渡る）
- SG は backend タスクの SG からの 6379 のみ
- #2809（SOCAIAGENT-820）のノード型（replication group）は本番に一度も apply されないまま Serverless に置き換え、定義も消した。本番はサイドカーから直接 Serverless へ移る
- staging はこの対象外。EC2 上の docker compose で、同じインスタンスの `redis` コンテナ（`redis:7-alpine`）を使う

## 本番切替・ロールバック（サイドカー → Serverless。SOCAIAGENT-820 / 978）

切替で失われるもの: 旧サイドカー上の未処理 asynq ジョブ（`interview:report` / メール等）とレート制限カウンタ。
どちらも再構築可能。ただし回復の仕方はジョブの種類で異なる:

- `interview:report`: `POST /api/interviews/:id/report/regenerate` で再投入して回復する
- `email:*`: 上の再生成 API では**回復しない**。運営側からの再送手段は無く、利用者が再度要求すると新しいトークンで送り直される
  - `email:verification` / `email:reverification`: 認証メールの再送（`POST /api/auth/resend-verification`）
  - `email:registration`: 登録画面からもう一度仮登録する（`POST /api/auth/register`。前回の仮登録は消える）
  - `email:password_reset`: パスワード再設定をもう一度要求する（`POST /api/auth/forgot-password`）
- レート制限カウンタ: 窓が過ぎれば元に戻る

切替は面接の少ない時間帯に行う。apply は CD（`.github/workflows/terraform-prod.yml`）が main への push で行う。

1. plan の要約で、**この PR 由来の差分**が、Serverless キャッシュ・ElastiCache ユーザー2件とユーザーグループ・SG・パスワード・`soc-app/redis-url` secret・アラーム2件の追加と、backend タスク定義（`REDIS_URL` を `secrets` へ移動・redis コンテナ削除）・実行ロールの secret 読み取り権限の変更だけであることを確認して承認する。
   同じ apply には develop に先に入った別課題の差分も乗る（frontend・rag-review などのタスク定義の置換が出ることがある）。それらは [terraform-apply-runbook.md](./terraform-apply-runbook.md) §5 のとおり、対象と理由を確かめてから承認する
2. タスク定義は secret の値（Serverless の接続先）ができてから作られる（`main.tf` は `aws_secretsmanager_secret_version.redis_url` を参照）。Serverless の作成で数分かかる
3. **apply だけでは稼働中の backend は入れ替わらない**（ECS サービスは `task_definition` を `ignore_changes` している）。
   CD の apply は同じ push の本番デプロイの後に走るので、切替が起きるのは次の本番デプロイか、
   [operations.md](./operations.md)「本番タスク定義へ反映する」の手順で backend を新リビジョンへ切り替えたとき。これを利用の少ない時間帯に行う
4. 確認: backend のログに `[redis] connected (rediss://...)` が出ること。
   **`起動時に Redis に繋がらない` が出たら、そのタスクは起動時点で接続できていない**（アプリは止まらずメモリで動き続けるので気づきにくい）。復旧すれば再起動なしで自動的に Redis へ切り替わる
5. 2タスクとも上記ログが出ていること、新規登録メール・面接レポートのジョブが処理されることを確認してから完了とする

### パスワードのローテーション

ElastiCache ユーザー `app` は2つのパスワード（`random_password.valkey_app_a` / `_b`）を同時に受け付ける。
`soc-app/redis-url` に入るのは変数 `valkey_app_active`（既定 `a`）の側だけ。新旧を重ねて切り替えるので、切替中も認証は失敗しない。

Secrets Manager の version の置換は CD が止める対象なので、手元で次の順に行う（以下は現行が `a` の例。`b` のときは a/b を読み替える）:

1. **非現行側だけ**を作り直す: `terraform plan -replace=random_password.valkey_app_b -out=tf.plan`。
   差分が `random_password.valkey_app_b` の置換と ElastiCache ユーザー `app` の変更だけで、`soc-app/redis-url` に差分が無いことを確かめて apply する。
   ユーザーは旧（a）と新（b）の両方を受け付けるので、稼働中のタスクはそのまま動く。**現行側（a）を -replace しない**（稼働中のタスクが認証に失敗する）
2. 現行を切り替える: `valkey_app_active = "b"` にして `terraform plan -out=tf.plan`。
   差分が `aws_secretsmanager_secret_version.redis_url` の置換（または変更）と、それを参照する backend タスク定義の置換だけで、
   `aws_secretsmanager_secret`（secret 本体）の destroy / replace が無いことを承認者が確かめてから apply する（[terraform-apply-runbook.md](./terraform-apply-runbook.md) §3「止める条件」の例外）
3. 変数の正（Secrets Manager `soc-app/terraform-prod` の tfvars）の `valkey_app_active` も同じ値に更新する。更新しないと次の CD の apply で元の側へ戻る
4. backend を新リビジョンへ切り替える（[operations.md](./operations.md)「本番タスク定義へ反映する」）。切替前後のどちらのタスクも認証できる

旧パスワード（a）は次のローテーションで作り直されるまで有効のまま残る。漏えいなどですぐ無効にしたいときは、手順4の後に手順1と同じ要領で a を -replace する。

ロールバック（問題があれば）:

- backend のタスク定義を `REDIS_URL=redis://localhost:6379/0` と redis サイドカーに戻す変更を apply し、上の手順3と同じく backend を新リビジョンへ切り替えれば、切替前に戻る
- 戻した時点で Serverless 上のキューは使われなくなり、未処理ジョブは消える。レポートは再生成 API で、メールは利用者の再要求で回復する（上の「切替で失われるもの」参照）
- 切替後に Redis が不通でもアプリは止まらない（レート制限は各タスクのメモリで判定、ジョブは channel にフォールバック）

## ジョブ

| タスク | リトライ | 備考 |
|--------|----------|------|
| `email:verification` / `email:reverification` / `email:registration` / `email:password_reset` | 5 | critical キュー / 学生のメール認証・再認証・仮登録・パスワード再設定（SOCAIAGENT-969）。下の「メールのジョブ」参照 |
| `email:company_invite` / `email:company_password_reset` / `email:scout_offer` | 5 | critical キュー / 企業担当者の招待・企業パスワード再設定・スカウト通知（SOCAIAGENT-953）。下の「メールのジョブ」参照 |
| `interview:report` | 3 | default キュー / セッション単位で重複排除（`asynq.TaskID`） |
| `matching:recalculate` | 2（試行3回） | **matching キュー**（専用のワーカー。1タスクの並行数 2）/ チャット・面接レポート・履歴書レビュー後の再マッチング（SOCAIAGENT-824・954）。計算は長い（最悪20分規模・1回の上限30分）ので、critical・default とは別の枠で動かし、メール・面接レポートを待たせない。`asynq.TaskID` + `ProcessIn(10秒)` で同一 (user, session) の待機中を束ね（組織 ID は経路で食い違い得るので枠に入れず、費用の配賦先としてペイロードにだけ載せる）、実行中に来た更新は Redis の pending フラグに溜め、ジョブが active を抜けてから1件だけ再投入する（並走で古いスコアが上書きするのを防ぐ。`asynq.Unique` は active 中もロックを保持し更新を捨てるため不使用）。チャットからの投入だけ、最新の会話で計算できた後に品質評価（`diagnosis:quality`）を1回投入する |

失敗はログ `[queue] task failed`。asynq の archive（DLQ）に保持。

### メールのジョブ（SOCAIAGENT-953・969・975）

学生向け（メール認証・再認証・仮登録・パスワード再設定）と企業向け（企業担当者の招待・企業パスワード再設定・スカウト通知）のメールは、API ではジョブを投入するだけにし、送信はワーカーが行う（API はメール送信を待たない）。

- ペイロードは ID と、暗号化した `sealed` だけ。宛先・氏名はワーカーが DB から読む
  - 学生向け: `user_id` と `sealed`（トークン）。仮登録はユーザー行が無いので `sealed`（トークン）だけを持ち、宛先はワーカーがトークンで仮登録を引いて読む
  - 企業向け: `company_user_id`（スカウトは `scout_id` と `user_id`）と `sealed`（招待・再設定はトークン、スカウトは学生向けの本文）
- メール本文のリンク先は、API と同じく設定（`APP_URL`）からワーカーが読む
- 暗号鍵は `TOKEN_ENCRYPTION_KEY` から HKDF で用途専用に導出し、暗号文はジョブの種別と ID に結びつける（別のジョブへ付け替えると復号できない）
- 送信エラーをジョブ・ログに残すときは、文中のメールアドレスを伏せる
- 完了したジョブは残さない（`Retention` なし）
- ワーカーは送る前に、トークンが今も有効か（再招待・再発行・使用済み・期限切れ・無効化・退会でないか）、スカウト・学生が残っていてブロック・非公開にされていないかを確かめ、該当しなければ送らずに完了する
- `sealed` の無い旧形式の学生向けメールのジョブ（SOCAIAGENT-969 より前の API が積んだもの。ローリングデプロイ中は旧タスクが積み続ける）も、捨てずに送る。旧ペイロードの宛先は使わず、ユーザー ID（パスワード再設定はメールアドレスで引いたユーザー）とトークンで新形式と同じ照合を通し、DB の宛先へ送る。トークンの無いものは送らずに完了する。この受け口は旧形式のジョブが残らなくなったら（次のリリースで）消す
- 送信失敗はエラーを返して再試行させる。壊れた・復号できないペイロードは `asynq.SkipRetry`
- Resend で送るときは、冪等キー（`Idempotency-Key`）に「ジョブの種別/ジョブ ID」を付ける（SOCAIAGENT-975）。ジョブ ID は再試行でも変わらないので、送れていたのに応答を受け取る前に失敗扱いになった試行を再試行しても、Resend は同じメールを 24 時間はもう一度送らない。キーにメールアドレス・トークンは入れない。API から直接送るとき（下）はキーを付けない
- Redis が無い、投入に失敗した、`TOKEN_ENCRYPTION_KEY` が未設定のときは、従来どおり API から直接送る（企業パスワード再設定は従来どおりリクエストの外で送る）
- `TOKEN_ENCRYPTION_KEY` を変えるときは、メールのジョブ（`email:*`）が critical キューに残っていないこと（pending・retry が空）を確かめてから変える
- SOCAIAGENT-969 のデプロイ後は、それより前に積まれて残っている学生向けメールのジョブ（`email:verification` / `email:reverification` / `email:registration` / `email:password_reset` の completed・archived）を `asynq` CLI か `asynq.Inspector` で消す

## 失敗時のリトライ / DLQ 方針（SOCAIAGENT-824）

- ハンドラがエラーを返す → asynq が `MaxRetry` まで指数バックオフで再実行する（既定の遅延）。
- 使い切る、または `asynq.SkipRetry` を包んで返す（壊れたペイロードなど直らない失敗）→ **archived**（DLQ 相当）へ移り、`Retention`（24時間）の間は残る。
- archived は自動では再実行されない。確認は下の「キューの状態を確かめる」の `queue-stats` で行う。本番では `asynq` CLI・ダッシュボード（`asynq dash`）は使えない（Valkey へは backend タスクの SG からしか繋がらず ECS Exec も無効。`asynq dash` などが使う `GetQueueInfo` は Serverless で動かない）。再投入・削除の手段は本番には用意していない（`asynq.Inspector` の `RunTask` / `DeleteTask` を使うコードを別途書く必要がある）。
  - ローカル・staging（同一インスタンス内の redis コンテナ）では `asynq dash` を使える
- 監視: ログの `[queue] task failed type=... err=...` を検知対象にする。本番は `aws logs tail /ecs/soc-app/backend --since 1h --format short --filter-pattern '"[queue] task failed"'` で見る。retry・archived の件数は `queue-stats` で確認する。
- 投入に失敗した（Redis 不通）場合は呼び出し側が従来の `go func` へフォールバックする（上のフォールバック節）。
- ジョブは **冪等であること**が移行の条件。ペイロードは ID のみで、個人情報の本文は載せない（worker が DB から読む）。

## キューの状態を確かめる（queue-stats。SOCAIAGENT-1087）

`/bin/queue-stats`（`Backend/cmd/queue-stats`）は、キュー×状態（pending / active / scheduled / retry / archived）の件数、種別ごとの件数、retry・archived の明細（種別・再試行回数・最終失敗時刻・最終エラー）を出す読み取り専用のコマンド。

- 出力は JSON 1行と、読みやすい表。ペイロード・接続情報は出さない。最終エラーはメールアドレスを伏せ、200文字までに切る
- 明細は最終失敗時刻の新しい順に `-details` 件（既定 20）。件数は全件
- オプション: `-queues default,critical,matching`（既定）/ `-details 20`
- `REDIS_URL` に接続できないときは終了コード 1（メッセージに URL は出さない）
- 使うのは `Inspector.List*Tasks` だけ（`GetQueueInfo`・`MEMORY`・`KEYS` と、削除・再実行などの書き込みは使わない）

ローカル:

```bash
cd Backend && REDIS_URL=redis://localhost:6379/0 go run ./cmd/queue-stats
```

本番（backend のタスク定義・SG で1回だけ Fargate タスクを動かし、CloudWatch Logs で読む。`ecs:RunTask` の権限が要る。`.github/workflows/import-market-info.yml` と同じ形）:

```bash
CLUSTER=soc-app
aws ecs describe-services --cluster "$CLUSTER" --services backend --query 'services[0]' --output json > /tmp/service.json
TASK_DEF=$(jq -r '.taskDefinition' /tmp/service.json)
NETWORK=$(jq -c '.networkConfiguration' /tmp/service.json)
aws ecs describe-task-definition --task-definition "$TASK_DEF" --query taskDefinition --output json > /tmp/td.json
CONTAINER=$(jq -r '.containerDefinitions[0].name' /tmp/td.json)
LOG_GROUP=$(jq -r '.containerDefinitions[0].logConfiguration.options["awslogs-group"]' /tmp/td.json)
LOG_PREFIX=$(jq -r '.containerDefinitions[0].logConfiguration.options["awslogs-stream-prefix"]' /tmp/td.json)

TASK_ARN=$(aws ecs run-task --cluster "$CLUSTER" --task-definition "$TASK_DEF" --launch-type FARGATE --count 1 \
  --network-configuration "$NETWORK" \
  --overrides "$(jq -cn --arg n "$CONTAINER" '{containerOverrides:[{name:$n,command:["/bin/queue-stats"]}]}')" \
  --started-by queue-stats --query 'tasks[0].taskArn' --output text)
aws ecs wait tasks-stopped --cluster "$CLUSTER" --tasks "$TASK_ARN"
aws ecs describe-tasks --cluster "$CLUSTER" --tasks "$TASK_ARN" \
  --query "tasks[0].containers[?name=='$CONTAINER'].exitCode | [0]" --output text
aws logs get-log-events --log-group-name "$LOG_GROUP" \
  --log-stream-name "$LOG_PREFIX/$CONTAINER/${TASK_ARN##*/}" --query 'events[].message' --output text
```

- `REDIS_URL` はタスク定義の `secrets` から入るので、コマンドラインに渡さない
- イメージは稼働中の backend と同じ。`/bin/queue-stats` を含むイメージがデプロイされる前は使えない
- staging は ECS ではなく EC2 上の docker compose なので、ホスト上で backend コンテナに `docker exec <backend コンテナ> /bin/queue-stats` で実行する
- Serverless 上での `List*Tasks`（Lua の `LRANGE` / `ZRANGE` + `HMGET`）の動作は本番でしか確かめられない。初回の本番実行の結果（エラーになったら使えなかったコマンド名）をここに追記する

## go func / goroutine の棚卸しと移行優先度（SOCAIAGENT-824）

`safego.Go` / `go func` で起動する非同期処理を、「消えると困るか」「再実行して安全か（冪等性）」「頻度」で分類した。
対象はリクエスト起点の投げっぱなし処理。結果を返す並列処理（`errgroup`・`sync.WaitGroup` での fan-out）、
プロセス内の周期処理（`safego.Every`、再起動で次の周期に拾われる）、ログ・利用量の記録は対象外。

| 優先 | 処理 | 消えると | 冪等 | 頻度 | 状況 |
|------|------|----------|------|------|------|
| 済 | 認証・PW リセット等のメール | 認証できない | 再送で可 | 中 | `email:*` へ移行済み |
| 済 | 面接レポート生成 | レポートが出ない | 主キー上書き＋スコアは DB で排他 | 中 | `interview:report` へ移行済み |
| 済 | **面接・履歴書レビュー後の再マッチング** | 推薦が古いまま（次のスコア更新まで気づけない） | 最新スコアから作り直すので可 | 高 | **`matching:recalculate` へ移行（本PR）** |
| A | Google カレンダー同期（作成/更新/削除） | 予定が Google とずれたまま | 更新・削除は可。作成は外部IDの冪等化が要る | 中 | 未。要・作成の冪等化 |
| A | 面接録画の S3 アップロード | 録画が失われる | 可 | 低〜中 | 未。ファイル本体が入力で ID だけでは渡せない（一時保管が要る）ため別設計 |
| B | 求人・人物像の RAG への push | 企業情報の精度が落ちる | 可（上書き） | 低 | 未。再取得で回復できる |
| B | GitHub 連携データの同期 | 連携情報が古い | 可（1時間キャッシュあり） | 低 | 未。次の同期で回復 |
| C | API 費用の閾値通知・利用量記録 | 通知が1回遅れる | 重複通知に注意 | 高 | 未。次の記録で再判定される |
| C | S3 へのエラーログ送信・レート制限の掃除 | 運用ログが欠ける | 可 | 高 | 対象外（失っても業務に影響しない） |
| C | 面接ターンの後処理（`interview_turn.go`）、TTS 並列取得 | その場の応答に必要 | - | 高 | 対象外（同期処理の一部で、キュー向きでない） |

方針: 今回は「消えると利用者の画面に影響し、かつ ID だけで再実行できる」最上位の再マッチングを移した。
A 以降は別PRで、上から順に同じ型（タスク型・ペイロードは ID のみ・フォールバック付き）で移す。

`interview:report` は発話が0件のセッションで `ErrNoUtterances` を返し、リトライ対象になる（#1476）。
発話保存がネットワーク瞬断などで欠落した場合に、空レポートを「正常終了」として確定させないため。
リトライし切っても0件ならレポートは作らない（フロントのポーリングがタイムアウトし、生成失敗として見える）。

### 未生成レポートの再生成（#1476）

リトライを使い切る／フォールバックの channel worker で失敗する／`jobCh` が満杯で捨てられる、
のいずれでもレポート生成ジョブは失われる。`POST /api/interviews/:id/finish` は終了済みセッションを
再キューしない（#1019 の冪等性）ため、回復経路は次の1本だけ。

`POST /api/interviews/:id/report/regenerate`

- 終了済み（`status = finished`）かつレポート未生成のときだけ再投入し、`{"queued": true}` を返す
- 既にレポートがあれば何もしない（`{"queued": false}`）。無条件に再投入すると LLM 費用が二重に掛かり、生成中のレポートを上書きする
- 未終了セッションは 400、他人のセッションは 403
- フォールバックの `jobCh` が満杯でジョブを投入できなかった場合は 503。
  ここを 202 で返すと、フロントは存在しないジョブを3分ポーリングして同じタイムアウト画面に戻るだけになる
- フロントはレポート画面の「再試行」ボタン（ポーリングのタイムアウト／失敗後）から叩く

再生成リクエスト自体が失敗した（オフライン・401・500 など）場合、フロントはポーリングへ戻さず
レポート画面にエラーを出す。ジョブが入り直っていないのに「生成中」へ戻すと、
ユーザーは失敗を知らされないままもう一度3分待たされる。

#### 重複排除と回復の両立

レポートが保存される前に `finish` と `regenerate` が重なると、同じセッションで複数のジョブが走り、
LLM 費用が二重に掛かり、レポートが後勝ちで上書きされ、スコアの移動平均も二重に効く。
`interview:report` は `asynq.TaskID`（`interview-report-<session_id>`）でセッション単位に重複排除する。
重複投入はエラーではなく成功扱い（＝既にジョブが控えている状態）で、channel へのフォールバックもしない。

- `asynq.Unique` は使わない。ロックが「投入から TTL まで」しか効かず、
  TTL（=1回の実行上限）はキュー待ち＋最大3回のリトライを含まないため、リトライ待ちのジョブに重ねられる。
- `TaskID` は pending/active/scheduled/retry の全状態と衝突するので、ジョブが生きている間は重複を弾ける。
- `TaskID` は「終わったタスク」（`Retention` 24時間の completed、リトライを使い切った archived）とも
  衝突する。ここを素通しにすると唯一の回復手段である再生成が最大24時間塞がるため、
  衝突時は `asynq.Inspector` でタスクの状態を見て、**終わっているものだけ削除してから入れ直す**。
  結果、回復は決して塞がらず、生きているジョブの重複も起きない。

フォールバックの channel 経路（Redis 未設定・障害時）にも同じ単位の重複排除を入れている。
セッションIDを投入時に登録し、worker が処理を終えるまで保持する（処理中の再投入も弾く）。
失敗して終わればすぐ登録が外れるので、こちらも再生成は塞がらない。

ただしこの登録は**プロセス内の map** なので、タスクをまたいでは効かない。
本番の backend は最大2タスクまでスケールするため、Redis 障害中に同じセッションの
レポート生成が2タスクで走りうる（#1512）。そこで**スコア反映だけは DB で排他する**。

`interview_reports.scores_applied_at` が NULL の行を条件付き UPDATE で奪い合い、
勝った1つだけが `user_weight_scores` へ書く。負けた側はスコア反映を飛ばして成功扱いにする
（レポート本体は主キーが `session_id` なので上書きで済み、行は増えない）。

反映に失敗したときは `scores_applied_at` を NULL へ戻す。戻さないと asynq のリトライが
スコアを書けないまま成功扱いになる。

残る二重分は LLM 費用だけ。排他で費用まで止めるには投入前の分散ロックが要るが、
Redis 障害中に Redis ロックは使えないので、ここでは正しさ（スコアの二重反映）を優先している。

## フォールバック

Redis に繋がらないとき（起動時・起動後とも）、アプリは止まらずインメモリで動作する（レート制限・OAuth コードはタスク内メモリ、ジョブは従来の `go func` / channel）。
Redis が復旧すれば、タスクを再起動しなくても Redis の利用に戻る。

- 起動ログの `[redis] connected` で接続を、`起動時に Redis に繋がらない` で未接続を確認できる
- 復旧しないときは URL・SG・証明書を確認する
