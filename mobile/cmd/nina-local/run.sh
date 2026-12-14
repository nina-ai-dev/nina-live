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
  cp "$mod/nina.yaml" "$dir/nina/nina.yaml"
  cp "$NINA/prompts/voice.md" "$NINA/prompts/premises.md" "$dir/nina/"; cp "$NINA/personas/nina/persona.md" "$dir/nina/nina.md" # her character: her persona plugin's
  cp -rL "$REPO_ROOT/nina-kiosk/ha-ui/www/nina" "$dir/nina-ui"
  for p in nina-google-plugin nina-ha-plugin; do
    [ -f "$REPO_ROOT/$p/plugin.yaml" ] || continue
    mkdir -p "$dir/plugins/$p" && cp "$REPO_ROOT/$p/plugin.yaml" "$dir/plugins/$p/"
    [ -d "$REPO_ROOT/$p/web" ] && cp -r "$REPO_ROOT/$p/web" "$dir/plugins/$p/"
  done
  mkdir -p "$dir/plugins/nina-android" && cp -r "$pocket/plugin/plugin.yaml" "$pocket/plugin/intents.json" "$pocket/plugin/web" "$dir/plugins/nina-android/"
  # the phone's dialogue.yaml for a desktop: no microphone, no sound, her panel on PANEL_PORT, no local models
  sed -e "s|addr: \"127.0.0.1:8770\"|addr: \"127.0.0.1:$PANEL_PORT\"|" \
      -e 's|^  device: none.*|  device: none # no microphone (nina-local)\n  out: "pulse:nina-local-no-sink" # no sound: a sink that is not there|' \
      -e 's|^  mic: true|  mic: false|' -e 's|^  voice: true|  voice: false|' \
      -e 's|^    pref: true|    pref: false|' -e 's|^    pref: local|    pref: "" # no wake word model here: the mode alone|' \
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
    GOWORK=off go build -o "$dir/bin/nina-local" ./cmd/nina-local)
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
