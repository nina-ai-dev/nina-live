#!/usr/bin/env bash
# packaging/tree.sh OPT: Nina's /opt/nina tree (nina-core's: packaging/deb/build.sh packages it), from this checkout
# and, beside it, nina-narratives (her rules: workspaces/persona), nina-kiosk (her screens only: ha-ui/www/nina) and
# metis-lang (METIS_LANG_DIR). Built on the machine of its architecture (amd64, arm64: the release's runners). The same
# script makes the release's and a local one. Her personality plugin, beside them too (nina-personality-plugin), ships in
# plugins/personality, and Google (nina-google-plugin) in plugins/nina-google-plugin. It refuses a home map that is not empty, and keys. (It was
# docker/context.sh: Nina has no Docker image since 2026-12-10, the user: nina-core and the kiosk script instead.)
set -euo pipefail
cd "$(dirname "$0")/.."; L=$PWD; UP=$(cd .. && pwd); O=${1:?tree.sh OPT}
export METIS_LANG_DIR="${METIS_LANG_DIR:-$UP/perotheia-packages/metis-lang}" GOWORK=off
RULES=${NINA_NARRATIVES:-$UP/nina-narratives}; UI=${NINA_UI:-$UP/nina-kiosk/ha-ui/www/nina}; METISC=$METIS_LANG_DIR/src/metisc
PERSONALITY=${NINA_PERSONALITY:-$UP/nina-personality-plugin}   # her personality: the plugin she ships (nina.yaml shipped: true)
GOOGLE=${NINA_GOOGLE_PLUGIN:-$UP/nina-google-plugin}   # Google: shipped too (the user, 2026-12-20: "ship Google as default")
RT=$METIS_LANG_DIR/runtime/build
[ -f "$RT/CMakeCache.txt" ] || cmake -S "$METIS_LANG_DIR/runtime" -B "$RT" > /dev/null
[ -f "$RT/libmetis_rt.so.0" ] || cmake --build "$RT" --target metis_rt -j4 > /dev/null
[ ! -e "$O" ] || { echo "$O is there already" >&2; exit 1; }
mkdir -p "$O"/{bin,lib,prompts,catalog/world}
export CGO_CFLAGS="-I$METIS_LANG_DIR/runtime/c" CGO_LDFLAGS="-L$RT -lmetis_rt"
go build -trimpath -ldflags "-s -w -r /opt/nina/lib" -o "$O/bin/nina" ./cmd/nina
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$O/bin/nina-plugin" ./cmd/nina-plugin
# her presence radar (an LD2410C on a Pi's UART): fsttm-live's cmd/radar at go.mod's pin (nina-radard.service runs it)
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$O/bin/nina-radard" github.com/nina-ai-dev/fsttm-live/cmd/radar
# her binary holds no plugin's code and no WhatsApp client (whatsmeow: the communication plugin's, a WASM module).
# go.mau.fi/libsignal (GPL-3.0) is hers by design: nina-live is GPL-3.0 since 2026-12-08 and her Signal sessions are
# wire/signal's (docs/design/messaging-layer.md, Q1); the user, 2026-12-10: the guard follows the licence. Any other
# go.mau.fi module (whatsmeow's own) is still refused.
if go list -deps ./cmd/nina ./cmd/nina-plugin github.com/nina-ai-dev/fsttm-live/cmd/radar | grep -vE '^go\.mau\.fi/libsignal(/|$)' | grep -E 'go\.mau\.fi|whatsmeow|nina-(ha|google|communication)-plugin'; then
  echo "a plugin's code, or a WhatsApp client, is linked into the persona" >&2; exit 1; fi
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
# her personality (the user, 2026-12-19: "keep personality into plugin. is default into Nina and can be upgraded"):
# the plugin as its commit has it (its shipped image built; a later install from her marketplace runs in its place,
# app/plugins.go Shipped). Its ontology link (for its own certify.sh) is left out: a machine reads the image's lock.
# Refused when its image's ontology is not her core image's, unit for unit: she would disable her plugins at start
# (app/binding.go sameOntology), so the two pins move together.
mkdir -p "$O/plugins/personality"; git -C "$PERSONALITY" archive HEAD | tar -x -C "$O/plugins/personality"
rm -f "$O/plugins/personality/domains/ontology"
python3 - "$O/catalog/domains/build/persona.image.v-$v/image.lock" "$O"/plugins/personality/domains/build/*.image.v-*/image.lock <<'E'
import json, sys
def keys(path):
    out = {}
    for m in json.load(open(path))['members'].values():
        for inc in m.get('includes', []):
            i = inc['path'].rfind('/ontology/')
            if i >= 0:
                out[inc['path'][i + len('/ontology/'):]] = inc['key']
    return out
