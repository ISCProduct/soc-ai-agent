#!/bin/bash
# company-graph を staging 用の定義と infra に置かない（SOCAIAGENT-570）。
#
# staging 用の docker-compose.yml は EC2 へ配られない。ここにサービスが残っていると
# 載せ忘れに見える。staging / 本番のクロールは COMPANY_GRAPH_URL が空のとき
# Backend の中で動く。infra にサービスや URL を足すと、その前提が崩れる。
#
# compose.yml にサービスがあっても、この検査は成功を必須にしない。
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

if [ ! -f docker-compose.yml ]; then
  echo "FAIL docker-compose.yml がありません"
  fail=$((fail + 1))
else
  # 説明コメントは残してよい。設定行だけを見る。
  # サービス名のキーだけでなく、別名サービスへの image / build と引用符付きの名前も見る。
  if grep -vE '^[[:space:]]*#' docker-compose.yml | grep -q 'company-graph'; then
    echo "FAIL docker-compose.yml に company-graph があります（ローカルの compose.yml だけにしてください）"
    fail=$((fail + 1))
  else
    echo "ok   docker-compose.yml に company-graph はない"
  fi

  if grep -vE '^[[:space:]]*#' docker-compose.yml | grep -q 'COMPANY_GRAPH_URL'; then
    echo "FAIL docker-compose.yml が COMPANY_GRAPH_URL を設定しています"
    fail=$((fail + 1))
  else
    echo "ok   docker-compose.yml は COMPANY_GRAPH_URL を設定していない"
  fi
fi

if [ ! -d infra ]; then
  echo "FAIL infra がありません"
  fail=$((fail + 1))
else
  hits=$(grep -R -n -E 'company-graph|COMPANY_GRAPH_URL' infra \
    --include='*.tf' --include='*.tftpl' --include='*.tfvars' \
    --include='*.json' --include='*.yml' --include='*.yaml' \
    --include='*.sh' --include='*.example')
  rc=$?
  if [ "$rc" -eq 0 ]; then
    echo "FAIL infra に company-graph または COMPANY_GRAPH_URL があります"
    printf '%s\n' "$hits" | sed 's/^/    /'
    fail=$((fail + 1))
  elif [ "$rc" -eq 1 ]; then
    echo "ok   infra に company-graph も COMPANY_GRAPH_URL もない"
  else
    echo "FAIL infra の検索に失敗しました (exit ${rc})"
    fail=$((fail + 1))
  fi
fi

if [ "$fail" -gt 0 ]; then
  echo "FAILED ($fail)"
  exit 1
fi
echo "PASSED"
