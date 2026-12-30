---
name: product-docs-writer
description: soc-ai-agent（就活支援SaaS）の PRD（プロダクト要求仕様）・Design Doc（技術設計）・仕様書（要件定義書/機能仕様）を Notion に作成し、Backlog に課題（タスク）を起票するためのスキル。「PRD/プロダクト要求を書いて」「設計ドキュメント/Design Docを書いて」「仕様書/要件定義書を書いて」「課題/タスクを作って」のいずれでも使う。3種は PRD → Design Doc → 仕様書 → 実装 のパイプラインで連携する。課題は Backlog 起点（GitHub Issue は作らない。PR は既存自動化で課題に紐づく）。依頼に合う種別を選び、必要なら上流→下流を続けて作る。
---

# Product Docs Writer Skill（soc-ai-agent 専用）

`ISCProduct/soc-ai-agent`（Go+Echo+GORM+MySQL / Next.js App Router+MUI / Python RAG）の企画・設計ドキュメントを **1つのスキルで** 作る。扱う種別は 3つ：

| 種別 | 何を固めるか | Notion タイトル |
|---|---|---|
| **PRD** | なぜ・誰のため・何を・成功指標（What/Why） | `[PRD] <機能名>` |
| **Design Doc** | どう実装するか：アーキ/データ/API/トレードオフ（How） | `[Design] <機能名>` |
| **仕様書** | 実装可能な粒度の機能要件・権限・API契約・受け入れ基準 | `[仕様] <機能名>` |

## パイプライン：PRD → Design Doc → 仕様書 → 実装
- 上流は「何を・なぜ」、下流にいくほど「どう・どの粒度で」。各ドキュメントは前工程のリンクを冒頭に置き、相互リンクする。
- API 仕様・テーブル定義は PRD に書かない（Design Doc / 仕様書 の責務）。採用理由や代替案は Design Doc に置き、仕様書には**決まった仕様**だけを書く。

## 種別の選び方
1. 依頼の言葉で判断する：「PRD/プロダクト要求」→ PRD、「設計/Design Doc/アーキ」→ Design Doc、「仕様書/要件定義/受け入れ基準」→ 仕様書。
2. 曖昧なら、今どの段階か（企画 / 設計 / 実装直前）を1問だけ確認する。
3. 「一通り作って」なら PRD → Design Doc → 仕様書 の順で続けて作り、都度リンクで繋ぐ。

## 出力：Notion に作成する（全種別共通）
1. 着手前に `notion-search` と、該当する既存ドキュメント（`docs/requirements/` `docs/design/`）を確認し、重複・不整合を避ける。
2. 保存先が未指定ならユーザーに確認。恒久保存が明らかで置き場所未定なら**プライベートの下書き**として作成し、リンクを返して「プライベートです。置き場所が決まれば移動します」と伝える。
3. 本文は日本語。タイトルは上表の規約。
4. 作成後、**ページのリンクを必ず返す**。前後の工程ドキュメント・関連 Backlog 課題と相互リンクし、次に作るべき下流ドキュメントを一言添える。

## 課題の起票：Backlog に作成する（GitHub Issue は作らない）
このプロジェクトは **Backlog 起点**で運用する。課題（タスク）を作るときは **Backlog に起票**し、**`gh issue create` は使わない**。Backlog 課題を作れば `backlog-to-github-issue.yml` が約15分ごとのポーリングで GitHub Issue（タイトル `[SOCAIAGENT-N] ...`）を自動生成する。両方から作ると二重になる（`docs/wiki/claude-commands.md`「/issue の起票先は Backlog」）。

### いつ起票するか
ドキュメント（PRD など）を作ったあと、その実装を追跡する課題が必要なとき。「課題/タスクを作って」と頼まれたとき。起票するか迷うときは1問確認する。

