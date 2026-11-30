#!/bin/bash
# 本番デプロイ後の「元PR番号の抽出」を検査する (SOCAIAGENT-769)。
#
# マージコミット運用では題名末尾の (#N) が無く、常に「元PR 0 件」になっていた。
# 一時リポジトリで3系統(マージコミット / squash / どちらも無し)を作り、
# deployed_commit_subjects + extract_pr_numbers が期待通りの番号を返すか確かめる。
#
# 使い方: ./automation/test/deployed-pr-numbers-test.sh

set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
fail=0

# 一時リポジトリ内で抽出結果(空白区切り)を返す。
extract() {
  (cd "$1" && PYTHONPATH="$ROOT/.github/scripts" python3 -c '
from resolve_deployed_issues import deployed_commit_subjects, extract_pr_numbers
print(" ".join(map(str, extract_pr_numbers(deployed_commit_subjects()))))')
}

new_repo() {
  local d; d=$(mktemp -d)
  git -C "$d" init -q -b main
  git -C "$d" config user.email t@example.com
  git -C "$d" config user.name t
  git -C "$d" commit -q --allow-empty -m "init"
  echo "$d"
}

expect() {
  if [ "$2" = "$3" ]; then echo "PASS $1"; else echo "FAIL $1: 期待='$2' 実際='$3'"; fail=1; fi
}

# 1. マージコミット: release 内に feature のマージコミットがあり、main へマージコミットで入る
d=$(new_repo)
git -C "$d" switch -q -c release
git -C "$d" commit -q --allow-empty -m "feat: 何か"
git -C "$d" switch -q main
git -C "$d" switch -q -c feature
git -C "$d" commit -q --allow-empty -m "fix: 直す"
git -C "$d" switch -q release
git -C "$d" merge -q --no-ff feature -m "Merge pull request #2583 from ISCProduct/feature"
git -C "$d" switch -q main
git -C "$d" merge -q --no-ff release -m "Merge pull request #2792 from ISCProduct/release"
expect "マージコミット" "2792 2583" "$(extract "$d")"
rm -rf "$d"

# 2. squash: 題名末尾の (#N)
d=$(new_repo)
git -C "$d" commit -q --allow-empty -m "release: まとめ (#1421)"
expect "squash" "1421" "$(extract "$d")"
rm -rf "$d"

# 3. どちらも無い: 0件(エラーにはならない)
d=$(new_repo)
git -C "$d" commit -q --allow-empty -m "chore: 直接コミット"
expect "番号なし" "" "$(extract "$d")"
rm -rf "$d"

# 4. git が失敗したら握りつぶさず非0で落ちる(履歴が1件しかなく HEAD~1 が無い)
d=$(mktemp -d); git -C "$d" init -q -b main
git -C "$d" config user.email t@example.com; git -C "$d" config user.name t
git -C "$d" commit -q --allow-empty -m "only"
if extract "$d" >/dev/null 2>&1; then echo "FAIL git 失敗が握りつぶされた"; fail=1; else echo "PASS git 失敗は例外"; fi
rm -rf "$d"

# 5. 抽出ロジックの自己チェック
python3 "$ROOT/.github/scripts/resolve_deployed_issues.py" >/dev/null && echo "PASS 自己チェック" || { echo "FAIL 自己チェック"; fail=1; }

exit $fail
