#!/usr/bin/env bash
# edits.sh: the talking head's four frames of each chosen neutral.png, as edits (never new generations), by
# Codex's image generation (step 3.2; as nina-live design/tools/codex-frames.sh).
#   edits.sh DIR...    each DIR: neutral.png (the maintainer's pick) and keep.txt, the persona's own marks that
#                      must not move, in one line ("her copper waves exactly as they fall, the deep side part...")
set -u
[ $# -gt 0 ] || { echo "usage: edits.sh DIR..." >&2; exit 2; }
declare -A W=(
 [talk-a]="the lips slightly parted, as if in the middle of a soft word"
 [talk-b]="the mouth open a little wider in the middle of a word, the upper teeth just visible and not bright"
 [blink]="the eyes fully closed, the lids relaxed, as in a blink"
 [smile]="a small warm smile with the mouth closed, the eyes a little warmer"
)
for d in "$@"; do
  d=$(cd "$d" && pwd); name=$(basename "$d")
  [ -f "$d/neutral.png" ] && [ -f "$d/keep.txt" ] || { echo "== $name: needs neutral.png and keep.txt" >&2; continue; }
  todo=""; for f in talk-a talk-b blink smile; do [ -f "$d/$f.png" ] || todo="$todo $f"; done
  [ -z "$todo" ] && { echo "== $name: complete"; continue; }
  echo "== $name:$todo ($(date +%T))"
  list=""; for f in $todo; do list="$list
- $f.png: ${W[$f]}"; done
  codex exec --skip-git-repo-check -i "$d/neutral.png" -s workspace-write -C "$d" "You are making animation frames of one portrait for a talking head. The attached image is neutral.png in this folder.

For each frame below, use your image generation tool to make an EDIT of the attached image: the same picture, the same person, the same framing and size; only the change named. Keep everything else exactly as it is: the same photograph, light, colours and background, the head at exactly the same position, size and angle, $(cat "$d/keep.txt"), the shoulders and clothes. Do not move, redraw, restyle or mirror anything else. No text, no letters, no logos.

Make each frame separately. After each one, copy the generated PNG from ~/.codex/generated_images into this folder under the frame's file name (overwrite nothing else), then go on to the next.

Frames (file name: what changes):$list

When all are saved, list the files you wrote with their pixel sizes (use the 'file' command). Do not edit any other file." 2>&1 | tail -12
done
