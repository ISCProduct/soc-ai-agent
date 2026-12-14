# スキルルーティング（2026-12-09 時点の実測・全CLIへ導入後）

**使う前に必ず実在を確認する。** ここに「なし」とあるものは呼ばない。導入状況は `G doctor` と下のコマンドで確かめる。

```bash
ls ~/.agents/skills ~/.claude/skills ~/.codex/skills ~/.cursor/skills <repo>/.claude/skills 2>/dev/null
```

見える範囲: Claude Code = `~/.claude/skills` + プラグイン + `<repo>/.claude/{skills,commands}` / Cursor = `~/.agents|.claude|.codex|.cursor/skills` / Codex = `~/.agents/skills` + `~/.codex/skills` + `~/.codex/prompts`（`/prompts:名前`）

## 観点ごとの候補

| 観点 | 候補（配置 / 版） | 見えるCLI | 副作用 | 監査中の使い方 |
| --- | --- | --- | --- | --- |
| 要求の詰め・批判 | `interview-me`, `doubt-driven-development`, `idea-refine`（~/.agents） | 全CLI | なし | 呼んでよい |
| 〃 | `grill-me`（Claude: `/mattpocock-skills:grill-me`、Codex/Cursor: `~/.agents/skills/grill-me`） | 全CLI | なし（明示呼び出し限定） | 呼んでよい。要求の WHY/WHAT を詰めるときの第一候補 |
| 〃 | `grill-with-docs`（同上） | 全CLI | ADR・用語集を**書き出す** | 監査中は呼ばない。資料修正の承認後に使う |
| 〃 | `mattpocock-skills:grilling` 1.3.1 / `superpowers:brainstorming` 7.0.2（プラグイン） | Claude | brainstorming は設計書を書いて commit する手順を含む | grilling は可。brainstorming は**読むだけ**（基準として借りる） |
| 経営・プロダクト | `office-hours`, `plan-ceo-review`, `autoplan`（gstack 1.106.5.0。Claude: ~/.claude/skills、Codex: ~/.codex/skills/gstack-*） | 全CLI（Codex では `$gstack-plan-ceo-review` のように `gstack-` 付き） | Write 権限あり。gstack の状態ディレクトリや計画ファイルを書く | **監査中は呼ばない**。SKILL.md の観点を読んで適用。実行する場合はユーザーに副作用を伝えて許可を得る。autoplan と個別レビューを二重に回さない |
| 技術設計 | `plan-eng-review`（gstack） | 全CLI | 同上 | 同上 |
| 〃 | `improve-codebase-architecture`（Claude: プラグイン、Codex/Cursor: ~/.agents/skills） | 全CLI | HTML レポートを書き出す | 監査中は呼ばない。アーキテクチャ改善 Issue の根拠集めで、許可を得て使う |
| UI/UX | `plan-design-review`, `design-consultation`（gstack） | 全CLI | Write 権限あり。design-consultation はプレビューを生成 | plan-design-review は観点を読んで適用。design-consultation は監査中は呼ばない |
| DX | `plan-devex-review`, `devex-review`（gstack） | 全CLI | Write 権限あり。devex-review は実際に手順を走らせる | plan-devex-review は観点を読んで適用。devex-review は監査中は呼ばない |
| 〃 | `mattpocock-skills:codebase-design`, `api-and-interface-design`, `documentation-and-adrs` | codebase-design は Claude / 他は全CLI | なし | 呼んでよい |
| コード理解 | Serena MCP（`mcp__serena__*`）, Context7 MCP | 設定されたCLIのみ | 読み取り | ライブラリ仕様は Context7、シンボル追跡は Serena |
| UI/UX | リポジトリの UI 規約スキル（例 `school-career-ui-design`）, `frontend-design`（プラグイン）, `impeccable` | 配置による | impeccable は編集を伴うモードあり | 規約スキルを基準に読む。編集系は呼ばない |
| 品質・テスト | `test-driven-development`, `agent-skills:test-engineer`（サブエージェント） | 全CLI / Claude | なし | 受け入れ条件・テスト可能性の観点で使う |
| 〃 | `test-audit`（gstack） | 全CLI | テスト削除を提案・実施しうる | 既存テストの価値を見るときに観点を読んで適用。削除は監査中にしない |
| セキュリティ | `security-audit`, `security-and-hardening`（~/.agents）, Claude 組込みの `/security-review` | 全CLI / Claude | security-review はブランチ差分が対象 | 監査対象が設計なら security-audit の「質問・焦点レビュー」モード |
| SRE | リポジトリの `/SRE` コマンド, `observability-and-instrumentation`, `shipping-and-launch` | 配置による | なし | 呼んでよい |
| 図 | `diagram-design`（~/.claude/skills。Mermaid 取込み可）, `screen-mock-doc`、Mermaid CLI `mmdc` 12.2.0（npm -g） | Claude, Cursor / mmdc は全CLI | 図ファイルを書く | 監査中は呼ばない。資料修正の承認後に使う |
| PRD/DesignDoc/仕様書の作成・修正 | リポジトリの `product-docs-writer`, `/requirements`, `/design`, `/notion-spec`, `/issue` | 配置による | Notion・Backlog に書き込む | **資料修正の承認後だけ**。/issue は Issue 作成承認後だけ |
| 独立レビュー | `codex:codex-rescue`（Claude→Codex）, Orca の `orchestration`（別エージェント起動） | Claude / 全CLI | 外部AIへコードを送る | DEEP のみ。送信内容をユーザーに示して許可を得る。最初の結論は渡さない |

## 存在しないもの

`cso`: gstack 1.104 で上流が削除した（素の `security-audit` の方が多くの脆弱性を見つけたため）。代わりに `security-audit` / `security-and-hardening` を使う。

Cursor は `~/.claude/skills` と `~/.codex/skills` の両方を読むため、gstack が `plan-eng-review` と `gstack-plan-eng-review` のように二重に見える。どちらを使っても中身は同じ。

CS・サポート・テクニカルライティング専用のスキルは存在しないため、`customer-success.md` / `customer-support.md` / `document-audit.md` を本スキル内の基準として使う。

## 記録

各スキルについて `G record <ID> --key skills --json '{"skill":"interview-me","ai":"claude-code","status":"executed|read-only|skipped","reason":"...","findings":[...]}'`。実行していないものを executed にしない。
