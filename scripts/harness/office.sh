#!/usr/bin/env bash
# office.sh: Nina in the OFFICE on a desktop, for testing her screens and turns on localhost before the real device
# (the maintainer, 2026-12-08: "we have similar web view on localhost and Android, we better clean bugs on localhost").
# Modelled on mobile/cmd/nina-local/run.sh (the keyless Pocket on a desktop).
#
#   office.sh prepare        her files under DIR: the persona (cmd/nina) built from this nina-live, her plugins (office-worker,
#                            host, her home's provider: HOME_PROVIDER) exported from their checkouts and built, her configs, her own silent player's
#   office.sh start          start her own player (a second mpd, null output) and her (log: DIR/nina.log, pids: DIR/*.pid)
#   office.sh stop           stop her and her player (by their pid files)
#   office.sh state          her panel's /api/state, and her player's status
#   office.sh say "TEXT"     a typed turn to her (the panel's POST /api/do {"action":"type"}); prints her reply and the
#                            tools she called, from her event log in DIR
#   office.sh desk world FILE | trace | state | clock SECONDS | answered | tool NAME 'ARGS'
#                            the invented desk (DESK=fake), through her panel's plugin_call: load a world; every call
#                            since, as JSON; the world as it is now; its clock moved on; she has answered the person
#                            (what the world does after her answer counts from now); one of its tools called with no
#                            model
#   office.sh task "GOAL"    a goal straight to her task runner, past her voice (POST /api/do {"action":"task"}: TYPED=1);
#                            prints her task's tools and result as say does
#
# Env:
#   DIR             her home (default ~/nina-harness/office); she runs with HOME=DIR and nothing else of the machine's
#   REPO_ROOT       the checkouts beside this nina-live (default its parent): nina-kiosk (her screens, ha-ui/www/nina),
#                   nina-personality-plugin (the office fixture's files: its 125019b), nina-tuya-plugin, nina-host-plugin
#   OFFICE_REF, TUYA_REF, HOST_REF, KIOSK_REF, NARRATIVES_REF   what is exported from them (git refs; default origin/main
#                   each; nina-narratives: its ontology/ only, the office's link);
#                   NO_FETCH=1: their remotes are not fetched first
#   METIS_LANG_DIR  metis-lang at nina-live's pin (ci.yml PIN_METIS_LANG): its runtime (libmetis_rt) and src/metisc
#   PANEL_PORT      her panel (default 18871, 127.0.0.1 only); MPD_PORT her player (default 6611, 127.0.0.1 only)
#   CRED_KEYS       the Gemini key files copied (default ~/.config/fsttm/gemini*.key); TUYA_DATA the tuya plugin's data
#                   (default ~/.local/share/nina/plugins-data/tuya). Copied 0600 into DIR, never printed.
#   NOKEY=1         no Gemini key at all: her first run, as a fresh install's (the release check's R4); needs FAKEWEB=1,
#                   whose invented Gemini her setup's key check asks (services.gemini.endpoint): the one key it takes
#                   is fakeweb's InventedKey. Her voice and her tasks have no key: TASKS=local
#   FSTTM_SETUP_FILE  her voice's whole setup (system instruction, tool declarations) written there at each new setup
#   SAY_WAIT        seconds say waits for her reply (default 60)
#   TRAVEL=fake     also an invented travel provider (scripts/harness/faketravel: two stops, one train ~11 minutes
#                   ahead, travel's own adapter with its watch: section; held and read again, cancelled from the 2nd read)
#   DESK=fake       also an invented desk in the Google plugin's place (scripts/harness/fakedesk: its tools by their own
#                   names and adapter, answered from a world a test loads with `office.sh desk world FILE`; every call
#                   kept). She is started with -simulated-clock: from a world's load her own clock is the world's
#                   (its start, its speed, `desk clock SECONDS`), so she lives on the world's day. Not with GOOGLE=1:
#                   the two have one name, google-services
#   KITCHEN=1       also nina-kitchen-plugin's module (KITCHEN_REF, default origin/main; was nina-provisioning-plugin),
#                   with no Mealie or Grocy address on its card: its tools offered, their calls answered "not set";
#                   from 0.3.0 its own rules too (home_kitchen), pinned by its domains/PIN's package_sha256
#   OFFLINE=1       the network down for her (design/ontology/sensing-and-query.md, non-functional): every outbound
#                   HTTP(S) call of hers goes to a proxy that is not there, so her models and any cloud are out of
#                   reach; her panel, her plugins' modules and the fake home stay local. Rules and automation must
#                   still fire.
#   NARRATION=important  her notes said at that level and above while she is awake (default off: none; no sound
#                   either way, her audio goes to a sink that is not there)
#   PREMISES        which plugins the harness lists, nothing she reads: office (default: the office-worker plugin
#                   is listed, and its image, the widest, is the one she runs) or house: without it, her home's own
#                   catalog (CATALOG, default this nina-live's catalog/: its domains' image built, the ontology beside
#                   them, and its planner's sandbox when it has one), its map discovered from the home's provider
#   HOME_PROVIDER   her home's provider: tuya (default: the tuya plugin at TUYA_REF, with TUYA_DATA's account), fake (an
#                   invented studio hall, scripts/harness/fakehome: a thermometer at 22.5 °C and a light, no account), or
#                   none (no home provider at all: the office alone), or ha: a Home Assistant (nina-ha-plugin's module at
#                   HA_REF, default origin/main; HA_URL, default http://127.0.0.1:8123, and HA_TOKEN, the file of a
#                   long-lived token, default ~/.config/nina/plugins/home-assistant/token, copied 0600, never printed;
#                   its HA is the operator's: a test HA with fake devices, e.g. nina-narratives evaluation/homebench)
#   TASKS           cloud (default: Gemini, as a house's) or local: her tasks on Ollama (TASK_MODEL, default gpt-oss:20b,
#                   at OLLAMA_BASE_URL or Ollama's own address), no fallback: nothing of hers leaves the machine but her
#                   voice, which a typed task does not use
#   TYPED=1         her panel's "task" action (tasks.typed): a goal to her task runner as a person's request
#   TRACE=0         her tasks' loop not traced (default: traced, tasks.trace: each request and its answer as a task
#                   "turn" event: what was put before, her thinking, calls, tokens, time; a harness is never a house)
#   PRANA=1         also her Prana ventilation (nina-prana-plugin's module at PRANA_REF, default origin/main); its units
#                   PRANA_UNITS ("HOST=ROOM, HOST=ROOM": a fake unit on localhost for a test, never needed real ones)
#   FAKEPRANA=1     PRANA=1 with an invented unit in the kitchen (scripts/harness/fakeprana, on 127.0.0.1:FAKEPRANA_PORT,
#                   default 18891; started and stopped with her): her air member's airing and heating carried out on it,
#                   every command kept (curl 127.0.0.1:18891/fake/log). PRANA_EFFECT=ENTITY=STATE: once its fans have run
#                   PRANA_AFTER seconds (default 20) it sets that reading of the invented home (HOME_PROVIDER=fake), as the
#                   room's air would answer; none: the room does not answer. Changed between cases with no restart:
#                   curl -d '{"effect":"…","after":20}' 127.0.0.1:18891/fake/effect
#   FAKEHA=1        HOME_PROVIDER=ha over an invented Home Assistant (scripts/harness/fakeha, on 127.0.0.1:FAKEHA_PORT,
#                   default 18893; started and stopped with her): its REST API and websocket as nina-ha-plugin speaks them,
#                   over an invented apartment (fakeha/home.json: eight rooms, dimmable lights, two recuperators, TVs, a
#                   hallway siren, an armed house alarm, a window contact, the outside air on a recuperator's sensor) and
#                   an invented token of its own: never the house's Home Assistant. A service call changes the entity's
#                   state there and is pushed to her; curl 127.0.0.1:18893/fake/log (every call since the last read);
#                   curl -d '{"entity":"…","state":"…","attributes":{…}}' 127.0.0.1:18893/fake/set (a reading put in place)
#   SKILLS          the plugins that bring her an image, listed as they ship (their shipped build, which she checks
#                   against its image.golden at her start, as a machine with no compiler does): personality (the
#                   nina-personality-plugin at PERSONALITY_REF), household (nina-household-plugin at
#                   HOUSEHOLD_REF), or both, in quotes; defaults origin/main. The widest runs: household's contains
#                   personality's. With SKILLS, PREMISES defaults to house (no office fixture)
#   EMPTY_HOUSE=1   with PREMISES=house: her catalog's own map left out (DIR/catalog: its files linked, its world/ an
#                   empty house), so her rooms and devices are only what her home's providers discover: the invented
#                   home's and the invented unit's, the unit then her air member's first (u1)
#   FAKEWEB=1       the web's stand-ins (scripts/harness/fakeweb, on 127.0.0.1:FAKEWEB_PORT, default 18895; started and
#                   stopped with her): Met.no's forecast (her services.weather, at an invented place 45.0 N 21.0 E, no
#                   Open-Meteo), and a Radio Browser directory (her music.directory) whose one station, Invented FM, is
#                   ten minutes of silence served there, played into her own mpd (null output): a weather series drawn
#                   and a station played with nothing fetched from the web (the release check's R3). What was asked:
#                   curl 127.0.0.1:18895/fake/log
#   GUESTS=1        her panel guarded on the network (fsttm-live web guests): nothing without her token, this device
#                   or a guest session; her screen's QR button mints a ticket, each scan a phone's session for an hour.
#                   A phone's request on the network: curl -H "X-Forwarded-For: 192.168.1.50" (as a proxy here sends it)
#   STORE=1         her plugin store on (plugin_store: DIR/store, emptied at prepare), and nina-plugins' marketplace
#                   exported at PLUGINS_REF (default origin/main) to DIR/marketplace, for a test to add through her own
#                   screens (plugin_market_add DIR/marketplace) and install from: the release check's plugins
#                   (nina-testing plugins/RELEASE-DESIGN.md). Its plugins' modules come from their GitHub releases;
#                   with FAKEWEB=1 its search is the harness's stand-in (scripts/harness/fakesearch: nina_web_search
#                   answered by fakeweb's /search, invented results; curl 127.0.0.1:18895/fake/log shows each query), so a
#                   web question reaches her web_search with no web asked. Her search is on, as a shipped desktop's
#                   (packaging/deb): without a search plugin installed her web_search fails (T2a: nina-testing search.spec)
#                   She ends herself after an install or an uninstall: start then starts her again each time, as her
#                   service does on a house (stop ends both)
#   KEEP=1          rules.keep on (rules-run-on): what her director keeps is rebuilt from her log at a start
#   SPANS           rules.spans, how long each span of her deeds is, in minutes (rules-run-on step 3: shows_within),
#                   e.g. '{moment: 0.1, quarter: 0.33, half_hour: 0.67, hour: 1}' for a test's short ones; none: hers
#   GOOGLE=1        also her Google plugin's module (nina-google-plugin at GOOGLE_REF, default origin/main) with no
#                   settings of its own and no Google sign-in, and the YouTube key her setup keeps (YOUTUBE_KEY, a key
#                   file, default ~/.config/nina/youtube.key; copied 0600 to DIR/.config/nina/youtube.key, where her
#                   setup writes it, never printed): her screen's videos from the setup's key alone
#                   (app/pluginconfig.go withSetupKeys). A search spends that key's YouTube quota (100 units of 10,000 a day)
#   COMM=1          also her WhatsApp channel (nina-communication-plugin's module at COMM_REF, default origin/main),
#                   for linking a test number by code on her Settings card and watching the module on the host
#   WAKE            cloud (default: her name heard by the transcriber) or local: her wake word on the machine, as a house's
#                   Nina (openWakeWord, OWW_DIR: its models and nina.onnx, default fsttm-live's models/oww beside this
#                   nina-live; sherpa's spotter alongside when KWS_DIR has its model, default ~/models/sherpa-kws/…),
#                   copied into DIR. For nina-testing's live voice tests: a recording said through a remote screen
#                   (/api/audio) wakes her as a person would
#
# e.g. METIS_LANG_DIR=… OFFICE_REF=origin/office/radio-tuya HOST_REF=origin/temps/warn-stop-smooth office.sh prepare
#      office.sh start; office.sh say "Nina, play the radio."; mpc -p 6611 status; office.sh stop
#
# Isolated: no microphone (audio.device none), no sound (prefs voice off, audio.out a sink that is not there, and no
# PulseAudio reachable: she runs under env -i), no narration; her music on her own mpd with a null output, never the
# house's (6600) nor the machine's Nina (8770). Her day's routines run on that player only; still, stop her when done.
set -euo pipefail
cmd=${1:?prepare|start|stop|state|say TEXT|task GOAL}
here=$(cd "$(dirname "$0")" && pwd); NINA=$(cd "$here/../.." && pwd)
REPO_ROOT=${REPO_ROOT:-$(cd "$NINA/.." && pwd)}
DIR=${DIR:-$HOME/nina-harness/office}
PANEL_PORT=${PANEL_PORT:-18871}; MPD_PORT=${MPD_PORT:-6611}; WAKE=${WAKE:-cloud}; HOME_PROVIDER=${HOME_PROVIDER:-tuya}
PREMISES=${PREMISES:-$([ -n "${SKILLS:-}" ] && echo house || echo office)}; CATALOG=${CATALOG:-$NINA/catalog}
for s in ${SKILLS:-}; do case $s in personality|household) ;; *) echo "SKILLS: personality, household, or both" >&2; exit 2 ;; esac; done
FAKEPRANA_PORT=${FAKEPRANA_PORT:-18891}; FAKEHA_PORT=${FAKEHA_PORT:-18893}; FAKEWEB_PORT=${FAKEWEB_PORT:-18895}
if [ "${FAKEHA:-}" = 1 ]; then HOME_PROVIDER=ha; HA_URL=http://127.0.0.1:$FAKEHA_PORT; HA_TOKEN=$DIR/fakeha.token; fi
if [ "${FAKEPRANA:-}" = 1 ]; then PRANA=1; PRANA_UNITS=${PRANA_UNITS:-127.0.0.1:$FAKEPRANA_PORT=kitchen}; fi
case $PREMISES in office|house) ;; *) echo "PREMISES: office or house" >&2; exit 2 ;; esac
case $HOME_PROVIDER in tuya|fake|ha|none) ;; *) echo "HOME_PROVIDER: tuya, fake, ha or none" >&2; exit 2 ;; esac
TASKS=${TASKS:-cloud}; case $TASKS in cloud|local) ;; *) echo "TASKS: cloud or local" >&2; exit 2 ;; esac
[ "$PANEL_PORT" != 8770 ] && [ "$MPD_PORT" != 6600 ] || { echo "8770 and 6600 are the house's: choose other ports" >&2; exit 2; }
mkdir -p "$DIR"; DIR=$(cd "$DIR" && pwd)
panel=http://127.0.0.1:$PANEL_PORT
db=$DIR/.local/share/nina/nina.db

