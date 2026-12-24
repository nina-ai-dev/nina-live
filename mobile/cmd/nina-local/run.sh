#!/usr/bin/env bash
# Nina Pocket's persona on a desktop (PROTOTYPE s-5621d2ba): her keyless setup in a desktop browser.
#
#   run.sh prepare DIR   her files under DIR (the phone's assets, as build.sh puts them; no Gemini key)
#   run.sh start DIR     build and start her in the background (log: DIR/nina-local.log, pid: DIR/nina-local.pid)
#   run.sh stop DIR      stop her
#   run.sh state DIR     her setup's state from her panel (/api/setup)
#
# Env: REPO_ROOT (the checkouts beside this nina-live: nina-kiosk (her screens), nina-pocket, the plugins; default: ../../..; this nina-live
# with its built catalog image),
# METIS_LANG_DIR (the runtime library), NINA_SIGNIN_JSON (Nina's Desktop sign-in client: copied 0600 into DIR),
# PANEL_PORT (default 18870). Her sign-in's loopback is the plugin's: port 8765.
# Isolated: HOME is DIR for her; no microphone (audio.device none), no sound (prefs voice off, audio.out a sink that
# is not there); nothing of the machine's own Nina (~/.config/nina, ~/.config/fsttm, ~/.local/share/nina) is used.
# NINA_LOCAL_MIC, NINA_LOCAL_OUT (prepare): a microphone and a sound for her after all (e.g. pulse:nina_ec_source,
# pulse:nina_ec_sink: the machine's own Nina's, echo cancelled), her mic and voice on: her Qt app's profiles beside
# the machine's Nina, who is told aside while a profile's window is in front (the user, 2026-12-21: "window in front
# gets it"; her Qt app's --house); with them her wake word and stop words (fsttm-live's models, FSTTM_LIVE).
set -euo pipefail
cmd=${1:?prepare|start|stop|state}; dir=${2:?DIR}
# mod: nina-live's mobile/ (the app's package, its own module); NINA: the nina-live it is in; the phone's plugin files
# (plugin/: the Android plugin's manifest, intents, web) are nina-pocket's, beside it (POCKET)
here=$(cd "$(dirname "$0")" && pwd); mod=$(cd "$here/../.." && pwd); NINA=$(cd "$mod/.." && pwd)
REPO_ROOT=${REPO_ROOT:-$(cd "$NINA/.." && pwd)}
pocket=${POCKET:-$REPO_ROOT/nina-pocket}
PANEL_PORT=${PANEL_PORT:-18870}
mkdir -p "$dir"; dir=$(cd "$dir" && pwd)

