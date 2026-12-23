# マルチテナント基盤（Organization）(#611)

## 概要

SaaS 向けに契約組織（テナント）単位でデータを分離するための基盤です。

組織（`organizations`）と学校（`schools`）は別の境界です。

- 画面のホスト名からフロントの middleware が `X-Tenant-Slug` を付け、バックエンドの `EchoTenantResolver` が slug で組織を解決する。クライアントが付けた `X-Tenant-Slug` は middleware が捨てて、ホストから付け直す。
- 学生の学校は `users.school_id`。学校名の自己申告から解決し、教員向けの一覧は `school_id` と `organization_id` の両方で絞る。
- 職員は `users.role = staff`。担当校は `admin_school_memberships`。担当校が無い職員は何も見えない。全校を見るのは `is_admin` のときだけ（`school.ResolveAccess`）。

組織側の分離は次のとおりです。

- `organizations` … テナント本体
- `organization_memberships` … ユーザー所属と組織内ロール（`owner` / `admin` / `member`）
- 主要ユーザーデータに `organization_id` を付与し、リポジトリ層でクロステナント参照を遮断

## データモデル

| テーブル | 役割 |
|---------|------|
| `organizations` | `name`, `slug`(unique), `status`(`active`/`disabled`) |
| `organization_memberships` | `(organization_id, user_id)` unique。現状は **ユーザーあたり1組織**（`user_id` UNIQUE） |
| `users.organization_id` | 所属組織（NOT NULL）。新規登録時はデフォルト組織へ自動所属 |
| `chat_messages` / `user_weight_scores` / `interview_sessions` / `interview_videos` / `resume_documents` | 組織スコープ列 |

### デフォルト組織

マイグレーション適用時に以下を seed します。

- ID: `1`
- slug: `default`
- name: `Default Organization`

既存ユーザーはすべてこの組織へバックフィルされ、メンバーシップが作成されます（`is_admin` ユーザーは `owner`）。

## API（プラットフォーム管理者）

認証: `X-Admin-Email` / `X-Admin-Token`

| 操作 | メソッド / パス |
|------|-----------------|
| 一覧 | `GET /api/admin/organizations` |
| 作成 | `POST /api/admin/organizations` `{ "name", "slug" }` |
| 取得 | `GET /api/admin/organizations/:id` |
| 更新 | `PUT /api/admin/organizations/:id` `{ "name?", "status?", "plan?", "contract_start_date?", "contract_end_date?", "email_domains?" }` |
| メンバー一覧 | `GET /api/admin/organizations/:id/members` |
| メンバー追加 | `POST /api/admin/organizations/:id/members` `{ "user_id", "role?" }` |
| ロール変更 | `PUT /api/admin/organizations/:id/members/:user_id` `{ "role" }` |
| メンバー削除 | `DELETE /api/admin/organizations/:id/members/:user_id` |

## 学園のメールのドメイン（SOCAIAGENT-987）

学園ごとにメールのドメイン（複数）を設定する（`organizations.email_domains`。カンマ区切り・小文字）。システム管理者だけが学園の編集画面で変えられる。

- 保存時に前後の空白と末尾のドットを除き、日本語ドメイン（IDN）は Punycode（`xn--…`）に、英字は小文字にそろえて重複を除く。形（`example.ac.jp` の形）と長さ（合わせて1000文字まで）を確かめる。誤りは 400。ログイン時にメールから取り出したドメインも同じ形にそろえてから照合する。
- 1つのドメインは1つの学園にだけ属する。別の学園と重なると 409。カンマ区切りのため DB では一意にできないので、学園の全行を `FOR UPDATE` で取ってから、同じトランザクションで重複を確かめて保存する（同時の保存は片方だけ通る）。学園の更新はドメインを含まないもの（名前だけなど）も同じロックを取り、ロックの中で読み直した最新の行に変更を当てて保存する（間に入った別の保存を古い値で消さない）。
- サブドメインは別のドメインとして扱う（`x.example.ac.jp` は `example.ac.jp` に一致しない）。
- ドメインが空なら、学園の判別は今と同じくホスト名の slug だけで行う。

## ログイン・新規登録での学園の判別（SOCAIAGENT-988）

メール＋パスワードのログイン・新規登録・メール認証の完了・Google / GitHub のログインで、メールのドメインから学園に結び付け、学園のサブドメインで使ってもらう。判定は `internal/services/tenantbinding` の `Decide`（副作用なし）1か所にまとめ、全経路から呼ぶ。

