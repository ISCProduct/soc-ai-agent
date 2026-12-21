# API リファレンス

## 3つの置き場所

API の情報は役割で分けてあります。探しているものに応じて見る先が変わります。

| 見る先 | 中身 | 更新 |
|---|---|---|
| `Backend/api/routes.txt` | **全エンドポイントの一覧**（252本） | 自動生成。`make api-catalog` |
| `Backend/api/openapi.yaml` | スキーマ・権限・エラー付きの契約（全252本） | 手で書く |
| このページ | テーマ別の解説。方針や経緯 | 手で書く |

Swagger UI で読む場合は `make api-docs`（http://localhost:8081 ）。

OpenAPI は**全 252 本を記載済み**です（網羅率 100%）。

実装と spec は**双方向**で突き合わせているので、どちらかに無いものがあると CI が落ちます。
体裁（summary / tags / security / responses の有無、`$ref` の解決）も `TestOpenAPILint` が見ます。

確認は次のコマンドで行えます。

```bash
cd Backend && go test ./internal/routes/ -v -run TestOpenAPIPaths
```

`openapi.yaml` に実装に無いパスを書くと CI が落ちます（`internal/routes/inventory_test.go`）。
逆方向（実装にあるが未記載）では落ちないので、記載漏れは網羅率で見てください。

---

## 認証

方式は4つあります。エンドポイントごとにどれが必要かは `openapi.yaml` の `security` を見てください。

| 方式 | ヘッダ | 用途 |
|---|---|---|
| ユーザー | `X-User-Token` | 学生・教員。ログインで発行される短TTLのJWT |
| 管理者 | `X-Admin-Email` + `X-Admin-Token` | 管理画面。管理者本人の認証 |
| サービス間 | `X-Admin-Secret` | CI・運用からのマシン間呼び出し。管理者になりすまさない。照合値は `SERVICE_SECRET`（`ADMIN_SECRET` とは別値、#1158） |
| 企業ポータル | Cookie 3本 | `company_user_id` / `company_user_token` / `company_refresh_token` |

テナントを切り替える場合は `X-Tenant-Slug` を併せて送ります。

### 管理者トークンの更新（SOCAIAGENT-476）

管理者トークンは `"<発行時刻>.<HMAC>"` 形式で、既定の有効期間は7日です（`ADMIN_TOKEN_TTL_HOURS`）。
ログインセッションの更新（`/api/auth/refresh`）のたびに再発行され、フロントの httpOnly Cookie
`admin_token` に保持します。

- 管理者トークンはフロントの httpOnly Cookie `admin_token` にだけ置き、画面（JS）は値を持ちません。
  管理APIへの `X-Admin-Token` は middleware が Cookie から付け、画面が送った値は捨てます（SOCAIAGENT-683）。
- 学生の `user_token` / `refresh_token` もフロントの httpOnly Cookie にだけ置き、画面（JS）は保存しません。
  Backend へは middleware が Cookie から `X-User-Token` を付けます（SOCAIAGENT-683）。
- 画面から Backend を直接呼んでいた API（面接・スカウト受信・スカウト設定・先生からの指導・学習データ同意・
  `auth/user`、ログイン・本登録・ゲスト作成）は、フロントの中継ルート `/api/bff/<Backend の /api 以下のパス>` を通します。
  中継するのは許可リストに合うパスだけです。ログイン・本登録・ゲスト作成は、中継ルートがセッション Cookie を張り、
  応答からトークンを取り除きます。本登録のゲスト引き継ぎ（`promote_guest: true`）のときだけ、今のセッションを Backend へ渡します。
- `GET /api/auth/session`（フロントの Route Handler）はトークンの値を返さず、`user_id` と `has_admin_token` だけを返します。
- 企業ユーザーも同じです。`company_user_token` はフロントの httpOnly Cookie にだけ置き、`X-Company-User-Token` は middleware が付けます。
  企業のログイン・登録・招待の受け入れ・パスワード再設定の Route Handler は、成功したらその場で Cookie を張り、応答からトークンを取り除きます。
  `GET /api/company-auth/me` は担当者のプロフィールだけを返し、トークンは返しません。
  `GET /api/company-auth/session` は `company_user_id` だけを返します。
  管理画面（`AdminShell`）は `X-Refresh-Admin-Token: 1` を付けてこれを呼び、Cookie が無い・期限が近いときは
  middleware がログインセッションの更新で取り直します（確認は10分に1回まで）。
- `POST /api/auth/session` で `adminToken` が無いとき、`DELETE` のときは `admin_token` Cookie を削除します。
- `POST /api/auth/session` と `POST /api/company-auth/session` は、`Content-Type: application/json` と
  自サイトの `Origin` を必須にしています（違えば 415 / 403、JSON が壊れていれば 400）。
  フロント外から呼ぶ場合もこの2つを付けてください。
- OAuth ログインはフロントの `GET /api/auth/oauth/start?provider=google|github` から始めます。
  ログインを始めたブラウザだけが持つ照合値（verifier）を httpOnly Cookie `oauth_verifier` に入れ、
  そのハッシュを `bind` として Backend の OAuth 開始へ渡します。
