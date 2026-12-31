#!/usr/bin/env bash
# Terraform (prod) の main の run の世代交代(SOCAIAGENT-1100)。
#   - 自分より古い「承認待ち(waiting)」の run を取り消す。waiting 以外(実行中・完了など)は取り消さない
#   - 自分より新しい run があれば stale=true を出力する(古い run は apply しない)
# 必要な環境変数: GH_TOKEN(actions: write) / GITHUB_REPOSITORY / RUN_NUMBER / GITHUB_OUTPUT
set -euo pipefail

runs=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow terraform-prod.yml --branch main --limit 100 \
  --json databaseId,number,event,status)

stale=$(jq --argjson me "$RUN_NUMBER" 'any(.[]; .event != "pull_request" and .number > $me)' <<<"$runs")
echo "stale=$stale" >> "$GITHUB_OUTPUT"
[ "$stale" = false ] || echo "::notice::より新しい main の run があるので、この run は apply しません"

for id in $(jq -r --argjson me "$RUN_NUMBER" \
  '.[] | select(.event != "pull_request" and .number < $me and .status == "waiting") | .databaseId' <<<"$runs"); do
  # 一覧を取ってから承認された run を取り消さないよう、直前にもう一度確かめる
  status=$(gh run view "$id" --repo "$GITHUB_REPOSITORY" --json status --jq .status)
  [ "$status" = waiting ] || continue
  if gh run cancel "$id" --repo "$GITHUB_REPOSITORY"; then
    echo "::notice::古い承認待ちの run $id を取り消しました"
  else
    echo "::warning::run $id を取り消せませんでした"
  fi
done
