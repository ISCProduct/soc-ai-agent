#!/usr/bin/env bash
# 本番デプロイ(Deploy ワークフロー)が動いている間は待つ(SOCAIAGENT-979)。
# デプロイが image を書き換え終えてから tf-preflight で比べないと、apply が古い image へ戻してしまう。
set -euo pipefail
for _ in $(seq 1 60); do
  n=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow Deploy --status in_progress --json databaseId --jq length)
  q=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow Deploy --status queued --json databaseId --jq length)
  [ "$((n + q))" -eq 0 ] && { echo "Deploy は動いていない"; exit 0; }
  echo "Deploy が実行中/待機中（$((n + q)) 件）。30秒待つ"
  sleep 30
done
echo "::error::30分待っても Deploy が終わりません"
exit 1