- `/auth/callback?code=...` で戻ってきたら、フロントの `POST /api/auth/oauth/exchange` が
  Cookie の verifier とコードを Backend の `/api/auth/oauth/exchange` に送り、セッション Cookie を張ります。
- フロントは7日固定（`frontend/lib/auth/admin-token.ts`）で期限を判定するため、
  `ADMIN_TOKEN_TTL_HOURS` を短縮するときはフロント側も同時に変更してください。

実装は `Backend/internal/routes/echo_adapter.go` の `EchoUserAuth` /
`EchoAdminAuth` / `EchoStaticSecretAuth` です。

`EchoStaticSecretAuth`（サービス間）が照合するのは `SERVICE_SECRET` で、
`EchoAdminAuth`（管理者トークンのHMAC鍵）が使う `ADMIN_SECRET` とは別の値です。
CI は既知の値でサービス間エンドポイントを叩く必要があるため、兼用すると
HMAC鍵の露出面が CI まで広がります（#1158）。`SERVICE_SECRET` が未設定の場合は
503 で拒否し、`ADMIN_SECRET` へのフォールバックはしません。プレースホルダー
（`change-me-service-secret`）のままの場合と `ADMIN_SECRET` と同値の場合も未設定扱いです。
この 503 の本文には `"code": "SERVICE_SECRET_NOT_CONFIGURED"` が入ります。ALB が
healthy target ゼロで返す 503 と区別するためで、CI がこのコードを見ています。

### ロールと職員（staff）

主体は **学生 / 職員 / 企業担当者 / 管理者** で、`users.role`（`student` / `staff`）と
`users.is_admin` の組み合わせで決まります。

- **職員（staff）** ＝ 学校の教員・キャリア担当。`role='staff'`。`is_admin` とは独立で、
  **全権限を持たない純粋な職員（is_admin=false）も表現できます**。既存の教員（担当校を
  持つ管理者）は migration で `role='staff'` にバックフィル済み。
- 管理エリア（`/api/admin/*`）に入れるのは **`is_admin` または `role='staff'`**
  （`EchoAdminAuth`）。ログインで職員にも管理者トークンを発行します。
- **「無制限＝全校閲覧」は `is_admin` のときだけ**成立します（`SchoolService.ResolveAccess`）。
  職員は担当校（`admin_school_memberships`）に絞られ、**担当校0件の職員は何も見えません**
  （fail-close）。これが無いと担当校未設定の職員が全校の学生PIIを閲覧できてしまいます。
- **プラットフォーム系ルート**（組織・監査・コスト等）は `is_admin && 担当校0件` のみ
  （`EchoRequirePlatformAdmin`）。**権限管理**（学校メンバー＝教員の割当、ユーザー
  アカウント編集/削除）は `is_admin` 必須（`EchoRequireAdmin`、職員は不可）。
- ログイン/リフレッシュの **`AuthResponse` に `is_staff`** が入ります（`token`＝管理者
  トークンも管理者と職員に発行）。フロントは保存済みユーザーの `is_staff` を見て、職員を
  ログイン直後からチャット画面ではなく教員指導画面（`/admin`）へ送り、`/`（チャット）へ
  直リンクしても `/admin` へ退避させます。OAuth コールバックでも `is_staff` を保持します。
- **職員ロールの付与/剥奪**は `PUT /api/admin/users/{id}` に `is_staff`（true で
  `users.role=staff`）を渡します。`is_admin` と同じく無制限管理者のみ変更可
  （制限adminは403）。UI はユーザー管理画面（`/admin/users`）の「職員にする/外す」
  ボタン。純粋な職員を実際に働かせるには別途、担当校の割当
  （`POST /api/admin/schools/{id}/members`）が必要です（担当校0件は fail-close）。

### 対象ユーザーはクエリで指定しない

学生向けAPIの対象ユーザーは `X-User-Token` から決まります。**`user_id` をクエリに
付けません。** Backend は読んでおらず、付けても URL・アクセスログ・ブラウザ履歴・
Referer に user_id が残るだけです。

`user_id` クエリを読んでいるのは管理者APIの2箇所だけで、どちらも「管理者が
対象の学生を指定する」用途です（`/api/admin/diagnosis-quality` と
`/api/admin/applications` の絞り込み）。

> **Basic 認証は使っていません。** 以前このページには管理者APIが
> `Authorization: Basic` と書かれていましたが、実装に存在したことはありません。
> 同じくユーザーAPIを「クエリパラメータ `user_id` で識別（将来JWT化予定）」と
> 書いていましたが、JWT 化は済んでいます。残っている `user_id` クエリは
> 管理者が対象ユーザーを指定する用途（`diagnosis_quality_controller.go`）と
> 応募一覧の絞り込み（`application/controller.go`）だけで、認証には使いません。

---

## 一覧APIの `limit`（#1478）

`httpapi.LimitQuery(ctx, "limit", 既定値)` を使うエンドポイントは、上限を `httpapi.MaxListLimit`
（= **100件**）に集約し、超過分は100へ頭打ちにします（既定値はエンドポイントごと）。
新規の一覧APIでは `IntQuery` ではなく `LimitQuery` を使ってください（`IntQuery` に上限はありません）。

