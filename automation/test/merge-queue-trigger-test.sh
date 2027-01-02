#!/usr/bin/env bash
# マージキューの前提を検査する（SOCAIAGENT-1103）。
#   1. 必須チェックを出すワークフローに merge_group があること（無いとキューが時間切れまで止まる）
#   2. 他のジョブの起動を決める changes と、Workflow Scripts が merge_group で飛ばされないこと
#   3. 全ブランチの push で動くワークフローが、キューの一時ブランチを除くこと（通知や検査が二重に走る）
# 必須チェックを足したら REQUIRED にワークフローを足す（正本は GitHub の ruleset）。
set -euo pipefail
WF="$(cd "$(dirname "$0")/../.." && pwd)/.github/workflows"
REQUIRED="test.yml"
NO_QUEUE_PUSH="pr-to-backlog.yml"
fail=0

for f in $REQUIRED; do
  grep -qE '^  merge_group:' "$WF/$f" || { echo "::error::$f に merge_group がありません"; fail=1; }
done
# トリガーがあってもジョブの if で飛ぶと、検査せずに必須チェックが通る（skipped は成功扱い）。
for job in changes test-workflow-scripts; do
  awk -v j="  $job:" '$0==j{on=1;next} /^  [a-z]/{on=0} on&&/^    if:/' "$WF/test.yml" | grep -q merge_group \
    || { echo "::error::test.yml の $job が merge_group で動きません"; fail=1; }
done
for f in $NO_QUEUE_PUSH; do
  grep -qE '^[^#]*gh-readonly-queue/\*\*' "$WF/$f" \
    || { echo "::error::$f の push が gh-readonly-queue/** を除いていません"; fail=1; }
done

[ "$fail" = 0 ] && echo "✓ マージキュー対応: OK"
exit "$fail"