### 作成手順
1. **先に Notion ドキュメントを作る**（PRD / Design Doc / 仕様書）。課題本文からそれらの URL を参照する。
2. **Backlog REST API で課題を作成**する。認証情報は環境変数：`BACKLOG_SPACE_ID` / `BACKLOG_API_KEY` / `BACKLOG_PROJECT_KEY`（= `SOCAIAGENT`）/ `BACKLOG_DOMAIN`（既定 `backlog.jp`）。ベース URL は `https://${BACKLOG_SPACE_ID}.${BACKLOG_DOMAIN}/api/v2`、`apiKey` はクエリで付ける。
   - `GET /projects/${BACKLOG_PROJECT_KEY}` → `id`（projectId）
   - `GET /projects/${BACKLOG_PROJECT_KEY}/issueTypes` → 先頭の `id`（issueTypeId）
   - `POST /issues` に `projectId` / `summary` / `issueTypeId` / `priorityId`（未指定なら「中」）/ `description`（**Notion の PRD・Design Doc・仕様書の URL を必ず含める**）。
   - **期限（`dueDate`）を付けるときはマイルストーンも付ける**: `GET /projects/${BACKLOG_PROJECT_KEY}/versions` から期限と同じ月の「YYYY年M月リリース」を探し、`milestoneId[]` に渡す。無ければ `POST /projects/${BACKLOG_PROJECT_KEY}/versions`（`name` / `startDate`=月初 / `releaseDueDate`=月末）で作る。期限なしならマイルストーンは付けない。
   - カテゴリ（機能領域）は `GET /projects/${BACKLOG_PROJECT_KEY}/categories` から選び `categoryId[]` で付ける。
   - レスポンスの **`issueKey`（例 `SOCAIAGENT-123`）を控える**。採番は即時。
3. 取得した `SOCAIAGENT-N` を **Notion ページに書き戻す**（`Backlogキー` として。GitHub Issue 番号/URL は15分後まで存在しないので推測で埋めない）。
4. ユーザーに **Backlog 課題のキーと URL** を返す。

### 認証情報が無い / API を叩けないとき
ローカルに `BACKLOG_*` が無い場合は**勝手に GitHub Issue へ切り替えない**。作成する課題の `summary` と `description`（Notion リンク入り）をそのまま提示し、ユーザーに「この内容で Backlog に起票してください（または認証情報を設定してください）」と依頼する。起票後に `SOCAIAGENT-N` を受け取り、手順3へ。

### PR を課題に紐づける（PR リンクの提示は自動）
課題に対する PR のリンクは **`pr-to-backlog.yml` が自動で課題の説明へ追記**する。成立条件は、実装 PR が Backlog キーを参照していること。実装フェーズでは次のいずれかで必ずキーを載せる：
- PR タイトルに `[SOCAIAGENT-N]` を付ける、または
- PR 本文に `<!-- backlog-key:SOCAIAGENT-N -->` マーカー、または「Backlog: SOCAIAGENT-N」を書く、または
- ブランチ名に番号を入れる（例 `feature/123-...`）

PR オープン時に課題は「処理中」になり説明へ PR URL が追記され、develop/release/main へのマージでステータスが進む。**このスキルから手作業で PR URL を課題に貼る必要はない**（キーさえ載っていれば自動）。

---

## テンプレート

### A. PRD
1. **1行サマリ**（誰が・何を・できるようになる）
2. **背景・課題**（定量があれば添える）
3. **なぜ今か（Why now）**
4. **ターゲットユーザー**（学生 / 教員・職員 / 企業担当者 / 管理者 とペルソナ・利用文脈）
5. **提供価値・ゴール**（ユーザー価値＋事業価値）
6. **非ゴール（スコープ外）**
7. **成功指標（KPI）**（計測可能・計測方法・評価時期）
8. **主要ユースケース / ユーザーストーリー**
9. **要求一覧**（Must / Should / Could）
10. **制約・前提**（下記「必須観点」を反映）
11. **リスクと対応**
12. **マイルストーン**
13. **未決事項・確認事項**
14. **関連**（Issue、docs/wiki、後続の Design Doc）

### B. Design Doc
1. **概要 / 目的**（PRD へのリンク）
2. **スコープ**（対象 / 対象外、触るレイヤ）
3. **現状（As-Is）**
4. **提案設計（To-Be）**
5. **アーキテクチャ**（FE/BE/RAG のどこを触るか。BE は **DDD 層 Controller → Service → Repository → GORM Model** のどこに責務を置くか）
6. **データモデル**（新規/変更テーブル。**`Backend/migrations/` の up/down SQL 必須・GORM AutoMigrate 禁止**、連番）
7. **API 設計**（エンドポイント、認証ヘッダ、**`Backend/api/openapi.yaml` 反映**、spec 網羅率テストが通る）
8. **主要フロー**（シーケンス）
9. **認可設計**（ロール・担当校スコープ・fail-close、該当すれば）
10. **外部依存**（OpenAI / RAG(ChromaDB/LangChain) / S3 / 法人API など）
11. **コスト影響**（AI 呼び出し。**OpenAI 依存削減方針**との整合）
12. **代替案とトレードオフ**
13. **移行・ロールアウト**（**ブランチは main から**：`git switch -c <name> origin/main`。`feature/*→develop→release→main`、develop→staging 自動デプロイ）
14. **可観測性** / 15. **テスト戦略**（Go=テーブル駆動・TDD、FE=型安全/any禁止） / 16. **セキュリティ・プライバシー** / 17. **リスク・未決事項** / 18. **後続（仕様書へ）**