| ドメインの学園 D | 利用者の今の学園 U | ホストの学園 T | 結果 |
| --- | --- | --- | --- |
| なし | - | - | 今と同じ（T があれば T、無ければ既定組織） |
| あり | 新規 | 0 | 確認済みなら D で作り、D のサブドメインへ移す。未確認なら既定組織で作る |
| あり | 新規 | D | 確認済みなら D で作る。未確認なら、パスワードの新規登録は既定組織で作ってメール認証の完了時に D へ移し、Google / GitHub は拒否する（`/login?reason=email_unverified`） |
| あり | 既定組織 | 0 または D | 確認済みなら D へ移す（関連データの organization_id・学校名からの学校も） |
| あり | D 以外の学園 | - | 移さない（手で移した利用者を上書きしない） |
| - | 学園の利用者 | 0 | セッションを出さず、利用者の学園のサブドメインへ移す |
| - | - | U 以外 | 拒否（tenant mismatch）。利用者の学園の URL を案内する |

- システム管理者（`is_admin` かつ担当校0件。`SchoolService.ResolveAccess` の「無制限」と同じ定義）は移さず、どのホストでもそのまま使える。担当校を持つ管理者（教員）・職員は学生と同じく、ルートでは学園のサブドメインへ案内し、別の学園では拒否する。ただし `is_admin` の利用者は既定組織から移さない。
- 拒否（403）には理由 `reason` を付け、画面は理由に合った文を出す: `other_school`（別の学園の利用者・ドメイン。所属の学園の URL を案内）、`email_unverified`（この学園のドメインだが未確認）、`outside_domain`（ドメインを設定した学園でドメイン外の新規登録。J6）、`not_member`（この学園の利用者でない）。OAuth は `/login?reason=` に同じ値（`other_school` は従来どおり `tenant_mismatch`）を付けて戻す。
- 結び付ける（作る・移す）のはメールが確認済みのときだけ。パスワードは `users.email_verified_at`、Google は `verified_email`、GitHub は確認済みのメールの一覧に入っているか（一覧の取得は5秒で打ち切り、取れなければ未確認として扱う）。新規登録の時点では未確認なので、メール認証の完了時に移す。
- ドメインを設定した学園のサブドメインでは、そのドメイン以外のメールアドレスで新規に登録できない（J6）。先生・職員は、ルートで登録してから管理画面で学園に加える。
- ログインの Cookie はホスト限定のまま。ルートのホストで始めたログインは、使い捨てコードで学園のサブドメインへ受け渡し、改めてログインさせない（J4 の受け渡し）。ルートのホストはホスト名から推測せず、ビルド時の `NEXT_PUBLIC_APP_ENV`（production → `shukatsu-ai.jp`、staging → `stg.shukatsu-ai.jp`）で決め、一致しないホスト（localhost など）では従来どおり学園で改めてログインする。
  - 照合値: ルートのホストでログインを始めるとき、FE が verifier を host-only の `oauth_verifier` に加えて、`tenant_handoff_verifier`（`Domain=<ルートのホスト>`・HttpOnly・SameSite=Lax・10分）にも置く。Backend へはハッシュ（パスワードは `handoff_bind`、OAuth は既存の `bind` と `handoff=1`）だけを渡す。
  - 受け渡しの callback URL には印 `handoff=1` を付ける。`/auth/callback` は印を交換へ引き継ぎ、学園の `/api/auth/oauth/exchange` は印があれば `tenant_handoff_verifier` だけ、無ければ `oauth_verifier` だけで交換する。同名の `tenant_handoff_verifier` が2つ以上届いたら拒否する。成否にかかわらず写しは同じ Domain で消す。
  - パスワードは、メール未確認・再認証などのチェックを通常どおり通したあとだけコードを出す（チェックで止まればそのエラー）。
