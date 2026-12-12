"""gate.py / mermaid_check.py の技術的制御のテスト。実 Issue は作らない（状態ファイルだけを一時ディレクトリに作る）。

実行: python3 -m unittest discover -s ~/.agents/skills/issue-gate/tests -v
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent.parent / "scripts"
GATE = [sys.executable, str(SCRIPTS / "gate.py")]
MERMAID = [sys.executable, str(SCRIPTS / "mermaid_check.py")]


class GateTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.env = {**os.environ, "AGENT_GOVERNANCE_HOME": self.tmp.name}
        self.repo = Path(self.tmp.name, "repo")
        self.repo.mkdir()
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        subprocess.run(["git", "-C", str(self.repo), "-c", "user.email=t@example.com", "-c", "user.name=t",
                        "commit", "-q", "--allow-empty", "-m", "init"], check=True)
        self.doc = self.repo / "spec.md"
        self.doc.write_text("# 仕様\n")
        self.payload = Path(self.tmp.name, "payload.json")
        self.write_payload("ログイン失敗時のエラー表示を修正")

    def tearDown(self):
        self.tmp.cleanup()

    def write_payload(self, title):
        self.payload.write_text(json.dumps({"repository": "ISCProduct/soc-ai-agent", "issues": [
            {"title": title, "type": "Bug", "acceptance_criteria": ["誤パスワードで日本語のエラーが出る"]}]},
            ensure_ascii=False))

    def run_gate(self, *args, ok=True):
        r = subprocess.run([*GATE, *args], capture_output=True, text=True, env=self.env)
        if ok:
            self.assertEqual(r.returncode, 0, r.stderr)
            return json.loads(r.stdout)
        self.assertNotEqual(r.returncode, 0, f"失敗するはずが成功した: {r.stdout}")
        return json.loads(r.stderr)["error"]

    def new_audit(self):
        aid = self.run_gate("init", "--repo", str(self.repo), "--request", "ログインエラーを直したい", "--ai", "test")["audit_id"]
        self.run_gate("hash-docs", aid, str(self.doc))
        return aid

    def passed_and_proposed(self):
        aid = self.new_audit()
        self.run_gate("set-state", aid, "AUDITING")
        self.run_gate("set-state", aid, "PASSED")
        h = self.run_gate("propose", aid, "--payload", str(self.payload))["payload_hash"]
        return aid, h

    # --- #37 監査を省略して起票しようとする ---
    def test_cannot_create_without_audit_pass(self):
        aid = self.new_audit()
        self.run_gate("set-state", aid, "AUDITING")
        self.assertIn("PASS していません", self.run_gate("propose", aid, "--payload", str(self.payload), ok=False))
        self.assertIn("未承認", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))

    def test_guarded_states_not_settable(self):
        aid = self.new_audit()
        for s in ("APPROVED", "CREATING_ISSUE", "CREATED"):
            self.assertIn("set-state では遷移できません", self.run_gate("set-state", aid, s, ok=False))

    # --- #30/#31 回答・資料承認だけでは起票に進まない（approve しない限り APPROVED にならない）---
    def test_waiting_for_approval_does_not_allow_create(self):
        aid, _ = self.passed_and_proposed()
        self.assertIn("未承認", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))

    def test_approve_requires_evidence_and_matching_hash(self):
        aid, h = self.passed_and_proposed()
        self.assertIn("ハッシュが一致しません", self.run_gate("approve", aid, "--payload-hash", "x" * 64, "--evidence", "OK", ok=False))
        self.assertIn("承認発言", self.run_gate("approve", aid, "--payload-hash", h, "--evidence", " ", ok=False))

    # --- #29 監査合格→承認→起票→完了 ---
    def test_happy_path(self):
        aid, h = self.passed_and_proposed()
        self.run_gate("approve", aid, "--payload-hash", h, "--evidence", "この内容で起票してOK")
        todo = self.run_gate("begin-create", aid, "--payload", str(self.payload))["to_create"]
        self.assertEqual(len(todo), 1)
        created = json.dumps([{"title": todo[0]["title"], "key": "SOCAIAGENT-1"}], ensure_ascii=False)
        self.assertEqual(self.run_gate("finish-create", aid, "--result", "ok", "--created", created)["state"], "CREATED")
        # 二重登録防止
        self.assertIn("起票済み", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))

    # --- #33 承認後に内容が変わる ---
    def test_payload_changed_after_approval(self):
        aid, h = self.passed_and_proposed()
        self.run_gate("approve", aid, "--payload-hash", h, "--evidence", "OK、作って")
        self.write_payload("ログイン失敗時のエラー表示を修正（スコープ拡大）")
        self.assertIn("再承認", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))

    # --- #36 監査後に資料が変わった ---
    def test_stale_docs_block_approval(self):
        aid, h = self.passed_and_proposed()
        self.doc.write_text("# 仕様\n変更\n")
        self.assertTrue(self.run_gate("check-stale", aid)["stale"])
        self.assertIn("監査後に変更", self.run_gate("approve", aid, "--payload-hash", h, "--evidence", "OK", ok=False))

    # --- #34 通信エラーで結果不明 ---
    def test_unknown_result_blocks_blind_retry(self):
        aid, h = self.passed_and_proposed()
        self.run_gate("approve", aid, "--payload-hash", h, "--evidence", "起票して")
        self.run_gate("begin-create", aid, "--payload", str(self.payload))
        # finish-create されずに再実行 → 登録済み確認を要求
        self.assertIn("二重登録防止", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))
        self.run_gate("finish-create", aid, "--result", "failed")
        self.assertIn("retry-confirmed", self.run_gate("begin-create", aid, "--payload", str(self.payload), ok=False))
        self.run_gate("begin-create", aid, "--payload", str(self.payload), "--retry-confirmed")

    # --- #35 複数セッションから同時に起票 ---
    def test_concurrent_begin_create_only_one_wins(self):
        aid, h = self.passed_and_proposed()
        self.run_gate("approve", aid, "--payload-hash", h, "--evidence", "OK")
        results = []

        def worker():
            r = subprocess.run([*GATE, "begin-create", aid, "--payload", str(self.payload)],
                               capture_output=True, text=True, env=self.env)
            results.append(r.returncode)

        ts = [threading.Thread(target=worker) for _ in range(5)]
        [t.start() for t in ts]
        [t.join() for t in ts]
        self.assertEqual(results.count(0), 1, results)

    # --- #41 別CLIから再開: 状態はファイル共有なので status で同じものが見える ---
    def test_resume_from_another_cli(self):
        aid = self.new_audit()
        self.run_gate("record", aid, "--key", "questions", "--json", json.dumps({"id": "Q1", "text": "誰の課題か"}))
        st = self.run_gate("status", aid)
        self.assertEqual(st["state"], "DISCOVERING")
        self.assertEqual(st["open_questions"][0]["id"], "Q1")
        self.run_gate("record", aid, "--key", "questions", "--json", json.dumps({"id": "Q1", "text": "誰の課題か", "answer": "学生"}))
        self.assertEqual(self.run_gate("status", aid)["open_questions"], [])

    def test_payload_requires_acceptance_criteria(self):
        aid = self.new_audit()
        self.run_gate("set-state", aid, "PASSED")
        self.payload.write_text(json.dumps({"repository": "x", "issues": [{"title": "t", "type": "Bug"}]}))
        self.assertIn("acceptance_criteria", self.run_gate("propose", aid, "--payload", str(self.payload), ok=False))

    def test_resolve_issue_prefers_project(self):
        cmd = self.repo / ".claude/commands/issue.md"
        cmd.parent.mkdir(parents=True)
        cmd.write_text("# issue\n")
        self.assertEqual(self.run_gate("resolve-issue", "--repo", str(self.repo))["scope"], "project")


class MermaidTest(unittest.TestCase):
    def check(self, body):
        with tempfile.NamedTemporaryFile("w", suffix=".md", delete=False) as f:
            f.write(body)
        r = subprocess.run([*MERMAID, f.name], capture_output=True, text=True)
        os.unlink(f.name)
        return r.returncode, json.loads(r.stdout)

    def test_valid_flowchart_and_sequence(self):
        code, out = self.check("""```mermaid
flowchart TD
  S([開始]) --> V{入力は妥当?}
  V -->|はい| OK[保存する]
  V -->|"いいえ (空欄)"| NG[エラー表示]
```

