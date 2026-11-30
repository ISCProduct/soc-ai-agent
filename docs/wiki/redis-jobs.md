# Redis / ジョブキュー運用メモ（#617）

## 環境変数

| 変数 | 説明 |
|------|------|
| `REDIS_URL` | 例 `redis://localhost:6379/0`。未設定時はインメモリレート制限 + `go func` / in-process channel |

## ローカル

```bash
docker compose up -d redis
# Backend/.env に REDIS_URL=redis://localhost:6379/0
```

compose の `backend` サービスは `redis` に依存し、既定で `REDIS_URL=redis://redis:6379/0`。

## 配置方針

- Redis は **Backend と別コンテナ**（同梱しない）
- 本番は共有 ElastiCache（`infra/terraform/environments/prod/elasticache.tf`）が正。
  `REDIS_URL` は `rediss://:<AUTHトークン>@<primary endpoint>:6379/0`（転送中暗号化 + AUTH。バックエンドの go-redis / asynq とも TLS・パスワードを引き継いで接続する）。
  トークン入りなので ECS タスク定義では `environment` ではなく `secrets`（Secrets Manager `soc-app/redis-url` の `redis_url` キー）で渡す
- 本番の同一タスク内 redis サイドカーは廃止済み。サイドカーはタスクごとに別の Redis になり、
  2タスク時にレート制限のカウンタとジョブキューが分裂するため
- ElastiCache は 1ノード・`maxmemory-policy noeviction`・SG は backend タスクの SG からの 6379 のみ + AUTH トークン
- AUTH トークンは `random_password`（英数字48文字）。tfstate には他の `random_password` と同様に平文で残るため、state のアクセス権で守る
- staging はこの対象外（別構成）

## 本番切替・ロールバック（SOCAIAGENT-820）

切替で失われるもの: 旧サイドカー上の未処理 asynq ジョブ（`interview:report` / メール等）とレート制限カウンタ。
どちらも再構築可能（レポートは `POST /api/interviews/:id/report/regenerate` で回復、カウンタは窓が過ぎれば元に戻る）。
切替は面接の少ない時間帯に行う。

1. `terraform plan` で ElastiCache 一式・AUTH トークン・`soc-app/redis-url` secret の追加と、backend タスク定義（`REDIS_URL` を `secrets` へ移動・redis コンテナ削除）・実行ロールの secret 読み取り権限だけが差分になっていることを確認
2. ElastiCache と secret を先に作る: `terraform apply -target=aws_secretsmanager_secret_version.redis_url`（依存で ElastiCache・トークンも作られる。数分〜十数分）
3. 残りを apply し、backend サービスをローリング更新
4. 確認: backend のログに `[redis] connected (rediss://...)` が出ること。
   **`インメモリフォールバック` / `ping 失敗` が出たら接続できていない**（フェイルオープンで動き続けるので気づきにくい）
5. 2タスクとも上記ログが出ていることを確認してから完了とする

### AUTH トークンのローテーション

`auth_token_update_strategy = "ROTATE"` を使う。新旧トークンを同時に通せる期間を作り、無停止で切り替える。

1. `random_password.redis_auth` を `terraform apply -replace=random_password.redis_auth -target=aws_elasticache_replication_group.redis`
   （ROTATE: 新トークンが追加され、旧トークンもまだ有効）
2. `terraform apply -target=aws_secretsmanager_secret_version.redis_url` で secret を新トークンへ更新
3. backend サービスを強制再デプロイ（タスク起動時に secret を読むため。全タスクが新トークンで `[redis] connected` を出すこと）
4. 旧トークンを失効させるには、全タスクの切替後にもう一度 apply して `auth_token_update_strategy = "SET"` で確定する
   （ROTATE のままだと旧トークンが残る場合がある。実機の挙動は apply 後に確認）

secret の更新だけでは稼働中のタスクに反映されない（起動時に注入される）。ステップ3を忘れないこと。

ロールバック（問題があれば）:

- 当該 PR を revert して apply すれば、`REDIS_URL=redis://localhost:6379/0` とサイドカーが戻る（ElastiCache・トークン・`soc-app/redis-url` secret は削除される）
- 戻した時点で ElastiCache 上のキューは使われなくなり、未処理ジョブは消える。再生成 API で回復する
- 切替後に Redis が不通でもアプリは止まらない（レート制限はフェイルオープン、ジョブは channel にフォールバック）

## ジョブ

| タスク | リトライ | 備考 |
|--------|----------|------|
| `email:*` | 5 | critical キュー |
| `interview:report` | 3 | default キュー / セッション単位で重複排除（`asynq.TaskID`） |

失敗はログ `[queue] task failed`。asynq の archive（DLQ）に保持。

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

Redis 不通時:

- レート制限: フェイルオープン（許可）
- ジョブ: エンキュー失敗時は従来の `go func` / channel にフォールバック