alive() { [ -f "$1" ] && kill -0 "$(cat "$1")" 2>/dev/null; }

# export REPO REF DEST: the checkout's REF as files (no worktree of anyone's is touched), its commit noted
# certified REPORT GOLDEN: the image metisc built (its "image NAME v-HASH" line) is certified by one of GOLDEN's lines
# ("<hash>" or "<hash> nina-core …", one for each nina-core, comments aside), as she checks it (app/binding.go
# certifiedAs); prints the hash
certified() {
  local h; h=$(grep -oE '^image [A-Za-z0-9_]+ v-[0-9a-f]+' <<<"$1" | head -1 | sed 's/.*v-//')
  [ -n "$h" ] && grep -vE '^[[:space:]]*(#|$)' "$2" | awk '{print $1}' | grep -Fxq "$h" && echo "$h"
}

# keep_golden DOMAINS HASH: only the image HASH stays in DOMAINS/build (two images: she does not choose, and does not
# start their premises; revisor, 2026-12-19: an office image of an earlier prepare stayed beside the new one)
keep_golden() {
  local im
  for im in "$1"/build/*.image.v-*; do
    [ -e "$im" ] || continue
    case $im in *".image.v-$2") ;; *) rm -rf "$im" ;; esac
  done
}

export_ref() {
  local repo=$REPO_ROOT/$1 ref=$2 dest=$3
  [ -d "$repo/.git" ] || [ -f "$repo/.git" ] || { echo "no checkout $repo" >&2; exit 1; }
  [ "${NO_FETCH:-}" = 1 ] || git -C "$repo" fetch -q origin
  rm -rf "$dest"; mkdir -p "$dest"
  git -C "$repo" archive "$ref" | tar -x -C "$dest"
  echo "$1 $ref $(git -C "$repo" rev-parse --short "$ref")" >> "$DIR/sources.txt"
}

case $cmd in
prepare)
  ML=${METIS_LANG_DIR:?"METIS_LANG_DIR: metis-lang at the pin of nina-live (ci.yml PIN_METIS_LANG)"}
  METISC=$ML/src/metisc
  [ -x "$METISC" ] && [ -f "$ML/runtime/c/metis_rt.h" ] || { echo "no metisc or runtime in $ML" >&2; exit 1; }
  if alive "$DIR/nina.pid"; then echo "she is running: office.sh stop first" >&2; exit 1; fi
  rm -f "$DIR/sources.txt"
  if [ "${EMPTY_HOUSE:-}" = 1 ] && [ "$PREMISES" = house ]; then # her catalog, but an empty house: only what is discovered
    rm -rf "$DIR/catalog" "$DIR/.local/share/nina/home.map.json"; mkdir -p "$DIR/catalog/world"
    for f in "$CATALOG"/*; do [ "$(basename "$f")" = world ] || ln -s "$(cd "$f" && pwd -P 2>/dev/null || readlink -f "$f")" "$DIR/catalog/$(basename "$f")"; done
    jq '{_doc: "an empty house (office.sh EMPTY_HOUSE=1): its rooms and devices are what her home'"'"'s providers discover",
      rooms: {}, lights: {}, units: {}, tvs: {}, ir: {}, radar: {}, thermometers: {}, unnamed: {}, sun: .sun, thresholds: .thresholds}' \
      "$CATALOG/world/home.map.json" > "$DIR/catalog/world/home.map.json"
    if [ "${FAKEPRANA:-}" = 1 ]; then # its unit as a house's map names one (by its prefix), in the kitchen the invented home has
      m=$DIR/catalog/world/home.map.json
      jq '.rooms = {r1: {name: "studio hall", words: ["studio hall"]}, r2: {name: "kitchen", words: ["kitchen"]}}
        | .units = {u1: {prefix: "prana_fake_kitchen_unit", room: "r2", source: "prana", words: ["kitchen ventilation", "kitchen vent", "kitchen fan", "kitchen recuperator", "ventilation"]}}' \
        "$m" > "$m.new" && mv "$m.new" "$m"
    fi
    CATALOG=$DIR/catalog
  fi
  echo "nina-live $(git -C "$NINA" rev-parse --short HEAD) (this worktree)" > "$DIR/sources.txt"
  mkdir -p "$DIR/bin" "$DIR/nina" "$DIR/.config/fsttm" "$DIR/.local/share/nina/plugins-data" "$DIR/mpd/music" "$DIR/mpd/playlists"
  chmod 700 "$DIR/.config" "$DIR/.config/fsttm" "$DIR/.local/share/nina/plugins-data"
  # her persona, built from this nina-live
  RTLIB=$DIR/metis-rt   # her rules' runtime, built here from METIS_LANG_DIR's sources (its own build/ is left alone)
  [ -f "$RTLIB/CMakeCache.txt" ] || cmake -S "$ML/runtime" -B "$RTLIB" > /dev/null
  cmake --build "$RTLIB" --target metis_rt -j4 > /dev/null
  (cd "$NINA" && CGO_CFLAGS="-I$ML/runtime/c" CGO_LDFLAGS="-L$RTLIB -Wl,-rpath,$RTLIB" GOWORK=off go build -o "$DIR/bin/nina" ./cmd/nina)
  echo "built $DIR/bin/nina"
  # her screens (nina-kiosk's), her prompts
  rm -rf "$DIR/nina-ui"; export_ref nina-kiosk "${KIOSK_REF:-origin/main}" "$DIR/src/nina-kiosk"
  mv "$DIR/src/nina-kiosk/ha-ui/www/nina" "$DIR/nina-ui"; rm -rf "$DIR/src/nina-kiosk"
  # her prompts and persona plugin: nina-core's, at the version nina-live's go.mod pins (nina-split step 6)
  CORE=$(cd "$NINA" && GOWORK=off go mod download github.com/nina-ai-dev/nina-core && GOWORK=off go list -m -f '{{.Dir}}' github.com/nina-ai-dev/nina-core)
  cp "$CORE/prompts/voice.md" "$CORE/prompts/premises.md" "$DIR/nina/"; cp "$CORE/personas/nina/persona.md" "$DIR/nina/nina.md" # her character: her persona plugin's
  chmod u+w "$DIR/nina/voice.md" "$DIR/nina/premises.md" "$DIR/nina/nina.md" # the module cache's files are read-only
  # her plugins: exported at their refs, each WASM module built with Go (the READMEs: TinyGo or Go), the office's image
  # built with the pinned metisc and checked against its image.golden (she refuses an uncertified one)
  P=$DIR/plugins
  # The office fixture (PREMISES=office): the last office-worker plugin's own files (its binds:, its day, its charter,
  # the studio's map), at OFFICE_REF (default OFFICE_PIN: that repository's main is the personality plugin since
  # 2026-12-19), over the wide image, which is the household plugin's now (nina-household-plugin image/domains, at
  # HOUSEHOLD_REF, default origin/main: the same image byte for byte, kept in step with her ontology there). An
  # OFFICE_REF of your own is taken whole, its image with it.
  OFFICE_PIN=125019b
  rm -rf "$P/nina-office-worker"
  if [ "$PREMISES" = office ]; then
    export_ref nina-personality-plugin "${OFFICE_REF:-$OFFICE_PIN}" "$P/nina-office-worker"   # its history: office-worker
    if [ -z "${OFFICE_REF:-}" ]; then
      export_ref nina-household-plugin "${HOUSEHOLD_REF:-origin/main}" "$P/.household"
      rm -rf "$P/nina-office-worker/domains"; mv "$P/.household/image/domains" "$P/nina-office-worker/domains"
      rm -rf "$P/.household"; ln -sfn ../../nina-narratives/ontology "$P/nina-office-worker/domains/ontology"
    fi
  fi
  rm -rf "$P/nina-personality" "$P/nina-household"
  for s in ${SKILLS:-}; do
    case $s in
    personality) export_ref nina-personality-plugin "${PERSONALITY_REF:-origin/main}" "$P/nina-personality" ;;
    household) export_ref nina-household-plugin "${HOUSEHOLD_REF:-origin/main}" "$P/nina-household" ;;
    esac
  done
  # its ontology is a link to nina-narratives' beside it (office-worker baf3a31, 2026-12-15: never a copy), so that
  # ontology is exported beside it too, at NARRATIVES_REF (default origin/main), or its household_director does not compile
  rm -rf "$P/nina-narratives"
  if [ "$PREMISES" = office ] && [ -L "$P/nina-office-worker/domains/ontology" ]; then
    r=$REPO_ROOT/nina-narratives ref=${NARRATIVES_REF:-origin/main}
    [ -d "$r/.git" ] || [ -f "$r/.git" ] || { echo "no checkout $r (the office's ontology)" >&2; exit 1; }
    [ "${NO_FETCH:-}" = 1 ] || git -C "$r" fetch -q origin
    mkdir -p "$P/nina-narratives"; git -C "$r" archive "$ref" ontology | tar -x -C "$P/nina-narratives"
    echo "nina-narratives $ref $(git -C "$r" rev-parse --short "$ref") (ontology/)" >> "$DIR/sources.txt"
  fi
  export_ref nina-host-plugin "${HOST_REF:-origin/main}" "$P/nina-host-plugin"
  rm -rf "$DIR/store" "$DIR/marketplace" # her store starts empty at every prepare: what a test installs, it installs
  [ "${STORE:-}" = 1 ] && export_ref nina-plugins "${PLUGINS_REF:-origin/main}" "$DIR/marketplace"
  mods="nina-host-plugin:nina-host"
  rm -rf "$P/nina-tuya-plugin" "$P/nina-ha-plugin" "$P/fakehome" "$P/faketravel"
  rm -rf "$P/fakedesk" "$DIR/bin/fakeprana" "$DIR/bin/fakeha" "$DIR/bin/fakeweb"
  if [ "${FAKEWEB:-}" = 1 ]; then # the web's stand-ins: Met.no and a Radio Browser with one silent station
    (cd "$NINA" && GOWORK=off go build -o "$DIR/bin/fakeweb" ./scripts/harness/fakeweb)
    echo "fakeweb (Met.no and a Radio Browser, invented, this nina-live)" >> "$DIR/sources.txt"; echo "built $DIR/bin/fakeweb"
  fi
  if [ "${STORE:-}" = 1 ] && [ "${FAKEWEB:-}" = 1 ]; then # the store's search, its stand-in: answered by fakeweb's /search
    m="$DIR/marketplace/.nina-plugin/marketplace.json"
    mkdir -p "$DIR/marketplace/fakesearch/bin"; cp "$here/fakesearch/plugin.yaml" "$DIR/marketplace/fakesearch/"
    (cd "$here/fakesearch" && GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared \
      -ldflags "-X main.base=http://127.0.0.1:$FAKEWEB_PORT" -o "$DIR/marketplace/fakesearch/bin/fakesearch.wasm" .)
    jq '(.plugins[] | select(.name == "search")) |= (.source = "./fakesearch" | .version = "0.0.1" | del(.homepage)
      | .description = "the harness'"'"'s stand-in (office.sh STORE=1 FAKEWEB=1): her web search answered by fakeweb'"'"'s invented results")' \
      "$m" > "$m.new" && mv "$m.new" "$m"
    jq -e '.plugins[] | select(.name == "search" and .source == "./fakesearch")' "$m" > /dev/null \
      || { echo "the marketplace offers no search to stand in for" >&2; exit 1; }
    echo "fakesearch (the store's search, answered by fakeweb, this nina-live)" >> "$DIR/sources.txt"; echo "built $DIR/marketplace/fakesearch/bin/fakesearch.wasm"
  fi
  if [ "${FAKEHA:-}" = 1 ]; then # an invented Home Assistant, and its own invented token (never a real one)
    (cd "$NINA/scripts/harness/fakeha" && GOWORK=off go build -o "$DIR/bin/fakeha" .)
    cp "$NINA/scripts/harness/fakeha/home.json" "$DIR/fakeha.home.json"
    [ -s "$DIR/fakeha.token" ] || (umask 077; head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$DIR/fakeha.token")
    echo "fakeha (an invented Home Assistant, this nina-live)" >> "$DIR/sources.txt"; echo "built $DIR/bin/fakeha"
  fi
  if [ "${FAKEPRANA:-}" = 1 ]; then
    (cd "$NINA" && GOWORK=off go build -o "$DIR/bin/fakeprana" ./scripts/harness/fakeprana)
    echo "fakeprana (an invented Prana unit in the kitchen, this nina-live)" >> "$DIR/sources.txt"; echo "built $DIR/bin/fakeprana"
  fi
  if [ "${DESK:-}" = fake ]; then
    [ "${GOOGLE:-}" = 1 ] && { echo "DESK=fake and GOOGLE=1: both are google-services; one of them" >&2; exit 1; }
    mkdir -p "$P/fakedesk/bin"; cp "$here/fakedesk/plugin.yaml" "$here/fakedesk/ontology.yaml" "$P/fakedesk/"
    (cd "$here/fakedesk" && GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o "$P/fakedesk/bin/fakedesk.wasm" .)
    echo "fakedesk (an invented desk under the Google plugin's tool names, this nina-live)" >> "$DIR/sources.txt"; echo "built $P/fakedesk/bin/fakedesk.wasm"
  fi
  if [ "${TRAVEL:-}" = fake ]; then
    mkdir -p "$P/faketravel/bin"; cp "$here/faketravel/plugin.yaml" "$here/faketravel/ontology.yaml" "$P/faketravel/"
    (cd "$here/faketravel" && GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o "$P/faketravel/bin/faketravel.wasm" .)
    echo "faketravel (an invented train, this nina-live)" >> "$DIR/sources.txt"; echo "built $P/faketravel/bin/faketravel.wasm"
  fi
  case $HOME_PROVIDER in
  tuya) export_ref nina-tuya-plugin "${TUYA_REF:-origin/main}" "$P/nina-tuya-plugin"; mods="nina-tuya-plugin:nina-tuya $mods" ;;
  ha) export_ref nina-ha-plugin "${HA_REF:-origin/main}" "$P/nina-ha-plugin"; mods="nina-ha-plugin:nina-ha:nina-ha-module $mods" ;;
  fake) mkdir -p "$P/fakehome/bin"; cp "$here/fakehome/plugin.yaml" "$here/fakehome/ontology.yaml" "$P/fakehome/"
        (cd "$here/fakehome" && GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o "$P/fakehome/bin/fakehome.wasm" .)
        echo "fakehome (an invented studio, this nina-live)" >> "$DIR/sources.txt"; echo "built $P/fakehome/bin/fakehome.wasm" ;;
  none) ;;
  esac
  if [ "${KITCHEN:-}" = 1 ]; then
    export_ref nina-kitchen-plugin "${KITCHEN_REF:-origin/main}" "$P/nina-kitchen-plugin"
    mods="$mods nina-kitchen-plugin:nina-kitchen"
  fi
  if [ "${COMM:-}" = 1 ]; then
    export_ref nina-communication-plugin "${COMM_REF:-origin/main}" "$P/nina-communication-plugin"
    mods="$mods nina-communication-plugin:nina-communication"
  fi
  if [ "${PRANA:-}" = 1 ]; then
    export_ref nina-prana-plugin "${PRANA_REF:-origin/main}" "$P/nina-prana-plugin"
    mods="$mods nina-prana-plugin:nina-prana:nina-prana-module"
  fi
  rm -rf "$P/nina-google-plugin"
  if [ "${GOOGLE:-}" = 1 ]; then
    export_ref nina-google-plugin "${GOOGLE_REF:-origin/main}" "$P/nina-google-plugin"
    mods="$mods nina-google-plugin:nina-google:nina-google-module"
  fi
  for m in $mods; do # repo:wasm[:cmd] (its cmd: the wasm's name when not given)
    d=$P/${m%%:*} w=${m#*:} c=${m##*:}
    w=${w%%:*}
    mkdir -p "$d/bin"
    (cd "$d" && GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o "bin/$w.wasm" "./cmd/$c")
    echo "built $d/bin/$w.wasm"
  done
  if [ "$PREMISES" = office ]; then
    od=$P/nina-office-worker/domains
    report=$(cd "$od" && METIS_HOME="$od" "$METISC" build .)
    h=$(certified "$report" "$od/image.golden") || { echo "the office's image is not one its image.golden certifies:" >&2; echo "$report" | tail -3 >&2; exit 1; }
    keep_golden "$od" "$h"
    echo "office image v-$h (certified)"
  else # the house: its catalog's image as build.sh makes it (checked against its image.golden), and its planner's sandbox
    hd=$CATALOG/domains
    report=$(cd "$hd" && "$METISC" build .)
    certified "$report" "$hd/image.golden" >/dev/null || { echo "the house's image is not one its image.golden certifies:" >&2; echo "$report" | tail -3 >&2; exit 1; }
    keep_golden "$hd" "$(cat "$hd/image.golden")" # one image, as build.sh leaves it
    echo "house image v-$(cat "$hd/image.golden") ($CATALOG)"
    ont=$(cd "$hd" && cd "$(pwd -P)/../ontology" 2>/dev/null && pwd || true)
    plan="$ont/plan"; [ -n "$ont" ] && [ ! -f "$plan/domain.yaml" ] && plan=$(dirname "$(ls "$ont"/*/plan/domain.yaml 2>/dev/null | head -1)")
    if [ -n "$ont" ] && [ -f "$plan/domain.yaml" ]; then
      rm -rf "$plan/build"
      (cd "$plan" && "$METISC" --link . -o build --serve sandbox.llp) | grep -E '^(image|result)'
    else
      echo "no planner's sandbox beside $hd: no plan tool"
    fi
  fi
  # credentials: the Gemini key files and the tuya plugin's data, 0600, never printed; nothing else of the machine's Nina
  shopt -s nullglob
  # shellcheck disable=SC2206 # a glob (or the listed files), split on purpose
  if [ "${NOKEY:-}" = 1 ]; then # her first run: no key anywhere in DIR, her setup asks for one
    [ "${FAKEWEB:-}" = 1 ] || { echo "NOKEY=1 needs FAKEWEB=1: her key check asks fakeweb's invented Gemini" >&2; exit 1; }
    rm -f "$DIR"/.config/fsttm/gemini*.key "$DIR"/.config/nina/gemini*.key
    echo "keys: none (NOKEY=1: her first-run setup; the key fakeweb takes is its InventedKey)"
  else
    keys=(${CRED_KEYS:-$HOME/.config/fsttm/gemini*.key})
    [ ${#keys[@]} -gt 0 ] || { echo "no Gemini key files (CRED_KEYS)" >&2; exit 1; }
    for k in "${keys[@]}"; do install -m 600 "$k" "$DIR/.config/fsttm/$(basename "$k")"; done
    [ -e "$DIR/.config/fsttm/gemini-tasks.key" ] || install -m 600 "$DIR/.config/fsttm/gemini.key" "$DIR/.config/fsttm/gemini-tasks.key"
  fi
  TUYA_DATA=${TUYA_DATA:-$HOME/.local/share/nina/plugins-data/tuya}
  rm -rf "$DIR/.local/share/nina/plugins-data/tuya"
  if [ "$HOME_PROVIDER" != tuya ]; then
    echo "home: $HOME_PROVIDER (no tuya account copied)"
  elif [ -d "$TUYA_DATA" ]; then
    mkdir -m 700 "$DIR/.local/share/nina/plugins-data/tuya"
    for f in "$TUYA_DATA"/*; do [ -f "$f" ] && install -m 600 "$f" "$DIR/.local/share/nina/plugins-data/tuya/"; done
    echo "tuya: its data copied (0600)"
  else
    echo "tuya: no data at $TUYA_DATA: link its account from its Settings card" >&2
  fi
  shopt -u nullglob
  hc=$DIR/.config/nina/plugins/home-assistant
  rm -rf "$hc"
  if [ "$HOME_PROVIDER" = ha ]; then # its settings as her Settings card keeps them (app/pluginconfig.go): url, the token's file
    HA_TOKEN=${HA_TOKEN:-$HOME/.config/nina/plugins/home-assistant/token}
    [ -s "$HA_TOKEN" ] || { echo "HOME_PROVIDER=ha: no token file $HA_TOKEN (HA_TOKEN)" >&2; exit 1; }
    mkdir -p -m 700 "$DIR/.config/nina" "$DIR/.config/nina/plugins" "$hc"
    install -m 600 "$HA_TOKEN" "$hc/token"
    printf 'url: %s\n' "${HA_URL:-http://127.0.0.1:8123}" > "$hc/config.yaml"; chmod 600 "$hc/config.yaml"
    echo "home-assistant: ${HA_URL:-http://127.0.0.1:8123}, its token copied (0600)"
  fi
  # GOOGLE=1: the YouTube key as her setup keeps it (her config folder's youtube.key), and no settings of the plugin's
  # own: what a machine set up by her setup alone has
  rm -rf "$DIR/.config/nina/plugins/google-services" "$DIR/.config/nina/youtube.key"
  if [ "${GOOGLE:-}" = 1 ]; then
    YOUTUBE_KEY=${YOUTUBE_KEY:-$HOME/.config/nina/youtube.key}
    [ -s "$YOUTUBE_KEY" ] || { echo "GOOGLE=1: no YouTube key file $YOUTUBE_KEY (YOUTUBE_KEY)" >&2; exit 1; }
    mkdir -p -m 700 "$DIR/.config/nina"
    install -m 600 "$YOUTUBE_KEY" "$DIR/.config/nina/youtube.key"
    echo "google-services: her setup's YouTube key copied (0600), no settings of its own"
  fi
  # her own player: a second mpd, null output (no sound), its files under DIR
  cat > "$DIR/mpd/mpd.conf" <<EOF
# office.sh: her own silent player (never the house's mpd on 6600)
music_directory    "$DIR/mpd/music"
playlist_directory "$DIR/mpd/playlists"
db_file            "$DIR/mpd/database"
state_file         "$DIR/mpd/state"
sticker_file       "$DIR/mpd/sticker.sql"
pid_file           "$DIR/mpd/mpd.pid"
log_file           "$DIR/mpd/mpd.log"
bind_to_address    "127.0.0.1"
port               "$MPD_PORT"
zeroconf_enabled   "no"
audio_output {
    type       "null"
    name       "null"
    mixer_type "software"
}
EOF
  # her config: with PREMISES=office the office-worker plugin listed (its image the widest: she runs it), her plugins listed by path, no
  # store (nothing from a marketplace), her voice's and tasks' keys in DIR
  cat > "$DIR/nina/nina.yaml" <<EOF
# office.sh: Nina in the office on a desktop (HOME is $DIR)
log: ~/.local/share/nina/nina.db
home:
  root: $CATALOG          # the house's; in the office, until the binding: the office-worker's composition replaces it
  metisc: $METISC
  beat: 1s
  checkpoint_every: 60
  call_timeout: 6s
  composed: true
  discover: $([ "$PREMISES" = house ] && echo true || echo false)   # the house: its map from the home provider (the office: its binding says)
dialogue: ~/nina/dialogue.yaml
levels: {result: context, event: info, surprise: info, error: context}
persona: ~/nina/nina.md
voice: ~/nina/voice.md
gate: ""
tasks:
  enabled: true
$(if [ "$TASKS" = local ]; then echo "  provider: ollama               # TASKS=local: her tasks on this machine
  model: ${TASK_MODEL:-gpt-oss:20b}"; else echo "  provider: google
  model: gemini-4-hydrogen       # as a packaged Nina's (packaging/deb/nina.yaml): made for agents, and it answers at once when overloaded, so the next is tried without a 20 s wait
  key: ~/.config/fsttm/gemini-tasks.key
  thinking: low
  fallback:
    - {provider: google, model: gemini-3.5-flash, key: ~/.config/fsttm/gemini-tasks.key}
    - {provider: google, model: gemini-3.8-flash, key: ~/.config/fsttm/gemini-tasks.key}
    - {provider: google, model: gemini-3.5-flash-lite, key: ~/.config/fsttm/gemini-tasks.key}
    - {provider: google, model: gemini-3.1-flash-lite, key: ~/.config/fsttm/gemini-tasks.key}"; fi)
  typed: $([ "${TYPED:-}" = 1 ] && echo true || echo false)   # her panel's "task" action (TYPED=1)
  trace: $([ "${TRACE:-1}" = 0 ] && echo false || echo true)   # her tasks' loop, a "turn" event a request (TRACE=0: off)
  max_turns: 10
  timeout: 5m
  transform: true
  steer: true
  follow_up: true
search: {enabled: true}   # as a shipped desktop's (packaging/deb): her web_search, her search plugin its engine (STORE=1 FAKEWEB=1: the harness's fakesearch); without one it fails (T2a, nina-testing search.spec)
music:
  curve: mpd                   # her player's software mixer
  languages: [english]
  mpd: 127.0.0.1:$MPD_PORT      # her own silent player (office.sh), never the house's
$([ "${FAKEWEB:-}" = 1 ] && echo "  directory: http://127.0.0.1:$FAKEWEB_PORT   # FAKEWEB=1: an invented Radio Browser, one silent station
services:
  weather: {lat: 45.0, lon: 21.0, name: the harness, url: \"http://127.0.0.1:$FAKEWEB_PORT/weatherapi/locationforecast/2.0/complete\", open_meteo: \"off\"}   # FAKEWEB=1: an invented Met.no")
$([ "${NOKEY:-}" = 1 ] && echo "  gemini: {endpoint: http://127.0.0.1:$FAKEWEB_PORT}   # NOKEY=1: her setup's key check at fakeweb's invented Gemini")
radar: false
rules: {keep: $([ "${KEEP:-}" = 1 ] && echo true || echo false)${SPANS:+, spans: $SPANS}}   # rules-run-on (KEEP=1; SPANS: her deeds' spans, minutes)
narration: {enabled: false}
plugin_store: $([ "${STORE:-}" = 1 ] && echo "$DIR/store   # STORE=1: what a test installs from DIR/marketplace" || echo "none             # her plugins are the ones listed here, nothing installed from a marketplace")
plugins:
$([ "$PREMISES" = office ] && echo "  - {name: office-worker, path: $P/nina-office-worker}")
  - {name: host, path: $P/nina-host-plugin}
EOF
  for s in ${SKILLS:-}; do # personality as nina-core lists it: shipped (a later version from her store runs in its place)
    echo "  - {name: $s, path: $P/nina-$s$([ "$s" = personality ] && echo ", shipped: true")}" >> "$DIR/nina/nina.yaml"; done
  case $HOME_PROVIDER in
  tuya) echo "  - {name: tuya, path: $P/nina-tuya-plugin}" >> "$DIR/nina/nina.yaml" ;;
  fake) echo "  - {name: fakehome, path: $P/fakehome}" >> "$DIR/nina/nina.yaml" ;;
  ha) echo "  - {name: home-assistant, path: $P/nina-ha-plugin}" >> "$DIR/nina/nina.yaml" ;;
  esac
  if [ "${KITCHEN:-}" = 1 ]; then # its own rules pinned as its domains/PIN says (the listing's word, here the harness's)
    pin=$(sed -n 's/^package_sha256: *//p' "$P/nina-kitchen-plugin/domains/PIN" 2>/dev/null)
    echo "  - {name: kitchen, path: $P/nina-kitchen-plugin${pin:+, package_sha256: $pin}}" >> "$DIR/nina/nina.yaml"
  fi
  if [ "${TRAVEL:-}" = fake ]; then echo "  - {name: travel, path: $P/faketravel}" >> "$DIR/nina/nina.yaml"; fi
  if [ "${COMM:-}" = 1 ]; then echo "  - {name: communication, path: $P/nina-communication-plugin}" >> "$DIR/nina/nina.yaml"; fi
  if [ "${GOOGLE:-}" = 1 ]; then echo "  - {name: google-services, path: $P/nina-google-plugin}" >> "$DIR/nina/nina.yaml"; fi
  if [ "${DESK:-}" = fake ]; then echo "  - {name: google-services, path: $P/fakedesk}" >> "$DIR/nina/nina.yaml"; fi
  if [ "${PRANA:-}" = 1 ]; then echo "  - {name: prana, path: $P/nina-prana-plugin, config: {units: \"${PRANA_UNITS:-}\"}}" >> "$DIR/nina/nina.yaml"; fi
  # her wake word (WAKE=local): its models into DIR (she runs with HOME=DIR)
  wake_yaml="    mode: cloud                # no wake word model here; a typed turn wakes her"
  if [ "$WAKE" = local ]; then
    OWW_DIR=${OWW_DIR:-$REPO_ROOT/fsttm-live/models/oww}
    [ -f "$OWW_DIR/nina.onnx" ] || { echo "WAKE=local: no nina.onnx in $OWW_DIR (OWW_DIR)" >&2; exit 1; }
    rm -rf "$DIR/models/oww"; mkdir -p "$DIR/models"; cp -r "$OWW_DIR" "$DIR/models/oww"
    wake_yaml="    mode: local                # asleep, only what her wake word took goes to the cloud (WAKE=local)
    engine: oww
    model: ~/models/oww
    word: ~/models/oww/nina.onnx
    label: NINA
    threshold: 0.3"
    KWS_DIR=${KWS_DIR:-$HOME/models/sherpa-kws/sherpa-onnx-kws-zipformer-gigaspeech-3.3M-2024-01-01}
    KWS_WORDS=${KWS_WORDS:-$REPO_ROOT/fsttm-live/testdata/kws-keywords.txt}
    if [ -d "$KWS_DIR" ] && [ -f "$KWS_WORDS" ]; then
      rm -rf "$DIR/models/kws"; cp -r "$KWS_DIR" "$DIR/models/kws"; cp "$KWS_WORDS" "$DIR/models/kws-keywords.txt"
      wake_yaml="$wake_yaml
    kws: ~/models/kws
    keywords: ~/models/kws-keywords.txt
    kws_threshold: 0.25"
      echo "wake: and the spotter, $KWS_DIR" >> "$DIR/sources.txt"
    fi
    echo "wake: local, $OWW_DIR" >> "$DIR/sources.txt"
  fi
  cat > "$DIR/nina/dialogue.yaml" <<EOF
# office.sh: her dialogue on a desktop: no microphone, no sound; her panel on 127.0.0.1:$PANEL_PORT
key: ~/.config/fsttm/gemini.key
charter: ~/nina/charter.md
models:
  ears: gemini-3.5-transcribe-live
  mind: gemini-3.1-flash-live-preview
  vocab: [Nina]
audio:
  device: none                 # no microphone
  out: "pulse:nina-harness-no-sink"   # no sound: a sink that is not there (and no PulseAudio under env -i)
  channels: 1
  speech: 0
  ref: -1
  vad_mode: 3
  hang: 700ms
  min_level: -60
  max_utterance: 25s
dialog:
  follow_up: 30s
  awake_for: 90s
  start_asleep: true
  note_gap: 2s
  wake:
$wake_yaml
prefs:
  mic: false
  voice: false
  voice_name: Zephyr
  local: ""
  narration: "${NARRATION:-off}"
  wake_word: false
  noise_filter: false
plugins:
  web:
    enabled: true
    addr: "127.0.0.1:$PANEL_PORT"
    static: {"/nina/": ~/nina-ui}
    home: /nina/shell.html
$([ "${GUESTS:-}" = 1 ] && echo "    guests: {}   # GUESTS=1: her panel guarded on the network, a phone's hour by her QR code (fsttm-live web guests)")
EOF
  echo "prepared $DIR"; cat "$DIR/sources.txt"
  ;;
start)
  [ -x "$DIR/bin/nina" ] && [ -f "$DIR/nina/nina.yaml" ] || { echo "office.sh prepare first" >&2; exit 1; }
  if ss -ltn "sport = :$MPD_PORT" | grep -q LISTEN && ! alive "$DIR/mpd/mpd.pid"; then echo "port $MPD_PORT is taken by another" >&2; exit 1; fi
  if ss -ltn "sport = :$PANEL_PORT" | grep -q LISTEN && ! alive "$DIR/nina.pid"; then echo "port $PANEL_PORT is taken by another" >&2; exit 1; fi
  if alive "$DIR/mpd/mpd.pid"; then echo "her player running: $(cat "$DIR/mpd/mpd.pid")"; else
    mpd "$DIR/mpd/mpd.conf"   # it daemonizes and writes its pid_file
    for _ in $(seq 25); do alive "$DIR/mpd/mpd.pid" && break; sleep 0.2; done
    alive "$DIR/mpd/mpd.pid" || { echo "her player did not start: $DIR/mpd/mpd.log" >&2; exit 1; }
    echo "her player: mpd pid $(cat "$DIR/mpd/mpd.pid") on 127.0.0.1:$MPD_PORT (null output)"
  fi
  if alive "$DIR/nina.pid"; then echo "running: $(cat "$DIR/nina.pid")"; exit 0; fi
  if [ -x "$DIR/bin/fakeprana" ] && ! alive "$DIR/fakeprana.pid"; then # its invented unit, before her module asks it
    if ss -ltn "sport = :$FAKEPRANA_PORT" | grep -q LISTEN; then echo "port $FAKEPRANA_PORT is taken by another" >&2; exit 1; fi
    nohup "$DIR/bin/fakeprana" -addr "127.0.0.1:$FAKEPRANA_PORT" -panel "$panel" -effect "${PRANA_EFFECT:-}" \
      -after "${PRANA_AFTER:-20}" >> "$DIR/fakeprana.log" 2>&1 < /dev/null &
    echo $! > "$DIR/fakeprana.pid"
    echo "fakeprana: pid $(cat "$DIR/fakeprana.pid") on 127.0.0.1:$FAKEPRANA_PORT (effect ${PRANA_EFFECT:-none})"
  fi
  if [ -x "$DIR/bin/fakeweb" ] && ! alive "$DIR/fakeweb.pid"; then # the web's stand-ins, before her weather asks
    if ss -ltn "sport = :$FAKEWEB_PORT" | grep -q LISTEN; then echo "port $FAKEWEB_PORT is taken by another" >&2; exit 1; fi
    nohup "$DIR/bin/fakeweb" -addr "127.0.0.1:$FAKEWEB_PORT" >> "$DIR/fakeweb.log" 2>&1 < /dev/null &
    echo $! > "$DIR/fakeweb.pid"
    for _ in $(seq 20); do curl -fsS -o /dev/null "http://127.0.0.1:$FAKEWEB_PORT/fake/log" 2>/dev/null && break; sleep 0.2; done
    echo "fakeweb: pid $(cat "$DIR/fakeweb.pid") on 127.0.0.1:$FAKEWEB_PORT"
  fi
  if [ -x "$DIR/bin/fakeha" ] && ! alive "$DIR/fakeha.pid"; then # the invented Home Assistant, before her module asks it
    if ss -ltn "sport = :$FAKEHA_PORT" | grep -q LISTEN; then echo "port $FAKEHA_PORT is taken by another" >&2; exit 1; fi
    nohup "$DIR/bin/fakeha" -addr "127.0.0.1:$FAKEHA_PORT" -home "$DIR/fakeha.home.json" -token "$DIR/fakeha.token" \
      >> "$DIR/fakeha.log" 2>&1 < /dev/null &
    echo $! > "$DIR/fakeha.pid"
    for _ in $(seq 20); do curl -fsS -o /dev/null "http://127.0.0.1:$FAKEHA_PORT/fake/log" 2>/dev/null && break; sleep 0.2; done
    echo "fakeha: pid $(cat "$DIR/fakeha.pid") on 127.0.0.1:$FAKEHA_PORT"
  fi
  cd "$DIR"
  offline=()
  [ -n "${OFFLINE:-}" ] && offline=(HTTPS_PROXY=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9 NO_PROXY=127.0.0.1,localhost)
  # her tasks' Ollama (tasks.modelOf reads it): passed through env -i, as the header says (it was not: 2026-12-18). A
  # closed port (http://127.0.0.1:9/v1) is a Nina with no local model at all, for a run while the GPU is another's.
  [ -n "${OLLAMA_BASE_URL:-}" ] && offline+=(OLLAMA_BASE_URL="$OLLAMA_BASE_URL")
  # her voice's whole setup to a file (fsttm-live's FSTTM_SETUP_FILE: the SITL's local model is given the same tools)
  [ -n "${FSTTM_SETUP_FILE:-}" ] && offline+=(FSTTM_SETUP_FILE="$FSTTM_SETUP_FILE")
  # prepared with the invented desk: her clock is the desk's world's from the moment a world is loaded (her flag
  # -simulated-clock: a harness's alone, no key of nina.yaml turns it on)
  simclock=()
  [ -d "$DIR/plugins/fakedesk" ] && simclock=(-simulated-clock)
  her=(env -i HOME="$DIR" PATH="$PATH" LANG=C.UTF-8 TZ="${TZ:-$(cat /etc/timezone 2>/dev/null || echo UTC)}" "${offline[@]}"
    "$DIR/bin/nina" -config "$DIR/nina/nina.yaml" "${simclock[@]}")
  rm -f "$DIR/nina.pid"
  { # her service: she ends herself after an install, an uninstall, her setup or her Restart her (a restore, with or
    # without her store), for her service to start her again (nina.service: Restart=always); here this loop is her
    # service, store or none (R2, 2026-12-18: without a store she was started once, and a restore never came back).
    # Her own 75 (she asks to be started again) is never a crash; five other ends in a row, each within 10 s of her
    # start, are a crash loop: it gives up
    ( trap '' HUP; trap 'kill "$(cat "$DIR/nina.pid" 2>/dev/null)" 2>/dev/null; exit 0' TERM
      quick=0
      while :; do
        t0=$(date +%s)
        "${her[@]}" >> "$DIR/nina.log" 2>&1 < /dev/null & echo $! > "$DIR/nina.pid"; rc=0; wait $! || rc=$? # set -e: her 75 is no end of this loop
        if [ "$rc" != 75 ] && [ $(( $(date +%s) - t0 )) -lt 10 ]; then quick=$((quick+1)); else quick=0; fi
        [ "$quick" -ge 5 ] && { echo "office.sh: she ended 5 times within 10 s of her start: not started again" >> "$DIR/nina.log"; exit 1; }
        echo "office.sh: she ended ($rc): started again, as her service would" >> "$DIR/nina.log"; sleep 1
      done ) > /dev/null 2>&1 < /dev/null & # its own output closed: office.sh start | tail must end
    echo $! > "$DIR/nina.sup.pid"
    for _ in $(seq 25); do [ -s "$DIR/nina.pid" ] && break; sleep 0.2; done
  }
  for _ in $(seq 120); do curl -fsS -o /dev/null "$panel/api/state" 2>/dev/null && break; alive "$DIR/nina.pid" || break; sleep 0.5; done
  alive "$DIR/nina.pid" || { echo "she stopped at once: tail $DIR/nina.log" >&2; tail -20 "$DIR/nina.log" >&2; exit 1; }
  echo "started: pid $(cat "$DIR/nina.pid"), log $DIR/nina.log, her screen $panel/nina/shell.html"
  ;;
stop)
  for pf in "$DIR/nina.sup.pid" "$DIR/nina.pid" "$DIR/mpd/mpd.pid" "$DIR/fakeprana.pid" "$DIR/fakeha.pid" "$DIR/fakeweb.pid"; do # her service first
    [ -f "$pf" ] || continue
    pid=$(cat "$pf")
    if kill "$pid" 2>/dev/null; then
      for _ in $(seq 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
      kill -0 "$pid" 2>/dev/null && kill -9 "$pid"
      echo "stopped $pid ($(basename "$pf" .pid))"
    fi
    rm -f "$pf"
  done
  ;;
state)
  curl -fsS "$panel/api/state" | jq -c '{status, prefs: (.prefs|{mic,voice,narration}), facts: (.facts|keys)}' || echo "her panel does not answer"
  if alive "$DIR/mpd/mpd.pid"; then mpc -h 127.0.0.1 -p "$MPD_PORT" status; else echo "her player is not running"; fi
  ;;
