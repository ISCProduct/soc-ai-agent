#!/bin/bash
# rag-internal-curl.sh と、それを使う rag-smoke / dev-rag-up の分岐を検証する（SOCAIAGENT-770）。
#
# docker と、Chroma /health 向けの curl は偽物に差し替える。/vector/status 自体は
# ダミーの HTTP サーバーへ本物の curl で送り、ヘッダーが一致したときだけ 200 にする。
# トークン文字列が標準出力・標準エラー・コマンド引数に出ないことも見る。
#
# 使い方: ./automation/test/rag-internal-curl-test.sh

set -uo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SCRIPT="$ROOT/scripts/rag-internal-curl.sh"
TOKEN="tok770-sentinel-value"

WORK="$(mktemp -d)"
FAKEBIN="$WORK/bin"
mkdir -p "$FAKEBIN"

CURL_ARGS_LOG="$WORK/curl-args"
DOCKER_ARGS_LOG="$WORK/docker-args"
ACCESS_LOG="$WORK/access"
MODE_FILE="$WORK/mode"
TOKEN_FILE="$WORK/expected-token"
: >"$CURL_ARGS_LOG"
: >"$DOCKER_ARGS_LOG"
: >"$ACCESS_LOG"
printf '%s' auth >"$MODE_FILE"
printf '%s' "$TOKEN" >"$TOKEN_FILE"

REAL_CURL="$(command -v curl)"
SERVER_PID=""
failures=0

cleanup() {
  if [[ -n "$SERVER_PID" ]]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

fail() {
  echo "NG: $1"
  failures=$((failures + 1))
}

ok() {
  echo "ok: $1"
}

# 引数ログとアクセスログを空に戻す。トークン値そのものは残さない。
reset_logs() {
  : >"$CURL_ARGS_LOG"
  : >"$DOCKER_ARGS_LOG"
  : >"$ACCESS_LOG"
}

cat >"$FAKEBIN/docker" <<'EOF'
#!/bin/bash
# compose exec の printenv だけトークンを返し、起動系は成功扱いにする。
set -u
printf '%s\n' "$@" >>"$DOCKER_ARGS_LOG"
if [[ "${1:-}" == "compose" && "${2:-}" == "exec" ]]; then
  case "${FAKE_DOCKER_MODE:-token}" in
    token) printf '%s\n' "${FAKE_RAG_TOKEN-}" ;;
    crlf) printf '%s\r\n' "${FAKE_RAG_TOKEN-}" ;;
    empty) printf '\n' ;;
    fail|psfail) exit 1 ;;
    *) echo "unknown FAKE_DOCKER_MODE" >&2; exit 1 ;;
  esac
  exit 0
fi
# 起動中かつトークン空（empty）のときだけコンテナ ID を返す。
# 止まっている（fail）は空で成功。ps 自体の失敗（psfail）は終了コード 1。
if [[ "${1:-}" == "compose" && "${2:-}" == "ps" ]]; then
  if [[ "${FAKE_DOCKER_MODE:-}" == "empty" ]]; then
    printf '%s\n' "container-up"
  elif [[ "${FAKE_DOCKER_MODE:-}" == "psfail" ]]; then
    echo "docker daemon error" >&2
    exit 1
  fi
fi
exit 0
EOF

cat >"$FAKEBIN/curl" <<EOF
#!/bin/bash
# Chroma と /health だけ偽物が答え、それ以外は本物の curl に渡す。
set -u
printf '%s\\n' "\$@" >>"\$CURL_ARGS_LOG"
for arg in "\$@"; do
  case "\$arg" in
    http://127.0.0.1:8000/api/v2/heartbeat)
      printf '%s' "\$CHROMA_BODY"
      exit 0
      ;;
    http://127.0.0.1:9000/health)
      printf '%s' "\$HEALTH_BODY"
      exit 0
      ;;
  esac
done
exec ${REAL_CURL} "\$@"
EOF
chmod +x "$FAKEBIN/docker" "$FAKEBIN/curl"

