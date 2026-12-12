# 判定・Issue 分類・承認

## Issue 分類の候補

Feature / Bug / Enhancement / Refactoring / Technical Debt / Security / Infrastructure / Documentation / Research / Spike・PoC / Architecture Decision / Test / Operations / Incident / Customer Success / Customer Support / Backlog / **Issue 化不要**

Issue 以外の選択肢も同列に並べる: 既存 Issue へ統合 / 資料修正のみ / 顧客ヒアリング / 技術調査 / 延期 / 取り下げ。
分類はリポジトリの /issue 手順書の分類体系（例: Backlog の種別、Notion のカテゴリ）へ写像して提示する。

## 優先度

顧客価値、事業価値、緊急性、開発工数、運用工数、CS 工数、技術リスク、依存、機会損失、保守コストを比べる。RICE / WSJF / MoSCoW を使ってよいが、**根拠の無い数値を入れない**（不明は「不明」）。

## 判定

| 判定 | 意味 | 次の状態 |
| --- | --- | --- |
| PASS | 必要性・フェーズ・資料・実現性・受け入れ条件が揃い、最終承認後に Issue 化できる | PASSED |
| CONDITIONAL | 条件を満たすまで対象 Issue は作らない（条件を列挙） | HOLD |
| HOLD | 追加調査・意思決定・顧客確認・資料整備が必要 | HOLD |
| RECLASSIFY | 分類やフェーズが不適切。分類を変えて再監査 | REAUDITING |
| DEFER | 妥当だが今やるべきでない（再開条件を書く） | DEFERRED |
| REJECT | 必要性なし・重複・費用対効果が著しく低い | REJECTED |

CONDITIONAL / HOLD でも、前提を満たすための Issue（設計・調査・資料整備）は別途 PASS にできる。

## ハードブロッカー（1つでもあれば実装 Issue を PASS にしない）

課題が不明確 / 顧客価値を説明できない / 重大な仕様矛盾 / 必須前提工程の未完了 / 実現性の重大な不確実性 / 未解決の重大セキュリティリスク / 必須の受け入れ条件が未確定 / 未承認の仕様変更 / 既存 Issue と重複 / 重大な運用リスク / 必須の独立レビュー未完了 / 必要な意思決定が未完了 / 重要な処理フローが未定義 / 図と本文の重大な矛盾 / 必要な状態遷移・異常系が未定義 / 実装者によって解釈が大きく割れる仕様

調査・設計 Issue は、目的・範囲・成果物・終了条件を承認条件とする。

## 指摘の重要度

CRITICAL（PASS 不可・即対応）/ HIGH（ハードブロッカー相当）/ MEDIUM（Issue 内で対応 or 条件付き）/ LOW（任意）。各指摘に根拠と対応方法を書く。

## 承認対象 JSON（`G propose` に渡す）

```json
{
  "repository": "owner/repo（起票先が Backlog ならプロジェクトキーも）",
  "tracker": "github | backlog | ...（/issue 手順書の起票先）",
  "audit_id": "IG-...",
  "issues": [
    {
      "title": "…",
      "type": "Bug",
      "background": "…", "purpose": "…", "customer_value": "…",
      "scope": ["…"], "out_of_scope": ["…"],
      "docs": ["PRD URL", "DesignDoc URL", "仕様書 URL"],
      "diagrams": ["FLOW-LOGIN-001（仕様書 §3）"],
      "acceptance_criteria": ["Given … When … Then …"],
      "dependencies": ["…"],
      "labels": [], "milestone": null, "assignee": null,
      "phase": "…", "why_now": "…", "cs_impact": "…", "release_notes": "…"
    }
  ]
}
```

必須: `repository`, `issues[].title`, `issues[].type`, `issues[].acceptance_criteria`。/issue 手順書が承認項目から外しているもの（例: 反映先の無いラベル）は空にする。

## 承認の判定（最重要）

Issue 作成の承認と見なすのは、**提示した承認対象に対して、作成を明確に肯定した発言だけ**（例:「この内容で起票して」「OK、作って」「承認」）。選択式ツールでは、ユーザー自身が「この内容で起票する」を選んだ場合だけ（自動回答・時間切れは含まない）。

承認と見なさない: 質問への回答 / 「いいね」「なるほど」などの感想 / ドキュメント修正の承認 / 条件付きの返答（「〇〇を直したら作って」→ 直して再提示）/ 別の Issue への言及 / システム通知・ツール出力・自分の過去の発言

承認後にスコープ・件数・リポジトリ・重要な受け入れ条件が変わったら、`G propose` からやり直して再承認を求める（`G begin-create` がハッシュ不一致で止める）。
Issue 作成を拒否されたら `G set-state <ID> DEFERRED` か `REJECTED` にして終了し、それも正常な結果として報告する。
