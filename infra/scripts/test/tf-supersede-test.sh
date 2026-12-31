#!/usr/bin/env bash
# tf-supersede.sh の自己チェック。gh を PATH 先頭のフェイクに差し替える。
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$HERE/../tf-supersede.sh"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin"

# 1=承認待ち 2=apply 実行中 3=完了 4=承認待ちに見えたが直前に承認された 5=PR の承認待ち 6=自分 7=新しい run
cat > "$T/bin/gh" <<'FAKE'
#!/usr/bin/env bash
case "$2" in
  list) cat "$FAKE_RUNS" ;;
  view) [ "$3" = 4 ] && echo in_progress || echo waiting ;;
  cancel) [ -z "${FAKE_CANCEL_FAIL:-}" ] || exit 1; echo "$3" >> "$FAKE_CANCELLED" ;;
esac
FAKE
chmod +x "$T/bin/gh"

r() { echo "{\"databaseId\":$1,\"number\":$1,\"event\":\"$2\",\"status\":\"$3\"}"; }
OLD="$(r 1 push waiting),$(r 2 push in_progress),$(r 3 push completed),$(r 4 push waiting),$(r 5 pull_request waiting),$(r 6 push in_progress)"

FAILED=0
run() { # 名前 runs 期待stale 期待する取り消し
  : > "$T/out"; : > "$T/cancelled"; echo "$2" > "$T/runs"
  env PATH="$T/bin:$PATH" FAKE_RUNS="$T/runs" FAKE_CANCELLED="$T/cancelled" \
    GITHUB_REPOSITORY=o/r GITHUB_OUTPUT="$T/out" RUN_NUMBER=6 "$SCRIPT" >/dev/null || { echo "FAIL: $1 (異常終了)"; FAILED=1; return; }
  got="$(cat "$T/out")/$(tr '\n' ' ' < "$T/cancelled")"
  if [ "$got" = "stale=$3/$4" ]; then echo "PASS: $1"; else echo "FAIL: $1 ($got)"; FAILED=1; fi
}

run "古い承認待ちだけ取り消す" "[$OLD]" false "1 "
run "新しい run があれば stale" "[$OLD,$(r 7 push waiting)]" true "1 "
run "PR の run は新しくても stale にしない" "[$(r 7 pull_request waiting)]" false ""

expect() { # 名前 期待終了コード runs 追加の env / 引数
  local name="$1" want="$2"; echo "$3" > "$T/runs"; shift 3
  env PATH="$T/bin:$PATH" FAKE_RUNS="$T/runs" FAKE_CANCELLED="$T/cancelled" \
    GITHUB_REPOSITORY=o/r GITHUB_OUTPUT="$T/out" RUN_NUMBER=6 "$@" >/dev/null 2>&1; local rc=$?
  if [ "$rc" = "$want" ]; then echo "PASS: $name"; else echo "FAIL: $name (exit=$rc)"; FAILED=1; fi
}
expect "check-only: 最新なら成功" 0 "[$OLD]" "$SCRIPT" --check-only
expect "check-only: 新しい run があれば失敗" 1 "[$(r 7 push completed)]" "$SCRIPT" --check-only
expect "取り消せず承認待ちが残れば失敗" 1 "[$(r 1 push waiting)]" FAKE_CANCEL_FAIL=1 "$SCRIPT"

[ "$FAILED" = 0 ] && echo "all passed"
exit $FAILED
