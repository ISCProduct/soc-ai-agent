#!/usr/bin/env python3
"""昇格PR(develop→release / release→main)の本文を作る。

    # 本文を標準出力へ（昇格PRを作るとき）
    git fetch origin
    python3 .github/scripts/release_body.py origin/release origin/develop

    # 既存の昇格PRの本文を更新する（手書きの節は残す）
    python3 .github/scripts/release_body.py --pr 1234

コミット題名の PR 番号を集め、マージコミットが base..head に入っている
マージ済みPRだけを載せる（Issue 番号の参照や反映済みのPRは混ざらない）。
"""
from __future__ import annotations

import json
import re
import subprocess
import sys

from resolve_deployed_issues import PROMOTION_HEADS, extract_pr_numbers

START = "<!-- release-body:start -->"
END = "<!-- release-body:end -->"
PROMOTIONS = {("release", "develop"), ("main", "release")}  # (base, head)
KEY = r"SOCAIAGENT-\d+"


def run(*args: str, stdin: str | None = None) -> str:
    r = subprocess.run(args, capture_output=True, text=True, input=stdin)
    if r.returncode != 0:
        raise RuntimeError(f"{' '.join(args[:3])} に失敗: {r.stderr.strip()}")
    return r.stdout


def backlog_keys(title: str, body: str) -> list[str]:
    """タイトルのキー。無ければ本文のマーカー / Backlog 記述 / 唯一のキー。"""
    keys = list(dict.fromkeys(re.findall(KEY, title)))
    if keys:
        return keys
    # pr-to-backlog.yml と同じ順(明示マーカーが先)。食い違うと同期先と本文の課題がずれる。
    m = (re.search(rf"<!--\s*backlog-key:\s*({KEY})\s*-->", body)
         or re.search(rf"[Bb]acklog\s*[：:]?\s*({KEY})", body))
    if m:
        return [m.group(1)]
    found = set(re.findall(KEY, body))
    return list(found) if len(found) == 1 else []


def collect_prs(base: str, head: str) -> list[dict]:
    rng = f"{base}..{head}"
    shas = set(run("git", "rev-list", rng).split())
    numbers = extract_pr_numbers(run("git", "log", "--format=%s", rng).splitlines())
    prs = []
    for n in sorted(numbers):
        try:
            pr = json.loads(run("gh", "pr", "view", str(n), "--json",
                                "number,title,body,author,headRefName,mergeCommit"))
        except RuntimeError as e:
            # 題名の (#N) は Issue 番号のこともある。それ以外の失敗は、欠けた一覧を出さないよう止める。
            if "Could not resolve to a PullRequest" in str(e):
                continue
            raise
        if pr["headRefName"] in PROMOTION_HEADS:
            continue
        if (pr.get("mergeCommit") or {}).get("oid") not in shas:
            continue
        prs.append(pr)
    return prs


def render(prs: list[dict], migrations: list[str]) -> str:
    lines = [f"## 含まれる PR（{len(prs)}件）"]
    for pr in prs:
        # 裸の @name は通知が飛ぶ（"bump @sentry/nextjs" など）
        title = re.sub(r"(?<![`\w])@[\w./-]+", lambda m: f"`{m.group()}`", pr["title"])
        extra = [k for k in backlog_keys(pr["title"], pr.get("body") or "") if k not in title]
        suffix = f" [{', '.join(extra)}]" if extra else ""
        author = pr["author"]["login"].removeprefix("app/")
        lines.append(f"- #{pr['number']} {title}{suffix}（{author}）")
    lines += ["", "## マイグレーション"]
    lines += [f"- `{m}`" for m in migrations] or ["- なし"]
    return "\n".join(lines)


def build(base: str, head: str) -> str:
    added = run("git", "diff", "--name-only", "--diff-filter=A", f"{base}...{head}",
                "--", "Backend/migrations/*.up.sql").split()
    migrations = [p.rsplit("/", 1)[-1].removesuffix(".up.sql") for p in added]
    return render(collect_prs(base, head), migrations)


def merge_body(current: str, generated: str) -> str:
    """マーカー行の間だけを差し替える。マーカーが無ければ末尾へ足す。手書きは消さない。"""
    block = [START, *generated.split("\n"), END]
    lines = current.replace("\r\n", "\n").split("\n")
    # 行全体が一致するものだけをマーカーとみなす（説明文中の言及は無視する）
    starts = [i for i, line in enumerate(lines) if line.strip() == START]
    ends = [i for i, line in enumerate(lines) if line.strip() == END]
    if not starts and not ends:
        return f"{current.rstrip()}\n\n".lstrip() + "\n".join(block)
    if len(starts) != 1 or len(ends) != 1 or starts[0] > ends[0]:
        raise RuntimeError("本文のマーカーが対になっていません。直してから実行してください")
    lines[starts[0]:ends[0] + 1] = block
    return "\n".join(lines)


def update_pr(number: str) -> None:
    pr = json.loads(run("gh", "pr", "view", number, "--json", "baseRefName,headRefName,state"))
    base, head = pr["baseRefName"], pr["headRefName"]
    if pr["state"] != "OPEN" or (base, head) not in PROMOTIONS:
        raise RuntimeError(f"#{number} は開いている昇格PRではありません（{head} → {base}, {pr['state']}）")
    run("git", "fetch", "origin", base, head)
    generated = build(f"origin/{base}", f"origin/{head}")
    # 収集中の手編集を消さないよう、本文は書き込む直前に読む
    current = json.loads(run("gh", "pr", "view", number, "--json", "body"))["body"]
    run("gh", "pr", "edit", number, "--body-file", "-", stdin=merge_body(current, generated))
    print(f"#{number} の本文を更新しました")


def main(argv: list[str]) -> int:
    if len(argv) == 2 and argv[0] == "--pr" and argv[1].isdigit():
        update_pr(argv[1])
    elif len(argv) == 2 and not argv[0].startswith("-"):
        # マーカー付きで出す。この出力で作ったPRも後から更新できる
        print(merge_body("", build(argv[0], argv[1])))
    else:
        print("使い方: release_body.py <base> <head> | --pr <番号>", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
