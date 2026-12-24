# fix-review-test 設定: soc-ai-agent-mock（SOC AI Agent: 採用支援SaaS）

分からない項目は「（要確認）」にしてある。推測で埋めず、最初の実行時にユーザーへ確認して更新する。

## プロジェクト
- 採用支援SaaS。Go（Backend）+ Next.js（frontend）+ Python RAG（rag）。DDD: Controller → Service → Repository → GORM Model。
- 規約の正本: `CLAUDE.md`、`AGENTS.md`、`docs/wiki/`。コメント・コミットは日本語。

## ブランチ・PR
- `feature/* → develop → release → main`。各ブランチへの PR はレビュー必須。
- 緊急修正（hotfix）の切り方: （要確認）
- PR 時（develop / release / main 宛）に Go と FE の Lint & Test が走る。
- push 時: develop → staging（ECS on EC2）、main → 本番（ECS on Fargate）へ自動デプロイ。release は中間ゲート。**自動デプロイがあるため、マージはユーザーの許可を PR ごとに得る。**
- `--admin` の扱い: （要確認）

## ローカル環境
- 全体: `docker compose up -d`（db / app / frontend / rag-review / chroma / company-graph）。
- Go: `cd Backend && go test ./internal/... ./migrations/...`
- フロント: `cd frontend && npm run lint && npm run build`
- RAG: `cd rag && pip install -r requirements.txt -c constraints.txt`、スモークは `make rag-smoke`。
- E2E: （要確認。無ければテスターは、API とコードの確認を中心にする）
- DB の接続方法: （要確認。`compose.yml` を参照し、資格情報はここに書かない）
- スキーマ変更は `Backend/migrations/` の up/down SQL が必須（GORM AutoMigrate は禁止）。
- 既知の環境依存の失敗: （要確認）

## 本番・ステージング
- 読み取り調査: （要確認。ユーザーの依頼があるときだけ、最小限の集計にとどめる）
- サーバーの変更・デプロイは一切しない（main / develop への push で自動デプロイされることに注意）。

## データ分割（テスターの書き込み範囲）
- 実在データには書き込まない。ローカル DB の検証用データだけを使う。
- テスターごとのデータ範囲: （要確認。例: ユーザー・企業の ID 範囲をテスターごとに分ける）
- LLM（OpenAI）を呼ぶ処理を試す場合は、費用が発生するため、件数と対象をユーザーに確認してから行う。

## レビュアー
- 種類を変えて2名: `feature-dev:code-reviewer` と `coderabbit:code-reviewer`。
- 重点観点:
  - Go の DI・エラー処理・テーブル駆動テストの有無。
  - マイグレーションの up/down の対称性と、既存データへの影響。
  - スコア計算（`user_weight_scores` / `CompanyWeightProfile`）やマッチングへの影響。
  - プロンプト・LLM 出力の JSON 検証、API キーの秘匿。
  - FE の型安全（any 禁止）。

## テスター観点（例）
- API の入出力・エラーケース、認可。
- 画面の主要フロー（FE）と、Lint / Build / Test の回帰。
- RAG のスモーク（`/health`）、プロンプト変更時の出力形式。
- マイグレーションの up / down を、ローカル DB で往復して確認する。

## 報告先（Backlog）
- 課題キー: `SOCAIAGENT-xxx`（プロジェクトキー `SOCAIAGENT`）。対象チケットは引数で受ける。
- **報告は、すべて Backlog に記載する。** GitHub の Issue・PR 本文には、要点とリンクだけを書く。
  - 注意: このプロジェクトの `/issue` コマンドは Notion を使う。このコマンドの報告は Notion には書かない（Backlog に統一）。
- 投稿手段: Backlog 用の MCP/CLI ツールが無いため、**ブラウザ操作（claude-in-chrome）** でログイン済みのBacklogを開き、下書きをコメントとして貼って投稿する。
- 記法: 確認が取れるまでは、見出しと箇条書き。
- 投稿前の確認: 要。下書きを先に示し、ユーザーの了承を得てから投稿する。
- 下書きの保存先: Claude のスクラッチパッド（リポジトリ外）。

## フロー適用範囲
- 診断・小粒の修正であっても、毎回フルフロー（レビュアー2名＋テスター複数名）を適用する（2026-10-17 ユーザー確認）。