cat >"$WORK/server.py" <<'PY'
#!/usr/bin/env python3
"""X-Internal-Token の一致で 200 / 401 を返すダミー。モードファイルで 503 / 500 も返す。"""
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Handler(BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        with open(os.environ["ACCESS_LOG"], "a", encoding="utf-8") as log:
            log.write(self.path + "\n")
        mode = open(os.environ["MODE_FILE"], encoding="utf-8").read().strip()
        expected = open(os.environ["TOKEN_FILE"], encoding="utf-8").read()
        provided = self.headers.get("X-Internal-Token", "")
        if mode == "503":
            code, body = 503, b'{"detail":"unavailable"}'
        elif mode == "500":
            code, body = 500, b'{"detail":"boom"}'
        elif expected != "" and provided == expected:
            code, body = 200, b'{"ok":true}'
        else:
            code, body = 401, b'{"detail":"Unauthorized"}'
        self.send_response(code)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt: str, *args: object) -> None:
        return


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    print(f"READY {server.server_address[1]}", flush=True)
    server.serve_forever()
PY

ACCESS_LOG="$ACCESS_LOG" MODE_FILE="$MODE_FILE" TOKEN_FILE="$TOKEN_FILE" \
  python3 "$WORK/server.py" >"$WORK/ready" 2>"$WORK/server.err" &
SERVER_PID=$!
PORT=""
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  if [[ -s "$WORK/ready" ]]; then
    PORT="$(awk '{print $2}' "$WORK/ready")"
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    break
  fi
  sleep 0.05
done
if [[ -z "$PORT" ]]; then
  echo "NG: ダミーサーバーが起動しない"
  cat "$WORK/server.err" >&2
  exit 1
fi

export PATH="$FAKEBIN:$PATH"
export CURL_ARGS_LOG DOCKER_ARGS_LOG ACCESS_LOG MODE_FILE TOKEN_FILE
export CHROMA_BODY='{"chroma":true}'
export HEALTH_BODY='{"status":"ok","vector_store":{"ok":true}}'
export FAKE_DOCKER_MODE="token"
export FAKE_RAG_TOKEN="$TOKEN"
export REAL_CURL

# 出力と引数にトークン値が含まれていれば失敗にする。
assert_token_hidden() {
  local name="$1"
  shift
  local leaked=0
  local f
  for f in "$@"; do
    if [[ -f "$f" ]] && grep -F -q "$TOKEN" "$f"; then
      leaked=1
    fi
  done
  if [[ "$leaked" -ne 0 ]]; then
    fail "$name: トークンが出力または引数に出ている"
    return 1
  fi
  return 0
}

run_script() {
  local out="$1" err="$2"
  shift 2
  env "$@" "$SCRIPT" /vector/status >"$out" 2>"$err"
}

if [[ ! -x "$SCRIPT" ]]; then
  fail "scripts/rag-internal-curl.sh が無い、または実行できない"