```mermaid
sequenceDiagram
  participant FE as フロント(Next.js)
  FE->>BE: POST /api/login (メール, パスワード)
  alt 認証成功
    BE-->>FE: 200
  else 失敗
    BE-->>FE: 401
  end
```

```mermaid
erDiagram
  USER ||--o{ SESSION : has
```
""")
        self.assertEqual(code, 0, out)
        self.assertEqual(out["blocks"], 3)

    # #12 構文不正
    def test_unclosed_alt_detected(self):
        code, out = self.check("```mermaid\nsequenceDiagram\n  alt ok\n    A->>B: x\n```\n")
        self.assertEqual(code, 1)
        self.assertTrue(any("閉じていない" in e for e in out["results"][0]["lint"]))

    def test_unknown_type_and_broken_bracket(self):
        self.assertEqual(self.check("```mermaid\nflowchat TD\n A-->B\n```\n")[0], 1)
        self.assertEqual(self.check("```mermaid\nflowchart TD\n A[開始 --> B\n```\n")[0], 1)

    def test_renderer_catches_what_lint_misses(self):
        # ラベル内の括弧を引用符なしで書くと本物の Mermaid は拒否する。簡易チェックでは拾えない
        if not shutil.which("mmdc"):
            self.skipTest("mmdc なし")
        code, out = self.check("```mermaid\nflowchart TD\n A -->|いいえ (空欄)| B\n```\n")
        self.assertEqual(code, 1)
        self.assertTrue(out["results"][0]["render"].startswith("error"))

    def test_missing_fence(self):
        self.assertEqual(self.check("```mermaid\nflowchart TD\n A-->B\n")[0], 1)


if __name__ == "__main__":
    unittest.main()
