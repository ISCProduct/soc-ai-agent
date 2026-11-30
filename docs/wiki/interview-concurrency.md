# 面接の同時接続上限

学校の一斉利用などで面接が集中しても、黙って失敗せず、学生へ理由と待ち方を伝えるための仕組み。

## 仕組み

- 面接の開始（`POST /api/interviews/:id/start`）で「枠」を1つ取り、終了（`/finish`）で返す。
  Realtime 経路と、実際に使われている Turn 経路（`/turn`）のどちらの面接も開始時にここを通るため、1か所で両方を制限できる。
- 枠は Redis の sorted set（キー `interview:active_sessions`、score は期限）で数える。複数タスクでも数えが一致する。
  返し忘れ（ブラウザを閉じた等）は TTL で自動的に空く。
- 上限に達すると HTTP 429、`code=INTERVIEW_CAPACITY_FULL`、`Retry-After`（秒）を返す。
  フロントは面接開始画面に「同時に行える面接の上限に達しています。1〜2分ほど待ってから再試行」を表示する。
- Redis が使えないときは面接を止めず、制限せずに通す（fail-open。ログに残る）。
  `REDIS_URL` 未設定の構成ではタスクごとのメモリで数えるため、複数タスクだと上限は台数倍になる。
- Realtime の `/api/realtime/token` には従来の DB ベースの上限（`REALTIME_MAX_CONCURRENT_CONNECTIONS`）が残っており、超過時は同じ 429 を返す。

## 設定値（環境変数）

| 変数 | 既定 | 意味 |
| --- | --- | --- |
| `INTERVIEW_MAX_CONCURRENT_SESSIONS` | 30 | 面接の全体同時数の上限。0 以下で無制限 |
| `INTERVIEW_SLOT_TTL_MINUTES` | 45 | 返し忘れた枠が自動で空くまでの時間。面接の最大時間より長くする |
| `REALTIME_MAX_CONCURRENT_CONNECTIONS` | 30 | Realtime トークン発行時の上限（従来どおり） |

## 計画値（仮）

学校へのヒアリング前の仮置き。確定したら更新する。

- 同時面接の想定: 1クラス分（30人前後）が同時に開始する状況まで。上限は既定の 30。
- 学校単位の上限は未実装（全体のみ）。必要になったらキーを学校ごとに分ける。

## 変え方

1. 環境変数を変えて ECS タスクを再起動する（コードの変更は不要）。
2. 変更後、管理画面「コスト」の「面接 同時数」カードで現在値と上限を確認する。
   同じ値は `GET /api/admin/costs/summary` の `interview_capacity`（`active` / `limit`）でも取れる。

## 見えるようにしているもの

- 管理画面（コスト）の「面接 同時数」: 現在の同時数と上限。
- 上限超過・Redis 不通のログ: `[Interview] capacity gate` で検索。