ただし**すべての一覧APIが100件上限ではありません**。上限超過を既定値へ戻す旧来の方式が残っており、
以下は #1478 の移行対象外です。クライアントは「応答は必ず100件以下」と前提せず、
利用するエンドポイントごとに上限を確認してください。

| エンドポイント | 受け付ける上限 | 超過時の挙動 | 既定値 |
|---|---|---|---|
| `GET /api/admin/audit-logs` | 200 | 既定値へ戻す | 50 |
| `GET /api/admin/diagnosis-quality` | 200 | 既定値へ戻す | 50 |
| `GET /api/company-portal/applications` | 100 | 既定値へ戻す | 30 |

---

## 認証エンドポイント

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/auth/register` | メール登録 |
| POST | `/api/auth/login` | ログイン（`user_token` + `refresh_token` を返す） |
| POST | `/api/auth/refresh` | トークンリフレッシュ（ローテーション #616） |
| POST | `/api/auth/logout` | リフレッシュトークン失効 |
| POST | `/api/auth/verify-email` | メール認証 |
| POST | `/api/auth/resend-verification` | メール認証のメール再送（期限切れ・未着のとき）。**存在有無に関わらず常に200**、IP 単位とメールアドレス単位のレート制限あり |
| POST | `/api/auth/forgot-password` | パスワードリセット要求 |
| GET | `/api/auth/google` | Google OAuth開始。`bind`（FE が作る照合値）を受け取る |
| GET | `/api/auth/github` | GitHub OAuth開始。`bind` は同上 |
| POST | `/api/auth/oauth/exchange` | OAuth 完了時の短命コードを認証情報と交換する（FE の Route Handler からサーバー間で呼ぶ） |

OAuth コールバックはトークンを URL に載せず、`/auth/callback?code=...` へ戻します。
コードは60秒・1回限りで、開始時の `bind` と対になる `verifier` を添えたときだけ交換できます。
開始時の `bind` が無い・形式が違うときはログインを止めます（`?error=auth_failed`）。
コードの保管は `REDIS_URL` があれば Redis、無ければプロセス内メモリです（複数タスク構成では Redis 必須）。

### トークン仕様（#616）

- **アクセストークン**（`user_token`）: JWT・有効期間 **1時間**。`X-User-Token` ヘッダーで送信
- **リフレッシュトークン**（`refresh_token`）: 不透明トークン・有効期間 **30日**・DB管理（SHA-256ハッシュ保存）
  - `/api/auth/refresh` のたびにローテーションされる（並行リクエスト対策で旧トークンは60秒の猶予あり）
  - ログアウト・パスワードリセット・アカウント削除で失効する
- フロントエンドは httpOnly Cookie（`user_token` / `refresh_token`）で保持し、`middleware.ts` が期限2分前に自動リフレッシュする
  - リフレッシュが **401/403**（失効が確定）なら、セッションCookieを削除して作り直させる。残すとログイン画面とローディングを無限に往復する（#1519）
  - リフレッシュが **5xx・タイムアウト・通信断**（一時障害）なら Cookie は残す。通信が不安定なだけの利用者を毎回ログアウトさせない
  - どちらの場合も、**期限切れのアクセストークンは後段へ渡さない**（`X-User-*` を注入せず、後段へ転送する Cookie からも `user_id` / `user_token` を外す）。そのリクエストは未ログイン扱いで描画される
  - 企業ポータル（`company_user_token` / `company_refresh_token`）も同じ扱い

---

## チャット分析

全8本。スキーマは [`Backend/api/openapi.yaml`](../../Backend/api/openapi.yaml) にあります（`make api-docs` で閲覧）。

| メソッド | パス | パラメータ | 概要 |
|---------|------|-----------|------|
| POST | `/api/chat/match-feedback` | body: match_id, verdict（fit / unfit / none） | 推薦への「合う／合わない」を記録（SOCAIAGENT-670） |
| POST | `/api/chat` | body: session_id, message, consult_intent（任意） | 発言・スコア更新・次の質問。応答に `judgment_percent`（判定の進み具合）・`suggest_provisional` |
| GET | `/api/chat/history` | ?session_id | 履歴 |
| GET | `/api/chat/scores` | ?session_id | チャット由来の10カテゴリスコア（適性検査と合流する前の値） |
| GET | `/api/chat/axis-scores` | ?session_id | 適性検査と合流した後の10軸スコア（整数に丸め、未計測の軸は null）。結果画面の「あなたの10の傾向」はこちらを使う |
| GET | `/api/chat/recommendations` | ?session_id | マッチング企業一覧 |
| GET | `/api/chat/analysis` | ?session_id | 診断結果サマリ |
| GET | `/api/chat/sessions` | — | セッション一覧 |
| POST | `/api/chat/send-report` | body: session_id | 分析レポートメール送信 |
| POST | `/api/chat/favorite` | body: session_id | お気に入り切替 |

以前この表には `/api/chat/messages` と `/api/chat/companies` が載っていましたが、
どちらも実装に存在しません。実体は `/api/chat` と `/api/chat/recommendations` です。
`POST /api/chat` は body の `user_id` を受け取りますが、サーバ側で
`X-User-Token` の値に上書きするため、指定しても意味がありません。

### スコアレスポンス例
```json
{
  "scores": [
    {"category": "技術志向", "score": 85},
    {"category": "チームワーク", "score": 72},
    {"category": "リーダーシップ", "score": 60}
  ]
}
```

---

## 面接

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/interviews` | セッション作成 |
| GET | `/api/interviews?page=&limit=` | セッション一覧 |
| POST | `/api/interviews/{id}/start` | 開始（チャットスコアをAIプロンプトに注入） |
| POST | `/api/interviews/{id}/turn` | 1ターン実行（音声→テキスト→AI→音声）。`/start-turn` とともに任意の `stage`（`first` / `second` / `final`）で面接の段階を指定でき、質問の重点をその段階に合わせる。不明な値・未指定は従来どおり（SOCAIAGENT-853）。学生の画面では、企業選択画面で段階を選ぶ。予定に同じ企業名（前後の空白を除いた完全一致。予定の会社名は自由入力なので表記ゆれは一致しない）の今日以降の1次・2次・最終面接があれば、その段階を初めから選ぶ。マッチング結果から企業を指定してロビーへ直行した場合は段階を選ぶ画面を通らないため、段階は指定なしになる。企業の人物像の上位軸を狙った行動事象型の質問をキューに含めることがあり、任意の `resume_reference`（`/start-turn` は JSON の boolean、`/turn` はフォームの `"true"`）が true のときだけ、その質問で本人の履歴書（属性欄を除き伏字済み）を参照する。未指定は参照しない（#2274） |
| POST | `/api/interviews/{id}/finish` | 終了・レポート生成キュー |
| POST | `/api/interviews/{id}/utterances` | 学生の発話保存（保存するのは `role=user` のみ。`role=ai` は保存せず 204）。面接官の発話は `/start-turn`・`/turn` の中でサーバーが保存する（#1969）。`client_utterance_id` を付けると再送が冪等になる（#1476） |
| GET | `/api/interviews/{id}/report` | レポート取得 |
| POST | `/api/interviews/{id}/report/regenerate` | 未生成レポートの生成ジョブ再投入（#1476, `docs/wiki/redis-jobs.md`） |
| POST | `/api/interviews/{id}/upload-video` | 動画S3アップロード |
| POST | `/api/interviews/{id}/send-report` | レポートメール送信 |
| POST | `/api/realtime/token` | WebRTCセッショントークン取得 |

