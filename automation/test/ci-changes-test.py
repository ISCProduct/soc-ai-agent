"""本番の差分判定を一時リポジトリで実行する。"""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / ".github/scripts/ci_changes.py"
ALL = {"backend", "frontend", "e2e", "terraform", "atlas", "rag", "audit"}


class ChangeTest(unittest.TestCase):
    def git(self, *args):
        return subprocess.check_output(
            ["git", "-c", "user.name=CI", "-c", "user.email=ci@example.invalid",
             "-c", "commit.gpgsign=false", *args], cwd=self.root, text=True
        ).strip()

    def commit(self, *paths):
        for name in paths:
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("example")
        self.git("add", "-A")
        self.git("commit", "-qm", "test")
        return self.git("rev-parse", "HEAD")

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.git("init", "-q")
        self.base = self.commit("Backend/old.go")

    def check(self, expected, event="pull_request", ref="refs/pull/1/merge", base=None, branch="develop"):
        output = self.root / ".git/output"
        output.write_text("")
        env = dict(os.environ, BASE=base or self.base, GITHUB_EVENT_NAME=event,
                   GITHUB_REF=ref, GITHUB_BASE_REF=branch, GITHUB_OUTPUT=str(output))
        subprocess.run([sys.executable, SCRIPT], env=env, cwd=self.root, check=True)
        key, value = output.read_text().strip().split("=", 1)
        self.assertEqual(key, "targets")
        self.assertEqual(set(json.loads(value)), expected)

    def test_paths(self):
        for path, expected in [
            ("README.md", set()),
            ("docs/wiki/how to.md", set()),
            ("docs/architecture/aws.drawio.xml", set()),
            ("frontend/tests/page.test.tsx", {"frontend"}),
            ("frontend/tests/fixtures/contrast.ts", {"frontend", "e2e"}),
            ("frontend/tests/a.ts", {"frontend", "e2e"}),
            ("frontend/lib/low-match.ts", {"frontend", "e2e", "backend"}),
            ("Backend/migrations/001.sql", {"backend", "atlas"}),
            ("Backend/internal/services/teacher/consultation_service.go", {"backend", "frontend"}),
            ("Backend/go.mod", {"backend", "rag"}),
            ("rag/main.py", {"rag", "audit"}),
            ("rag/testdata/test.json", {"rag", "audit", "backend"}),
            ("docs/research/ai-eval/test.jsonl", {"backend"}),
            ("infra/terraform/foo.tf", {"terraform"}),
            (".github/pip-audit-allowlist.json", {"audit"}),
            (".github/workflows/test.yml", ALL),
        ]:
            with self.subTest(path=path):
                head = self.commit(path)
                self.check(expected)
                self.base = head

    def test_move_and_multiple_commits(self):
        (self.root / "Backend/old.go").rename(self.root / "README.md")
        self.commit("README.md")
        self.commit("frontend/new.ts")
        self.check({"backend", "frontend", "e2e"}, "push", "refs/heads/develop")

    def test_other_base_branch(self):
        self.commit("Backend/main.go", "rag/main.py")
        self.check({"rag", "audit"}, branch="feature/parent")
        self.check({"backend", "rag", "audit"}, branch="release")

    def test_full_checks(self):
        self.commit("README.md")
        self.check(ALL, "push", "refs/heads/main")
        self.check(ALL, "schedule")
        self.check(ALL, "workflow_dispatch")
        self.check(ALL, base="0" * 40)

    def test_merge_group(self):
        self.commit("README.md", "infra/terraform/foo.tf")
        self.check({"backend", "frontend", "rag"}, "merge_group",
                   "refs/heads/gh-readonly-queue/develop/pr-1-abc", branch="")


if __name__ == "__main__":
    unittest.main()
