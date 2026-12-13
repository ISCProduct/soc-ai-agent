#!/usr/bin/env python3
"""issue-gate の監査証跡・状態遷移・承認検証・排他制御（共通 Issue 実行アダプター）。

Claude Code / Cursor / Codex のどこから呼んでも同じ状態ファイルを読む。
保存先は $AGENT_GOVERNANCE_HOME（既定 ~/.config/agent-governance）。

起票そのもの（Backlog / Notion / GitHub への登録）は既存 /issue の手順が行う。
このスクリプトが保証するのは「承認された内容と一字一句同じものだけを、一度だけ」起票に回すこと。
"""
from __future__ import annotations

import argparse
import contextlib
import datetime as dt
import fcntl
import hashlib
import json
import os
import secrets
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

POLICY_VERSION = "1.0.0"
HOME = Path(os.environ.get("AGENT_GOVERNANCE_HOME", Path.home() / ".config" / "agent-governance"))
STATE_DIR = HOME / "state"
LOG_DIR = HOME / "audit-logs"

AUDIT_FLOW = {
    "DISCOVERING", "AUDITING", "QUESTIONING", "WAITING_FOR_ANSWER", "DOCUMENTATION_REQUIRED",
    "WAITING_FOR_DOCUMENT_APPROVAL", "DOCUMENTATION_UPDATING", "DIAGRAM_VALIDATING", "REAUDITING", "HOLD",
}
CLOSE = {"HOLD", "REJECTED", "DEFERRED", "INVALIDATED"}
# 承認・起票まわりだけは厳格に縛る。監査中の工程は行き来を許す（対話で戻るのが普通のため）。
TRANSITIONS: dict[str, set[str]] = {s: AUDIT_FLOW | {"PASSED"} | CLOSE for s in AUDIT_FLOW}
TRANSITIONS |= {
    "PASSED": {"WAITING_FOR_APPROVAL", "REAUDITING"} | CLOSE,
    "WAITING_FOR_APPROVAL": {"APPROVED", "REAUDITING"} | CLOSE,  # APPROVED は approve コマンド専用
    "APPROVED": {"CREATING_ISSUE", "REAUDITING", "INVALIDATED"},  # CREATING_ISSUE は begin-create 専用
    "CREATING_ISSUE": {"CREATED", "PARTIALLY_CREATED", "FAILED"},  # finish-create 専用
    "PARTIALLY_CREATED": {"CREATING_ISSUE", "CREATED", "FAILED"},
    "FAILED": {"CREATING_ISSUE", "REAUDITING", "INVALIDATED"},
    "REJECTED": {"REAUDITING"},
    "DEFERRED": {"REAUDITING"},
    "INVALIDATED": {"REAUDITING"},
    "CREATED": set(),
}
GUARDED = {"APPROVED", "CREATING_ISSUE", "CREATED", "PARTIALLY_CREATED", "FAILED"}  # set-state では入れない
LEVELS = {"AUTO", "LIGHT", "STANDARD", "DEEP", "INCIDENT"}


class GateError(Exception):
    pass


def now() -> str:
    return dt.datetime.now().astimezone().isoformat(timespec="seconds")


def sha256_bytes(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def canonical_hash(obj) -> str:
    return sha256_bytes(json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode())


def git(repo: str, *args: str) -> str:
    try:
        return subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True, timeout=10).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        return ""


def repo_info(repo: str) -> dict:
    return {
        "path": str(Path(repo).resolve()),
        "remote": git(repo, "remote", "get-url", "origin"),
        "branch": git(repo, "rev-parse", "--abbrev-ref", "HEAD"),
        "head": git(repo, "rev-parse", "HEAD"),
        "worktree": git(repo, "rev-parse", "--show-toplevel"),
        "dirty_files": len([l for l in git(repo, "status", "--porcelain").splitlines() if l]),
    }


def state_path(aid: str) -> Path:
    if not aid or "/" in aid or ".." in aid:
        raise GateError(f"不正な監査ID: {aid!r}")
    return STATE_DIR / f"{aid}.json"