---

## 職務経歴書

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/resume/upload` | PDF アップロード（S3） |
| POST | `/api/resume/{id}/review` | レビュー実行（スコア更新も実施） |
| GET | `/api/resume/{id}/review/stream` | レビューSSEストリーミング |
| GET | `/api/resume/{id}/annotated` | 注釈済みPDF取得 |
| GET | `/api/resume/document?document_id=` | レビュー画面が描く、PDFに揃えた元の書類（本人のみ・`Cache-Control: private, no-store`。レビュー前は404） |
| GET | `/api/resume/status` | 自分の履歴書の対応要否（リマインダー用、#1030） |

---

## ES添削（#1531）

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/es/review` | ES添削。成功時は履歴へ保存し、同一設問の前回結果を `previous` で返す |
| POST | `/api/es/rewrite` | ESリライト（保存しない） |
| GET | `/api/admin/teacher/students/{id}/es-reviews` | 教員向けの添削履歴。担当校スコープ |

**認証は任意**。ES添削は未ログインでも使える経路として開いており（ログイン前に試す導線）、
認証を必須にするとそれが壊れる。`EchoOptionalUserAuth` が `X-User-Token` を見て、
あれば実行者を載せ、無ければ素通りする。壊れたトークン・退会済みユーザーも
401 ではなく「未ログイン」として扱う。期限切れだけで添削そのものが使えなくなる方が重い。

**保存は添削が成功したときだけ**。失敗した応答まで履歴に残すと、前回との差分が
「失敗した回」と比較されて意味を失う。実行者が取れないときは保存しない（ゲストは
ユーザー行を持つので、ログイン済みであれば昇格後も履歴が続く）。

**前回との差分**は設問文を正規化した `question_key` で突き合わせる。種別
（`question_type`）だけだと「学チカ」と「ガクチカ」が別扱いになり差分が永久に出ない。
正規化で落とすのは空白と記号だけで、それ以上は落とさない（別の設問が同一視されるため）。
前回は保存の**後**に引く。先に引くと自分自身が前回になって差分が常にゼロになる。

設問文は**履歴の突き合わせにだけ使い、RAG の添削プロンプトには渡していない**。
添削の内容は従来どおり `es_text` と `question_type` で決まる。
プロンプトに渡すかどうかは RAG 側の変更になるため別課題。

