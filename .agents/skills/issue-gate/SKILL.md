---
name: issue-gate
description: Development Governance & Pre-Issue Audit。Issue を作る前に、要求の必要性・顧客価値・開発フェーズ・PRD/DesignDoc/仕様書の正しさと整合・処理フロー(Mermaid)・実現性・優先度・品質/セキュリティ・運用/CS影響を多角的に監査し、合格かつユーザーが最終承認したときだけ既存の /issue を実行する。明示的に /issue-gate（Codex は $issue-gate）と呼ばれたときだけ使う。
argument-hint: "[要求] [--light|--deep|--docs-only|--diagram-review|--phase-only|--cs-review|--audit-only|--resume ID|--status ID|--doctor]"
disable-model-invocation: true
---

# issue-gate — Issue 作成前の開発ガバナンス監査

目的は要求を Issue に変換することではなく、**今このプロジェクトで取り組むべきかを根拠つきで判定すること**。
**Issue を作らない判定（HOLD / DEFER / REJECT / RECLASSIFY）も正常な成果**として扱う。

`G` = `python3 ~/.agents/skills/issue-gate/scripts/gate.py`（状態・証跡・承認検証・排他制御）
`M` = `python3 ~/.agents/skills/issue-gate/scripts/mermaid_check.py`（Mermaid 検証）

## 絶対ルール（監査中）

- 禁止: Issue/課題の作成・更新、ソースコード変更、ドキュメントの無断変更、ブランチ/Worktree作成、commit/push、PR作成、デプロイ、インフラ変更、未承認の有料API・外部AI送信。
- 許可: 読み取り調査と、`G` による `~/.config/agent-governance/` への監査記録。
- 承認は3種類あり、**混同しない**: ①質問への回答 ②ドキュメント修正の承認 ③Issue 作成の承認。`G approve` を呼べるのは③だけ。
- ユーザーに迎合しない。要求をそのまま肯定しない。問題と解決策を分ける。「作らない」案を必ず検討する。
- 実行していないスキル・検証を実行済みと書かない。レンダリングできなかった図は「未検証」。
- リポジトリの CLAUDE.md / AGENTS.md / 既存 /issue の規約（起票先・テンプレート・公開範囲）が本スキルより優先。
- 公開リポジトリでは、弱点・実データ・顧客情報を Issue 本文や図に書かない（非公開の正本へ）。

## 引数の解釈

| 引数 | 動作 | Issue 作成 |
| --- | --- | --- |
| なし | 会話中の要求を統合監査 | 合格＋最終承認で可 |
| 要求テキスト | その要求を統合監査 | 同上 |
| `--light` / `--deep` | 監査レベルを固定（既定は AUTO） | 同上 |
| `--docs-only` `--diagram-review` `--phase-only` `--cs-review` `--audit-only` | 部分監査のみ | **不可**（統合監査を経ていないため） |
| `--resume ID` | `G status ID` → `G check-stale ID` → 中断工程から再開 | 状態次第 |
| `--status ID` | `G status ID` を表示して終了 | 不可 |
| `--doctor` | `G doctor --repo .` と連携スキルの存在確認を表示して終了 | 不可 |

## 手順

各工程の開始時に `G set-state <ID> <STATE>` を呼び、下の「ステータス表示」を出す。

1. **開始** — `G init --repo . --request "<要求原文>" --ai <claude-code|cursor|codex> --level <AUTO|...> --mode <full|docs-only|...>`。監査IDを控える。同じ要求の未完了監査が `G list --repo .` にあれば再開を提案する。
2. **DISCOVERING: 自力調査**（質問より先に） — `references/discovery.md` の順に、リポジトリ/ブランチ/HEAD/未コミット変更、CLAUDE.md・AGENTS.md・README、PRD/DesignDoc/仕様書（正本の場所を特定。Notion 等の外部正本はコネクタで読む）、既存 Issue/課題・PR（重複検出）、関連ソースとテストを読む。読んだ資料は `G hash-docs <ID> <files...>` で記録。
3. **監査レベル決定** — `references/risk-classification.md`。LIGHT/STANDARD/DEEP/INCIDENT。INCIDENT は通常工程で遅らせない。
4. **AUDITING: 審査** — `references/stakeholder-review.md` から**必要な専門家だけ**選ぶ（全員を毎回出さない）。各観点の基準:
   - フェーズ: `references/phase-gates.md`（プロジェクト全体と対象機能を別々に判定）
   - 資料: `references/document-audit.md`（存在ではなく内容の正しさ・実装可能性・テスト可能性）
   - 図: `references/visual-documentation.md` と `references/mermaid-standards.md`（図が必要か→粒度→本文との整合→`M <files>` で構文→意味的検証）
   - 追跡: `references/traceability-policy.md`
   - 顧客: `references/customer-success.md` / `references/customer-support.md`
   - 方針全般: `references/governance-policy.md`
   - 既存スキルの再利用: `references/skill-routing.md`（実在確認→副作用確認→読み取り専用で使えるものだけ。結果と未実行理由を `G record <ID> --key skills`）
   - 指摘は `G record <ID> --key findings --json '{"severity":"HIGH","expert":"QA","blocker":true,...}'`