else
  if ! bash -n "$SCRIPT"; then
    fail "rag-internal-curl.sh の構文"
  else
    ok "rag-internal-curl.sh の構文"
  fi
  if ! grep -q -- '-H @-' "$SCRIPT"; then
    fail "curl が -H @- でヘッダーを読んでいない"
  else
    ok "ヘッダーは -H @- で渡す"
  fi

  # 成功: ヘッダーが一致したときだけ本文を返す。
  reset_logs
  printf '%s' auth >"$MODE_FILE"
  out="$WORK/out"
  err="$WORK/err"
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 0 ]] && grep -q '{"ok":true}' "$out"; then
    ok "一致したトークンで 200"
  else
    fail "一致したトークンで 200 (exit=$rc)"
    sed 's/^/    /' "$out" "$err"
  fi
  assert_token_hidden "成功時" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"
  if ! grep -q '/vector/status' "$ACCESS_LOG"; then
    fail "成功時に /vector/status が呼ばれていない"
  fi

  # 改行付きで読んでも照合できる（docker compose exec の出力）。
  reset_logs
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=crlf FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 0 ]] && grep -q '{"ok":true}' "$out"; then
    ok "末尾の改行を除いて照合する"
  else
    fail "末尾の改行を除いて照合する (exit=$rc)"
  fi
  assert_token_hidden "改行付きトークン" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  # コンテナは起動しているがトークンが空: 失敗（終了コード 1）。HTTP は呼ばない。
  reset_logs
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=empty
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q 'RAG_INTERNAL_TOKEN が空です' "$err"; then
    ok "起動中でトークンが空なら失敗する"
  else
    fail "起動中でトークンが空なら失敗する (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  if [[ -s "$ACCESS_LOG" ]]; then
    fail "トークンが空なのに /vector/status を呼んだ"
  fi
  assert_token_hidden "空トークン" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  # コンテナが止まっていて読めない: 終了コード 3。HTTP は呼ばない。
  reset_logs
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=fail
  rc=$?
  if [[ "$rc" -eq 3 ]] && grep -q 'RAG_INTERNAL_TOKEN を読めませんでした' "$err"; then
    ok "コンテナ未起動でトークンを読めないときは終了コード 3"
  else
    fail "コンテナ未起動でトークンを読めないときは終了コード 3 (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  if [[ -s "$ACCESS_LOG" ]]; then
    fail "トークンを読めないのに /vector/status を呼んだ"
  fi
  assert_token_hidden "読めない (fail)" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  # docker compose ps 自体が失敗したときは、未起動とみなしてスキップしない。
  reset_logs
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=psfail
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q 'docker compose ps' "$err" && ! grep -q '読めませんでした' "$err"; then
    ok "起動確認が失敗したらスキップせず失敗する"
  else
    fail "起動確認が失敗したらスキップせず失敗する (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  if [[ -s "$ACCESS_LOG" ]]; then
    fail "起動確認の失敗なのに /vector/status を呼んだ"
  fi

  # 不一致は 401。本文は出さない。
  reset_logs
  printf '%s' other-token >"$TOKEN_FILE"
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '401' "$err" && grep -q '別の compose' "$err" && ! grep -q 'Unauthorized' "$out"; then
    ok "不一致は 401 で失敗する"
  else
    fail "不一致は 401 で失敗する (exit=$rc)"
    sed 's/^/    /' "$out" "$err"
  fi
  assert_token_hidden "401" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"
  printf '%s' "$TOKEN" >"$TOKEN_FILE"

  # RAG 側が 503。
  reset_logs
  printf '%s' 503 >"$MODE_FILE"
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '503' "$err"; then
    ok "503 で失敗する"
  else
    fail "503 で失敗する (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  assert_token_hidden "503" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"
  printf '%s' auth >"$MODE_FILE"

  # 想定外の HTTP ステータス。
  reset_logs
  printf '%s' 500 >"$MODE_FILE"
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$PORT" FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q 'HTTP 500' "$err"; then
    ok "想定外の HTTP ステータスで失敗する"
  else
    fail "想定外の HTTP ステータスで失敗する (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  printf '%s' auth >"$MODE_FILE"

  # 接続できない。
  reset_logs
  closed="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
  run_script "$out" "$err" PATH="$PATH" RAG_REVIEW_PORT="$closed" FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '接続できません' "$err"; then
    ok "接続できないとき失敗する"
  else
    fail "接続できないとき失敗する (exit=$rc)"
    sed 's/^/    /' "$err"
  fi
  assert_token_hidden "接続失敗" "$out" "$err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  # パス無しは失敗する。
  if "$SCRIPT" >/dev/null 2>"$err"; then
    fail "パス無しなのに成功した"
  elif grep -q 'path' "$err"; then
    ok "パス無しは失敗する"
  else
    fail "パス無しのメッセージが無い"
  fi
fi

# Makefile の rag-smoke は、make が展開するレシピそのものを実行して確かめる。
dry="$(make -C "$ROOT" --no-print-directory -n rag-smoke 2>"$WORK/make-n.err")" || {
  fail "make -n rag-smoke が失敗した"
  dry=""
}
if [[ -z "$dry" ]] || ! grep -q 'scripts/rag-internal-curl.sh' <<<"$dry"; then
  fail "make rag-smoke が scripts/rag-internal-curl.sh を呼んでいない"