教員向けの履歴は、学校の学園・本人の学園・保存時点の学園の3つが揃う行だけを返す。
`users.school_id` はプロフィールの学校名（自己申告）から解決されるため、
学校だけで絞ると他学園の学生の履歴が混ざる（#1675 と同じ方針）。
担当校外・他学園の学生は 404 ではなく空配列で返す（存在を明かさないため）。

ES本文と改善文は `es_reviews` に残る。退会の猶予期間中は閲覧できず
（`ListByUser` / `ListForSchoolStudent` とも `withdrawn_at IS NULL` を要求する）、
物理削除時は `users` への FK CASCADE で一緒に消える。

スコア連携は `docs/wiki/scoring.md` の「ES添削 → 10カテゴリ」を参照。

---

## 企業ポータル（#1091 / #1196）

企業担当者用。学生用(`X-User-Token`)・管理者用(`X-Admin-Token`)とは
別シークレット・別ヘッダで、認可境界が独立している。

| メソッド | パス | 認証 | 概要 |
|---------|------|------|------|
| POST | `/api/company-auth/login` | なし（レート制限あり） | ログイン |
| POST | `/api/company-auth/accept-invite` | なし（レート制限あり） | 招待受諾＋パスワード設定 |
| POST | `/api/company-auth/forgot-password` | なし（レート制限あり） | リセットメール要求。**存在有無に関わらず常に200** |
| POST | `/api/company-auth/reset-password` | なし（レート制限あり） | リセット実行＋ログイン |
| POST | `/api/company-auth/refresh` | リフレッシュトークン | トークンローテーション |
| POST | `/api/company-auth/logout` | リフレッシュトークン | ログアウト |
| GET | `/api/company-auth/me` | `X-Company-User-Token` | 自分の情報 |
| GET | `/api/company-portal/*` | `X-Company-User-Token` | 学生検索・タグ・分析（company_id はJWT由来） |
| GET/POST/DELETE | `/api/company-portal/school-applications` | `X-Company-User-Token` | 学校への掲載申請（#1506）。申請・取消は owner のみ。他社の申請取消は403 |
| POST | `/api/admin/companies/{id}/company-users` | システム管理者 | 企業ユーザー招待（SOCAIAGENT-752） |
| GET | `/api/admin/companies/{id}/company-users` | システム管理者 | 企業ユーザー一覧（SOCAIAGENT-752） |
| PATCH | `/api/admin/companies/{id}/company-users/{userID}` | システム管理者 | 有効/無効の切替（#1196 / SOCAIAGENT-752） |

企業ユーザーの**アクセス剥奪は行削除ではなく無効化**で行う。
削除はタグの外部キー制約（`RESTRICT`）で失敗する。

---

## 掲載申請フロー（#1505）

企業が「この学校の学生に求人・情報を掲載したい」と申請し、学校のキャリア担当
職員が承認する。承認されると `school_company_approvals` に行が入り、学生側の
絞り込み（`ListActiveFiltered` / `ListJobPositions` の JOIN）がそのまま効く。

| メソッド | パス | 認証 | 概要 |
|---------|------|------|------|
| GET | `/api/company-portal/school-applications` | `X-Company-User-Token` | 自社の申請一覧 |
| POST | `/api/company-portal/school-applications` | company owner | 掲載申請（#1506）。承認待ちの重複は不可 |
| DELETE | `/api/company-portal/school-applications/{id}` | company owner | 申請取消。他社の申請は403 |
| GET | `/api/admin/schools/{id}/company-applications?status=pending` | admin（担当校） | 審査キュー（#1507） |
| POST | `/api/admin/schools/{id}/company-applications/{appId}/approve` | admin（担当校） | 承認。承認リストへ追加＋status=approved |
| POST | `/api/admin/schools/{id}/company-applications/{appId}/reject` | admin（担当校） | 却下。status=rejected |
| GET | `/api/admin/schools/{id}/job-suppressions` | admin（担当校） | 個別停止一覧（#1508） |
| POST | `/api/admin/schools/{id}/job-suppressions` | admin（担当校） | 求人を学校向けに個別停止。重複は409 |
| DELETE | `/api/admin/schools/{id}/job-suppressions/{jobId}` | admin（担当校） | 個別停止の解除（べき等） |

`company_id` は企業側JWT由来。管理者側は担当校スコープ（`CanAdminAccessSchool`,
#1157）で他校の申請に触れさせない。承認は「承認リスト追加 → status更新」の順で
行い、途中失敗時に「承認済み表示なのに学生に出ない」不整合を防ぐ。

承認された企業の求人は学生に自動掲載される（`ListJobPositions` の承認JOIN）。
問題のある求人だけは `job-suppressions` で学校ごとに個別停止でき、停止された
求人は同 JOIN の `LEFT JOIN ... IS NULL` で学生一覧から除外される（#1508）。

---

## 適性検査（#1678 / #1675）

学生に性格検査を配信する。名称は `assessment` で統一する（`aptitude` はチャット分析のフェーズ名で別物）。
スキーマは `migrations/000048_assessments`（第1段）と `000049_assessment_school_templates`（第2段）。

### 学生向け（`X-User-Token`）

