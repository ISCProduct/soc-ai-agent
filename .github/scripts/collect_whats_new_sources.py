#!/usr/bin/env python3
"""本番へ反映された「個別PR」を集めて、更新情報の取り込み用JSONを標準出力へ出す。

main へ直接マージされるのは `release:` 傘PRだけで、その本文は運用担当者向けに
書かれる。「起動ジョブの失敗通知が初めて有効になる」「スキーマ変更あり」のような
記述がそのまま要約され、学生向けの更新情報として表示されてしまった。

傘PRは要約対象にせず、squash マージのコミット題名に残る元PR番号 `(#1234)` を辿り、
**中身の個別PR**を送る。個別PRのタイトルは `feat:` / `fix:` / `ops:` のように
主題が書かれているため、Backend 側の開発者向け判定が効く。

close_deployed_issues と同じ抽出ロジック(extract_pr_numbers)を使う。
別々に持つと、片方だけ直したときに拾う範囲がずれる。
"""

import json
import os
import subprocess
import sys

sys.path.insert(0, ".github/scripts")
from resolve_deployed_issues import deployed_commit_subjects, extract_pr_numbers, filter_promotion

REPO = os.environ.get("GH_REPO") or os.environ.get("GITHUB_REPOSITORY", "")

# 1回のデプロイで取り込む個別PRの上限。
# 傘PR1本に数十件ぶら下がるため、際限なく引くとAPIを叩きすぎる。
MAX_PRS = 60


class GhError(Exception):
    pass


def fetch_pr(number: int) -> dict | None:
    """マージ済みPRを返す(未マージは None)。head は昇格PR判定用。gh の失敗は GhError。"""
    r = subprocess.run(
        ["gh", "pr", "view", str(number), "--repo", REPO,
         "--json", "number,title,body,mergedAt,headRefName"],
        capture_output=True, text=True)
    if r.returncode != 0:
        raise GhError(r.stderr.strip()[:200])
    pr = json.loads(r.stdout)
    if not pr.get("mergedAt"):
        return None
    return {
        "head": pr.get("headRefName") or "",
        "pr_number": pr["number"],
        "title": pr.get("title") or "",
        "body": pr.get("body") or "",
        "merged_at": pr["mergedAt"],
    }


def main() -> int:
    detected = extract_pr_numbers(deployed_commit_subjects())
    numbers = detected[:MAX_PRS]
    print(f"元PR {len(detected)} 件を検出", file=sys.stderr)
    if len(detected) > MAX_PRS:
        print(f"検出 {len(detected)} 件のうち {MAX_PRS} 件を取り込み", file=sys.stderr)
    if not detected:
        print("::warning::元PRを1件も検出できませんでした(コミット題名の形式を確認)", file=sys.stderr)

    fetched, failed = {}, 0
    for n in numbers:
        try:
            pr = fetch_pr(n)
        except GhError as e:
            print(f"::warning::PR #{n} の取得に失敗: {e}", file=sys.stderr)
            failed += 1
            continue
        if pr is not None:
            fetched[n] = pr

    # 昇格PR(develop/release/main)は要約対象にしない。個別PRだけを送る。
    keep = filter_promotion({n: pr["head"] for n, pr in fetched.items()})
    sources = [{k: v for k, v in fetched[n].items() if k != "head"} for n in keep]

    print(f"取り込み対象 {len(sources)} 件 / 取得失敗 {failed} 件", file=sys.stderr)
    json.dump(sources, sys.stdout, ensure_ascii=False)
    # 一部の失敗は止めない(ingest は pr_number でべき等で後続実行が回収する)。
    # gh の失敗があり、取り込める個別PRが0件のときだけ落とす。
    # 昇格PRや未マージだけで0件になる場合は失敗にしない。
    if failed and not sources:
        print("::error::gh の失敗により取り込める個別PRが0件です", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