elif grep -q 'curl .*9000/vector/status' <<<"$dry"; then
  fail "make rag-smoke がトークン無しの curl で /vector/status を呼んでいる"
else
  ok "make rag-smoke は内部認証つきスクリプトを使う"
  if grep -F -q "$TOKEN" <<<"$dry"; then
    fail "make -n rag-smoke にトークンが出た"
  fi

  # make はバックスラッシュ継続を1つのシェルに渡す。make -n は行を分けて出すので、同じように結合する。
  run_recipe() {
    local out="$1" err="$2"
    (
      cd "$ROOT" || exit 99
      rc=0
      logical=""
      while IFS= read -r line || [[ -n "$line" ]]; do
        if [[ "$line" == *\\ ]]; then
          logical="${logical}${line%\\}"
          continue
        fi
        logical="${logical}${line}"
        if [[ -z "${logical//[[:space:]]/}" ]]; then
          logical=""
          continue
        fi
        bash -c "$logical"
        rc=$?
        logical=""
        if [[ "$rc" -ne 0 ]]; then
          exit "$rc"
        fi
      done <<<"$dry"
    ) >"$out" 2>"$err"
  }

  reset_logs
  printf '%s' auth >"$MODE_FILE"
  export FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN" RAG_REVIEW_PORT="$PORT"
  export HEALTH_BODY='{"status":"ok","vector_store":{"ok":true}}'
  run_recipe "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 0 ]] && grep -q '{"ok":true}' "$WORK/out" && grep -q 'Chroma:' "$WORK/out"; then
    ok "rag-smoke は認証つきで最後まで通る"
  else
    fail "rag-smoke は認証つきで最後まで通る (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  assert_token_hidden "rag-smoke 成功" "$WORK/out" "$WORK/err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  reset_logs
  export FAKE_DOCKER_MODE=fail
  unset FAKE_RAG_TOKEN
  run_recipe "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 0 ]] && grep -q 'RAG_INTERNAL_TOKEN を読めませんでした' "$WORK/err" && ! grep -q '旧イメージの可能性' "$WORK/out"; then
    ok "rag-smoke はトークンを読めないときスキップして続ける"
  else
    fail "rag-smoke はトークンを読めないときスキップして続ける (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  if [[ -s "$ACCESS_LOG" ]]; then
    fail "rag-smoke のスキップなのに /vector/status を呼んだ"
  fi

  reset_logs
  printf '%s' other-token >"$TOKEN_FILE"
  export FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  run_recipe "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '401' "$WORK/err" && grep -q '別の compose' "$WORK/err"; then
    ok "rag-smoke は 401 で止まる"
  else
    fail "rag-smoke は 401 で止まる (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  assert_token_hidden "rag-smoke 401" "$WORK/out" "$WORK/err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"
  printf '%s' "$TOKEN" >"$TOKEN_FILE"

  # 旧イメージ判定は、/vector/status をスキップしても残る。
  reset_logs
  export FAKE_DOCKER_MODE=fail
  unset FAKE_RAG_TOKEN
  export HEALTH_BODY='{"status":"ok"}'
  run_recipe "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '旧イメージの可能性' "$WORK/out"; then
    ok "rag-smoke は旧イメージのとき従来どおり失敗する"
  else
    fail "rag-smoke は旧イメージのとき従来どおり失敗する (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  export HEALTH_BODY='{"status":"ok","vector_store":{"ok":true}}'
fi

if ! bash -n "$ROOT/scripts/dev-rag-up.sh"; then
  fail "dev-rag-up.sh の構文"
else
  ok "dev-rag-up.sh の構文"
fi

if ! grep -q 'rag-internal-curl.sh' "$ROOT/scripts/dev-rag-up.sh"; then
  fail "dev-rag-up.sh が rag-internal-curl.sh を呼んでいない"
elif grep -q 'curl -sf "http://127.0.0.1:9000/vector/status"' "$ROOT/scripts/dev-rag-up.sh"; then
  fail "dev-rag-up.sh がトークン無しの curl で /vector/status を呼んでいる"