desk)
  alive "$DIR/nina.pid" || { echo "she is not running: office.sh start" >&2; exit 1; }
  # one of the invented desk's routes through her panel (plugin_call reaches a module's /ui/… alone, and returns no
  # body: the desk writes what it says into its data folder, read here)
  data="$DIR/.local/share/nina/plugins-data/google-services"
  call() { # PATH BODY-FILE FILE: the route called with the body in BODY-FILE (JSON), then the file it wrote
    rm -f "$data/$3"
    for _ in $(seq 1 30); do # just started, its module may still be loading
      out=$(jq -c --arg p "$1" '{action: "plugin_call", arg: ({plugin: "google-services", path: $p, body: .} | tojson)}' "$2" \
        | curl -sS -H 'Content-Type: application/json' -d @- "$panel/api/do") || exit 1
      case $out in *"is not loaded"*) sleep 1 ;; *) break ;; esac
    done
    [ -s "$data/$3" ] || { echo "desk $1: $out" >&2; exit 1; }
    cat "$data/$3"; echo
  }
  body=$(mktemp); trap 'rm -f "$body"' EXIT; echo '{}' > "$body"
  case ${2:-} in
  world) [ -s "${3:-}" ] || { echo "desk world FILE: a world's JSON (scripts/harness/fakedesk/README.md)" >&2; exit 2; }
         call /ui/world "$3" said.json ;;
  trace) call /ui/trace "$body" trace.json ;;
  state) call /ui/state "$body" state.json ;;
  answered) call /ui/answered "$body" said.json ;;
  clock) jq -cn --argjson s "${3:?desk clock SECONDS}" '{advance: $s}' > "$body"; call /ui/clock "$body" said.json ;;
  tool)  jq -cn --arg n "${3:?desk tool NAME [ARGS]}" --arg a "${4:-}" '{name: $n, args: (if $a == "" then {} else ($a | fromjson) end)}' > "$body"
         call /ui/tool "$body" said.json ;;
  *) echo "desk world FILE | trace | state | clock SECONDS | answered | tool NAME 'ARGS'" >&2; exit 2 ;;
  esac
  ;;