case $cmd in
prepare)
  gold="v-$(cat "$NINA/catalog/domains/image.golden")"
  [ -d "$NINA/catalog/domains/build/home.image.$gold" ] || { echo "no catalog image $gold in $NINA (build.sh builds it)" >&2; exit 1; }
  rm -rf "$dir/catalog" "$dir/nina-ui" "$dir/plugins"
  mkdir -p "$dir/nina" "$dir/.config/nina" "$dir/.config/fsttm" "$dir/.local/share/nina"
  cp -rL "$NINA/catalog" "$dir/catalog"; rm -rf "$dir/catalog/tests" "$dir/catalog/deploy"
  for old in "$dir"/catalog/domains/build/home.image.v-*; do [ "$old" = "$dir/catalog/domains/build/home.image.$gold" ] || rm -rf "$old"; done
  cp "$mod/home.map.json" "$dir/catalog/world/home.map.json"
  # her ontology, inside the catalog's domains as the phone's build puts it (nina-pocket build.sh; core.ontologyOf looks
  # there first): the gate of every composition with intent cards, without which she does not start (nina-live b24358a;
  # her Qt app's first profile, 2026-12-21: "no ontology for the catalog's cards"). On a desktop it is beside the
  # narratives' devices that catalog/domains links to
  ont="$(cd -P "$NINA/catalog/domains" && cd .. && pwd)/ontology"
  [ -f "$ont/ontology.llp" ] || { echo "no ontology beside $NINA/catalog/domains (her start refuses a catalog with intent cards without it)" >&2; exit 1; }
  mkdir -p "$dir/catalog/domains/ontology" && cp -rL "$ont/." "$dir/catalog/domains/ontology/"
  cp "$mod/nina.yaml" "$dir/nina/nina.yaml"
  # her prompts and her own persona are nina-core's since the split (22 December 2026; they were this repository's,
  # and prepare failed on a clean checkout: claudia, 24 December): taken from the nina-core this module is built with
  # (the module cache; its files are read-only, so they are installed 0644), or from NINA_CORE, a checkout
  core=${NINA_CORE:-$(cd "$mod" && GOWORK=off GOFLAGS=-mod=mod go list -m -f '{{.Dir}}' github.com/nina-ai-dev/nina-core)}
  [ -f "$core/prompts/voice.md" ] && [ -f "$core/personas/nina/persona.md" ] || { echo "no prompts and persona of hers in nina-core at '$core' (NINA_CORE names a checkout)" >&2; exit 1; }
  install -m 0644 "$core/prompts/voice.md" "$core/prompts/premises.md" "$dir/nina/"
  install -m 0644 "$core/personas/nina/persona.md" "$dir/nina/nina.md" # her character: her persona plugin's
  cp -rL "$REPO_ROOT/nina-kiosk/ha-ui/www/nina" "$dir/nina-ui"
  # her plugins as the phone's build ships them (nina-pocket build.sh): plugin.yaml, its adapter, its web, and its WASM
  # module (plugin.yaml's module: wasm:, built from its cmd/*-module with this Go) in bin/; without the module it is not
  # started ("no nina-google.wasm in its bin/", her Qt app's first profile, 2026-12-21)
  for p in nina-google-plugin nina-ha-plugin; do
    [ -f "$REPO_ROOT/$p/plugin.yaml" ] || continue
    mkdir -p "$dir/plugins/$p" && cp "$REPO_ROOT/$p/plugin.yaml" "$dir/plugins/$p/"
    [ ! -f "$REPO_ROOT/$p/ontology.yaml" ] || cp "$REPO_ROOT/$p/ontology.yaml" "$dir/plugins/$p/"
    [ -d "$REPO_ROOT/$p/web" ] && cp -r "$REPO_ROOT/$p/web" "$dir/plugins/$p/"
    wasm=$(sed -n '/^module:/,/^[^ #]/s/^  wasm: *\([A-Za-z0-9._-]*\.wasm\).*/\1/p' "$REPO_ROOT/$p/plugin.yaml" | head -1 || true)
    cmd=$(cd "$REPO_ROOT/$p" && ls -d cmd/*-module 2>/dev/null | head -1 || true)
    [ -n "$wasm" ] && [ -n "$cmd" ] || continue
    mkdir -p "$dir/plugins/$p/bin"
    (cd "$REPO_ROOT/$p" && GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 GOFLAGS="-mod=readonly -buildvcs=false" GOWORK=off go build \
       -buildmode=c-shared -trimpath -ldflags "-s -w -buildid=" -o "$dir/plugins/$p/bin/$wasm" "./$cmd") ||
      { echo "$p: its module $wasm did not build" >&2; exit 1; }
  done
  mkdir -p "$dir/plugins/nina-android" && cp -r "$pocket/plugin/plugin.yaml" "$pocket/plugin/intents.json" "$pocket/plugin/web" "$dir/plugins/nina-android/"
  # the phone's dialogue.yaml for a desktop: no microphone, no sound, her panel on PANEL_PORT, no local models
  audio=(-e 's|^  device: none.*|  device: none # no microphone (nina-local)\n  out: "pulse:nina-local-no-sink" # no sound: a sink that is not there|'
         -e 's|^  mic: true|  mic: false|' -e 's|^  voice: true|  voice: false|')
  wake=(-e 's|^    pref: local|    pref: "" # no wake word model here: the mode alone|')
  if [ -n "${NINA_LOCAL_MIC:-}" ]; then # a microphone and a sound of this machine's after all (NINA_LOCAL_MIC, NINA_LOCAL_OUT)
    audio=(-e "s|^  device: none.*|  device: \"$NINA_LOCAL_MIC\" # this machine's (NINA_LOCAL_MIC)\n  out: \"${NINA_LOCAL_OUT:?NINA_LOCAL_OUT with NINA_LOCAL_MIC}\" # (NINA_LOCAL_OUT)|")
    # and her wake word and stop words, as on the phone (the user, 2026-12-21: "wake word is not working"): the models
    # are fsttm-live's (FSTTM_LIVE, default beside this nina-live), at ~/models/oww under her HOME (DIR)
    oww=${FSTTM_LIVE:-$REPO_ROOT/fsttm-live}/models/oww
    [ -f "$oww/nina.onnx" ] || { echo "$oww: no wake word models (FSTTM_LIVE)" >&2; exit 1; }
    mkdir -p "$dir/models/oww" && cp "$oww"/*.onnx "$dir/models/oww/"
    wake=()
  fi
  sed -e "s|addr: \"127.0.0.1:8770\"|addr: \"127.0.0.1:$PANEL_PORT\"|" "${audio[@]}" \
      -e 's|^    pref: true|    pref: false|' ${wake[@]+"${wake[@]}"} \
      "$mod/android.yaml" > "$dir/nina/dialogue.yaml"
  grep -q "127.0.0.1:$PANEL_PORT" "$dir/nina/dialogue.yaml" || { echo "dialogue.yaml: the panel's address not set" >&2; exit 1; }
  if [ -n "${NINA_SIGNIN_JSON:-}" ]; then install -m 600 "$NINA_SIGNIN_JSON" "$dir/nina/nina-signin-desktop.json"; fi
  rm -f "$dir/.config/fsttm/gemini.key" "$dir/.config/fsttm/gemini-tasks.key"   # no Gemini key: her setup mode
  [ "${FRESH:-}" = 1 ] && rm -rf "$dir/.local/share/nina" "$dir/.config/nina"/google-token.json*   # FRESH=1: her memory and sign-in forgotten
  echo "prepared $dir"
  ;;
start)
  [ -f "$dir/nina/nina.yaml" ] || { echo "run.sh prepare $dir first" >&2; exit 1; }
  ML=${METIS_LANG_DIR:?METIS_LANG_DIR}
  mkdir -p "$dir/bin"
  (cd "$mod" && CGO_CFLAGS="-I$ML/runtime/c" CGO_LDFLAGS="-L$ML/runtime/build -Wl,-rpath,$ML/runtime/build" \
    GOWORK=off go build -tags grpc -o "$dir/bin/nina-local" ./cmd/nina-local) # gRPC: her Qt app talks to her only there
  if [ -f "$dir/nina-local.pid" ] && kill -0 "$(cat "$dir/nina-local.pid")" 2>/dev/null; then echo "running: $(cat "$dir/nina-local.pid")"; exit 0; fi
  cd "$dir"
  nohup "$dir/bin/nina-local" -home "$dir" >> "$dir/nina-local.log" 2>&1 < /dev/null &   # $!: her own pid (a restart execs in place)
  echo $! > "$dir/nina-local.pid"; echo "started: pid $(cat "$dir/nina-local.pid"), log $dir/nina-local.log, panel http://localhost:$PANEL_PORT/nina/setup.html"
  ;;
stop)
  if [ -f "$dir/nina-local.pid" ]; then
    pid=$(cat "$dir/nina-local.pid")
    if kill "$pid" 2>/dev/null; then
      for _ in $(seq 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
      kill -0 "$pid" 2>/dev/null && kill -9 "$pid"
      echo "stopped $pid"
    fi
    rm -f "$dir/nina-local.pid"
  fi
  ;;
state)
  curl -fsS "http://127.0.0.1:$PANEL_PORT/api/setup"; echo
  ;;
*) echo "prepare|start|stop|state" >&2; exit 2 ;;
esac