- 応答: パスワードは 409 `{"error":"tenant_redirect","redirect_url":"<学園>/auth/callback?provider=password&code=<コード>&handoff=1"}`（照合値なしは `<学園>/login?reason=tenant_redirect`。どちらもトークンなし・ルートでセッションを出さない）、拒否は 403 `{"error":"tenant mismatch","redirect_url":"<所属の学園>/login"}`。OAuth は学園の `/auth/callback?provider=<google|github>&code=…&handoff=1` へ戻す（受け渡せなければコードを発行せず `<学園>/login?reason=tenant_redirect`、拒否は `?reason=tenant_mismatch`）。URL は DB の slug から `buildTenantURL` で作る。メールアドレスは URL・ログに出さない（ログは `[TenantBinding] result=… org=… school=…`）。
- 移すときに付け替える表: users・organization_memberships・chat_messages・user_weight_scores・interview_sessions・interview_videos・resume_documents・es_reviews・api_call_logs（費用の明細）。すべて1つのトランザクションで、途中で失敗すれば全部戻る。
- 費用の日次合計 `api_call_log_daily` は、24ヶ月より古い明細を畳んで明細を消した合計で、利用者の ID を持たない。付け替えでは触らず、畳んだ分は元の組織のまま残る（作り直す日次合計は無い）。残っている明細は行ロックを取って付け替えるので、畳む定期処理（`RollupBatch`）と同時に走っても、1行は「明細のまま移る」か「先に畳まれて元の組織の日次に入る」のどちらか一方になり、二重に数えない。
- プロフィールの学校の選択肢は `GET /api/user/schools`（本人の学園の有効な学校）から出す。決まらなければ学校は未設定のまま（J2）。
- 既存の利用者の一括の移し替え（J7）: `go run ./cmd/bind-org-email-domains` で学園ごとの件数と、付け替える関連データの件数（チャット・スコア・面接・費用の明細など表ごと）を確認し（dry-run。何も変えない）、`-apply` で移す。対象は既定組織・メール確認済み・学園のドメインに一致・システム管理者でない利用者。
- ロールバック: 学園のドメインを空にすれば判別は止まる。移した利用者は戻さない。

## 学校のメールのドメインと契約（SOCAIAGENT-989）

学校（`schools`）にも、学園と同じ意味の `email_domains`・`plan`・`contract_start_date`・`contract_end_date` を持たせる。システム管理者だけが `PUT /api/admin/schools/:id` で変えられ（担当の先生・職員は 403）、`GET` の応答にも含む。値の形・検証は学園と同じ。`plan` を空（null）にすると学園の契約を引き継ぐ。

- 学校の判別: 学校のドメインに1校だけ一致したら、その学校と学園に結び付ける（新規作成・既定組織からの移し替え）。複数校に一致したら学園だけ、学校に一致しなければ学園のドメイン。学校が決まらないときは `school_id` を未設定のままにする。無効（disabled）な学校・学園は一致扱いにしない。すでに移し先の学園の学校を持つ利用者は上書きしない。移し替えの学校の優先順位は「ドメインで決まった学校 → 従来の学校名」。
- 重複: 1つのドメインは1つの学園にだけ属する。別の学園の学園・学校と重なると 409。同じ学園の中の学園・学校どうしは重なってよい。学園の保存と学校の保存は同じロック（`organizations` の全行 `FOR UPDATE`）を先に取ってから、学園と学校のドメイン一覧を読んで確認する。
- 有効なプラン: 学校の有効な契約（期限内で `plan` が正しい）→ 学園の契約 → free。学校の契約が期限切れ・不正なときは free ではなく学園の契約に戻る。学校が決まらない学生は学園の契約。契約の機能行列（`entitlement` の matrix）は変えない。
- 先生・職員の管理機能（エクスポートなど）は、担当校のうち最も高い有効なプラン（pro > standard > free）で判定する。担当校が0件（システム管理者）は学園の契約。

## スコープ強制

1. `EchoUserAuth` が JWT 検証後に `organization_id` をリクエストコンテキストへ載せる
2. チャット / 面接 / 履歴書の取得は `OrganizationService.Get*ForOrganization` で **自組織以外は `ErrCrossOrganization`（403）**
3. Create 系リポジトリは `user_id` から `organization_id` を自動解決して保存

## マイグレーション

```
Backend/migrations/000004_add_organizations.up.sql
Backend/migrations/000004_add_organizations.down.sql
```

```bash
cd Backend && go run ./cmd/migrate
```

## 移行計画（既存環境）

1. デプロイ前に DB バックアップ
2. アプリ起動時（または `cmd/migrate`）で 000004 を適用
3. 全ユーザーが `organization_id=1` かつ membership を持つことを確認
4. 新規契約組織は管理 API で作成し、メンバーを移動（現状はユーザー1組織のため、移動は membership 削除→別組織へ追加）

## Phase 2（未実装）

- 組織切り替え UI / 組織管理者コンソール
- カタログ（企業マスタ等）のテナント化
- 複数組織所属
- JWT への org claim 埋め込み
