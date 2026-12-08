#!/usr/bin/env bash
# link.sh: make Nina's skill visible to Claude Code (and Codex): one symlink, nina -> skills/nina, in each skills
# folder. Its sub-skills (skills/nina/<sub>/GUIDE.md) are read on demand, so they take no room in the skill list.
# Old per-skill links (nina-*, acasa-*: before 2026-12-08) are removed when they are links.
#   skills/link.sh                         → ~/.claude/skills and, when there, ~/.codex/skills
#   CLAUDE_SKILLS=DIR skills/link.sh       → DIR only
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
dests=${CLAUDE_SKILLS:-"$HOME/.claude/skills $( [ -d "$HOME/.codex/skills" ] && echo "$HOME/.codex/skills")"}
for dest in $dests; do
  mkdir -p "$dest"
  for old in "$dest"/nina-* "$dest"/acasa-*; do
    [ -L "$old" ] && { rm "$old"; echo "removed old link $old"; }
  done
  for d in "$here"/*/; do
    [ -f "$d/SKILL.md" ] || continue
    n=$(basename "$d")
    if [ -e "$dest/$n" ] && [ ! -L "$dest/$n" ]; then echo "skip $n: $dest/$n exists and is not a link" >&2; continue; fi
    ln -sfn "${d%/}" "$dest/$n"
    echo "$dest/$n -> ${d%/}"
  done
done
