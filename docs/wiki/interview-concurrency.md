# 面接の同時接続上限

学校の一斉利用などで面接が集中しても、黙って失敗せず、学生へ理由と待ち方を伝えるための仕組み。

## 仕組み

- 面接の開始（`POST /api/interviews/:id/start`）で「枠」を1つ取り、終了（`/finish`）で返す。
  Realtime 経路と、実際に使われている Turn 経路（`/turn`）のどちらの面接も開始時にここを通るため、1か所で両方を制限できる。
- 枠は Redis の sorted set（全体はキー `interview:active_sessions`、学校ごとは `interview:active_sessions:org:<組織ID>`。score は期限）で数える。複数タスクでも数えが一致する。
  学校は面接セッションの `organization_id`（学生の所属組織）を使う。全体と学校の両方の空きを Lua で1回に確認してから取るため、片方だけ枠が残ることはない。所属なしは全体枠のみ。
  返し忘れ（ブラウザを閉じた等）は TTL で自動的に空く。
- ページを離れる（リロード・タブを閉じる・戻る）ときは、フロントが `pagehide` で終了 API を `keepalive` 付きで送り、枠をすぐ返す。
  「再接続する」は元のセッションを終了してから新しく参加する。
- それでも `in_progress` のまま残った面接は、サーバーの定期処理（5分ごと）が終了にする。開始から
  `INTERVIEW_TURN_MAX_MINUTES` + `INTERVIEW_STALE_SESSION_GRACE_MINUTES` を過ぎたものが対象で、枠を返し、回答があればレポートを作る
  （開始が24時間より前のものは終了だけ）。複数タスクで同時に走っても、条件付き更新で1件につき1回だけ処理する。
- 上限に達すると HTTP 429、`code=INTERVIEW_CAPACITY_FULL`、`Retry-After`（秒）を返す。`detail` は満員の範囲（`global`=全体 / `organization`=学校）。
  フロントは面接開始画面に「同時に行える面接の上限に達しています。1〜2分ほど待ってから再試行」を表示する。
- Redis が使えないとき（エラー時）は、同じ上限値（全体・学校）でタスク内メモリのゲートに切り替えて判定を続ける。
  レート制限（SOCAIAGENT-822）の Redis 不通時の方針と同じ。タスクごとの計数なので複数タスクだと上限は台数倍に緩むが、無制限にはならない。
  Redis が復旧すれば新規の枠は Redis で数える。メモリで取った枠はメモリ側で解放し、Redis 側は減らさない。警告ログは1分に1回に間引く。
  `REDIS_URL` 未設定の構成も同じくタスクごとのメモリで数える。
- Realtime の `/api/realtime/token` には従来の DB ベースの上限（`REALTIME_MAX_CONCURRENT_CONNECTIONS`）が残っており、超過時は同じ 429 を返す。

## 設定値（環境変数）

| 変数 | 既定 | 意味 |
| --- | --- | --- |
| `INTERVIEW_MAX_CONCURRENT_SESSIONS` | 30 | 面接の全体同時数の上限。0 以下で無制限 |
| `INTERVIEW_MAX_CONCURRENT_SESSIONS_PER_ORG` | 0 | 1校あたりの同時数の上限。0 以下は学校単位では制限しない（現在数は数える） |
| `INTERVIEW_SLOT_TTL_MINUTES` | 45 | 返し忘れた枠が自動で空くまでの時間。面接の最大時間より長くする |
| `REALTIME_MAX_CONCURRENT_CONNECTIONS` | 30 | Realtime トークン発行時の上限（従来どおり） |
| `INTERVIEW_STALE_SESSION_GRACE_MINUTES` | 15 | 定期処理で閉じるまでの猶予。ターン上限（`INTERVIEW_TURN_MAX_MINUTES`、既定45分）に足した時間（既定60分）を過ぎた進行中を閉じる |
| `INTERVIEW_STALE_SESSION_SWEEP` | （有効） | `off` で残った面接を閉じる定期処理を止める |

## 計画値（仮）

学校へのヒアリング前の仮置き。確定したら更新する。

- 同時面接の想定: 1クラス分（30人前後）が同時に開始する状況まで。上限は既定の 30。
- 学校単位の上限（`INTERVIEW_MAX_CONCURRENT_SESSIONS_PER_ORG`）は既定 0（制限しない）。
  1校の一斉利用が全体枠を食い尽くし、他校が面接できなくなるのを防ぐための設定。全体枠が埋まりそうな規模の学校が複数使い始めたら、全体上限より小さい値（例: 全体の半分）を入れる。

## 変え方

1. 環境変数を変えて backend に反映する（アプリのコードの変更は不要）。
   - 本番（ECS on Fargate）: この変数は今の terraform のタスク定義に無く、既定値で動いている。変えるときは `infra/terraform/environments/prod/main.tf` の backend の `environment` に追加する PR を出し、`terraform apply` のあと [operations.md「本番タスク定義へ反映する」](./operations.md#本番タスク定義へ反映する) で backend を新しいリビジョンへ切り替える。タスクを手で止めて入れ替えない。
   - staging（EC2 上の docker compose）: インスタンスの `/opt/app/.env` を直し、`/opt/app` で `docker compose up -d backend` を実行する。新しいインスタンスにも入れるなら user_data（`infra/terraform/environments/staging/app_user_data.sh.tftpl`）にも足す。
2. 変更後、管理画面「コスト」の「面接 同時数」カードで現在値と上限を確認する。
   同じ値は `GET /api/admin/costs/summary` の `interview_capacity`（`active` / `limit` / `org_limit` / `orgs`）でも取れる。
   `orgs` は学校別の現在数の上位10校（`organization_id` / `organization_name` / `active`）。カードにも学校別を表示する。

## 見えるようにしているもの

- 管理画面（コスト）の「面接 同時数」: 現在の同時数と上限、学校別の現在数（上位10校）。
- 上限超過・Redis 不通のログ: `[Interview] capacity gate` で検索。