### C. 仕様書（既存 `docs/requirements/` 様式準拠）
1. **目的**
2. **この仕様書で作成してほしいこと**（実装スコープを箇条書き）
3. **背景**（PRD / Design Doc / Issue リンク）
4. **対象範囲**（対象 / 対象外）
5. **利用者**（ロール別の操作）
6. **用語・状態定義**
7. **状態遷移ルール**（基本遷移・遷移制約、該当機能のみ）
8. **操作権限**（「ロール × 操作」の表）
9. **必須データ項目**（必須/任意/バリデーション）
10. **画面要件**（ユーザー/管理者。各画面で **Loading / Empty / Error** を必ず定義。`.claude/skills/school-career-ui-design/SKILL.md` 準拠）
11. **API要件**（エンドポイントごとに メソッド/パス/認証ヘッダ/リクエスト/レスポンス/エラー。**openapi.yaml 反映**）
12. **エラールール**
13. **受け入れ基準**（**テストで検証可能な形**「〜のとき〜になる」。Go はテーブル駆動・TDD で満たせる粒度）
14. **確認事項**

---

## プロジェクト固有の必須観点（全種別で該当を判断して反映）
- **公平性（事業の大原則）**: 課金している企業が AI 推薦・マッチング（`UserWeightScore × CompanyWeightProfile`）のランキングで優遇されてはならない。該当機能では PRD の成功指標・制約、仕様書の受け入れ基準に明記。
- **認可**: ロール（学生 / 教員・職員 / 企業 / 管理者）と**担当校スコープ**。「無制限＝全校閲覧は is_admin のみ」「職員は担当校に限定」「担当校0件は何も見えない（fail-close）」「越境は 403」。認証ヘッダ：`X-User-Token`=学生 / `X-Admin-Email`+`X-Admin-Token`=管理者・職員 / `X-Company-User-Token`=企業。
- **マルチテナント**: 学園サブドメイン＋個別校ディレクトリ（`docs/wiki/multitenancy.md`）。
- **プライバシー**: 学生PII。対象ユーザーはトークンから決め、`user_id` をクエリに付けない（`docs/wiki/data-privacy.md`）。
- **AIコスト方針**: OpenAI 依存を減らしローカルAI化（Search 工程のコスト削減が最優先）。AI を増やすなら理由と代替を書く。
- **スキーマ/ドキュメント同期**: スキーマ変更は migration up/down 必須。API 追加・変更は `openapi.yaml`、必要なら `docs/wiki/` を更新する前提を書く。
- **フライホイール / スコア**: `user_weight_scores`（10カテゴリ×4フェーズ）への影響（`docs/wiki/flywheel.md` `scoring.md`）。

## 完了条件（チェックリスト）
- [ ] 作る種別を確定した（曖昧なら段階を1問確認）
- [ ] Notion ページを作成し、リンクを返した（保存先確認 or プライベート下書きの明示）
- [ ] 前後工程ドキュメント／関連 Backlog 課題と相互リンクした
- [ ] 公平性・認可（担当校スコープ・fail-close）・プライバシー・コストの該当を判断して反映した
- [ ] スキーマ/API 変更があれば migration up/down・openapi.yaml 反映の要否を書いた
- [ ] 仕様書なら受け入れ基準がテスト可能な粒度／画面は Loading・Empty・Error を定義
- [ ] 課題が必要なら **Backlog に起票**し（`gh issue create` しない）、`SOCAIAGENT-N` を Notion に書き戻した／認証情報が無ければ起票内容を提示して依頼した
- [ ] 実装 PR で課題キーを載せる旨を伝えた（PR リンクは `pr-to-backlog.yml` が自動追記）
- [ ] 未決事項を正直に残した（空欄を推測で埋めない）

参照：`CLAUDE.md`、`docs/wiki/`（claude-commands=Backlog起点運用 / migrations / multitenancy / scoring / flywheel / data-privacy）、Notionフォーマットの正本 `docs/notion/prd-designdoc-format.md`（新フォーマットを発明しない）、既存 `docs/requirements/`・`docs/design/`、UI方針 `.claude/skills/school-career-ui-design/SKILL.md`。
