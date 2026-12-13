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
- ユーザーグループは `app`（全コマンド・全キー・全チャンネル）と、無効にした `default` の2人。パスワードは `random_password.valkey_app`（英数字48文字）で、tfstate に平文で残るため state のアクセス権で守る
- パラメータグループが無く noeviction は置けない。保存容量の上限（1GB）に達すると TTL 付きのキーだけを LRU で消し、消せなければ書き込みを OOM で拒否する。asynq のキューは TTL を持たないので黙って消えない。上限の75%で CloudWatch アラーム（`valkey-storage` / `valkey-ecpu`）が SNS に通知する
- Serverless では `KEYS`・`CLIENT LIST`・`MEMORY` などが使えない。asynq の `Inspector.GetQueueInfo`（内部で `MEMORY USAGE`）は使わないこと。今使っているのは `GetTaskInfo` / `DeleteTask` だけ
- 本番の同一タスク内 redis サイドカーは、下の切替で廃止する（全タスクで共有 Redis を正にするため）
- SG は backend タスクの SG からの 6379 のみ
- #2809（SOCAIAGENT-820）のノード型（replication group）は本番に一度も apply されないまま Serverless に置き換え、定義も消した。本番はサイドカーから直接 Serverless へ移る
- staging はこの対象外（別構成）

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

`terraform apply -replace=random_password.valkey_app` で ElastiCache ユーザー `app` のパスワードと `soc-app/redis-url` が同時に替わる。
このとき plan には `aws_secretsmanager_secret_version.redis_url` の置換（destroy → create）が出ることがある。これは新しい値の version を作り直すもので、ローテーションでは想定内とする。
ただし Secrets Manager の置換・削除は CD が止める対象なので、ローテーションは手元で次の順に行う:

1. `terraform plan -replace=random_password.valkey_app -out=tf.plan` で、差分が `random_password.valkey_app` の置換・ElastiCache ユーザー `app` の変更・`aws_secretsmanager_secret_version.redis_url` の置換（とそれを参照する backend タスク定義の置換）だけで、`aws_secretsmanager_secret`（secret 本体）の destroy / replace が無いことを確かめる
2. 承認者がその plan の要約を見て承認してから `terraform apply tf.plan` する（[terraform-apply-runbook.md](./terraform-apply-runbook.md) §3「止める条件」の例外）

稼働中のタスクは起動時の secret を持ち続けるので、apply の後に backend を再デプロイする。再デプロイまでの新しい接続は認証に失敗する
（アプリはメモリ／channel にフォールバックして動き続ける）。利用の少ない時間帯に行う。

ロールバック（問題があれば）:

- backend のタスク定義を `REDIS_URL=redis://localhost:6379/0` と redis サイドカーに戻す変更を apply し、上の手順3と同じく backend を新リビジョンへ切り替えれば、切替前に戻る
- 戻した時点で Serverless 上のキューは使われなくなり、未処理ジョブは消える。レポートは再生成 API で、メールは利用者の再要求で回復する（上の「切替で失われるもの」参照）
- 切替後に Redis が不通でもアプリは止まらない（レート制限は各タスクのメモリで判定、ジョブは channel にフォールバック）

## ジョブ

| タスク | リトライ | 備考 |
|--------|----------|------|
| `email:*` | 5 | critical キュー |
| `interview:report` | 3 | default キュー / セッション単位で重複排除（`asynq.TaskID`） |
| `matching:recalculate` | 5 | default キュー / 面接レポート・履歴書レビュー後の再マッチング（SOCAIAGENT-824）。`asynq.TaskID` + `ProcessIn(10秒)` で同一 (user, org, session) の待機中を束ね、実行中に来た更新は Redis の pending フラグに溜め、終了後に1件だけ再投入する（並走で古いスコアが上書きするのを防ぐ。`asynq.Unique` は active 中もロックを保持し更新を捨てるため不使用） |

失敗はログ `[queue] task failed`。asynq の archive（DLQ）に保持。

## 失敗時のリトライ / DLQ 方針（SOCAIAGENT-824）

- ハンドラがエラーを返す → asynq が `MaxRetry` まで指数バックオフで再実行する（既定の遅延）。
- 使い切る、または `asynq.SkipRetry` を包んで返す（壊れたペイロードなど直らない失敗）→ **archived**（DLQ 相当）へ移り、`Retention`（24時間）の間は残る。
- archived は自動では再実行されない。確認・再投入は `asynq` CLI（`asynq dash` / `asynq task list --queue=default --state=archived` / `asynq task run`）か、`asynq.Inspector` の `RunTask` / `ArchiveTask` で行う。
- 監視: ログの `[queue] task failed type=... err=...` を検知対象にする。archived 件数はダッシュボードで確認する。
- 投入に失敗した（Redis 不通）場合は呼び出し側が従来の `go func` へフォールバックする（上のフォールバック節）。
- ジョブは **冪等であること**が移行の条件。ペイロードは ID のみで、個人情報の本文は載せない（worker が DB から読む）。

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

Redis 不通時（起動時から不通でも、起動後に不通になっても同じ）:

- レート制限: 同じ窓・上限のタスク内メモリで判定する（上限は外さない。ただしタスクごとに数える）
- OAuth コード: タスク内メモリに置く（別タスクで引き換えると失敗。再ログインで回復）
- ジョブ: エンキュー失敗時は従来の `go func` / channel にフォールバック

### 起動時に Redis が落ちていた場合

`REDIS_URL` が設定されていて URL が正しければ、起動時の PING に失敗しても Redis クライアントは作る
（URL が不正なときだけ従来どおりメモリ固定）。go-redis は呼び出しごとに接続を試みるので、
Redis（ElastiCache）が復旧すれば**タスクを再起動しなくても**共有レート制限・面接上限・asynq が Redis に戻る。
起動時に nil にすると、復旧後もそのタスクはタスクの寿命中ずっとメモリのままで、タスクごとにバラバラに数えてしまう。

運用上の注意:

- 起動ログに `起動時に Redis に繋がらない` が出たタスクは、接続できるまで共有されない。`[redis] connected` が出ているタスクと混在しうる
- 不通の間は asynq のワーカーも `Dequeue error` を出し続ける（復旧すれば自動で動き出す。ジョブはエンキュー側が channel にフォールバック済み）
- 復旧後に Redis が空なら、不通中にメモリで数えた分は持ち越さない（レート制限は窓が短いので実害は小さい）
- 接続先・認証・TLS の設定ミスでも同じログになる。復旧しないときは URL・SG・証明書を確認する
