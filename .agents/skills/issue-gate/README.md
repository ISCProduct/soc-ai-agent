# issue-gate 利用マニュアル

Issue を作る前に「今これをやるべきか」を多角的に監査し、合格かつ最終承認されたときだけ既存の `/issue` で起票するスキル。

## 呼び出し

| CLI | 呼び方 | 読み込み元 |
| --- | --- | --- |
| Claude Code | `/issue-gate <要求>` | `~/.claude/skills/issue-gate`（正本への symlink） |
| Cursor | `/issue-gate <要求>` | `~/.agents/skills/issue-gate` |
| Codex | `$issue-gate <要求>` | `~/.agents/skills/issue-gate` |

どの CLI も明示的に呼んだときだけ動く（Claude/Cursor: `disable-model-invocation: true`、Codex: `agents/openai.yaml` の `allow_implicit_invocation: false`）。

例:
```
/issue-gate 面接結果を学校の先生にメール通知したい
/issue-gate --light ログイン画面の誤字修正
/issue-gate --docs-only               # 資料だけ監査（起票しない）
/issue-gate --resume IG-20261209-101500-ab12
/issue-gate --status IG-20261209-101500-ab12
/issue-gate --doctor
```

## 流れ

```mermaid
stateDiagram-v2
  [*] --> DISCOVERING: /issue-gate
  DISCOVERING --> AUDITING
  AUDITING --> QUESTIONING: 判断材料不足
  QUESTIONING --> AUDITING: 回答（承認ではない）
  AUDITING --> DOCUMENTATION_REQUIRED: 資料・図に問題
  DOCUMENTATION_REQUIRED --> DOCUMENTATION_UPDATING: 資料修正を承認
  DOCUMENTATION_UPDATING --> REAUDITING: 保存・図検証後
  REAUDITING --> AUDITING
  AUDITING --> PASSED: 合格
  AUDITING --> HOLD: CONDITIONAL / HOLD
  AUDITING --> DEFERRED
  AUDITING --> REJECTED
  PASSED --> WAITING_FOR_APPROVAL: 承認対象を提示
  WAITING_FOR_APPROVAL --> APPROVED: Issue 作成を明示的に承認
  WAITING_FOR_APPROVAL --> REJECTED: 作成を拒否
  APPROVED --> CREATING_ISSUE: 内容ハッシュ一致
  CREATING_ISSUE --> CREATED
  CREATING_ISSUE --> PARTIALLY_CREATED
  CREATING_ISSUE --> FAILED
  CREATED --> [*]
```

`APPROVED` / `CREATING_ISSUE` / `CREATED` へは `gate.py` の専用コマンドでしか進めない（`set-state` では拒否）。

## ファイル構成

```
~/.agents/skills/issue-gate/        正本（Git 管理したければこのディレクトリを repo 化）
├── SKILL.md                        入口と手順（ここだけ毎回読まれる）
├── agents/openai.yaml              Codex: 明示呼び出し限定
├── references/                     観点別の基準（必要な工程で読む）
│   ├── governance-policy.md  phase-gates.md  risk-classification.md
│   ├── discovery.md  stakeholder-review.md  document-audit.md（ライティング基準含む）
│   ├── visual-documentation.md（AS-IS/TO-BE・図と本文の整合）  mermaid-standards.md
│   ├── traceability-policy.md  customer-success.md  customer-support.md
│   ├── skill-routing.md  questioning-policy.md  approval-policy.md
│   └── issue-adapter.md  report-template.md
├── scripts/
│   ├── gate.py            状態・証跡・承認検証・ロック（共通 Issue 実行アダプター）
│   ├── mermaid_check.py   Mermaid 構文チェック（mmdc があれば描画も）
│   ├── install.sh / uninstall.sh
└── tests/
    ├── test_gate.py       技術的制御の自動テスト
    └── scenarios.md       43 シナリオの確認表
~/.config/agent-governance/
├── state/IG-*.json        監査ごとの状態（CLI 間で共有、ロックつき）
├── audit-logs/IG-*.jsonl  追記専用の証跡
└── backups/
```

依頼文にあった `~/.config/agent-governance/skills/` と `adapters/{claude,cursor,codex}/` は作っていない。スキルの正本は既存の `~/.agents/skills`（`npx skills` と symlink で管理）に合わせ、3 CLI とも同じ SKILL.md を読むので CLI 別アダプターは不要だった。

## インストール・更新・アンインストール

```bash
~/.agents/skills/issue-gate/scripts/install.sh            # symlink と状態ディレクトリを作り doctor を表示
python3 -m unittest discover -s ~/.agents/skills/issue-gate/tests -v
~/.agents/skills/issue-gate/scripts/uninstall.sh          # Claude の symlink だけ外す
~/.agents/skills/issue-gate/scripts/uninstall.sh --purge  # 本体も backups へ退避
```

### リポジトリに同梱する（clone した全員が使える）

```bash
~/.agents/skills/issue-gate/scripts/install.sh --project <repo>
# → <repo>/.agents/skills/issue-gate（実体。Codex・Cursor が読む）
#   <repo>/.claude/skills/issue-gate -> ../../.agents/skills/issue-gate（Claude Code）
# commit・PR は手動。状態・証跡は各自の ~/.config/agent-governance に保存され、リポジトリには書かれない
```

グローバルとプロジェクトの両方にあると、CLI によっては同名スキルが2つ見える（Claude Code は個人スキルが優先）。中身を揃えるには、グローバル側を直したあと `--project` を再実行して差分を commit する。

更新: `~/.agents/skills/issue-gate/` 内のファイルを編集するだけ（symlink なので全 CLI に即反映）。監査基準を大きく変えたら `gate.py` の `POLICY_VERSION` を上げる。
このスキルは `npx skills` の管理外（`.skill-lock.json` に載せていない）なので、`npx skills update` で上書きされない。

## gate.py の主なコマンド

```bash
G=~/.agents/skills/issue-gate/scripts/gate.py
python3 $G list --repo .
python3 $G status IG-…
python3 $G check-stale IG-…
python3 $G doctor --repo .
```

## 既知の制約

- 監査判断（必要性・迎合の回避・承認発言の解釈）はプロンプトによる制御で、技術的には強制できない
- `gate.py` を通らない起票（`/issue` の直接実行、`gh issue create`、Backlog API、MCP）は止められない。止める PreToolUse フック案は `references/issue-adapter.md` 末尾（未適用）
- Mermaid のレンダリング検証は `mmdc`（12.2.0、npm -g で導入済み）で行う。GitHub・Notion・Orca 上の表示は目視するまで未検証
- Notion 等の外部資料はハッシュで失効検出できない（URL と更新日時で人が判断）
- gstack は Codex では `gstack-` 付きの名前（`$gstack-plan-eng-review`）。Superpowers と mattpocock の grilling/codebase-design は Claude Code 限定（grill-me / grill-with-docs / improve-codebase-architecture は全CLIに導入済み）
- 43 シナリオのうち LLM の判断に依存するものは手動確認が必要（`tests/scenarios.md`）
