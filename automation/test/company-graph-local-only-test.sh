#!/bin/bash
# company-graph はローカルの compose.yml だけに置く（SOCAIAGENT-570）。
#
# staging 用の docker-compose.yml は EC2 へ配られない。ここにサービスが残っていると
# 載せ忘れに見える。staging / 本番のクロールは COMPANY_GRAPH_URL が空のとき
# Backend の中で動く。infra にサービスや URL を足すと、その前提が崩れる。
#
# 使い方: ./automation/test/company-graph-local-only-test.sh

set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT" || exit 1

fail=0

if grep -qE '^  company-graph:' compose.yml; then
  echo "ok   compose.yml に company-graph がある"
else
  echo "FAIL compose.yml に company-graph がありません（ローカル専用の定義が消えています）"
  fail=$((fail + 1))
fi

if grep -qE '^  company-graph:' docker-compose.yml; then
  echo "FAIL docker-compose.yml に company-graph があります（ローカルの compose.yml だけにしてください）"
  fail=$((fail + 1))
else
  echo "ok   docker-compose.yml に company-graph はない"
fi

# 説明コメントは残してよい。設定行だけを見る。
if grep -vE '^[[:space:]]*#' docker-compose.yml | grep -q 'COMPANY_GRAPH_URL'; then
  echo "FAIL docker-compose.yml が COMPANY_GRAPH_URL を設定しています"
  fail=$((fail + 1))
else
  echo "ok   docker-compose.yml は COMPANY_GRAPH_URL を設定していない"
fi

if grep -R -n -E 'company-graph|COMPANY_GRAPH_URL' infra --include='*.tf' --include='*.tftpl' --include='*.json' --include='*.yml' --include='*.yaml' --include='*.sh' >/tmp/company-graph-infra-hits.txt; then
  echo "FAIL infra に company-graph または COMPANY_GRAPH_URL があります"
  sed 's/^/    /' /tmp/company-graph-infra-hits.txt
  fail=$((fail + 1))
else
  echo "ok   infra に company-graph も COMPANY_GRAPH_URL もない"
fi
rm -f /tmp/company-graph-infra-hits.txt

if [ "$fail" -gt 0 ]; then
  echo "FAILED ($fail)"
  exit 1
fi
echo "PASSED"
