#!/usr/bin/env python3
"""昇格PRの本文生成(.github/scripts/release_body.py)の検査。

使い方: python3 automation/test/release-body-test.py
"""
import json
import pathlib
import sys

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[2] / ".github/scripts"))
import release_body as rb  # noqa: E402


def pr(number, title, head="feature/x", oid=None, body=""):
    return {"number": number, "title": title, "body": body, "headRefName": head,
            "author": {"login": "app/dependabot"}, "mergeCommit": {"oid": oid or f"sha{number}"}}


PRS = {
    1: pr(1, "feat: 足す [SOCAIAGENT-10]"),
    2: pr(2, "build: bump @sentry/nextjs", body="Backlog: SOCAIAGENT-20"),
    3: pr(3, "develop を release へ", head="develop"),
    4: pr(4, "反映済みのPR", oid="old"),
}
SUBJECTS = [
    "Merge pull request #2 from o/feature/x",
    "feat: 足す (#1)",
    "fix: 同じPRの別コミット (#1)",
    "Merge pull request #3 from o/develop",
    "fix: 反映済みを指す (#4)",
    "fix: Issue を指す (#99)",
    "Merge branch 'develop' into feature/x",
]


def fake_run(*args, stdin=None):
    if args[:2] == ("git", "rev-list"):
        return "sha1\nsha2\nsha3\n"
    if args[:2] == ("git", "log"):
        return "\n".join(SUBJECTS)
    if args[:2] == ("git", "diff"):
        return "Backend/migrations/2027_add.up.sql\n"
    n = int(args[3])
    if n not in PRS:
        raise RuntimeError("Could not resolve to a PullRequest with the number of 99.")
    return json.dumps(PRS[n])


rb.run = fake_run
assert rb.build("base", "head") == """## 含まれる PR（2件）
- #1 feat: 足す [SOCAIAGENT-10]（dependabot）
- #2 build: bump `@sentry/nextjs` [SOCAIAGENT-20]（dependabot）

## マイグレーション
- `2027_add`"""


# gh の他の失敗は、欠けた一覧を出さずに止める
def broken(*args, stdin=None):
    if args[0] == "gh":
        raise RuntimeError("HTTP 502")
    return fake_run(*args)


rb.run = broken
try:
    rb.build("base", "head")
    raise AssertionError("止まらなかった")
except RuntimeError:
    pass

# 手書きの節は残し、生成部分だけを差し替える
first = rb.merge_body("手書き\n", "A")
assert first == f"手書き\n\n{rb.START}\nA\n{rb.END}"
assert rb.merge_body(first + "\n\n## 順番の注意", "B") == f"手書き\n\n{rb.START}\nB\n{rb.END}\n\n## 順番の注意"
assert rb.merge_body("", "A") == f"{rb.START}\nA\n{rb.END}"

# 説明文中のマーカーの言及は無視し、更新を繰り返しても手書きは残る
noted = f"`{rb.START}` の説明\n手順"
assert rb.merge_body(rb.merge_body(noted, "A"), "B") == f"{noted}\n\n{rb.START}\nB\n{rb.END}"

# 対になっていないマーカーは書き換えない
for bad in (rb.START, f"{rb.END}\n{rb.START}", f"{first}\n{first}"):
    try:
        rb.merge_body(bad, "B")
        raise AssertionError(f"受け付けた: {bad}")
    except RuntimeError:
        pass

# 明示マーカーは「Backlog:」記述より優先する
assert rb.backlog_keys("t", "Backlog: SOCAIAGENT-10\n<!-- backlog-key:SOCAIAGENT-20 -->") == ["SOCAIAGENT-20"]

# 昇格PR以外の本文は書き換えない
rb.run = lambda *a, **k: json.dumps({"baseRefName": "develop", "headRefName": "feature/x", "state": "OPEN"})
try:
    rb.update_pr("5")
    raise AssertionError("feature PR を受け付けた")
except RuntimeError:
    pass

print("PASSED")