hers, theirs = keys(sys.argv[1]), keys(sys.argv[2])
differ = sorted(u for u in theirs if hers.get(u) != theirs[u])
if not theirs or differ:
    sys.exit('her personality plugin\'s image is of another ontology than hers: %s' % (differ[:4] or 'none recorded'))
E
# Google (the user, 2026-12-20: "ship Google as default"), as the Pocket ships it (nina-pocket build.sh): its
# plugin.yaml, its adapter, its web part and its WASM module built here (wasip1; reproducible: -trimpath, no build id,
# no VCS stamp), in plugins/nina-google-plugin; a later version from her marketplace runs in its place.
[ -f "$GOOGLE/plugin.yaml" ] || { echo "no nina-google-plugin beside ($GOOGLE): Google would be missing" >&2; exit 1; }
G=$O/plugins/nina-google-plugin; mkdir -p "$G/bin"; cp "$GOOGLE/plugin.yaml" "$G/"
[ ! -f "$GOOGLE/ontology.yaml" ] || cp "$GOOGLE/ontology.yaml" "$G/"
[ ! -d "$GOOGLE/web" ] || cp -r "$GOOGLE/web" "$G/"
wasm=$(sed -n '/^module:/,/^[^ #]/s/^  wasm: *\([A-Za-z0-9._-]*\.wasm\).*/\1/p' "$GOOGLE/plugin.yaml" | head -1)
cmd=$(cd "$GOOGLE" && ls -d cmd/*-module | head -1)
[ -n "$wasm" ] && [ -n "$cmd" ] || { echo "nina-google-plugin: no module (wasm $wasm, cmd $cmd)" >&2; exit 1; }
(cd "$GOOGLE" && GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 GOFLAGS="-mod=readonly -buildvcs=false" go build -buildmode=c-shared -trimpath \
   -ldflags "-s -w -buildid=" -o "$G/bin/$wasm" "./$cmd")
cp catalog/character.yaml catalog/persona.yaml "$O/catalog/"; cp packaging/home.map.json "$O/catalog/world/"
python3 - "$O/catalog/world/home.map.json" <<'E'
import json, sys
m = json.load(open(sys.argv[1]))
bad = [k for k in ('rooms', 'lights', 'units', 'tvs', 'ir', 'unnamed', 'radar', 'thermometers') if m.get(k)]
sys.exit('the home map is not empty: %s' % bad if bad else 0)
E
# her prompts and her persona plugin are nina-core's, at the version go.mod pins (nina-split step 6, 2026-12-22); the
# module cache's copies are read-only, so the tree's get write permission back for the next build's rm
go mod download github.com/nina-ai-dev/nina-core; CORE=$(go list -m -f '{{.Dir}}' github.com/nina-ai-dev/nina-core)
[ -f "$CORE/prompts/voice.md" ] && [ -f "$CORE/personas/nina/persona.md" ] || { echo "nina-core's prompts/ or personas/nina: not in $CORE" >&2; exit 1; }
cp "$CORE/prompts/voice.md" "$CORE/prompts/premises.md" "$O/prompts/"
mkdir -p "$O/personas"; cp -r "$CORE/personas/nina" "$O/personas/" # Nina herself: her persona plugin (the user, 2026-12-14)
chmod -R u+w "$O/prompts" "$O/personas"
cp -rL "$UI" "$O/ui"; cp LICENSE packaging/THIRD-PARTY.md "$O/"
{ echo "nina-live $(git rev-parse HEAD)"; for d in "$RULES" "$(dirname "$UI")" "$METIS_LANG_DIR" "$PERSONALITY" "$GOOGLE"; do echo "$(basename "$(git -C "$d" rev-parse --show-toplevel)") $(git -C "$d" rev-parse HEAD)"; done
  echo "persona image $v"; go list -m -f '{{.Path}} {{.Version}}' github.com/nina-ai-dev/nina-core github.com/nina-ai-dev/fsttm-live github.com/metis-lang-dev/metis-runtime github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go; } > "$O/VERSIONS"
chmod -R a+rX "$O"; chmod 755 "$O"/bin/*
if grep -rIlE 'AIza[0-9A-Za-z_-]{30}|sk-or-v1-[0-9a-f]{20}|-----BEGIN [A-Z ]*PRIVATE KEY' "$O"; then echo "a key is in the tree" >&2; exit 1; fi
if [ -z "${CI:-}" ]; then echo "a LOCAL tree: image.lock names this computer's folders. Never publish it."; fi
cat "$O/VERSIONS"
