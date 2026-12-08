#!/usr/bin/env bash
# issue-gate の登録を外す。監査記録（~/.config/agent-governance）は消さない。
#   uninstall.sh          … Claude Code の symlink だけ外す（スキル本体は残す＝Codex/Cursor からは見える）
#   uninstall.sh --purge  … スキル本体も backups へ退避して外す（削除はしない）
set -euo pipefail

SRC="$HOME/.agents/skills/issue-gate"
GOV="${AGENT_GOVERNANCE_HOME:-$HOME/.config/agent-governance}"
LINK="$HOME/.claude/skills/issue-gate"

if [[ -L "$LINK" ]]; then rm "$LINK"; echo "removed: $LINK"; fi

# 退避前のバックアップがあれば戻す
last="$(ls -1d "$GOV"/backups/claude-skill-issue-gate.* 2>/dev/null | tail -n 1 || true)"
if [[ -n "$last" && ! -e "$LINK" ]]; then mv "$last" "$LINK"; echo "restored: $last -> $LINK"; fi

if [[ "${1:-}" == "--purge" && -d "$SRC" ]]; then
  mkdir -p "$GOV/backups"
  dest="$GOV/backups/issue-gate-skill.$(date +%Y%m%d-%H%M%S)"
  mv "$SRC" "$dest"
  echo "moved: $SRC -> $dest（Codex/Cursor からも見えなくなります）"
fi
echo "監査記録は $GOV に残しています"