5. **QUESTIONING** — 判断材料が足りなければ `references/questioning-policy.md` に従い**1回に1問**。**質問はその CLI の選択式ツールで出す**（Claude Code `AskUserQuestion` / Cursor `AskQuestion` / Codex `request_user_input`。使えないときだけ文章で1問）。質問は `G record --key questions`、回答後 `answer` を付けて再記録し、再監査する。回答は承認ではない。自動回答・無回答は回答として扱わない。
6. **DOCUMENTATION_REQUIRED**（資料に問題がある場合） — 修正案（対象ファイル・箇所・修正前後・追加する Mermaid・影響）を提示し、**ドキュメント修正の承認**を求める（WAITING_FOR_DOCUMENT_APPROVAL）。承認されたら既存の PRD/DesignDoc/仕様書スキル（`references/skill-routing.md`）で実際に保存し（DOCUMENTATION_UPDATING）、`M` で検証（DIAGRAM_VALIDATING）、`G hash-docs` を取り直して REAUDITING。前回結果を流用しない。
7. **判定** — `references/approval-policy.md` の判定基準とハードブロッカー。PASS 以外は `G set-state <ID> HOLD|DEFERRED|REJECTED --verdict <...>`（RECLASSIFY は分類を変えて REAUDITING）。PASS は `G set-state <ID> PASSED`。
8. **レポート** — `references/report-template.md` の形式で最終監査レポートを出す。
9. **最終承認（PASS かつ統合監査のときだけ）** — 登録予定の Issue を承認対象 JSON（`references/approval-policy.md` の形式）として scratch に書き、`G propose <ID> --payload <file>` → 返った `payload_hash` とともに内容を本文で提示し、Issue 作成の可否を選択式ツールで尋ねる（「この内容で起票する / 修正して再提示する / 起票しない」）。ユーザー自身が「起票する」を選んだときだけ承認として扱う。
10. **承認後の自動起票** — ユーザーが Issue 作成を明示的に承認したら、確認を重ねずに:
    1. `G approve <ID> --payload-hash <hash> --evidence "<承認発言の原文>"`（監査後の変更を検出したら内容を読み、影響がなければ `--accept-stale`、あれば再監査）
    2. `G begin-create <ID> --payload <file>`（未承認・内容変更・二重実行・結果不明はここで止まる）
    3. 既存 /issue を実行（`references/issue-adapter.md`）。**どの CLI でも** `G resolve-issue --repo .` が返す手順書を Read で読み、その手順どおりに実行する（Claude Code の Skill ツールで `issue` を呼ぶと、リポジトリ版ではなくグローバル版が読まれることがあるため使わない）。**コマンド文字列を出力しただけで実行したと報告しない。**
    4. `G finish-create <ID> --result ok|partial|failed --created '[{"title":..,"key":..,"url":..}]'` → 作成後の検証（`references/issue-adapter.md`）→ 番号・タイトル・URL を報告。
    通信エラーで結果不明なら、登録先で既存を確認してから再試行する。

## ステータス表示（各工程の先頭に1行。色に頼らず記号と文字で）

```
[issue-gate] IG-… | ◐ REVIEWING | AI: claude-code | repo@branch (worktree) | LEVEL: STANDARD
  工程: AUDITING  専門家: CPO, QA, CS  スキル: plan-eng-review  PRD: △  DesignDoc: ✕  仕様書: －  Mermaid: 未検証
  未回答の質問: 1  ハードブロッカー: 2  判定: －  Issue: 未作成
```

記号: `◐ REVIEWING` `✔ PASS` `⏸ HOLD` `⛔ BLOCKED` `📝 DOCUMENTATION REQUIRED` `◇ DIAGRAM VALIDATION` `？ WAITING FOR ANSWER` `✋ WAITING FOR APPROVAL` `⇢ CREATING ISSUE` `✔✔ CREATED`。資料評価は `○ 適切 / △ 要修正 / ✕ 不足・矛盾 / － 対象外`。

## コストと効率

- LIGHT では専門家 1〜3 観点・サブエージェント無し。DEEP だけ独立レビュー（別AI、結論を伏せて評価）を検討し、外部AIへのコード/顧客情報送信は事前に許可を取る。
- autoplan と個別レビュー（plan-ceo-review 等）を二重に回さない。独立な観点だけ並列化する。
- `G check-stale` で変化が無ければ過去の監査結果を再利用してよい。
- 図は目的があるときだけ。同じ図を複数資料に複製しない。
