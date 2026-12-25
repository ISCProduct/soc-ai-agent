#!/bin/bash
# AI を呼ぶ経路が機能名を付けずに記録されていないかを静的に検出する（#1294 / DesignDoc §6）。
#
# 機能名を付け忘れた経路は api_call_logs.feature='unknown' として記録される。
# 「計測されているつもりで、機能別に割れていない」状態は、集計を見るまで気づけない。
# #1193 で「Turn 経路が一切記録されていない」ことが後から発覚したのと同じ壊れ方なので、
# 追加時点で落とす。
#
# 判定: AI クライアント呼び出しの直前5行以内に usagectx.WithFeature か usagectx.WithDefaultFeature があること。
# WithDefaultFeature は、呼び出し元が付けた機能名を保ち、無ければ既定の機能名を付ける（#1993。共通の下位関数向け）。
# どちらでも unknown にはならない（SOCAIAGENT-894）。
# 例外: 上位の関数で機能名を付けている経路（共通の下位関数・ラッパー）は、呼び出し行の行末に
#   // ai-usage: feature set by <機能名を付けている関数名>
# と書いて明示する（SOCAIAGENT-1082）。黙って素通りさせず、どこで付けているかを読めるようにする。
# 除外: internal/openai（記録層そのもの）。
# 対象: internal/openai の生成・埋め込み・音声の公開メソッドすべて（SOCAIAGENT-1082 で3種類から拡大）。
#
# 使い方: ./automation/test/ai-usage-feature-check.sh

set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

METHODS="ChatCompletionJSON|ChatCompletionWithSchema|ChatCompletionWithSchemaSeed|ChatInterview|Embedding|Responses|ResponsesJSONWithMaxTokens|ResponsesJSONStreamWithMaxTokens|ResponsesWithMaxTokens|ResponsesWithTemperature|WebSearchJSON|TTS|Transcribe|TranscribeWithHints|TranscribeWithModel|CreateEmbeddings?"
hits=$(grep -rn -E "\.(${METHODS})\(" \
  "$ROOT/Backend/internal" "$ROOT/Backend/cmd" --include="*.go" \
  | grep -v "_test.go" \
  | grep -v "/internal/openai/" || true)

total=$(printf '%s\n' "$hits" | grep -c . || true)

# 抽出条件が壊れると「検査したつもり」で素通りする。件数の下限を固定する。
MIN_CHECKED=44
if [ "$total" -lt "$MIN_CHECKED" ]; then
  echo "NG: AI 呼び出しが $total 件しか見つかりません（期待 $MIN_CHECKED 件以上）。抽出条件が壊れています。"
  exit 1
fi

fail=0
while IFS= read -r hit; do
  [ -z "$hit" ] && continue
  file="${hit%%:*}"
  rest="${hit#*:}"
  line="${rest%%:*}"

  if sed -n "${line}p" "$file" | grep -qE "// ai-usage: feature set by [A-Za-z_]"; then
    continue
  fi

  from=$((line - 5))
  [ "$from" -lt 1 ] && from=1
  if ! sed -n "${from},${line}p" "$file" | grep -qE "usagectx\.With(Default)?Feature\("; then
    echo "FAIL ${file#"$ROOT/"}:$line 機能名が付いていません（直前に usagectx.WithFeature か usagectx.WithDefaultFeature を入れるか、上位で付けているなら行末に // ai-usage: feature set by <関数名> を書いてください）"
    fail=$((fail + 1))
  fi
done <<< "$hits"

if [ "$fail" -gt 0 ]; then
  echo "----"
  echo "機能名の無い AI 呼び出しが $fail 件あります。api_call_logs.feature='unknown' で記録され、機能別に割れません。"
  exit 1
fi

echo "PASS (AI 呼び出し $total 件すべてに機能名が付いています)"
