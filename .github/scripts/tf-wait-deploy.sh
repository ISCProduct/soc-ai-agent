#!/usr/bin/env bash
# 本番デプロイ(Deploy ワークフロー)が動いている間は待つ(SOCAIAGENT-979)。
# デプロイが image を書き換え終えてから tf-preflight で比べないと、apply が古い image へ戻してしまう。
set -euo pipefail
for _ in $(seq 1 60); do
  # main の Deploy だけを見る(develop の staging デプロイは関係ない)。
  # queued / in_progress に加え、concurrency 待ちの pending・環境の承認待ちの waiting なども「終わっていない」に数える
  n=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow Deploy --branch main --limit 20 --json status \
    --jq '[.[] | select(.status != "completed")] | length')
  [ "$n" -eq 0 ] && { echo "Deploy は動いていない"; exit 0; }
  echo "Deploy が実行中/待機中（$n 件）。30秒待つ"
  sleep 30
done
echo "::error::30分待っても Deploy が終わりません"
exit 1
