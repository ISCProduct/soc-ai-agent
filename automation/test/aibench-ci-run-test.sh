#!/bin/bash
# automation/aibench/ci-run.sh の、キー未設定の扱いと基準との比較を検証する（SOCAIAGENT-663）。
#
# API は呼ばない。PATH の先頭に偽の go を置き、ビルドの代わりに偽の aibench を作らせる。
# 偽の aibench は環境変数で結果（manifest_sha256・observations）と -diff の終了コードを決める。
#
# 使い方: ./automation/test/aibench-ci-run-test.sh

set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TARGET="$ROOT/automation/aibench/ci-run.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

pass=0 fail=0
check() {
  local name="$1" ok="$2"
  if [ "$ok" = 0 ]; then
    echo "ok   $name"; pass=$((pass + 1))
  else
    echo "FAIL $name"; fail=$((fail + 1))
  fi
}

# 偽の go: "go build -o <out> ./cmd/aibench" で偽の aibench を <out> に置く
mkdir -p "$WORK/bin"
cat >"$WORK/bin/go" <<'EOF'
#!/bin/bash
out=""
while [ $# -gt 0 ]; do
  [ "$1" = -o ] && out="$2"
  shift
done
cp "$FAKE_AIBENCH" "$out"
chmod +x "$out"
EOF
chmod +x "$WORK/bin/go"

cat >"$WORK/fake-aibench" <<'EOF'
#!/bin/bash
out="" dry="" diff=""
while [ $# -gt 0 ]; do
  case "$1" in
    -out) out="$2"; shift ;;
    -dry-run) dry=1 ;;
    -diff) diff="$2"; shift ;;
  esac
  shift
done
if [ -n "$diff" ]; then
  echo "差分（偽）"
  exit "${FAKE_DIFF_RC:-0}"
fi
if [ -n "$dry" ] && [ -z "$out" ]; then
  echo "概算コスト \$0.0100"
  exit 0
fi
cat >"$out" <<JSON
{"target": "es", "manifest_sha256": "${FAKE_SHA:-aaa}", "measured_runs": ${FAKE_MEASURED:-4}, "runs_per_case": ${FAKE_RUNS:-2},
 "cases_detail": [{"case_id": "es-1"}], "observations": [{"case_id": "es-1", "error": "LLM の出力（基準に入れてはいけない）"}]}
JSON
echo "es / model=fake"
EOF
chmod +x "$WORK/fake-aibench"

# ci-run.sh を走らせる。$1 以降は env に渡す「名前=値」
run() {
  rm -rf "$WORK/out"
  : >"$WORK/summary"
  env PATH="$WORK/bin:$PATH" FAKE_AIBENCH="$WORK/fake-aibench" GITHUB_STEP_SUMMARY="$WORK/summary" \
    AIBENCH_TARGETS=es AIBENCH_RUNS=2 AIBENCH_BASE_REF= AIBENCH_OUT_DIR="$WORK/out" \
    "$@" bash "$TARGET" >"$WORK/stdout" 2>&1
}

# --- キー未設定 ---
run OPENAI_API_KEY= AIBENCH_REQUIRE_KEY=1
rc=$?
check "AIBENCH_REQUIRE_KEY=1 でキー未設定なら失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q '::error' "$WORK/stdout"
check "未計測をエラーの注釈で出す" $?

run OPENAI_API_KEY=
rc=$?
check "AIBENCH_REQUIRE_KEY が無ければ従来どおり成功で終わる" "$([ "$rc" = 0 ] && echo 0 || echo 1)"
grep -q '::warning title=AI Bench は未計測です' "$WORK/stdout"
check "従来どおり未計測の警告を出す" $?

# --- 基準との比較 ---
BASE="$WORK/baseline"
mkdir -p "$BASE"

run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE"
rc=$?
check "基準が無ければ測るだけで成功する" "$([ "$rc" = 0 ] && echo 0 || echo 1)"
grep -q "baseline-es.json" "$WORK/summary"
check "基準が無いときは候補のコミットを案内する" $?
check "基準の候補を出力する" "$(test -f "$WORK/out/baseline-es.json" && echo 0 || echo 1)"
test -f "$WORK/out/baseline-es.json" && ! grep -q "observations\|LLM の出力" "$WORK/out/baseline-es.json"
check "基準の候補に呼び出しごとの記録（LLM の出力）を含めない" $?
grep -q '"cases_detail"' "$WORK/out/baseline-es.json"
check "基準の候補に集計値は残す" $?

