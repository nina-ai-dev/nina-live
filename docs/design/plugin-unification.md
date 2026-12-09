# Plugin unification: one plugin form on every machine (s-231fe072)

Status: built on branches, merged after the checks (2026-12-08); every plugin a module and the process path removed
(2026-12-09, §10). The maintainer: "converge in parallel with WhatsApp, so plugins are debugged on the
host exactly as they run on the phone." Owner: nina-controller.

**Goal.** Every marketplace plugin is a WASM module on Nina's plugin contract ([wasmplug/ABI.md](../../wasmplug/ABI.md)):
the same `.wasm` loaded into her process on a desktop, a Pi and the phone. What differs per machine is Nina's
facilities (mic, sound, BLE, sensors, sockets, crypto, a phone's own sign-in), never the plugin. Android cannot run
a downloaded binary (targetSdk 34), so a process plugin cannot be a marketplace plugin there; a plugin compiled
into the app cannot be installed, upgraded or certified apart from her.

## 1. Three forms today

| Form | Plugins | Where it runs | How it reaches her |
|---|---|---|---|
| Process (plugin.yaml `process:`; no longer run since 2026-12-09, §10) | communication (WhatsApp 0.2.0, whatsmeow), home-assistant ≤ 0.4.x (`cmd/nina-ha`), google-services ≤ 0.5 (`cmd/nina-google`, kept as source) | desktop, Pi: a binary from its release (`bin/<os>-<arch>/<exec>`), supervised (app/processes.go, supervisor.go) | HTTP both ways: her MCP client on its `/mcp`; its posts to her panel's `/api/do` with its token |
| Module (plugin.yaml `module:`) | tuya, host, telegram, google-services ≥ 0.6 | every machine: `bin/<name>.wasm`, in her process (wazero) | her calls into its exports; its calls into her facilities (module `nina`) |
| Linked (Go package compiled into her binary) | nina-google-plugin `binding/`, nina-ha-plugin `binding/` | the phone (nina-live `mobile/go.mod` requires both; `mobile/persona.go` imports them blank) and nina-ha-integration's `cmd/nina` | registry.Register at init: setup integrations, backends, registry.Home |

## 2. Home Assistant today (nina-ha-plugin 0.4.1)

**Process** `cmd/nina-ha` (plugin.yaml `process: {exec: nina-ha, mcp: true, home: true}`), Home Assistant's side in
packages `ha/`, `hass/`, `discover/`, `glow/`, `hatools/` (gorilla/websocket, encoding/json, net/http, semantic-world,
nina-live's mcp, tasks and taste):

- **Her home's own calls** (MCP tools `nina_home_*`, hers only: app/remotehome.go): `discover {prev, overrides}` → the
  map from Home Assistant's registries (one websocket session: area, device and entity registries and `get_states`;
  discover/ binds them onto the rules' slots r1..r8, l1..l16, u1..u8, t1..t4, keeping the previous map's slots and the
  person's words); `wire {map, map_path}` → what it brings (`has, device, music, music_pause, hush, agenda, handles,
  reader, hosts, publish, presence, albums, watch, observed`) and the readings start; `do {kind, role, op, value}`
  (lights and TVs by entity, the Prana units by prefix: one fan a call, a dropped call retried once, boost back to
  normal after 10 minutes); `music` (play, stop, volume, pause, resume, state of `media_player.music_player_daemon`);
  `hush` (the person's chosen players paused while they talk, played on after); `agenda` (calendar.create_event,
  todo add/remove/get_items); `read` (her read tools: named lists, calendars, weathers; items, events, forecast);
  `host` (the glow package's rule host: tick, event, name, her_mood, set_moods; the bedroom light's colours through
  Alexa, `script.<glow_script>`, chosen from a taste of its own in memory); `publish` (her persona on
  `sensor.nina_persona`); `albums` (Google Photos' albums through Home Assistant's media source, a websocket
  browse); `nina_plugin_test` (her Settings' Test: connected, its home discovered in words).
- **Her tasks' tools**: `ha_find`, `ha_automation`, `ha_diagnose` (hatools: her three over Home Assistant's own MCP
  server, `assist_mcp` or `<url>/api/mcp` with the token, and ha-mcp, `config_mcp`).
- **Its posts** (her panel, token-checked): `home_event` (each state as a semantic-world `ha_state` event: all states
  and `location.home` at connect, then every `state_changed`; `feed_down` when the websocket drops),
  `home_line` (a line of the observed classes: weather with its forecast, to-do items, calendar events, timers,
  people, players, the home's location), `home_observed` (all those lines, when they change), `home_presence` (a
  radar's sensor polled every 2 s).
- **Websocket**: one session kept (auth, `subscribe_events state_changed`, reconnect with backoff 1 s → 30 s, a refused
  token stops it) and short sessions for the registries, the albums and the Test.
- **Cards**: `web/cards.json` (her side page's tabs, `nina-domain-card`), `web/home-card.js` (what she controls, on her
  settings page). Its settings: url, token, glow_script, persona_sensor, radar, config_mcp, hush_players.
- **Linked** `binding/` (registry.Home): the same in her process, for the phone and nina-ha-integration's `cmd/nina`.

## 3. Google today (nina-google-plugin 0.7.0)

- **Module** `gmod` (`cmd/nina-google-module`, 0.6.0+): her tasks' `google_*` tools (calendar, tasks, Workspace
  search), her own `nina_agenda_*`, `nina_mail_*`, `nina_videos_*`, `nina_photos_*` (provides: agenda, media, mail),
  her world's lines every five minutes. Google's Workspace MCP servers through her `mcp` facility (Gmail stateless),
  YouTube's Data API and the Photos Picker over `http`, a picked photo relayed with `http_relay`, her `clock`.
  **Its sign-in**: it read `google-token.json` (client id, client secret, refresh token) with `data_get` and refreshed
  access tokens itself at Google's token endpoint: the refresh token was in the module's memory.
- **Linked** `binding/` + `creds/` + `google/`: her guided setup's Google card (the services she may use; the sign-in by
  Nina's own OAuth client, a browser's loopback or, on the phone, Google Play services' authorization; the cloud step
  that makes the person's own voice and tasks projects and a Gemini key each: the keyless setup, s-5621d2ba), the
  credential store (creds: refresh, Play renewal, health, quota project) and her Google backends (agenda, read tools'
  lists, albums, Picker, YouTube) for a binary that links it.
- **Process** `cmd/nina-google`: kept as source, no longer released.

## 4. The phone today

`mobile/go.mod` requires nina-google-plugin and nina-ha-plugin; `mobile/persona.go` imports both bindings blank;
`mobile/google.go` gives the Google binding the app's Play services sign-in (`playauth`), the return URL after a
browser sign-in and the "Nina is setting up" foreground service. nina-pocket's `build.sh` binds `nina-live/mobile`
with the two plugin checkouts beside it, and packs each plugin's `plugin.yaml` and `web/` (no `.wasm`) into
`assets/plugins/<repo>/`. The Pixel (Pocket 0.1.87, nina-live a630552, nina-google-plugin 1261bb2, 2026-12-08):
"plugins: Go parts of google-services", then "plugin google-services: no nina-google.wasm in its bin/ (its release's
module) (not started)". So on the phone today Google is the linked binding only: her setup's card and sign-in, and,
signed in with Calendar or Tasks chosen (or `agenda: google`), her agenda, the read tools' Google lists and calendars,
the agenda's lines, the Picker and YouTube, all from the binding's Go; the module's half (her tasks' `google_*` tools,
Workspace search, mail, its own lines) never starts. A google-services installed from her marketplace would not have
helped: a plugin the deployment lists (mobile/nina.yaml lists google-services from the app's copy) kept the listed copy.
Home Assistant's binding is linked but not listed on a phone: not started.

## 5. The split: Nina's facilities, the module's own

The rule (ABI.md): frameworks live once, in Nina; a module carries its logic, its strings, its state. Measured per
plugin: module size, and zero allocations per call across the boundary on hot paths.

| Need | Already in Nina | New in Nina (this subject) | In the module |
|---|---|---|---|
| REST (HA's services, states, config; Google's APIs) | `http` (TLS, HTTP/2, timeouts; the answer into a module-sized buffer) | – | request lines, answers read with its JSON |
| A request that must not hold her lock (glow's Alexa script, the observer's service reads, radar polls) | `http_start` + `nina_recv` kinds 5/6 | – | its queue of requests under way |
| HA's websocket stream (state_changed) | `sock_open` with no codec (`Codec: raw`, the default: one websocket message's bytes a frame), pushed to `nina_recv`; its answer sent at once (the auth frame) | – | auth, subscribe, reconnect from `nina_tick` |
| A websocket exchange inside one tool call (registries, album browse, the Test) | – (events were only pushed, under the module's lock: a tool could not wait for them) | **pulled sockets**: option `Pull: yes`, `sock_recv(id, wait_ms, out)` | the exchange |
| OAuth sign-in and refresh | – (the module refreshed its own token) | **`token(name)`**: access tokens of a sign-in Nina holds, for a module whose plugin.yaml names it (`module: signin: [google]`); its file refused to that module's `data_get` | asks per call; `NAME renew` on a 401 |
| Google sign-in, Play services, the cloud step (keys in the person's projects) | in the plugin's `binding/`, `creds/` (linked) | **Nina's own**: `signin/` (the store) and `setup/google` (her setup's Google card) | – |
| A rule host's taste (glow's colours) | her world's taste for linked hosts (core.Tasted); a process had a memory of its own | **`taste(req)`**: register, prefer, select on her taste (her world's once open, else the plugin's own) | the host's logic |
| The person's corrections to discovery (home.overrides, YAML) | given to the provider as read | **given as JSON** (a module carries no YAML; JSON is YAML for a process) | its JSON |
| MCP serving, MCP calls to other servers | Nina serves `/mcp` from plugin.yaml's tools; `mcp` facility | – | `nina_tool` |
| Her home's map, her world's entries | `home` (rooms, entry) | – | – |
| Posts to her | `tell` (home_event, home_line, home_observed, home_presence, observe, plugin_event…) | – | a bounded queue of readings refused while she starts |
| Settings, files, keys, crypto, QR, clock, log | `config_*`, `data_*`, `kv_*`, held keys, hashes, AES, `qr`, `clock`, `log` | – | – |
| Streaming | `http_relay` (a photo from one service into another, never in the module) | – | – |

**Does `sock_open`'s `Codec: raw` serve Home Assistant's websocket API?** For the stream, yes: plain `ws://`/`wss://`,
headers, a text message per frame, the module's answer to an event sent at once (the auth frame on `auth_required`),
with `Text: yes`: the module's messages go as text frames (Pascal, 2026-12-09: sent as binary ones, Home Assistant
closed the connection, 1000, before answering the auth; the module's discovery kept its last map).
Two things it did not serve: (1) an exchange inside a tool call (now: pulled sockets); (2) a message past 256 KB
(wire/sock's `MaxIn`): `get_states` of a full home exceeds it, so the module reads all states over REST
(`GET /api/states`, as large as its buffer); the registries come over the socket, each its own request, and a
registry past 256 KB fails the discovery with "needs N bytes" (the last map stays). Proposed for wire/sock's owner
(the messaging layer, not changed here): a per-socket `Max-In:` option up to the module's in-buffer (e.g. 4 MB).

**Sign-ins.** The token facility's sources are registered by name (`app.UseSignIn`); Google's is Nina's store
(`signin`): the plugin data folder's `google-token.json` first (nina-google-auth's file, where the 0.6/0.7 module read
it), else her setup's (`services.google.token`, `~/.config/nina/google-token.json`), a phone's renewed through Google
Play services. A module released before the facility names no sign-in and keeps reading its own file (google-services
0.7.0 on a new Nina); that allowance ends with the retirement below.

**Allocation.** Unchanged on the hot paths: a pushed frame, `http_start`'s end, `sock_send` allocate nothing on her
side once warm. New calls that allocate, by design and off the hot path: `sock_recv` (an exchange's events copied into
its queue), `taste` (a request parsed; a few a beat), `token` (a string; one per call to Google). `tell`'s
`home_event` parses its JSON as a process's post did.

## 6. Home Assistant as a module (nina-ha-plugin 0.5.0, branch unify/module)

`hamod` + `cmd/nina-ha-module` (TinyGo-clean: no fmt, reflect, os, encoding/json, net/http; `internal/jx` its small
JSON), `discover/` made TinyGo-clean and shared by the process and the module (its tests unchanged but for JSON
overrides). The same `nina_home_*` tools and answers, her tasks' three tools (static in plugin.yaml: with no
`config_mcp`, ha_find and ha_automation answer that ha-mcp is not set), the same posts. Results in §9.

Differences from the process, each forced by the contract (no goroutines, no sleeping, no files):
- a Prana fan call that drops is retried at once, not after a second;
- the glow's Alexa commands go by `http_start` (the process ran them in a goroutine): the rule host does not wait;
- the sunset fade's stages and a boost's end come from `nina_tick` (the process's timers): up to a tick late;
- the glow's taste is her world's (as the linked binding had; the process had a memory of its own, lost at restart);
  its part of the day in her clock's zone (the process: the machine's);
- `get_states` over REST, not the websocket (the 256 KB cap); on connect it is read inside `nina_recv`, under the
  module's lock, while REST answers;
- `nina_home_wire` takes the map from `map` only (`map_path` ignored: a module has no files; Nina sends both);
- `ha_find` and `ha_automation` are always declared (plugin.yaml is static): without `config_mcp` they answer that
  ha-mcp is not set (the process did not list them);
- an `http_start` answer past 256 KB fails that request (kind 4) instead of being dropped;
- her posts refused while she starts are kept a minute and sent again (the process retried its HTTP posts).

## 7. Google: its sign-in Nina's (nina-google-plugin 0.8.0, branch unify/module)

`module: signin: [google]`; the module asks `token("google")` per call and `token("google renew")` once on a 401; it
never reads `google-token.json` nor calls Google's token endpoint. Nina's own `signin/` and `setup/google`
(branch unify/signin, merged into unify/facilities) carry the store, the sign-in and the cloud step, so a binary
needs no Google plugin code to set her up. A binary that still links the old binding (nina-ha-integration's
`cmd/nina`) shows the binding's Google card and not Nina's (no duplicate) until it stops linking it.

## 8. The phone without compiled-in plugins

nina-live `mobile/`: no blank imports, `go.mod` without nina-google-plugin and nina-ha-plugin; `google.go` gives
Nina's own `setup/google` and `signin` the app's Play services sign-in, the return URL and the busy service, as it gave
the binding. Her setup's Google card, the keyless keys and her Google sign-in are unchanged for the person.

What the phone **gains**: the same google-services and home-assistant modules as Pascal (installed and upgraded from
the marketplace, certified once); Home Assistant through the module path every desktop takes (startRemoteHome).
What it **loses** until the modules are on it: the binding's Google backends (agenda on Google, the read tools'
Google lists, albums, the Picker, YouTube) — the google-services module provides them (provides: agenda, media,
mail) once its `.wasm` is there; and a linked Home Assistant (none is configured on a phone today).