| メソッド | パス | 内容 |
| --- | --- | --- |
| GET | `/api/assessments` | 受けられる検査と自分の受検状況。運営標準 + 自分の学校の独自テンプレートだけ（他校のものは出ない） |
| POST | `/api/assessments/:templateId/sessions` | 受検開始（受検中があればそれを返す）。他校の独自テンプレートは 404 |
| GET | `/api/assessments/sessions/:sessionId` | 受検セッションと保存済みの回答 |
| PUT | `/api/assessments/sessions/:sessionId/answers/:questionId` | 1問の回答保存（冪等） |
| POST | `/api/assessments/sessions/:sessionId/submit` | 提出（二重提出は 409） |
| GET | `/api/assessments/sessions/:sessionId/result` | 結果。`scope` が `standard` / `school` |

一覧の各行に `scope`・`due_at`・`overdue` がある。期限を過ぎても受検・提出はできる（`overdue` は表示用）。

学校独自テンプレートの可視範囲は `users.school_id` をそのまま信用しない。`school_id` はプロフィールの
学校名から更新される（自己申告）ため、学校の `organization_id` が本人の `organization_id` と一致する
ときだけ所属校として扱い、一致しなければ運営標準だけを見せる。受検セッションの各操作
（取得・回答保存・提出・結果）も現在の所属校と照合し、学校が変わった後の旧学校の受検は 404。
運営標準（`school_id` が NULL）は学校に紐づかないので影響を受けない。

テナント境界は解決時と読み取り時の二段で閉じる（#1675）。

- 解決時: `SchoolRepository.FindByName(name, organizationID)` は学園内の学校しか返さない。
  `organization_id` は必須で、`0` は既定組織として扱う（`users` の保存側と同じ正規化）。
  学校名から `school_id` を解決する経路は新規登録・ゲスト昇格・プロフィール更新の3つで、
  いずれも本人の学園を渡す。解決できなかった学校名はログに残す（黙って学校向け機能から外れると気づけない）。
- 読み取り時: 担当校（`EchoAdminSchoolScope` の結果）で `users` を絞るクエリは、学校の
  `organization_id` と本人の `organization_id` の一致も要求する。境界の判定をデータの綺麗さに
  依存させないため。一覧系の4経路（ユーザー一覧・生徒一覧・応募一覧・面接集計）は
  `repositories.scopeUsersBySchool` に一本化してある。**新しく `users.school_id` で絞る経路を
  足すときは必ずここを通すこと。** 素の `school_id` で絞ると同じ穴がその経路に開く。
  1件ごとの認可判定は `httpapi.EnsureAdminSchoolAccessForUser` に通す。対象ユーザーを読んでから
  認可するすべての経路（学生詳細・面接動画・ユーザー編集/削除・面談記録の作成）がこれを使う。
  素の `EnsureAdminSchoolAccess` は、学校に属する行（卒業生就職情報の `school_id` など、
  管理画面で直接指定され自己申告でない値）専用。
  応募の `FindOwnerSchoolID` はリポジトリ側で学校を学園一致つきに LEFT JOIN している。
  無制限の管理者は学校で絞らないので、学園一致の判定にも入らない。
- 認可には脚が2本ある。「対象ユーザーの学校が本人の学園のものか」だけでなく、
  **「呼び出し元の担当校が自分の学園のものか」**も要る。`ListSchoolsForAdmin` は自分の学園の
  学校だけを返す。ここを閉じないと、越境した `admin_school_memberships` の行が1つあるだけで
  他学園の学校が担当校として通り、その学校の学生は（学校と学生の学園が揃うので）
  対象ユーザー側の判定をすべて通過してしまう。
- 担当校の割当（`POST /api/admin/schools/:id/members`）も学園をまたげない。
  `SchoolService` はユーザー参照を渡さないと `AddMember` が失敗する（fail-close）。
  拒否の応答は「存在しない」と「他学園に存在する」を区別しない（打ち分けると、
  担当校を持つ管理者が他学園のユーザーの存在を判定できてしまう）。理由はログに残す。
- 既存の越境データは migration `000051`（`users.school_id`）と `000052`
  （`admin_school_memberships`）で外した。どちらも down は復元すると越境状態に戻るため no-op。
- 解決の失敗とルックアップのエラーは区別する。`resolveSchoolID` はエラーを返し、プロフィール
  更新は**エラー時に既存の `school_id` を保つ**。一時的な DB エラーで在学生が担当校の教員の
  一覧から黙って消えないようにするため。学校名が解決できなかった場合（エラーではない）は
  `school_id` が NULL になり、ログに残る。
- 既存データ: 穴が開いていた間に入った越境行は migration `000051_repair_cross_organization_school_id`
  で外した（`school_id` のみ NULL にし、自己申告の `school_name` は残す）。`users.school_id` を書くのは
  プロフィール更新とゲスト昇格の2経路だけで、どちらも上記の解決を通るため、以後は越境行が生まれない。

適性検査の可視判定（`AssessmentRepository.FindUserSchoolID` と `Service.session`）は独自に学園一致を
見ており、上の4経路とは別に閉じている。

### 能力検査（学生向け、`X-User-Token`）

