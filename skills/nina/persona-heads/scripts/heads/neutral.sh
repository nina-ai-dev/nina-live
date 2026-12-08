#!/usr/bin/env bash
# neutral.sh: two neutral portrait candidates for each persona folder, by Codex's image generation (step 3.1).
# The maintainer picks one by eye (it becomes neutral.png) before any edit.
#   neutral.sh DIR...    each DIR: identity.txt (the identity text) and reference images named *front*,
#                        *three-quarter*, *listening*, *sheet* (the source's own: see sources.md)
set -u
[ $# -gt 0 ] || { echo "usage: neutral.sh DIR..." >&2; exit 2; }
for d in "$@"; do
  d=$(cd "$d" && pwd); name=$(basename "$d")
  [ -f "$d/identity.txt" ] || { echo "== $name: no identity.txt" >&2; continue; }
  [ -f "$d/neutral-1.png" ] && [ -f "$d/neutral-2.png" ] && { echo "== $name: done"; continue; }
  refs=(); for f in "$d"/*front*.* "$d"/*three-quarter*.* "$d"/*listening*.* "$d"/*sheet*.*; do [ -f "$f" ] && refs+=(-i "$f"); done
  echo "== $name ($(date +%T)): ${#refs[@]} args of refs"
  codex exec --skip-git-repo-check "${refs[@]}" -s workspace-write -C "$d" "You are making the neutral portrait of one character for an animated talking head. The attached images are reference photographs of this one person (the first is the front view; a reference sheet may follow). Keep the face exactly: the same person, nothing slimmed, beautified or changed.

Who: $(cat "$d/identity.txt")

Make a single head-and-shoulders portrait: the person faces the viewer, head turned very slightly, chin level, eyes open and looking at the viewer, mouth closed and relaxed, a calm face with a little warmth in the eyes (not smiling with teeth). Vertical 4:5 frame (as close to 896x1120 as your tool allows), the head in the middle of the frame with plenty of plain, softly lit background around it on every side, the shoulders reaching the bottom edge. The same photographic style, light and finish as the references; a plain background in the references' palette. Never mirror the references: anything on one side stays on that side. Only one of the person, not a sheet or a grid; the picture fills the frame edge to edge, no border; no text, no letters, no logos, no watermark; no headset, no microphone.

Use your image generation tool twice, two separate candidates of the same instruction. After each, copy the generated PNG from ~/.codex/generated_images into this folder as neutral-1.png and then neutral-2.png (overwrite nothing else). Then list the files you wrote with their pixel sizes (use the 'file' command). Do not edit any other file." 2>&1 | tail -15
done
