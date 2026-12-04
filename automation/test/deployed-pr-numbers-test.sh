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

# 1. 一時リポジトリ: feature のマージコミット1件、昇格PRのマージコミット2件、squash 1件、番号なし1件。
#    題名から取れる番号まで(昇格の除外は headRefName が要るので 6 の関数で検査する)。
d=$(new_repo)
git -C "$d" switch -q -c release
git -C "$d" commit -q --allow-empty -m "feat: squash された (#1234)"
git -C "$d" switch -q main
git -C "$d" switch -q -c feature
git -C "$d" commit -q --allow-empty -m "Merge branch 'develop' into feature/x"
git -C "$d" switch -q release
git -C "$d" merge -q --no-ff feature -m "Merge pull request #2681 from ISCProduct/feature/x"
git -C "$d" commit -q --allow-empty -m "Merge pull request #2682 from ISCProduct/develop"
git -C "$d" switch -q main
git -C "$d" merge -q --no-ff release -m "Merge pull request #2683 from ISCProduct/release"
expect "マージコミット+squash" "2683 2682 2681 1234" "$(extract "$d")"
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

# 6. 題名の形式(受け入れ条件)と昇格PRの除外(filter_promotion)
r=$(PYTHONPATH="$ROOT/.github/scripts" python3 -c '
from resolve_deployed_issues import extract_pr_numbers as e, filter_promotion as f
cases = [
  (e(["Merge pull request #2681 from ISCProduct/feature/x"]), [2681]),
  (e(["feat: 何か (#1234)"]), [1234]),
  (e(["Revert \"feat: 何か (#99)\""]), []),
  (e(["Merge branch \x27develop\x27 into feature/x", "chore: 番号なし"]), []),
  (f({2681: "feature/x", 2682: "develop", 2683: "release", 2684: "main", 1234: "fix/y"}), [2681, 1234]),
  (f({}), []),
  (f({5: ""}), [5]),
]
bad = [i for i, (g, w) in enumerate(cases) if g != w]
print("ok" if not bad else f"NG {bad}")' 2>&1)
expect "題名形式と昇格PR除外" "ok" "$r"

# 5. 抽出ロジックの自己チェック
python3 "$ROOT/.github/scripts/resolve_deployed_issues.py" >/dev/null && echo "PASS 自己チェック" || { echo "FAIL 自己チェック"; fail=1; }

exit $fail