性格検査とはパスを分ける（SOCAIAGENT-433）。能力検査の点数は `user_weight_scores` に入らず、マッチングには使わない。

| メソッド | パス | 内容 |
| --- | --- | --- |
| GET | `/api/ability-assessments` | 受けられる能力検査と自分の受検状況。受検中のまま制限時間を過ぎたものは `status: expired` |
| POST | `/api/ability-assessments/:templateId/sessions` | 受検開始（受検中があればそれを返す）。制限時間を過ぎた受検中は 410 |
| GET | `/api/ability-assessments/sessions/:sessionId` | 問題と保存済みの回答。**正解は含まない** |
| PUT | `/api/ability-assessments/sessions/:sessionId/answers/:questionId` | 1問の回答保存（冪等）。本文は `{"choice": 0始まりの添字}` |
| POST | `/api/ability-assessments/sessions/:sessionId/submit` | 提出（二重提出は 409） |
| GET | `/api/ability-assessments/sessions/:sessionId/result` | section 別の正答数と出題数 |

- 受検中のレスポンスに `correct_choice` は出さない。採点はサーバ側のみ。
- 制限時間はサーバが決める（開始時に `deadline_at` を凍結）。超過後の取得・回答・再開は **410**。
  404（無い）・409（提出済み）と区別して返す。
- **提出は締め切り後も 200 で通る。** 締め切り時点の回答で採点する。
- 未回答は誤答扱いだが出題数には数える。

### 学校側（`X-Admin-Email` / `X-Admin-Token`、担当校スコープ。職員も担当校内で使える）

| メソッド | パス | 内容 |
| --- | --- | --- |
| GET | `/api/admin/assessment-templates?school_id=` | 学校独自テンプレートの一覧 + 選択できる正典カテゴリ（`categories`） |
| POST | `/api/admin/assessment-templates?school_id=` | 作成。1〜60問、カテゴリは正典10個のみ。入力不正は 400（メッセージはそのまま画面に出せる） |
| GET | `/api/admin/assessment-templates/:id/students?school_id=` | 学生ごとの受検状況。他校のテンプレートは 404 |

- `school_id` は必須（システム管理者でも。未指定は 400）。担当校外は 403。
- 担当校・作成者・`is_standard` は認証情報から決める。リクエスト本文の値は使わない。
- 受検状況は 期限超過 → 未受検 → 途中 → 完了 の順。**スコアの生値は返さず**、提出済みの学生の上位2カテゴリ名だけ返す（数字を並べると成績表として読まれ、学生が正直に答えなくなるため）。
- 学生の対象は `school_id` と `organization_id` が一致する在籍中（退会済みを除く）の `student` ロール。

## 選考管理（#201）

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/applications` | 応募登録。`STUDENT_APPLY_ENABLED` が `true` でない間は 403 |
| GET | `/api/applications/availability` | 応募を受け付けているか（`{"enabled": bool}`）。画面のボタン表示に使う |
| GET | `/api/applications` | 選考一覧 |
| PUT | `/api/applications/{id}` | ステータス更新 |

### 応募の開閉（SOCAIAGENT-403）

学生の新規応募は既定で閉じている。開くときは Backend の環境変数 `STUDENT_APPLY_ENABLED=true` を設定して再起動する。

- フロントは実行時に `GET /api/applications/availability` で取得する。再ビルドは不要。
- 閉じている間、マッチング結果の応募ボタンは「応募は準備中」で無効になる。取得に失敗したときも閉じている側に倒す。
- 登録済みの応募の閲覧・辞退・内定承諾、企業側の選考管理は影響を受けない。

### ステータス一覧
```
applied          → 応募済み
document_passed  → 書類通過
interview        → 面接中
offered          → 内定
accepted         → 内定承諾
declined         → 辞退
rejected         → 不合格
```

---

## 統合プロファイル（#204）

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/user/profile?session_id=xxx` | 統合プロファイル取得（`session_id` 省略時は面接・職務経歴書のスコアの書き込み先を使い、`chat_session_id` で返す） |

### レスポンス例
```json
{
  "user_id": 1,
  "chat_session_id": "session-abc123",
  "weight_scores": [...],
  "top_categories": [
    {"weight_category": "技術志向", "score": 85}
  ],
  "source_summary": {
    "has_chat_scores": true,
    "interview_count": 3,
    "resume_review_done": true
  }
}
```

---

## 学習利用の同意（#2167 / #2168）

