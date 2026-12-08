#!/usr/bin/env bash
# assemble.sh: one persona's plugin bundle from its head folder (step 5).
#   assemble.sh HEAD_DIR OUT_DIR
# HEAD_DIR: face/{neutral,talk-a,talk-b,blink,smile,depth}.webp, persona.md, temperament.yaml, voice.yaml (default:,
# alternative:), wake/<name>.onnx + wake/wake.yaml, and bundle.env: SAID (the spoken name), CREDIT (the card's corner
# line, e.g. "Elio · MODEL 07 · #slopcore · AI-generated") and TERMS (the dossier's source.md, whose "## Usage terms"
# section is copied verbatim into CREDIT.md).
set -eu
h=$(cd "${1:?HEAD_DIR}" && pwd); out=${2:?OUT_DIR}; n=$(basename "$h")
. "$h/bundle.env"; : "${SAID:?}" "${CREDIT:?}" "${TERMS:?}"
b=$out/persona-$n; rm -rf "$b"; mkdir -p "$b/face" "$b/wake"
for f in neutral talk-a talk-b blink smile depth; do cp "$h/face/$f.webp" "$b/face/"; done
cp "$h/persona.md" "$h/temperament.yaml" "$b/"; cp "$h/wake/$n.onnx" "$h/wake/wake.yaml" "$b/wake/"
dv=$(sed -n 's/^default: *\([A-Za-z]*\).*/\1/p' "$h/voice.yaml"); av=$(sed -n 's/^alternative: *\([A-Za-z]*\).*/\1/p' "$h/voice.yaml")
printf 'name: persona-%s\ntitle: %s\nversion: 0.1.0\nkind: persona\nprovides: {persona: %s}\n' "$n" "$SAID" "$n" > "$b/plugin.yaml"
cat > "$b/persona.yaml" <<Y
name: $n
said: $SAID
stands_in: true
names: [$SAID]
voice: {default: $dv, alternative: $av}
character: persona.md
temperament: temperament.yaml
face: face
wake: wake/wake.yaml
credit: "$CREDIT"
Y
{ echo "# Credit and terms: $SAID"; echo; echo "$CREDIT"; echo; echo "An AI-generated fictional character; not a real person. The frames in face/ were regenerated for this bundle."; echo; awk '/^## Usage terms/{p=1} p&&/^## /&&!/^## Usage terms/{exit} p' "$TERMS"; } > "$b/CREDIT.md"
echo "$n: $(find "$b" -type f | wc -l) files, $(du -sh "$b" | cut -f1), terms lines $(wc -l < "$b/CREDIT.md")"