say|task)
  text=${2:?$cmd "TEXT"}
  action=type; [ "$cmd" = task ] && action=task
  alive "$DIR/nina.pid" || { echo "she is not running: office.sh start" >&2; exit 1; }
  since=$(python3 -I -c 'import sqlite3,sys; c=sqlite3.connect("file:"+sys.argv[1]+"?mode=ro",uri=True); print(c.execute("select coalesce(max(seq),0) from events").fetchone()[0])' "$db")
  curl -fsS -H 'Content-Type: application/json' -d "$(jq -cn --arg a "$action" --arg t "$text" '{action:$a,arg:$t}')" "$panel/api/do" > /dev/null
  # her events after the turn: what she was told, the tools (hers and her tasks'), her reply; until a reply ends and
  # nothing more comes for a few seconds, or SAY_WAIT
  python3 -I - "$db" "$since" "${SAY_WAIT:-60}" <<'EOF'
import json, sqlite3, sys, time
db, since, wait = sys.argv[1], int(sys.argv[2]), float(sys.argv[3])
c = sqlite3.connect("file:%s?mode=ro" % db, uri=True)
end = time.time() + wait; quiet_after = None; seen = since
kinds = ('typed', 'typed_task', 'turn', 'tool', 'reply_done', 'no_reply', 'silent_after_tool', 'note', 'task_done', 'task', 'refused', 'gate')
def short(v, n=400):
    s = v if isinstance(v, str) else json.dumps(v, ensure_ascii=False)
    return s if len(s) <= n else s[:n] + '…'
