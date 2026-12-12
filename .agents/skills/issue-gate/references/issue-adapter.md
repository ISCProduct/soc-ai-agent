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

| CLI | /issue の実行方法 |
| --- | --- |
| Claude Code | Skill ツールで `issue` を呼ぶ。引数に承認対象（タイトル・背景・範囲・受け入れ条件・関連資料・監査ID）を渡す |
| Cursor | `resolve-issue` が返すファイルを読み、その手順どおりに実行する |
| Codex | 同上（`~/.codex/prompts/issue.md` は `/prompts:issue` 用だが、モデルからは呼べないため手順書を読んで実行） |

/issue の手順に「承認を得てから作成」等の確認ステップがあっても、**本スキルの最終承認で同じ内容を承認済み**なので、内容が承認対象と一致する限り確認を重ねない。/issue 側で新たに決める項目（例: 採番、テンプレートの追加項目）が承認対象の範囲を超えるなら、そこで止めて再承認を求める。

本文に入れるもの: 背景・目的、解決する課題、顧客価値、開発フェーズ、今やる理由、範囲・対象外、関連 PRD/DesignDoc/仕様書/ADR、図ID と参照先、技術的留意点、依存、受け入れ条件、テスト要件、CS 影響、リリース時の注意、**監査ID**。詳細設計は複製せず承認済み資料へリンクする。図は理解に不可欠な最小限だけ。

## 作成後

```bash
G finish-create <ID> --result ok --created '[{"title":"…","key":"SOCAIAGENT-123","url":"https://…"}]'
```

検証: 正しいリポジトリ/プロジェクトか / 件数一致 / タイトル・本文が承認内容と一致 / 資料リンクが開ける / 受け入れ条件がある / 重複登録が無い（同タイトルで検索）/ 監査IDが本文にある。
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
