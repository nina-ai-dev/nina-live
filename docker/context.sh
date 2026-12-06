#!/usr/bin/env bash
# docker/context.sh OUT: the Docker context of Nina's persona, from this checkout and, beside it, nina-narratives (her
# rules: workspaces/persona), nina-ha-integration (her screens only: ha-ui/www/nina) and metis-lang (METIS_LANG_DIR).
# The same script makes the release's and a local one. It refuses a home map that is not empty, and keys.
set -euo pipefail
cd "$(dirname "$0")/.."; L=$PWD; UP=$(cd .. && pwd); OUT=${1:?context.sh OUT}
export METIS_LANG_DIR="${METIS_LANG_DIR:-$UP/perotheia-packages/metis-lang}" GOWORK=off
RULES=${NINA_NARRATIVES:-$UP/nina-narratives}; UI=${NINA_UI:-$UP/nina-ha-integration/ha-ui/www/nina}; METISC=$METIS_LANG_DIR/src/metisc
RT=$METIS_LANG_DIR/runtime/build
[ -f "$RT/CMakeCache.txt" ] || cmake -S "$METIS_LANG_DIR/runtime" -B "$RT" > /dev/null
[ -f "$RT/libmetis_rt.so.0" ] || cmake --build "$RT" --target metis_rt -j4 > /dev/null
[ ! -e "$OUT" ] || { echo "$OUT is there already" >&2; exit 1; }
O=$OUT/rootfs/opt/nina; mkdir -p "$O"/{bin,lib,etc,prompts,catalog/world}
export CGO_CFLAGS="-I$METIS_LANG_DIR/runtime/c" CGO_LDFLAGS="-L$RT -lmetis_rt"
go build -trimpath -ldflags "-s -w -r /opt/nina/lib" -o "$O/bin/nina" ./cmd/nina
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$O/bin/nina-plugin" ./cmd/nina-plugin
if go list -deps ./cmd/nina ./cmd/nina-plugin | grep -E 'go\.mau\.fi|libsignal|whatsmeow|nina-(ha|google|communication)-plugin'; then
  echo "a plugin's code, or a GPL library, is linked into the persona" >&2; exit 1; fi
case $(go env GOARCH) in amd64) TRIPLE=x86_64-unknown-linux-gnu ;; arm64) TRIPLE=aarch64-unknown-linux-gnu ;; # a Pi 4 builds its own
  *) echo "no sherpa-onnx libraries for $(go env GOARCH)" >&2; exit 1 ;; esac
SH=$(go list -m -f '{{.Dir}}' github.com/k2-fsa/sherpa-onnx-go-linux); SO=$SH/lib/$TRIPLE
cp -L "$SO/libsherpa-onnx-c-api.so" "$SO/libonnxruntime.so" "$RT/libmetis_rt.so.0" "$O/lib/"
W=$RULES/workspaces/persona/domains; rm -rf "$W/build"
(cd "$W" && METIS_HOME="$RULES" "$METISC" build . | grep '^image')
v=$(cat "$W/image.golden"); [ -d "$W/build/persona.image.v-$v" ] && [ "$(ls -d "$W"/build/*.image.v-* | wc -l)" = 1 ] || {
  echo "the persona's image is not its golden ($v)" >&2; exit 1; }
cp -rL "$W" "$O/catalog/domains"; find "$O/catalog/domains" -type d \( -name records -o -name sim \) -prune -exec rm -rf {} +
# her ontology: the gate of every composition with intent cards (without it she does not start, core b24358a): inside
# the catalog's domains, where core.ontologyOf looks first
[ -f "$RULES/ontology/ontology.llp" ] || { echo "context: no ontology at $RULES/ontology" >&2; exit 1; }
mkdir -p "$O/catalog/domains/ontology" && cp -rL "$RULES/ontology/." "$O/catalog/domains/ontology/"
cp catalog/character.yaml catalog/persona.yaml "$O/catalog/"; cp docker/home.map.json "$O/catalog/world/"
python3 - "$O/catalog/world/home.map.json" <<'E'
import json, sys
m = json.load(open(sys.argv[1]))
bad = [k for k in ('rooms', 'lights', 'units', 'tvs', 'ir', 'unnamed', 'radar', 'thermometers') if m.get(k)]
sys.exit('the home map is not empty: %s' % bad if bad else 0)
E
cp prompts/nina.md prompts/voice.md prompts/premises.md "$O/prompts/"; cp docker/nina.yaml docker/dialogue.yaml "$O/etc/"; cp docker/entrypoint.sh "$O/bin/"
cp -rL "$UI" "$O/ui"; cp LICENSE docker/THIRD-PARTY.md "$O/"; cp docker/Dockerfile "$OUT/"
{ echo "nina-live $(git rev-parse HEAD)"; for d in "$RULES" "$(dirname "$UI")" "$METIS_LANG_DIR"; do echo "$(basename "$(git -C "$d" rev-parse --show-toplevel)") $(git -C "$d" rev-parse HEAD)"; done
  echo "persona image $v"; go list -m -f '{{.Path}} {{.Version}}' github.com/nina-ai-dev/fsttm-live github.com/metis-lang-dev/metis-runtime github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go; } > "$O/VERSIONS"
chmod -R a+rX "$OUT/rootfs"; chmod 755 "$O"/bin/*
if grep -rIlE 'AIza[0-9A-Za-z_-]{30}|sk-or-v1-[0-9a-f]{20}|-----BEGIN [A-Z ]*PRIVATE KEY' "$OUT"; then echo "a key is in the context" >&2; exit 1; fi
if [ -z "${CI:-}" ]; then echo "a LOCAL context: image.lock and the program's library path name this computer's folders. Never publish it."; fi
cat "$O/VERSIONS"
