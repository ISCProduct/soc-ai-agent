# CLAUDE.md
SOC AI Agent: 採用支援SaaS (Go + Next.js + Python RAG)

## コマンド
### Backend (Go)
- `cd Backend && go run ./cmd/server` (8080) / `go test ./internal/... ./migrations/...` / `go run ./cmd/migrate`（up/down/version/force）
### Frontend (Next.js)
- `cd frontend && npm run dev` (3000) / `npm run build` / `npm run lint`
### RAG (Python)
- `cd rag && pip install -r requirements.txt -c constraints.txt && python3 main.py` (9000)
### Docker
- `docker compose up -d`（ローカル。db/app/frontend/rag-review/chroma/company-graphを含む。company-graph は staging / 本番では起動していない。`docker compose stop` / `down` で全停止・削除可）
- RAGのみ起動/リビルド: `make rag-up` または `docker compose up -d --build chroma rag-review`
- スモーク: `make rag-smoke`（`/health` の `vector_store.ok` と Chroma heartbeat）
- 旧イメージ疑い: `make rag-rebuild`

## アーキテクチャ & フライホイール
- **構造**: FE(Next.js) -> BE(Go/MySQL/S3) -> RAG(Python/ChromaDB/LangChain)
- **DDD**: Controller -> Service -> Repository -> GORM Model
- **Flywheel**: チャット分析/面接/職務経歴書スコアがDBへ反映され、マッチングやプロファイルを自動調整

## 環境変数 (主要)
- `OPENAI_API_KEY`, `OPENAI_REALTIME_MODEL`, `RAG_REVIEW_URL`, `DB_HOST/USER/PASS`
- FE: `NEXT_PUBLIC_BACKEND_URL=http://localhost:8080`

## CI/CD
- ブランチフロー: `feature/* → develop → release → main`（各ブランチPRレビュー必須）
- PR時(develop/release/main宛): Go/FEのLint & Test
- push時: develop→staging(EC2 の ASG 上の docker compose。ECS クラスタは無い)へ自動デプロイ / main→本番(ECS on Fargate)へ自動デプロイ。releaseは中間ゲート（自動デプロイなし）

## コード規約
- **共通**: 日本語(コメント/コミット), UTF-8/LF, camelCase(Go/TS), snake_case(Py)
- **Go 1.25+**: `any`, `slices`, `for i := range n`, `errors.Is/As`, 手動DI, テーブル駆動テスト,TDD
- **FE**: 型安全(any禁止), Functional Components/Hooks, MUI, App Router。UI/UXの設計・改修は `.claude/skills/school-career-ui-design/SKILL.md` に従う
- **RAG**: Python 3.12 型ヒント, Pydantic, `logging`, プロンプト管理
- **AI/LLM**: プロンプト版管理, ストリーミング, JSON出力検証, APIキー秘匿

## 注意点
- **スキーマ変更は `Backend/migrations/` のup/down SQL必須**（GORM AutoMigrate禁止、`docs/wiki/migrations.md` 参照）。
- RAG依存関係は `constraints.txt` 必須。
- スコアは `user_weight_scores` (10カテゴリ×4フェーズ)。
- マッチングは `UserWeightScore × CompanyWeightProfile`。
- 詳細設計は `docs/wiki/` 参照。

## スキルルーティング
ユーザーの依頼がこのプロジェクトのスキルに合致する場合は、それを呼び出す。該当がなければ直接対応する。

- 起票する前に「今やるべきか」を監査したい（必要性・フェーズ・資料/図の整合・CS影響。合格＋承認で `/issue` を実行） → `/issue-gate`（Codex は `$issue-gate`。明示呼び出しのみ）
- 機能/バグ修正のIssue起票＋Notion PRD/DesignDoc作成 → `/issue`
- PRD/Design Doc/仕様書を個別に作成・更新したい → `product-docs-writer` スキル
- Issue確認→実装チーム→クロスレビュー2名→ロール別テスター→報告 → `/issue-team`（事前に `.claude/issue-team.config.md` 必須）
- 他者PRのレビュー（単体・動作確認込み） → `/pr-review`
- 他者PRのレビュー（テスター/レビュアー分離・観点別並列） → `/pr-review-parallel`
- 不具合修正→クロスレビュー→並列テスト→Backlog報告 → `/fix-review-test`（事前に `.claude/fix-review-test.config.md` 必須）
- UI/UX設計・改修 → `.claude/skills/school-career-ui-design/SKILL.md` に従う
- terraform plan/apply・本番/staging へのインフラ反映 → `.claude/skills/terraform-apply/SKILL.md` に従う

課題（タスク）の起票先は **Backlog**（`gh issue create` は使わない。`backlog-to-github-issue.yml` がGitHub Issueを自動生成する）。