while time.time() < end:
    for seq, stream, kind, data in c.execute("select seq, stream, kind, data from events where seq > ? order by seq", (seen,)):
        seen = seq
        try: d = json.loads(data or '{}')
        except ValueError: d = {'raw': data}
        if kind == 'typed': print('said   :', d.get('text'))
        elif kind == 'tool': print('tool   : [%s] %s %s → %s' % (stream, d.get('name') or d.get('tool'), short(d.get('args'), 200), short(d.get('result'), 300)))
        elif kind == 'reply_done': print('reply  :', d.get('said')); quiet_after = time.time() + 6
        elif kind in ('no_reply', 'silent_after_tool'): print('%-7s: %s' % (kind, short(d, 200))); quiet_after = time.time() + 6
        elif stream == 'task' and kind in ('done', 'failed', 'stopped', 'limit'): print('%-7s: [task %s] %s' % (kind, d.get('task') or '', short(d, 600))); quiet_after = time.time() + 3
        elif stream == 'task' or kind in kinds: print('%-7s: [%s] %s' % (kind, stream, short(d, 300)))
    if quiet_after and time.time() > quiet_after: break
    time.sleep(0.5)
else:
    print('(no reply within %ds)' % wait)
EOF
  ;;
selftest) # its own helpers, checked: keep_golden leaves the golden's image alone and nothing else
  t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
  mkdir -p "$t/build/household.image.v-aaaaaaaaaaaa" "$t/build/household.image.v-bbbbbbbbbbbb"; touch "$t/build/household.build"
  keep_golden "$t" bbbbbbbbbbbb
  [ "$(ls "$t/build" | tr '\n' ' ')" = "household.build household.image.v-bbbbbbbbbbbb " ] || { echo "keep_golden: left $(ls "$t/build")" >&2; exit 1; }
  rm -rf "$t/build"; keep_golden "$t" bbbbbbbbbbbb || { echo "keep_golden: no build/" >&2; exit 1; } # CONTROL: nothing built
  echo "selftest: ok"
  ;;
*) echo "prepare|start|stop|state|say TEXT|task GOAL|selftest" >&2; exit 2 ;;
esac