@contextlib.contextmanager
def locked(aid: str):
    """監査ID単位の排他ロック。別CLI・別セッションからの同時更新を直列化する。"""
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    with open(STATE_DIR / f"{aid}.lock", "w") as fh:
        try:
            fcntl.flock(fh, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise GateError(f"{aid} は別セッションが更新中です。完了を待ってから再実行してください")
        try:
            yield
        finally:
            fcntl.flock(fh, fcntl.LOCK_UN)


def load(aid: str) -> dict:
    p = state_path(aid)
    if not p.exists():
        raise GateError(f"監査 {aid} が見つかりません（{p}）")
    return json.loads(p.read_text())


def save(rec: dict) -> None:
    """一時ファイル→rename でアトミックに保存し、証跡ログへ追記する。"""
    rec["updated_at"] = now()
    p = state_path(rec["audit_id"])
    fd, tmp = tempfile.mkstemp(dir=STATE_DIR, prefix=".tmp-")
    with os.fdopen(fd, "w") as fh:
        json.dump(rec, fh, ensure_ascii=False, indent=2)
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(tmp, p)


def log(aid: str, event: str, **data) -> None:
    LOG_DIR.mkdir(parents=True, exist_ok=True)
    with open(LOG_DIR / f"{aid}.jsonl", "a") as fh:
        fh.write(json.dumps({"at": now(), "event": event, **data}, ensure_ascii=False) + "\n")


def transition(rec: dict, to: str, note: str = "") -> None:
    frm = rec["state"]
    if to not in TRANSITIONS.get(frm, set()):
        raise GateError(f"{frm} → {to} には遷移できません")
    rec["state"] = to
    rec.setdefault("history", []).append({"at": now(), "from": frm, "to": to, "note": note})
    log(rec["audit_id"], "transition", frm=frm, to=to, note=note)


def read_payload(path: str) -> dict:
    data = json.loads(Path(path).read_text())
    issues = data.get("issues")
    if not isinstance(issues, list) or not issues:
        raise GateError("承認対象 JSON には issues 配列（1件以上）が必要です")
    for i, it in enumerate(issues):
        missing = [k for k in ("title", "type", "acceptance_criteria") if not it.get(k)]
        if missing:
            raise GateError(f"issues[{i}] に必須項目がありません: {', '.join(missing)}")
    if not data.get("repository"):
        raise GateError("承認対象 JSON に repository がありません")
    return data


# ---------------- commands ----------------

def cmd_init(a) -> dict:
    level = a.level.upper()
    if level not in LEVELS:
        raise GateError(f"監査レベルは {sorted(LEVELS)} のいずれか")
    aid = f"IG-{dt.datetime.now():%Y%m%d-%H%M%S}-{secrets.token_hex(2)}"
    rec = {
        "audit_id": aid, "policy_version": POLICY_VERSION, "created_at": now(), "state": "DISCOVERING",
        "ai": a.ai, "mode": a.mode, "level": level, "request": a.request,
        "request_hash": sha256_bytes(a.request.encode()), "repo": repo_info(a.repo),
        "doc_hashes": {}, "findings": [], "skills": [], "decisions": [], "questions": [], "verdict": None,
        "approval": None, "issues_created": [], "history": [],
    }
    with locked(aid):
        save(rec)
        log(aid, "init", ai=a.ai, level=level, repo=rec["repo"]["path"])
    return rec


def cmd_set_state(a) -> dict:
    to = a.state.upper()
    if to in GUARDED:
        raise GateError(f"{to} へは set-state では遷移できません（approve / begin-create / finish-create を使う）")
    with locked(a.id):
        rec = load(a.id)
        transition(rec, to, a.note or "")
        if to == "PASSED":
            rec["verdict"] = "PASS"
        elif a.verdict:
            rec["verdict"] = a.verdict.upper()
        save(rec)
    return rec


def cmd_record(a) -> dict:
    """findings / skills / decisions / questions へ追記、それ以外のキーは上書き。"""
    value = json.loads(a.json)
    with locked(a.id):
        rec = load(a.id)
        if rec["state"] in {"CREATING_ISSUE", "CREATED"}:
            raise GateError("起票中・起票済みの監査は変更できません")
        if isinstance(rec.get(a.key), list):
            for v in value if isinstance(value, list) else [value]:
                # id 付きの要素（質問・指摘）は同じ id を上書きする（回答の追記など）
                if isinstance(v, dict) and v.get("id"):
                    rec[a.key] = [x for x in rec[a.key] if not (isinstance(x, dict) and x.get("id") == v["id"])]
                rec[a.key].append(v)
        elif a.key in {"audit_id", "state", "approval", "issues_created", "history"}:
            raise GateError(f"{a.key} は record で書き換えできません")
        else:
            rec[a.key] = value
        save(rec)
        log(a.id, "record", key=a.key)
    return rec


def cmd_hash_docs(a) -> dict:
    with locked(a.id):
        rec = load(a.id)
        for f in a.files:
            rec["doc_hashes"][str(Path(f).resolve())] = sha256_bytes(Path(f).read_bytes())
        save(rec)
    return {"doc_hashes": rec["doc_hashes"]}


def stale_reasons(rec: dict) -> list[str]:
    reasons = []
    cur = repo_info(rec["repo"]["path"])
    if cur["head"] and cur["head"] != rec["repo"]["head"]:
        reasons.append(f"HEAD が変わった: {rec['repo']['head'][:8]} → {cur['head'][:8]}")
    for f, h in rec["doc_hashes"].items():
        p = Path(f)
        if not p.exists():
            reasons.append(f"資料が消えた: {f}")
        elif sha256_bytes(p.read_bytes()) != h:
            reasons.append(f"資料が変わった: {f}")
    return reasons


def cmd_check_stale(a) -> dict:
    rec = load(a.id)
    r = stale_reasons(rec)
    return {"audit_id": a.id, "stale": bool(r), "reasons": r,
            "note": "変更が承認対象に影響するかは内容を読んで判断する。HEAD 変更だけで自動失効はさせない"}


def cmd_propose(a) -> dict:
    payload = read_payload(a.payload)
    with locked(a.id):
        rec = load(a.id)
        if rec["state"] not in {"PASSED", "WAITING_FOR_APPROVAL"}:
            raise GateError(f"監査が PASS していません（現在 {rec['state']}）。承認依頼は出せません")
        if rec["state"] == "PASSED":
            transition(rec, "WAITING_FOR_APPROVAL", "承認依頼を提示")
        h = canonical_hash(payload)
        rec["approval"] = {"payload": payload, "payload_hash": h, "approved": False, "proposed_at": now()}
        save(rec)
        log(a.id, "propose", payload_hash=h, count=len(payload["issues"]))
    return {"audit_id": a.id, "payload_hash": h, "count": len(payload["issues"])}


def cmd_approve(a) -> dict:
    """ユーザーが Issue 作成を明示的に承認した直後にだけ呼ぶ。質問への回答や資料修正の承認では呼ばない。"""
    with locked(a.id):
        rec = load(a.id)
        if rec["state"] != "WAITING_FOR_APPROVAL" or not rec.get("approval"):
            raise GateError(f"承認待ちではありません（現在 {rec['state']}）")
        if a.payload_hash != rec["approval"]["payload_hash"]:
            raise GateError("提示した承認対象とハッシュが一致しません。最新の承認対象を提示し直してください")
        if not a.evidence.strip():
            raise GateError("--evidence にユーザーの承認発言をそのまま記録してください")
        r = stale_reasons(rec)
        if r and not a.accept_stale:
            raise GateError("監査後に変更があります: " + " / ".join(r) + "（影響なしと判断したら --accept-stale）")
        rec["approval"] |= {"approved": True, "approved_at": now(), "evidence": a.evidence, "stale_accepted": r}
        transition(rec, "APPROVED", "ユーザーが Issue 作成を承認")
        save(rec)
    return {"audit_id": a.id, "state": "APPROVED", "payload_hash": a.payload_hash}


def cmd_begin_create(a) -> dict:
    payload = read_payload(a.payload)
    with locked(a.id):
        rec = load(a.id)
        if rec["state"] == "CREATING_ISSUE":
            raise GateError("前回の起票が完了記録されていません。登録先で既に作られていないか確認し、"
                            "finish-create で結果を記録してから進めてください（二重登録防止）")
        if rec["state"] == "CREATED":
            raise GateError(f"起票済みです: {rec['issues_created']}")
        if rec["state"] not in {"APPROVED", "PARTIALLY_CREATED", "FAILED"}:
            raise GateError(f"未承認です（現在 {rec['state']}）。APPROVED になるまで起票できません")
        if rec["state"] == "FAILED" and not a.retry_confirmed:
            raise GateError("前回は失敗記録です。登録先に残っていないか確認したうえで --retry-confirmed を付けてください")
        appr = rec.get("approval") or {}
        if not appr.get("approved") or canonical_hash(payload) != appr.get("payload_hash"):
            raise GateError("承認時点から内容が変わっています。再承認が必要です")
        done = {i.get("title") for i in rec["issues_created"]}
        todo = [i for i in payload["issues"] if i["title"] not in done]
        transition(rec, "CREATING_ISSUE", f"{len(todo)} 件を起票")
        save(rec)
    return {"audit_id": a.id, "state": "CREATING_ISSUE", "to_create": todo, "already_created": sorted(done)}


def cmd_finish_create(a) -> dict:
    created = json.loads(a.created) if a.created else []
    with locked(a.id):
        rec = load(a.id)
        if rec["state"] != "CREATING_ISSUE":
            raise GateError(f"起票中ではありません（現在 {rec['state']}）")
        rec["issues_created"].extend(created)
        expected = len(rec["approval"]["payload"]["issues"])
        got = len(rec["issues_created"])
        to = "CREATED" if a.result == "ok" and got >= expected else ("FAILED" if got == 0 else "PARTIALLY_CREATED")
        transition(rec, to, f"{got}/{expected} 件登録")
        save(rec)
        log(a.id, "issues", created=created)
    return {"audit_id": a.id, "state": to, "created": rec["issues_created"], "expected": expected}


def cmd_status(a) -> dict:
    rec = load(a.id)
    out = {k: rec.get(k) for k in ("audit_id", "state", "verdict", "level", "ai", "mode", "request", "updated_at")}
    out["repo"] = rec["repo"]
    out["open_questions"] = [q for q in rec.get("questions", []) if not q.get("answer")]
    out["blockers"] = [f for f in rec.get("findings", []) if f.get("blocker")]
    out["issues_created"] = rec.get("issues_created")
    out["stale_reasons"] = stale_reasons(rec)
    return out


def cmd_list(a) -> list:
    if not STATE_DIR.exists():
        return []
    rows = []
    for p in sorted(STATE_DIR.glob("IG-*.json")):
        r = json.loads(p.read_text())
        if a.repo and r["repo"]["path"] != str(Path(a.repo).resolve()):
            continue
        rows.append({"audit_id": r["audit_id"], "state": r["state"], "request": r["request"][:60],
                     "updated_at": r.get("updated_at")})
    return rows


ISSUE_CANDIDATES = [".claude/commands/issue.md", ".cursor/commands/issue.md", ".codex/prompts/issue.md",
                    ".agents/skills/issue/SKILL.md"]


def resolve_issue(repo: str) -> dict:
    """既存 /issue の手順書を、リポジトリ固有 → グローバルの順に探す。"""
    root = Path(git(repo, "rev-parse", "--show-toplevel") or repo)
    for base, scope in ((root, "project"), (Path.home(), "global")):
        for rel in ISSUE_CANDIDATES:
            p = base / rel
            if p.exists():
                return {"scope": scope, "path": str(p)}
    return {"scope": None, "path": None}


def cmd_resolve_issue(a) -> dict:
    return resolve_issue(a.repo)


def cmd_doctor(a) -> dict:
    home = Path.home()
    skill = home / ".agents/skills/issue-gate"
    claude_link = home / ".claude/skills/issue-gate"
    checks = {
        "skill_source": skill.joinpath("SKILL.md").exists(),
        "claude_link": claude_link.is_symlink() and claude_link.resolve() == skill.resolve(),
        "codex_reads_~/.agents/skills": shutil.which("codex") is not None,
        "cursor_reads_~/.agents/skills": Path("/Applications/Cursor.app").exists() or shutil.which("cursor-agent") is not None,
        "codex_duplicate_link": (home / ".codex/skills/issue-gate").exists(),
        "cursor_duplicate_link": (home / ".cursor/skills/issue-gate").exists(),
        "state_dir_writable": os.access(HOME, os.W_OK) if HOME.exists() else False,
        "mmdc": shutil.which("mmdc"),
        "gh": shutil.which("gh"),
        "issue_command": resolve_issue(a.repo),
    }
    return checks


def main(argv=None) -> int:
    p = argparse.ArgumentParser(prog="gate.py")
    sub = p.add_subparsers(dest="cmd", required=True)

    s = sub.add_parser("init"); s.add_argument("--repo", default="."); s.add_argument("--request", required=True)
    s.add_argument("--ai", default="unknown"); s.add_argument("--level", default="AUTO"); s.add_argument("--mode", default="full")
    s = sub.add_parser("set-state"); s.add_argument("id"); s.add_argument("state"); s.add_argument("--note"); s.add_argument("--verdict")
    s = sub.add_parser("record"); s.add_argument("id"); s.add_argument("--key", required=True); s.add_argument("--json", required=True)
    s = sub.add_parser("hash-docs"); s.add_argument("id"); s.add_argument("files", nargs="+")
    s = sub.add_parser("check-stale"); s.add_argument("id")
    s = sub.add_parser("propose"); s.add_argument("id"); s.add_argument("--payload", required=True)
    s = sub.add_parser("approve"); s.add_argument("id"); s.add_argument("--payload-hash", required=True)
    s.add_argument("--evidence", required=True); s.add_argument("--accept-stale", action="store_true")
    s = sub.add_parser("begin-create"); s.add_argument("id"); s.add_argument("--payload", required=True)
    s.add_argument("--retry-confirmed", action="store_true")
    s = sub.add_parser("finish-create"); s.add_argument("id"); s.add_argument("--result", choices=["ok", "partial", "failed"], required=True)
    s.add_argument("--created", help='JSON 配列 例: [{"title":"...","key":"SOCAIAGENT-1","url":"..."}]')
    s = sub.add_parser("status"); s.add_argument("id")
    s = sub.add_parser("list"); s.add_argument("--repo")
    s = sub.add_parser("resolve-issue"); s.add_argument("--repo", default=".")
    s = sub.add_parser("doctor"); s.add_argument("--repo", default=".")

    a = p.parse_args(argv)
    try:
        out = globals()["cmd_" + a.cmd.replace("-", "_")](a)
    except (GateError, json.JSONDecodeError, FileNotFoundError) as e:
        print(json.dumps({"ok": False, "error": str(e)}, ensure_ascii=False), file=sys.stderr)
        return 1
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