Two ways for the module to be there, both done:
- **The APK carries it.** nina-pocket branch `unify/modules` (claudia's repo; a branch, not merged): `build.sh` builds
  each plugin's module from its checkout beside (`cmd/*-module`, the `wasm:` its plugin.yaml names) with the Go it
  already uses (wasip1, `-trimpath`, no build id: the same bytes twice, so F-Droid's build from source matches) into
  `assets/plugins/<repo>/bin/`, as her marketplace installs it; the plugin checkouts are no longer required for the
  bind (replaced as before while a nina-live still links them). Go, not TinyGo: 2.6 MB and 3.2 MB instead of 0.3 and
  0.5 MB, with no second toolchain in F-Droid's recipe; TinyGo can replace it there later.
- **Her marketplace installs it.** A listed plugin whose module is missing from its bin/ is now taken from its
  installed copy when that has the module (app/plugins.go `withInstalled`), its settings kept.

Order: nina-live's `mobile/` without the binding and the APK with the module go together. A Pocket built from nina-live
main after this merge and nina-pocket main before `unify/modules` has no Google agenda until google-services is
installed from her marketplace (0.8.0 needs a release: the maintainer's word).

## 9. Results (2026-12-08)

| | google-services 0.8.0 | home-assistant 0.5.0 |
|---|---|---|
| module, TinyGo 0.45.0 `-opt=z -no-debug` (CI) | 293,375 bytes | 511,835 bytes |
| module, Go 1.26 wasip1 `-s -w` (CI) | 2,612,895 bytes | 3,199,274 bytes |
| frameworks in the module (`go list -deps`: fmt, reflect, os, encoding/json, net/http, net/url, YAML, gorilla, nina-live) | none | none (`errors` brings internal/reflectlite) |
| its tests over a fake host and fake servers | gmod: the process's answers, a refused token renewed once, her world's lines | hamod: Prana, follow and reconnect, registries, the apartment's discovery byte for byte as the process's, the Test, player, hush, agenda, wiring, `ha_*`, observed lines, glow step for step against `glow.Host`, a registry past 256 KB |
| loaded by nina-live's wasmplug (this branch) over fake servers | the Picker over `http` with tokens from `token`: a 401 renewed once, its sign-in file never read | discovery over a pulled socket equal to `discover.Run`, the Test, the wiring, 47 readings as `home_event`; and through `startRemoteHome`: home.overrides' YAML given as JSON (the person's word in the map), her world's events, `Device.Do` reaching `light.turn_on` |

**Found on the way (wire/sock, not changed here: the messaging layer's):** a websocket message whose last frame is an
empty continuation with FIN (gorilla's server writes any single write over twice its buffer, about 8 KB, so) is never
delivered: `ws.next` takes the empty final frame as the message's end and reads on for another frame, and `message`
waits for ever. Home Assistant's server (aiohttp) sends a message as one frame, so a real home is not affected; any
server that fragments is. Fixed 2026-12-09 in `ws.next`: an empty continuation with FIN returns, so `message` sees
the end (wire/sock/ws_empty_test.go; without it, the next message was read on into this one).

## 10. Retiring the process path

**Done 2026-12-09** (the maintainer: "remove code"; steps 3 and 4 below at once, once Pascal and the Pixel ran only
modules: communication 0.4.4, google-services 0.8.0, home-assistant 0.5.0, prana 0.3.0, tuya, host): the
supervisor's process run (`run`, the port, the TCP readiness), market's `release()` and its binaries, and the
process→module upgrade case (`ErrAtStart`) are gone. A `process:` manifest is refused at install
(`market.ErrProcessPlugin`) and, if one is still in a store, not started (its log says so). What served processes and
modules alike stays: the supervisor, `remoteWhatsApp` (her settings' WhatsApp card reaches a channel module's
`/whatsapp/…`), `procmedia.go`, `remotehome.go` (both over a module's address), the `chat_in` and `plugin_*` actions
(token-checked). Her screens now read a module's `media:` and `channel:` as what it provides (they read only a
process's before). The supervisor's tests run the test module (wasmplug/testdata/guest: a data file `mode` fails its
start, `hello` says which start answers). Still to do, outside nina-live: the plugins' `cmd/<process>` and release
jobs of binaries, the linked `binding/` packages (nina-ha-integration's `cmd/nina`), and data_get refusing every
`*-token.json`. The plan as it was:

What it is: `app/processes.go` (launch, the env, the posts' actions), `app/supervisor.go`'s process run (`run`,
`awaitReady`, `watch`, the port), `remoteWhatsApp` (her settings' WhatsApp card over a process), `procmedia.go`,
`remotehome.go`'s process half (its MCP dial, `ready`), market's `release()` (`bin/<os>-<arch>/<exec>` from a
release), each plugin's `process:` and its release job of binaries, and the linked `binding/` packages.

| Step | Gate | Change |
|---|---|---|
| 0 (now) | – | nothing removed; modules and processes side by side; the module path is what every new plugin uses |
| 1 | communication is a module (wire/, chat/), switched on Pascal by the maintainer (linked device migrated or relinked) | its `process:` gone from the marketplace's index; remoteWhatsApp unused |
| 2 | every entry of the marketplace's index is a module (a check in market's tests: an index entry with `process:` fails); home-assistant 0.5.0 and google-services 0.8.0 on Pascal, pero and the Pixel by the maintainer's word | plugin repos drop their binaries' release jobs; nina-ha-integration's `cmd/nina` stops linking the bindings |
| 3 | one release with no process running anywhere (her log: no "plugin X: started" of a process) | a `process:` manifest is refused at install ("process plugins retired: install its module"); the supervisor's process run kept, unreachable |
| 4 | a release later, nothing reported | remove the process run, `launch`'s ports and env, `remoteWhatsApp`, `procmedia.go`, market's `release()`, `processes_test`'s process cases; the plugins' `cmd/<process>` and `binding/` (and creds/, google/ setup parts) deleted; data_get refuses every `*-token.json`; docs/design/plugins.md and this file keep the history |

The supervisor itself stays: a module's generations, stop, restart and upgrade are the same code (modules.go).
