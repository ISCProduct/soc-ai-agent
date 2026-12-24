# issue-team 設定: soc-ai-agent-mock（SOC AI Agent: 採用支援SaaS）

分からない項目は「（要確認）」にしてある。推測で埋めず、最初の実行時にユーザーへ確認して更新する。
ブランチ・ローカル環境・データ分割・本番/ステージングの扱いは **`.claude/fix-review-test.config.md` を参照**（食い違うときは本ファイルを優先）。

## Issue ソース（パターン C: Backlog のみ）
- GitHub Issue: 参照しない（PR 作成先としてのみ使う。PR 番号が引数ならレビュー対応として扱う）
- Backlog 課題: 参照する（プロジェクトキー `SOCAIAGENT`、`https://iwasaki-ac.backlog.com/view/SOCAIAGENT-xxx`）
  - 取得手段: MCP `backlog-design` の `get_issue`。無ければ、ブラウザ操作（claude-in-chrome）でログイン済み Backlog を開いて読む。
- Notion PRD・DesignDoc・仕様書: 参照する（Backlog 課題本文の「## PRD」「## DesignDoc」「## 仕様書」のリンクを、実装・設計の前に必ず読む。読み取りのみ。書き込みは確認後）。読めないときは推測で補わず、報告に「未参照」と理由を書く
- 正本の優先順位: Notion 仕様書 > DesignDoc > PRD > Backlog 課題本文 > コメント（コメントで受け入れ条件が更新されていれば新しい方を優先。矛盾は一覧にして確認）

## 実装チーム
- 実装担当の既定人数: 1（大きい課題は `--implementers` で増やす）
- 並列実装時の分割単位: 層ごと（Backend / frontend / rag）。マイグレーションは1名に固定。
- 規約の正本: `CLAUDE.md`、`AGENTS.md`、`docs/wiki/`。コード変更が wiki に影響するなら同じ PR で更新する。

## レビュアー（2名）
- 種類: `feature-dev:code-reviewer` と `coderabbit:code-reviewer`
- 重点観点:
  - 認可境界（`is_admin` / 職員 `role='staff'` / 担当校。fail-close になっているか、越境できないか）
  - Go の DI・エラー処理・テーブル駆動テスト
  - マイグレーションの up/down の対称性と既存データへの影響
  - スコア計算（`user_weight_scores` / `CompanyWeightProfile`）・マッチングへの影響
  - プロンプト・LLM 出力の JSON 検証、API キーの秘匿
  - FE の型安全（any 禁止）、`.claude/skills/school-career-ui-design/SKILL.md` への準拠

## テスター（ロール）
テストアカウントの参照先は（要確認）。パスワードは書かない。ローカル DB の検証用ユーザーだけを使う。

### 必須ロール
- T1 管理者（無制限）: `is_admin=true` かつ担当校0件。全校閲覧・権限管理・プラットフォーム系ができること。
- T2 職員（教員・キャリア担当）: `users.role='staff'`。担当校の範囲だけ見えて操作でき、他校は403。担当校0件は何も見えない。権限管理（学校メンバー割当・ユーザー編集/削除）は不可。
- T3 学生: `role='student'`。`/api/admin/*` と管理画面に入れず、自分のデータだけ読み書きできること。

### 追加ロール（`--testers` が多いとき、上から割り当てる）
- T4 企業ユーザー: 企業ポータルの範囲だけ。他社データ・管理 API に入れないこと。
- T5 制限 admin（担当校付きの is_admin）: 担当校内だけできて、越境は403。

### 横断観点
- 同じ欠陥が残る別経路の探索（実リクエスト。`/api/admin/*` 直叩き）
- RAG のスモーク（`make rag-smoke`）、プロンプト変更時の出力形式、性能

## ローカル環境
- `.claude/fix-review-test.config.md` の「ローカル環境」を参照。
- E2E・DB 接続方法・既知の環境依存の失敗は（要確認）。無ければテスターは API とコード確認を中心にする。

## データ分割
- 実在データへは書き込まない。ローカル DB の検証用データのみ。
- テスターごとの ID 範囲: （要確認。T1〜T5 で重ならないよう、最初の実行時に決める）
- LLM（OpenAI）を呼ぶ処理は費用が発生するため、件数と対象をユーザーに確認してから行う。
- 後片付けの確認: 各テスターが自分の作成データの残り件数ゼロを確認して報告する。

## ブランチ・PR・本番
- 切り元 / PR ベース: `main` から `feature/*` を切り（全リポジトリ共通の規則）、PR は `develop` 宛（`feature/* → develop → release → main`）。
- マージ・`--admin` は PR ごとにユーザーの明示的な許可を得る（push で自動デプロイされる）。
- 本番・ステージングの設定・データ・デプロイは一切変更しない。
- ローカル専用の成果物（`.claude/*.config.md`、`tmp-design/`、下書き）は PR に含めない。

## 報告先
- 主: Backlog 課題コメント（`SOCAIAGENT-xxx`）。GitHub PR 本文には要点とリンクだけ書く。Notion には書かない。
- 投稿手段: ブラウザ操作（claude-in-chrome）で、ログイン済み Backlog に下書きを貼って投稿。
- 記法: 見出しと箇条書き（表は使わない）。
- 投稿前の確認: 要。下書きをスクラッチパッドに置き、了承を得てから投稿する。

## PR 作成後の自動対応（2026-12-13 追加）
- PR を作ったら、セルフレビュー・他の人のレビューへの対応・自分宛てのレビュー依頼は、`.claude/auto-review/ROUTINE.md` の巡回で自動で行う。
- 巡回はセッションの cron（約20分ごと）で起動する。セッションを開き直したら cron を作り直す。
