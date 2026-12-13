# 共通 Issue 実行アダプター（既存 /issue との統合）

## 責務分担

| 担当 | 責務 |
| --- | --- |
| issue-gate（本スキル） | 調査・監査・質問・資料/図の監査・修正提案・再監査・最終承認・証跡 |
| `gate.py`（アダプター） | 承認済みデータのハッシュ照合、状態遷移の強制、監査ID単位のロック、二重起票防止、結果記録 |
| 既存 /issue | 起票先・テンプレート・命名・ラベル・PRD/DesignDoc/仕様書の作成と課題登録の手順そのもの |

起票の手順・テンプレート・起票先は**既存 /issue をそのまま使う**。本スキルで別のテンプレートを発明しない。

## 実行手順

```bash
G approve <ID> --payload-hash <hash> --evidence "<承認発言の原文>"
G begin-create <ID> --payload <file>     # to_create に未作成分だけが返る
G resolve-issue --repo .                 # 使う /issue 手順書（project 優先 → global）
```

**どの CLI でも、`resolve-issue` が返すファイルを Read で読み、その手順どおりに実行する。** 承認対象（タイトル・背景・範囲・受け入れ条件・関連資料・監査ID）をその手順の入力として使う。

- Claude Code の Skill ツールで `issue` を呼ばない。リポジトリ版（`.claude/commands/issue.md`）があってもグローバル版（`~/.claude/commands/issue.md`）が読まれることがあり、起票先が食い違う（2026-12-09 に実際に発生。グローバル版は `gh issue create`、リポジトリ版は Backlog）
- Codex の `~/.codex/prompts/issue.md` はモデルからは呼べないため、同じく手順書を読んで実行する
- 読み込んだ手順の起票先（GitHub / Backlog など）が、リポジトリの CLAUDE.md / AGENTS.md の規約と合っているかを実行前に確かめる

/issue の手順に「承認を得てから作成」等の確認ステップがあっても、**本スキルの最終承認で同じ内容を承認済み**なので、内容が承認対象と一致する限り確認を重ねない。/issue 側で新たに決める項目（例: 採番、テンプレートの追加項目）が承認対象の範囲を超えるなら、そこで止めて再承認を求める。

本文に入れるもの: 背景・目的、解決する課題、顧客価値、開発フェーズ、今やる理由、範囲・対象外、関連 PRD/DesignDoc/仕様書/ADR、図ID と参照先、技術的留意点、依存、受け入れ条件、テスト要件、CS 影響、リリース時の注意、**監査ID**。詳細設計は複製せず承認済み資料へリンクする。図は理解に不可欠な最小限だけ。

## 作成後

```bash
G finish-create <ID> --result ok --created '[{"title":"…","key":"SOCAIAGENT-123","url":"https://…"}]'
```

検証: 正しいリポジトリ/プロジェクトか / 件数一致 / タイトル・本文が承認内容と一致 / 資料リンクが開ける / 受け入れ条件がある / 重複登録が無い（同タイトルで検索）/ 監査IDが本文にある。

起票先と課題番号が別の追跡先に同期される構成（例: Backlog → GitHub Issue）では、同期先の番号が振られたかも確認する。振られていなければ、資料側（Notion の `GitHub` 欄など）に `未採番（同期待ち）` と理由を書き、報告にも「未採番」と明記する。空欄のまま完了扱いにしない。
書き戻しは起票したエージェントが担当する。同期ワークフロー（`.github/workflows/backlog-to-github-issue.yml`）は GitHub Issue を作るだけで Notion は更新しないため、自動では埋まらない。
1. 同期は15分ごとに走る。待てるセッションなら同期後に `gh issue list --search "<課題キー> in:title" --state all` で Issue を探す。検索は部分一致なので、タイトルが `[<課題キー>] ` で始まるものだけを採る
2. 見つかったら番号と URL を資料側の欄へ書き戻し、報告の「未採番」を番号に置き換える
3. セッション内で採番されなかったときは、報告の末尾に「未採番: <課題キー>（同期後に番号と URL を <資料URL> へ書き戻す）」を残し、次に作業するエージェントか報告を受けたユーザーが 1〜2 を行う

報告: 課題番号・タイトル・URL・作成結果。

## 失敗・結果不明のとき

- 通信エラー等で結果が分からない → **再実行の前に登録先を検索**して作られていないか確認 → 作られていれば `finish-create --result ok`（または partial）で記録、無ければ `finish-create --result failed` → `begin-create --retry-confirmed`
- 一部だけ作成 → `--result partial` で作成分を記録。次の `begin-create` は未作成分だけ返す

## 強制できる範囲と、できない範囲

| 制御 | 方式 |
| --- | --- |
| PASS 前に承認依頼できない / 承認前に起票状態へ進めない / 承認後の内容変更を検出 / 二重 begin-create を拒否 / 同時実行を直列化 | `gate.py` で**技術的に強制**（テスト済み） |
| ユーザーの発言が本当に承認か / 監査を経ずに `/issue` や `gh issue create`・Backlog API・MCP を直接呼ぶこと | **プロンプトによる運用上の制御のみ**。gate.py を通らない経路は止められない |

直接経路まで止めたい場合の案（**未適用**。適用するには各 CLI の設定変更の承認が必要）:
- Claude Code の PreToolUse フック: `gh issue create` / Backlog の `POST /issues` を含む Bash を、`~/.config/agent-governance/state/` に CREATING_ISSUE 状態の監査が無ければ拒否する
- 影響: issue-gate を通さない手動起票もすべて止まる。Cursor・Codex には同等のフックを別途用意する必要がある。MCP 経由の作成は Bash フックでは止まらない
