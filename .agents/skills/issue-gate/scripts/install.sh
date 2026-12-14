#!/usr/bin/env bash
# issue-gate を各 CLI から使えるようにする。何度実行しても同じ結果になる。
#
#   install.sh                 … グローバル（自分のマシンの全プロジェクト）
#     正本:        ~/.agents/skills/issue-gate   （Codex・Cursor はここを直接読む）
#     Claude Code: ~/.claude/skills/issue-gate -> ../../.agents/skills/issue-gate
#   install.sh --project <repo> … リポジトリに同梱（clone した全員が使える。commit は手動）
#     実体:        <repo>/.agents/skills/issue-gate （Codex・Cursor）
#     Claude Code: <repo>/.claude/skills/issue-gate -> ../../.agents/skills/issue-gate
#
# 状態・証跡はどちらも ~/.config/agent-governance/ に置き、リポジトリには書かない。
# Codex / Cursor 用の symlink は作らない（.agents/skills と二重に見えるため）。
set -euo pipefail

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GOV="${AGENT_GOVERNANCE_HOME:-$HOME/.config/agent-governance}"
[[ -f "$SRC/SKILL.md" ]] || { echo "error: $SRC/SKILL.md がありません" >&2; exit 1; }

# $1=リンクの場所 $2=バックアップ名
link_claude() {
  local link="$1"
  if [[ -L "$link" && "$(readlink "$link")" == "../../.agents/skills/issue-gate" ]]; then
    echo "ok: $link は設定済み"
    return
  fi
  if [[ -e "$link" || -L "$link" ]]; then
    local bk="$GOV/backups/$2.$(date +%Y%m%d-%H%M%S)"
    mkdir -p "$GOV/backups"
    mv "$link" "$bk"
    echo "backup: 既存の $link を $bk へ退避"
  fi
  mkdir -p "$(dirname "$link")"
  ln -s ../../.agents/skills/issue-gate "$link"
  echo "linked: $link"
}

if [[ "${1:-}" == "--project" ]]; then
  REPO="$(cd "${2:?--project にはリポジトリのパスが必要です}" && git rev-parse --show-toplevel)"
  DEST="$REPO/.agents/skills/issue-gate"
  if [[ "$(cd "$SRC" && pwd -P)" != "$(mkdir -p "$DEST" && cd "$DEST" && pwd -P)" ]]; then
    rsync -a --delete --exclude '__pycache__' --exclude '.DS_Store' "$SRC/" "$DEST/"
    echo "copied: $SRC -> $DEST"
  fi
  link_claude "$REPO/.claude/skills/issue-gate" "project-claude-skill-issue-gate"
  echo
  echo "次: cd $REPO && git add .agents/skills/issue-gate .claude/skills/issue-gate して commit"
  exit 0
fi

mkdir -p "$GOV/state" "$GOV/audit-logs" "$GOV/backups"
chmod +x "$SRC"/scripts/*.py "$SRC"/scripts/*.sh
link_claude "$HOME/.claude/skills/issue-gate" "claude-skill-issue-gate"

for dup in "$HOME/.codex/skills/issue-gate" "$HOME/.cursor/skills/issue-gate"; do
  [[ -e "$dup" ]] && echo "warn: $dup があると二重に表示されます（削除は手動で判断してください）"
done

python3 "$SRC/scripts/gate.py" doctor --repo "${1:-.}"
echo
echo "使い方: Claude Code / Cursor は /issue-gate、Codex は \$issue-gate"