面接データを採点モデルの学習に使うことへの同意。認証は `X-User-Token`（JWT）。
希望条件（`PUT /api/user/preferences`）とは別の口です（希望条件はまるごと保存するため、同意だけを変える画面から呼ぶと希望条件を空で上書きしてしまう）。

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/user/training-consent` | 同意の現在値と、最後に変更した日時 |
| PUT | `/api/user/training-consent` | 同意を変更し、履歴（`training_consent_events`）に1行追加する |

### リクエスト（PUT）
```json
{"allow_training_use": true, "consent_text_version": "2026-11-11"}
```

| 項目 | 必須 | 内容 |
|------|------|------|
| `allow_training_use` | ✓ | 同意するか |
| `consent_text_version` | ✓ | 画面に出していた同意の文言の版。今の版（`models.TrainingConsentTextVersion`）と違えば保存しない |

### レスポンス（GET / PUT）
```json
{"allow_training_use": true, "updated_at": "2026-11-17T10:41:08.123+09:00"}
```

`updated_at` は本人が最後に変更した日時（履歴の最後の行）。一度も変更していなければ `null`。

| ステータス | 条件 |
|-----------|------|
| 400 | `allow_training_use` か `consent_text_version` が無い |
| 409 | `consent_text_version` が今の版と違う（古いタブ・古いフロント）。画面を再読み込みして、今の文言を見せ直す |
| 500 | 値の更新か履歴の追加に失敗（両方とも巻き戻る） |

---

## 集合知レコメンド（#205）

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/collective-insights/recommendations?session_id=xxx` | 集合知レコメンド |
| GET | `/api/collective-insights/top-companies?limit=10` | 通過率上位企業 |
| PUT | `/api/collective-insights/consent` | 同意設定更新 |
| POST | `/api/collective-insights/actions` | 行動ログ記録 |

### レコメンドレスポンス例
```json
{
  "recommendations": [
    {
      "company_id": 42,
      "company_name": "株式会社Example",
      "pass_count": 8,
      "similar_users": 15,
      "collective_score": 53.3,
      "reason": "あなたと似たスコアプロファイルの8人が通過・応募した企業です"
    }
  ],
  "count": 5
}
```

### 行動ログ記録リクエスト例
`action_type` は `viewed` のみ。応募・通過・不採用は応募の状態遷移からサーバー側で記録する。
```json
{
  "session_id": "session-abc123",
  "company_id": 42,
  "action_type": "viewed"
}
```

---

## 管理者API

### 企業プロファイル再計算（#202）

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/admin/profile-recalculation/run` | 全企業を再計算 |
| POST | `/api/admin/profile-recalculation/{id}/run` | 指定企業を再計算 |
| POST | `/api/admin/profile-recalculation/{id}/rollback` | 1バージョン前に戻す |
| GET | `/api/admin/profile-recalculation/history/{id}` | 更新履歴 |

### スコア精度検証（#203）

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/admin/score-validation/correlation` | スコアvs通過率相関レポート |
| GET | `/api/admin/score-validation/phase-metrics` | フェーズ別精度メトリクス |
| GET | `/api/admin/score-validation/calibration` | 現在の重み |
| POST | `/api/admin/score-validation/calibration/run` | キャリブレーション実行 |
| GET | `/api/admin/score-validation/calibration/history` | 重み履歴 |
| GET | `/api/admin/score-validation/variants` | 実験一覧 |
| POST | `/api/admin/score-validation/variants` | バリアント作成 |
| GET | `/api/admin/score-validation/variants/results?experiment=xxx` | バリアント結果 |

### 診断妥当性レポート

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/admin/diagnosis-quality` | 直近レポート一覧（`?limit=`） |
| GET | `/api/admin/diagnosis-quality?user_id=&session_id=` | セッション単位のレポート |

マッチング完了後に asynq `diagnosis:quality` が非同期実行し、信頼度とフラグのみ保存する（スコアは自動補正しない）。

### 集合知バッチ（#205）

| メソッド | パス | 概要 |
|---------|------|------|
| POST | `/api/admin/collective-insights/rebuild-summaries` | 企業別サマリー再集計 |

### その他管理者API

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/api/admin/companies` | 企業一覧 |
| POST | `/api/admin/companies` | 企業作成 |
| GET/PUT | `/api/admin/companies/{id}` | 企業詳細・更新 |
| GET | `/api/admin/interviews` | 面接セッション一覧 |
| GET | `/api/admin/dashboard/users` | ユーザーダッシュボード |
| GET | `/api/admin/dashboard/export/csv` | データCSVエクスポート |
| GET | `/api/admin/ai-budgets` | AI利用予算の一覧 |
| PUT | `/api/admin/ai-budgets` | AI利用予算の設定 |
| DELETE | `/api/admin/ai-budgets/:scope/:scope_id` | AI利用予算の削除 |

個別の設定が無いゲストには、1日100円相当（`GUEST_AI_DAILY_LIMIT_USD`、既定 0.6667 USD = 1ドル150円で換算。0 で上限なし）の日次上限が掛かります。超えると 429（`code: ai_budget_exceeded`）を返し、AI を呼びません。
| GET | `/api/admin/costs/summary` | APIコストサマリー |
| GET | `/api/admin/costs/daily` | 日別コスト |
| GET | `/api/admin/costs/monthly` | 月別コスト |
| GET | `/api/admin/audit-logs` | 監査ログ |

---

## ヘルスチェック

| メソッド | パス | 概要 |
|---------|------|------|
| GET | `/health` | 生存確認（後方互換）。DB は見ない |
| GET | `/healthz` | 生存確認。ALB / ECS が使う。DB は見ない |
| GET | `/ready` | DB へ ping する。失敗時は 503 `{"status":"unavailable"}`。ALB の向き先にはしない |

生存確認の成功レスポンス: `{"status":"ok"}`
