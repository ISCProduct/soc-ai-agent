"""Exercise the deploy workflows' actual change detection with local Git history."""

import os
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory
from textwrap import dedent


WORKFLOWS = Path(__file__).resolve().parents[2] / ".github/workflows"


def run(*args, cwd, env=None):
    return subprocess.check_output(args, cwd=cwd, env=env, text=True).strip()


def commit(repo, file):
    path = Path(repo, file)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("changed\n")
    run("git", "add", file, cwd=repo)
    run("git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
        "commit", "-qm", file, cwd=repo)
    return run("git", "rev-parse", "HEAD", cwd=repo)


caller = (WORKFLOWS / "deployment.yml").read_text()

with TemporaryDirectory() as repo:
    run("git", "init", "-q", cwd=repo)
    last_success = commit(repo, "README.md")
    previous_push = commit(repo, "Backend/change.go")
    head = commit(repo, "frontend/change.ts")
    run("git", "checkout", "--detach", last_success, cwd=repo)
    other_history = commit(repo, "rag/force-pushed.py")
    run("git", "checkout", "--detach", head, cwd=repo)
    output = Path(repo, "output")
    all_services = "frontend=true\nbackend=true\nrag=true"

    for target, branch in (("staging", "develop"), ("production", "main")):
        workflow = (WORKFLOWS / f"deploy-{target}-job.yml").read_text()
        for source in (caller, workflow):
            job = re.search(
                rf"^  deploy-{target}:\n((?:    [^\n]*\n)+)", source, re.M
            )
            assert job and re.search(r"^      actions: read$", job[1], re.M), target

        script = re.search(
            r"      - name: Detect changed services\n.*?        run: \|\n"
            r"((?:          [^\n]*\n)+)",
            workflow,
            re.S,
        )
        assert script, target
        shell = dedent(script[1]).replace("${{ github.event.before }}", previous_push)

        for event, lookup, found, expected in (
            ("push", 0, last_success, "frontend=true\nbackend=true\nrag=false"),
            ("push", 1, last_success, all_services),
            ("push", 0, "", all_services),
            ("push", 0, other_history, all_services),
            ("workflow_dispatch", 0, last_success, all_services),
        ):
            output.unlink(missing_ok=True)
            cmd = (
                'gh() { printf "%s" "$FOUND_BASE"; return "$LOOKUP_STATUS"; }\n'
                + shell.replace("${{ github.event_name }}", event)
            )
            env = dict(
                os.environ, FOUND_BASE=found, LOOKUP_STATUS=str(lookup),
                GITHUB_REPOSITORY="test/deploy", GITHUB_REF_NAME=branch,
                GITHUB_OUTPUT=str(output), GITHUB_EVENT_NAME=event,
            )
            run("bash", "-eo", "pipefail", "-c", cmd, cwd=repo, env=env)
            assert output.read_text().strip() == expected, (target, event, lookup, found)

print("PASS: deploy permissions and safe change detection for staging and production")