else
  ok "dev-rag-up.sh は内部認証つきスクリプトを使う"

  run_up() {
    local out="$1" err="$2"
    "$ROOT/scripts/dev-rag-up.sh" >"$out" 2>"$err"
  }

  reset_logs
  printf '%s' auth >"$MODE_FILE"
  export FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN" RAG_REVIEW_PORT="$PORT"
  export HEALTH_BODY='{"status":"ok","vector_store":{"ok":true}}'
  run_up "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 0 ]] \
    && grep -q 'OK: chroma (:8000) + rag-review (:9000) are ready.' "$WORK/out" \
    && grep -q '{"ok":true}' "$WORK/out"; then
    ok "rag-up は認証つきで完了する"
  else
    fail "rag-up は認証つきで完了する (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  assert_token_hidden "rag-up 成功" "$WORK/out" "$WORK/err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"

  reset_logs
  export FAKE_DOCKER_MODE=fail
  unset FAKE_RAG_TOKEN
  run_up "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 0 ]] \
    && grep -q 'SKIPPED（RAG_INTERNAL_TOKEN を読めませんでした）' "$WORK/out" \
    && grep -q 'RAG_INTERNAL_TOKEN を読めませんでした' "$WORK/err" \
    && grep -q 'are ready.' "$WORK/out"; then
    ok "rag-up はトークンを読めないときスキップして完了する"
  else
    fail "rag-up はトークンを読めないときスキップして完了する (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  if [[ -s "$ACCESS_LOG" ]]; then
    fail "rag-up のスキップなのに /vector/status を呼んだ"
  fi

  reset_logs
  printf '%s' other-token >"$TOKEN_FILE"
  export FAKE_DOCKER_MODE=token FAKE_RAG_TOKEN="$TOKEN"
  run_up "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 1 ]] \
    && grep -q 'FAILED' "$WORK/out" \
    && grep -q '確認に失敗しました' "$WORK/out" \
    && grep -q '401' "$WORK/err" \
    && grep -q '別の compose' "$WORK/err" \
    && ! grep -q 'are ready.' "$WORK/out"; then
    ok "rag-up は 401 で失敗する"
  else
    fail "rag-up は 401 で失敗する (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  assert_token_hidden "rag-up 401" "$WORK/out" "$WORK/err" "$CURL_ARGS_LOG" "$DOCKER_ARGS_LOG"
  printf '%s' "$TOKEN" >"$TOKEN_FILE"

  # トークンが読めなくても、/health の旧イメージ判定は続ける。
  reset_logs
  export FAKE_DOCKER_MODE=fail
  unset FAKE_RAG_TOKEN
  export HEALTH_BODY='{"status":"ok"}'
  run_up "$WORK/out" "$WORK/err"
  rc=$?
  if [[ "$rc" -eq 1 ]] && grep -q '旧 RAG イメージ' "$WORK/out"; then
    ok "rag-up はトークンを読めなくても旧イメージを検出する"
  else
    fail "rag-up はトークンを読めなくても旧イメージを検出する (exit=$rc)"
    sed 's/^/    /' "$WORK/out" "$WORK/err"
  fi
  export HEALTH_BODY='{"status":"ok","vector_store":{"ok":true}}'
fi

readme="$ROOT/README.md"
if ! grep -q 'scripts/rag-internal-curl.sh /vector/status' "$readme"; then
  fail "README が内部認証つきの呼び方を書いていない"
else
  ok "README は内部認証つきの呼び方を書いている"
fi
if grep -q 'curl -s http://localhost:9000/vector/status' "$readme"; then
  fail "README にトークン無しの /vector/status が残っている"
fi
if ! grep -q '401' "$readme" || ! grep -q 'RAG_INTERNAL_TOKEN' "$readme"; then
  fail "README が 401 と RAG_INTERNAL_TOKEN の関係を書いていない"
else
  ok "README は 401 の確認を書いている"
fi

if [[ "$failures" -gt 0 ]]; then
  echo "FAILED ($failures)"
  exit 1
fi
echo "PASSED"
