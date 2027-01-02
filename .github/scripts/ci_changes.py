"""CI の検査対象を選ぶ。未知のパス、比較不能、main への push は全検査。"""

import json
import os
import subprocess

ALL = {"backend", "frontend", "e2e", "terraform", "atlas", "rag", "audit"}
# マージキューでは必須チェックのジョブだけを、差分で絞らず走らせる（SOCAIAGENT-1103）。
MERGE_GROUP = {"backend", "frontend", "rag"}


def targets_for(path):
    if path.endswith(".md") and ("/" not in path or path.startswith("docs/")):
        return set()
    if path.startswith("docs/") and path.endswith((".drawio.xml", ".png", ".jpg", ".pdf")):
        return set()
    if path.startswith("docs/research/ai-eval/"):
        return {"backend"}
    if path.startswith("Backend/"):
        targets = {"backend"}
        if path.startswith("Backend/migrations/"):
            targets.add("atlas")
        if path.startswith(("Backend/internal/controllers/consultation/",
                            "Backend/internal/services/teacher/consultation_service.go")):
            targets.add("frontend")
        if path.startswith(("Backend/internal/services/interview/shadowscorer/",
                            "Backend/go.mod", "Backend/go.sum")):
            targets.add("rag")
        return targets
    # E2E も tests/fixtures を読むため、単体テスト本体だけを除外。
    if path.startswith("frontend/tests/") and path.endswith((".test.ts", ".test.tsx")):
        return {"frontend"}
    if path.startswith("frontend/"):
        # Playwright は実バックエンドに接続せず、API をモックする。
        targets = {"frontend", "e2e"}
        # Go の契約テストから直接読まれるファイル。
        if path in {"frontend/components/profile/TrainingConsentCard.tsx",
                    "frontend/lib/low-match.ts",
                    "frontend/app/interview/hooks/useInterviewRecorder.ts"}:
            targets.add("backend")
        return targets
    if path.startswith("rag/"):
        targets = {"rag", "audit"}
        if path.startswith("rag/testdata/"):
            targets.add("backend")
        return targets
    if path in {".github/pip-audit-allowlist.json", ".github/scripts/pip_audit_filter.py"}:
        return {"audit"}
    if path.startswith("infra/terraform/") or path == ".trivyignore":
        return {"terraform"}
    if path == "atlas.hcl":
        return {"atlas"}
    return ALL


def select(event, ref, base):
    if event == "merge_group":
        return MERGE_GROUP
    if event not in ("pull_request", "push") or ref == "refs/heads/main" or not base:
        return ALL
    try:
        # PR は base とマージ結果の差分。移動は削除と追加の両方で判定する。
        names = subprocess.check_output(
            ["git", "diff", "--name-only", "--no-renames", "-z", base, "HEAD", "--"]
        )
    except subprocess.CalledProcessError:
        print("::warning::差分を取得できないため全検査を実行します")
        return ALL
    targets = set()
    for name in names.split(b"\0"):
        if name:
            targets.update(targets_for(os.fsdecode(name)))
    return targets


if __name__ == "__main__":
    selected = select(os.environ["GITHUB_EVENT_NAME"], os.environ["GITHUB_REF"], os.environ["BASE"])
    # develop/release/main 以外を対象とする PR では従来の RAG 検査だけを実行。
    if os.environ["GITHUB_EVENT_NAME"] == "pull_request" and os.environ["GITHUB_BASE_REF"] not in (
        "develop", "release", "main"
    ):
        selected = selected & {"rag", "audit"}
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print("targets=" + json.dumps(sorted(selected)), file=output)