printf '{"target": "es", "manifest_sha256": "aaa", "runs_per_case": 2}\n' >"$BASE/es.json"
run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE" FAKE_DIFF_RC=0
rc=$?
check "基準と比べて劣化が無ければ成功する" "$([ "$rc" = 0 ] && echo 0 || echo 1)"
grep -q "基準との差分: 劣化なし" "$WORK/summary"
check "劣化なしをサマリーに出す" $?

run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE" FAKE_DIFF_RC=1
rc=$?
check "基準と比べて劣化したら失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q "劣化を検知しました" "$WORK/summary"
check "劣化をサマリーに出す" $?

run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE" FAKE_DIFF_RC=1 FAKE_SHA=bbb
rc=$?
check "固定セットが基準と違えば劣化の判定をしない（成功）" "$([ "$rc" = 0 ] && echo 0 || echo 1)"
grep -q "固定セットが基準を取ったときと違う" "$WORK/summary"
check "固定セットの違いをサマリーに出す" $?

# --- 定期実行（AIBENCH_REQUIRE_BASELINE=1）: 判定できないときは失敗にする ---
REQ=(OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE" AIBENCH_REQUIRE_BASELINE=1)

run "${REQ[@]}" FAKE_DIFF_RC=0
rc=$?
check "定期実行でも基準が使えて劣化が無ければ成功する" "$([ "$rc" = 0 ] && echo 0 || echo 1)"

run "${REQ[@]}" FAKE_DIFF_RC=1
rc=$?
check "定期実行で劣化したら失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"

run "${REQ[@]}" FAKE_DIFF_RC=0 FAKE_SHA=bbb
rc=$?
check "定期実行で固定セットが基準と違えば（差分が無くても）失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q '::error title=AI Bench: es は劣化の判定ができません' "$WORK/stdout"
check "固定セットの違いをエラーの注釈で出す" $?

mv "$BASE/es.json" "$BASE/es.json.bak"
run "${REQ[@]}"
rc=$?
check "定期実行で基準が無ければ失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
check "基準が無くても候補は出力する" "$(test -f "$WORK/out/baseline-es.json" && echo 0 || echo 1)"
mv "$BASE/es.json.bak" "$BASE/es.json"

printf 'not json\n' >"$BASE/es.json"
run "${REQ[@]}"
rc=$?
check "定期実行で基準が壊れていれば失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q "壊れているか manifest_sha256 が無い" "$WORK/summary"
check "壊れた基準は固定セットの違いと区別して案内する" $?
run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE"
rc=$?
check "手動実行では基準が壊れていても成功する（警告のみ）" "$([ "$rc" = 0 ] && echo 0 || echo 1)"

printf '{"target": "es"}\n' >"$BASE/es.json"
run "${REQ[@]}"
rc=$?
check "定期実行で基準に manifest_sha256 が無ければ失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
printf '{"target": "es", "manifest_sha256": "aaa", "runs_per_case": 2}\n' >"$BASE/es.json"

# 実行回数が基準と違うと、母数が変わるので比べられない
run "${REQ[@]}" FAKE_DIFF_RC=0 FAKE_RUNS=3
rc=$?
check "定期実行で実行回数が基準と違えば失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q "実行回数が基準と違う" "$WORK/summary"
check "実行回数の違いをサマリーに出す" $?
run OPENAI_API_KEY=dummy AIBENCH_BASELINE_DIR="$BASE" FAKE_DIFF_RC=0 FAKE_RUNS=3
rc=$?
check "手動実行では実行回数が違っても成功する（警告のみ）" "$([ "$rc" = 0 ] && echo 0 || echo 1)"

# 1件も測れなかった実行は失敗にし、その結果を基準の候補にしない
run "${REQ[@]}" FAKE_DIFF_RC=0 FAKE_MEASURED=0
rc=$?
check "1件も計測できなければ失敗する" "$([ "$rc" = 1 ] && echo 0 || echo 1)"
grep -q "1件も計測できませんでした" "$WORK/summary"
check "計測できなかった理由をサマリーに出す" $?
check "計測できなかった実行は基準の候補を出力しない" "$(test ! -f "$WORK/out/baseline-es.json" && echo 0 || echo 1)"

# base と比べる従来の経路では基準を使わない（AIBENCH_BASELINE_DIR が空なら比べない）
run OPENAI_API_KEY=dummy FAKE_DIFF_RC=1
rc=$?
check "基準の指定が無ければ比べずに成功する" "$([ "$rc" = 0 ] && echo 0 || echo 1)"
check "基準の指定が無ければ候補を出さない" "$(test ! -f "$WORK/out/baseline-es.json" && echo 0 || echo 1)"

echo ""
echo "pass=$pass fail=$fail"
[ "$fail" -eq 0 ]
