#!/usr/bin/env bash
# rag-review（RAG）の内部認証つきエンドポイントを GET する（SOCAIAGENT-770）。
#   使い方: scripts/rag-internal-curl.sh /vector/status
# トークンは rag-review コンテナの RAG_INTERNAL_TOKEN を読む。RAG が実際に照合する値と
# 必ず一致する（ホストの .env は compose.yml と docker-compose.yml で出どころが違う）。
# トークンは出力・引数に出さない（curl には -H @- で標準入力から渡す）。
#   終了コード: 0=成功 / 3=コンテナが止まっていてトークンを読めない（呼び出し側はスキップしてよい）
#              1=失敗（起動中なのにトークンが空、起動確認の失敗、401、タイムアウトなど）
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

path="${1:?path を渡してください（例: /vector/status）}"
url="http://127.0.0.1:${RAG_REVIEW_PORT:-9000}${path}"

token="$(docker compose exec -T rag-review printenv RAG_INTERNAL_TOKEN 2>/dev/null | tr -d '\r\n')"
if [[ -z "${token}" ]]; then
  # ps の失敗（daemon 障害など）は出力が空になる。未起動と区別し、スキップにしない。
  ps_out="$(docker compose ps --status running -q rag-review 2>/dev/null)"
  ps_rc=$?
  if [[ "${ps_rc}" -ne 0 ]]; then
    echo "ERROR: rag-review の起動確認（docker compose ps）に失敗しました。${path} は確認できません。" >&2
    exit 1
  fi
  if [[ -n "${ps_out}" ]]; then
    echo "ERROR: rag-review は起動していますが RAG_INTERNAL_TOKEN が空です。${path} は確認できません。" >&2
    echo "      RAG は未設定だと /health 以外すべて 503 になります。Backend/.env に RAG_INTERNAL_TOKEN を設定し、make rag-rebuild してください。" >&2
    exit 1
  fi
  echo "WARN: rag-review の RAG_INTERNAL_TOKEN を読めませんでした（コンテナ未起動）。${path} は確認しません。" >&2
  echo "      RAG は未設定だと /health 以外すべて 503 になります。Backend/.env に RAG_INTERNAL_TOKEN を設定してください。" >&2
  exit 3
fi

body="$(mktemp)"
trap 'rm -f "${body}"' EXIT
code="$(curl -s -m 10 -o "${body}" -w '%{http_code}' -H @- "${url}" <<<"X-Internal-Token: ${token}")"
curl_rc=$?
if [[ "${curl_rc}" -eq 28 ]]; then
  echo "ERROR: ${path} が時間内に応答しませんでした（${url}）。" >&2
  exit 1
fi

case "${code}" in
  200) cat "${body}" ;;
  401) echo "ERROR: ${path} が 401 を返しました。9000番で応答しているのが、トークンを読んだ rag-review ではありません（別の compose プロジェクトや、コンテナを使わない直接起動）。RAG_INTERNAL_TOKEN はコンテナの環境変数から読むので、Backend/.env との不一致ではこの 401 にはなりません。" >&2; exit 1 ;;
  503) echo "ERROR: ${path} が 503 を返しました。RAG 側で RAG_INTERNAL_TOKEN が未設定か、${path} の処理に失敗しています（docker compose logs --tail 50 rag-review）。" >&2; exit 1 ;;
  000) echo "ERROR: ${path} に接続できません（${url}）。" >&2; exit 1 ;;
  *)   echo "ERROR: ${path} が HTTP ${code} を返しました。" >&2; exit 1 ;;
esac
