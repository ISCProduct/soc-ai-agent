#!/usr/bin/env bash
# マージキューの前提を検査する（SOCAIAGENT-1103）。
#   1. 必須チェックを出すワークフローに merge_group があること（無いとキューが時間切れまで止まる）
#   2. 全ブランチの push で動くワークフローが、キューの一時ブランチを除くこと（通知や検査が二重に走る）
# 必須チェックを足したら REQUIRED にワークフローを足す（正本は GitHub の ruleset）。
set -euo pipefail
WF="$(cd "$(dirname "$0")/../.." && pwd)/.github/workflows"
REQUIRED="test.yml rag-lint.yml rag-tests.yml"
NO_QUEUE_PUSH="rag-lint.yml rag-tests.yml backlog-notify.yml pr-to-backlog.yml"
fail=0

for f in $REQUIRED; do
  grep -qE '^  merge_group:' "$WF/$f" || { echo "::error::$f に merge_group がありません"; fail=1; }
done
for f in $NO_QUEUE_PUSH; do
  grep -qE '^[^#]*gh-readonly-queue/\*\*' "$WF/$f" \
    || { echo "::error::$f の push が gh-readonly-queue/** を除いていません"; fail=1; }
done

[ "$fail" = 0 ] && echo "✓ マージキュー対応: OK"
exit "$fail"
