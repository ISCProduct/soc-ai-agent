#!/bin/bash
# company-graph を staging 用の定義と infra に置かない（SOCAIAGENT-570）。
#
# staging 用の docker-compose.yml は EC2 へ配られない。ここにサービスが残っていると
# 載せ忘れに見える。staging / 本番のクロールは COMPANY_GRAPH_URL が空のとき
# Backend の中で動く。infra にサービスや URL を足すと、その前提が崩れる。
#
# 守れるのはリポジトリの中の定義だけ。稼働中の staging の .env、
# Secrets Manager の app-env（ignore_changes）、本番で動いているタスク定義は見えない。
# リポジトリ側で .env とタスク定義を書き換える workflow は走査する。
#
# compose.yml に company-graph があることは検査しない（存在を必須にしない）。
# COMPANY_GRAPH_URL を読むのは Backend だが、compose.yml が渡しているのは
# frontend で、フロントのコードは参照していない。存在必須にすると
# 使われていないコンテナを固定することになる。URL を app に移すと、
# コンテナ停止時にクロールが 502 になり内蔵の処理へ戻らない。
#
# 使い方: ./automation/test/company-graph-local-only-test.sh

set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT" || exit 1

fail=0

# 0: 禁止語なし。1: 禁止語がある、または読めない。
# grep -q をパイプの後段に置くと、先に終了したとき前段が SIGPIPE になり
# 「一致なし」と誤判定する。一度読んでから変数を調べる。
check_text_file() {
  local file="$1"
  local label="$2"
  local cfg rc
  cfg=$(grep -vE '^[[:space:]]*#' "$file")
  rc=$?
  if [ "$rc" -ge 2 ]; then
    echo "FAIL ${label} を読めません (exit ${rc})"
    return 1
  fi
  if grep -qiE 'company[-_]graph' <<<"$cfg"; then
    echo "FAIL ${label} に company-graph があります（ローカルの compose.yml だけにしてください）"
    return 1
  fi
  echo "ok   ${label} に company-graph はない"
  return 0
}

check_text_file docker-compose.yml "docker-compose.yml" || fail=$((fail + 1))

if [ ! -d infra ]; then
  echo "FAIL infra がありません"
  fail=$((fail + 1))
else
  hits=$(grep -RIn -i -E 'company[-_]graph' infra --exclude-dir=.terraform)
  rc=$?
  if [ "$rc" -eq 0 ]; then
    echo "FAIL infra に company-graph があります"
    printf '%s\n' "$hits" | sed 's/^/    /'
    fail=$((fail + 1))
  elif [ "$rc" -eq 1 ]; then
    echo "ok   infra に company-graph はない"
  else
    echo "FAIL infra の検索に失敗しました (exit ${rc})"
    fail=$((fail + 1))
  fi
fi

for workflow in .github/workflows/deploy-staging-job.yml .github/workflows/deploy-production-job.yml; do
  check_text_file "$workflow" "$workflow" || fail=$((fail + 1))
done

echo
echo "--- 判定ロジックの自己検査 ---"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

selfcheck() {
  local name="$1" expected="$2" file="$3"
  check_text_file "$file" "fixture" >/dev/null 2>&1
  local actual=$?
  if [ "$actual" -ne "$expected" ]; then
    echo "FAIL 自己検査: ${name}（期待 exit=${expected}, 実際 exit=${actual}）"
    fail=$((fail + 1))
  else
    echo "ok   自己検査: ${name}"
  fi
}

printf '%s\n' '# company-graph はローカルだけ' '# COMPANY_GRAPH_URL は空' > "$WORK/comments.yml"
selfcheck "コメントだけは通す" 0 "$WORK/comments.yml"

printf '%s\n' '  other:' '    image: soc-company-graph:latest' > "$WORK/alias.yml"
selfcheck "別名サービスのイメージは落とす" 1 "$WORK/alias.yml"

printf '%s\n' '  "company-graph":' '    image: busybox' > "$WORK/quoted.yml"
selfcheck "引用符付きの名前は落とす" 1 "$WORK/quoted.yml"

printf '%s\n' 'company_graph_url = "http://example"' > "$WORK/lower.yml"
selfcheck "小文字のキーは落とす" 1 "$WORK/lower.yml"

{
  printf '%s\n' 'image: soc-company-graph:latest'
  # 一致が先頭にある大きいファイル。パイプの後段が先に終わると取りこぼす。
  yes 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx' | head -n 2000
} > "$WORK/large-hit.yml"
selfcheck "大きいファイルの先頭にある一致は落とす" 1 "$WORK/large-hit.yml"

{
  printf '%s\n' 'services:'
  yes 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx' | head -n 2000
} > "$WORK/large-clean.yml"
selfcheck "大きいファイルでも一致が無ければ通す" 0 "$WORK/large-clean.yml"

if [ "$(id -u)" -eq 0 ]; then
  echo "ok   自己検査: root では読めないファイルを再現できないので飛ばす"
else
  printf '%s\n' 'image: soc-company-graph:latest' > "$WORK/unreadable.yml"
  chmod 000 "$WORK/unreadable.yml"
  selfcheck "読めないファイルは落とす" 1 "$WORK/unreadable.yml"
  chmod 644 "$WORK/unreadable.yml"
fi

echo
if [ "$fail" -gt 0 ]; then
  echo "FAILED ($fail)"
  exit 1
fi
echo "PASSED"
