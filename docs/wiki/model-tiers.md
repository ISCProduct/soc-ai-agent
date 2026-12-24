# 工程ごとのモデルの二層化（#1526）

LLM を使う工程を「学生に見える判断」と「内部の定型処理」に分け、層ごとにモデルを差し替えられるようにしている。
品質が体験に直結する工程に上位のモデルを、定型処理に軽量のモデルを割り当て、**全体の単価を上げずに配分を変える**のが狙い。

## 工程の分類

| 層 | 工程 | 工程ごとの環境変数 | 今の既定 |
|---|---|---|---|
| 上位（`AI_MODEL_PREMIUM`） | 面接の応答 | `OPENAI_INTERVIEW_MODEL` | gpt-4o-mini |
| 上位 | 面接レポート | `INTERVIEW_REPORT_MODEL` | アプリの既定（`AI_TEXT_MODEL` → `OPENAI_MODEL` → gpt-4o-mini） |
| 上位 | チャット診断の回答の採点 | `AI_MODEL_SCORE_EVALUATION` | アプリの既定 |
| 上位 | マッチング理由 | `AI_MODEL_MATCHING_REASON` | アプリの既定 |
| 上位 | ES添削の評価（RAG） | `OPENAI_ES_REVIEW_MODEL` | `OPENAI_CHAT_MODEL` → gpt-4o |
| 上位 | 履歴書レビューのレポート（RAG） | `OPENAI_REVIEW_MODEL` | gpt-4o-mini |
| 軽量（`AI_MODEL_LIGHT`） | 企業情報の抽出 | `OPENAI_COMPANY_EXTRACT_MODEL` | gpt-4o-mini |
| 軽量 | 企業情報の parse | `OPENAI_COMPANY_PARSE_MODEL` | gpt-4o-mini |
| 軽量 | チャットの要約 | `AI_MODEL_CHAT_SUMMARY` | アプリの既定 |
| 軽量 | 検索結果の要約・ヒント（RAG） | （なし） | `OPENAI_CHAT_MODEL` → gpt-4o-mini |
| 軽量 | ヒントの parse（RAG） | `OPENAI_HINTS_PARSE_MODEL` | gpt-4o-mini |
| 軽量 | ES添削の改善文（RAG、SOCAIAGENT-559） | `OPENAI_ES_IMPROVE_MODEL` | gpt-4o-mini |

工程表は Go が `Backend/internal/aimodel`、RAG が `rag/services/model_tiers.py`。分類を変えるときは両方のテストも直す。

## モデルを決める順番

1. 工程ごとの環境変数（既存の名前をそのまま使う）
2. 層ごとの環境変数（`AI_MODEL_PREMIUM` / `AI_MODEL_LIGHT`）
3. 今までの既定

**何も設定しなければ今までと同じモデル**になる。導入しただけではコストは変わらない。

例外: ES添削の改善文（第2呼び出しと字数の作り直し）は、SOCAIAGENT-559 で既定を gpt-4o-mini に変えた。評価（良し悪しの判断）は上位のまま、改善文は評価のフィードバックに沿った書き直しなので軽量にしている。元に戻すときは `OPENAI_ES_IMPROVE_MODEL` に評価と同じモデルを入れる（Terraform の `es_improve_model` 変数。prod / staging とも空なら既定のまま）。評価と改善文でモデルが違うので、RAG は使用量をモデルごとの内訳（`usage.by_model`）でも返し、Backend はモデルごとに記録する。
prod は工程ごとの環境変数をいくつか明示している（例: RAG の `OPENAI_HINTS_PARSE_MODEL`）。明示している工程は層の設定より優先されるので、
層で一括に切り替えたいときはその値も見直す。

Terraform では変数 `ai_model_premium` / `ai_model_light`（既定は空。工程ごとには `es_review_model` / `es_improve_model`）で prod の Backend・rag-review と staging の `.env` に渡す。
staging は新規インスタンスの user_data にしか届かないので、稼働中のインスタンスは `/opt/app/.env` も手で更新する。

## 切り替える前に測る

層を切り替えるときは、[AI出力品質の評価ハーネス](../research/ai-eval/README.md)（aibench）で品質とコストの差を測ってから決める。
aibench の各評価対象は、本番と同じ工程表でモデルを決める（`-model` で上書きできる）。

```bash
cd Backend
# 今の既定で測る
go run ./cmd/aibench -target chat-answer -manifest ../docs/research/ai-eval/chat-answer.jsonl -out /tmp/before.json
# 上位の層を変えた場合を測る
AI_MODEL_PREMIUM=gpt-4o go run ./cmd/aibench -target chat-answer -manifest ../docs/research/ai-eval/chat-answer.jsonl -out /tmp/after.json
go run ./cmd/aibench -diff /tmp/before.json,/tmp/after.json
```

採否の基準:

- 上位の層を上げるなら、品質（弁別力・破損率・指示遵守率）が改善していること
- 総コストが現状より増えないこと。上位を上げる分は、軽量の層を下げる（SLM・より安いモデル）ことで相殺する。
  費用は `api_call_logs` の `feature` 別集計（運用手順書の 3.6）で前後を比べる
- 層の値を入れるのは、機能名の取りこぼしを直す #1993（PR #2149）がデプロイされ、`feature = unknown` の比率が十分に下がったのを確かめてから。
  先に入れると、履歴書レビューなどが `unknown` のまま混ざり、前後の比較がずれる

現時点では層の値はどちらも未設定（既定のまま）で、品質とコストの実測による採否の判断は未実施。

## staging での明示設定と計測（SOCAIAGENT-1040）

staging で層を明示し、ES 添削・要約のレイテンシと品質を前後比較する手順。**本番 apply はしない。** staging への反映は terraform-apply スキル経由で人が承認する。

### 1. 設定前の解決結果を記録する

rag-review コンテナ（または同等の環境変数を読めるシェル）で:

```bash
cd rag && python3 scripts/print_model_tiers.py
```

出力の `resolved:` を「設定前」として残す。

### 2. staging に層を明示する

`infra/terraform/environments/staging/terraform.tfvars`（リポジトリ外・秘密扱い）に例:

```hcl
ai_model_premium = "gpt-4o"
ai_model_light   = "gpt-4o-mini"
```

apply 後、稼働中インスタンスは user_data だけでは変わらないので `/opt/app/.env` の同名変数も更新し、rag-review を再起動する。

再確認:

```bash
cd rag && python3 scripts/print_model_tiers.py
```

`es_review` が premium、`es_improve` / `summary` が light になっていること。

### 3. 前後比較（レイテンシ・費用・品質）

- レイテンシ: 同条件の ES 添削を数件。評価・改善文・要約の所要を表にする
- 費用: `usage.by_model` または `api_call_logs` の feature 別
- 品質: 上記 aibench、または既存の ES サンプルで口調・妥当性が許容内か

### 4. ロールバック

1. tfvars の `ai_model_premium` / `ai_model_light` を空（または直前の値）に戻して staging apply
2. `/opt/app/.env` からも削除または戻す
3. rag-review 再起動 → `print_model_tiers.py` で設定前に戻ったことを確認

改善文だけ上位に戻す場合は `es_improve_model`（`OPENAI_ES_IMPROVE_MODEL`）に評価と同じモデル名を入れる（SOCAIAGENT-559）。

ES添削の評価だけモデルを変える場合は `es_review_model`（`OPENAI_ES_REVIEW_MODEL`、SOCAIAGENT-1083）に入れる。`AI_MODEL_PREMIUM` と違い面接などほかの上位の工程には効かない。空なら今まで通り（`OPENAI_CHAT_MODEL` → gpt-4o）。戻すときは空に戻して apply する。
