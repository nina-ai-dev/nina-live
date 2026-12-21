# Her screens on Qt: her core the presenter, two transports (proposed, 2026-12-21)

The user, 2026-12-20: *"Okay, we have quite stable test suite. do small refactoring. to deploy Nina into AGL linux with
QT interface. we need to refactor separates view from presentation. Then we can replace config cards and her view
deploy into car infotainment system. do analyze what it means and how we can do it. Right now everything is in web view
and model presenter is JavaScript. How would we change architecture to replace web view with Qt based UI?"*

How it was settled, the same night (the user's words):

- *"Also, I would prefer that communication protocol, now abstracted as JSON, can be pluggable, that on the Qt
  platform we can reuse OpenQT transport. between presenter and view."*
- The car integrator's requirements for the presenter (NPR-01..12, below): *"extra thing you can ignore, but just for
  your information, please try to comply."*
- *"move the presenter into Nina's core - as we figured out now, the automatic grade Linux new version relies on gRPC
  and protobuf. So we have to sync representation, but the transport is the same as currently can be used by our web
  view."*
- *"gRPC and proto both are pluggable in the presenter. Can you do this? quite happy with our HTTP and JSON right now.
  No need to redesign everything."*
- *"Actually, we can keep both adapters, and we can do the choice in the compilation time. It's almost the same like
  Nina core and Nina UI separation. Nina core still keeping the HTTPS session that we can view it in the browser. So
  this will be extremely useful for the testing."*

It follows [screens-presenter.md](screens-presenter.md) (one presenter, two layouts), [one-screen.md](one-screen.md)
(host and phone share the screens) and [plugin-cards.md](plugin-cards.md) (a plugin's cards, the catalog of
elements).

## What there is (read, nina-kiosk 91b39a0)

**Her panel speaks a small protocol** (fsttm-live `internal/plugins/web`, served by her core):

| | call | what |
|---|---|---|
| heard | `GET /api/events` (SSE: `ev`, `status`) | everything she does, as it happens |
| read | `GET /api/state` | prefs, choices, the sticky facts (screen, settings, view, narration, personas, …) |
| | `GET /api/recent`, `GET /api/conversation` | her recent records; the conversation so far |
| sent | `POST /api/do {action, arg}` | what the person did (about 70 actions: `type`, `wake`, `gesture`, `music`, `plugin_call`, …) |
| | `POST /api/prefs`, `POST /api/screen`, `POST /api/guest` | settings; what a screen shows (kept, restored); a guest's link |
| audio | `/api/audio` (WebSocket) | a remote device's microphone up, her voice down |

**Her screens are 7,100 lines of JavaScript** (nina-kiosk `ha-ui/www/nina`). A presenter exists (`nina-presenter.js`:
the conversation, the open card, the audio), but before this change every view also talked to her panel by itself:
about 100 places built her panel's URL, posted to `/api/do`, or opened its own event stream (seven copies of the same
stream factory). Half of the logic of her screens was therefore spread over the views.

**Plugins' cards are code**: each plugin ships a web component (`web/<plugin>-card.js`), restricted since 2026-12-08 to
her catalog of elements (`row`, `field`, `slider`, `toggle`, `button`, `note`, `list`, `pill`, `empty`), and talks to
its plugin through her panel (`plugin_call`).

**The Android app is already a second platform**: the same files in a WebView, with a bridge (`NinaApp`).

## The design

**Her core is the presenter.** It keeps what her screens show and decides; a view draws it and reports what the
person did. Nothing of this is redesigned: her panel's HTTP and JSON stay as they are.

**Transports are her core's plugins, chosen when she is built.** Her panel's HTTP server is already a plugin of her
core (fsttm-live `internal/plugin`: `plugin.Register("web", …)`, run with one `Host`: `Status`, `Prefs`, `SetPrefs`,
`Subscribe`, `Do`, `Choices`, `Log`). A gRPC server is a second plugin on the same `Host`:

```
 her core (Go): rules, tools, the presenter (plugin.Host)
   ├── web plugin: HTTP + SSE + JSON       always built; a browser can look at any build (the tests use it)
   └── grpc plugin: gRPC + protobuf        built with -tags grpc only (a car's Qt/QML head unit, through QtGrpc)
 both at once when both are built; either client may come and go
```

**One model, two encodings.** The gRPC contract (fsttm-live `api/panel/v1/panel.proto`) has typed messages, as the car
platform's own services do (applaunchd, agl-shell, KUKSA: gRPC with typed protobuf). The user, 2026-12-21: "agl
services communication is already on gRPC in protobuf, and it's more decided than to make Qt job easier." Each message
is the schema of her panel's HTTP JSON: its fields are named by that JSON's keys, and the HTTP routes and bodies don't
change. The adapter answers through her HTTP handler and reads its JSON into the messages; its tests read her real JSON
with unknown keys refused, so a key the proto lacks fails them. Integers stay integers (a protobuf `Value` would have
made every number a double, and QtProtobuf gives `Struct`/`Value` no QML side). What a viewer doesn't draw yet stays
HTTP only and is listed in the proto: the guest tickets, the facts and event kinds not typed, `bubble_points`. A
tool's own values (a card's `args`, the stage's options) are a string map, each a string or a value's JSON text.

| HTTP (web plugin) | gRPC (grpc plugin) |
|---|---|
| `GET /api/events` (SSE `ev`, `status`) | `Stream() → stream Event` (oneof: status, screen, prefs, turn, reply_done, tool, explanation) |
| `GET /api/state` | `GetState() → State{prefs, status, choices, facts.screen}` |
| `GET /api/conversation`, `/api/recent` | `GetConversation()`, `GetRecent() → Events` (the typed kinds) |
| `POST /api/do {action, arg}` | `Do(Action) → Status` |
| `POST /api/prefs`, `/api/screen` | `SetPrefs(Prefs) → Prefs` (a patch by presence), `SetScreen(ScreenWrite) → ScreenAnswer` |
| `POST /api/guest` | not carried yet (the guest tickets) |
| `/api/audio` (WebSocket) | not carried: a head unit has her core's own audio |

**On the browser side** her screens reach her panel only through `nina-port.js` (step 2): the one place that knows the
transport, with `use(t)` for another.

## The car integrator's requirements

The integrator asked for the presenter to be independent of transport and rendering, with a system-facing and a
view-facing transport plugged in at once (NPR-02, its main point). Where this design stands:

| ID | Requirement | Here |
|---|---|---|
| NPR-01 | Transport-independent presenter core | yes: the core knows `plugin.Host`, not HTTP or gRPC |
| NPR-02 | Independently pluggable transports, at the same time | yes, at build time (web always, grpc by tag); a system-facing one is one more plugin |
| NPR-03 | A standalone, supervised process | **no, by the user's decision**: the presenter is in her core; her core is the supervised process |
| NPR-04 | Versioned, typed contracts | yes: `panel.v1`, typed messages, the HTTP JSON's schema |
| NPR-05 | Asynchronous, non-blocking | yes: a stream and unary calls |
| NPR-06 | Snapshot and incremental updates | `State()` then `Events()`; a snapshot after reconnecting |
| NPR-07, 08 | Session, revisions, correlation, expiry; stale events refused | later: the choice cards' `generation` is the start |
| NPR-09 | Requests apart from operation authority | already: an action is a request; her core and the platform's services decide |
| NPR-10 | Headless, deterministic simulator | yes: her core runs without a screen; nina-testing's fake panel |
| NPR-11 | No mandatory GUI framework | yes: no Qt in her core; gRPC only with its tag |
| NPR-12 | Configuration, structured logging, health | her config, her event log; health: plugin health's pattern |

What stays the integrator's: its Qt/QML renderer and its system-side adapters, its deployment and supervision, its
attention arbitration and control bindings.

## Config cards become data

A plugin's card becomes **a tree of catalog elements with its actions** (JSON), not a component. The plugin answers
`ui/state` with the tree; a tap is an action (`plugin_call` with the element's `act`). The tuya card already works
almost this way (`ui/state`, `ui/login`, `ui/devices`). Each view draws the tree its own way: the web with her sheet
(`nina-ui.js`), Qt with a QML component per catalog element. A new plugin then works in the car with no Qt code.

What can't be data stays **web-only, by name**, behind a slot the Qt view shows as "on your phone": the video stage
(YouTube), Google's photo picker (web-only by Google's terms), the calendar's Google look. In a car these would also
be restricted while driving.

**Driving.** What may be shown while the car moves (no video, short text, fewer cards) is decided by her core, as part
of the screen model (`driving: true` in the model; her rules choose), never by the Qt code.

## Steps, each checked by the suite before the next

1. **The gRPC contract**, mirroring her panel's HTTP (fsttm-live `api/panel/v1/panel.proto`, branch `panel/grpc`).
   *Small; written.*
2. **Every view through one port** (nina-kiosk `nina-port.js`, branch `refactor/view-presenter`). *Small; done, below.*
3. **The gRPC adapter** (fsttm-live branch `panel/grpc`, 2026-12-21). In her panel's plugin, built only with
   `-tags grpc`; configured by `web.grpc: "127.0.0.1:8771"`. Each gRPC call is answered by her panel's own HTTP
   handler in the same process, so the routes, the JSON, the token (the call's `authorization` metadata), the
   writers' and guests' rules (the caller's address) and the event filter are the same. A build without the tag
   logs that `web.grpc` is not in it and serves HTTP alone. Tests: each call answers the same over both, events
   alike, the token asked alike; mutation-checked, `-race`. *Done on the branch.*
4. **What her screens show, kept in her core** (fsttm-live `panel/grpc`, nina-kiosk `refactor/view-presenter`,
   nina-testing `screens/shared`, 2026-12-21): the open card, the docked ones, the stage, so every view (a browser, a
   head unit) draws the same, at once and when it connects. *Done on the branches, below.*
5. **Config cards as data** (above; fsttm-live `panel/grpc`, nina-kiosk `refactor/view-presenter`,
   nina-host-plugin `cards/data`, nina-testing `screens/shared`, 2026-12-21): the host plugin's card first. *Done on
   the branches, below.* 5b, her tools' cards made by her core (the guests): *done on the branches, below*; it closes
   step 4's limit.
7. **Her Qt view, tested here first** (the user, 2026-12-21: "rewrite Nina-UI package as Qt application … reuse the
   test suite … to be sure that Nina as application with 2 views and 1 presenter with 2 protocols work properly";
   built locally with CMake, no Yocto yet). nina-kiosk `qt/` (branch `qt/view`, revisor), below. *In progress.*
6. **The car**: the integrator's Qt/QML client on the grpc plugin; a desktop check with a browser and a gRPC client
   at once, one leaving while the other stays. *Theirs; ours to support.*

A shortcut for a first demo in a car: AGL can show today's web screens in a Qt WebEngine view, with no change.

## Step 2, as done (nina-kiosk `refactor/view-presenter`)

`nina-port.js` is the one module that knows the transport. `port(panel)` has `stream`, `state`, `recent`,
`conversation`, `act(action, arg)`, `prefs`, `screen`, `guest`, `audio`, and `call(path, body)` for plugins' cards
(`window.Nina.api`, kept; `window.Nina.port` added). `panelOf(conf)` is the one rule for where her panel is.
`http` is her panel's transport; `use(t)` puts another in its place.

Moved onto it: the presenter, her face's card, her cards (`nina-cards.js`), the domain, narration, weather, people,
sensors and panels cards, the page view (`nina-view.js`), `side.html` and `shell.html`. The seven stream factories are
one. `nina-stream.js` (the plain script her own pages run first) stays: it is the HTTP transport's own part.

Checked (2026-12-21): nina-kiosk's unit tests, 159 of 159 (main: 155 of 155), with `nina-port.test.mjs`: the guard,
and what each verb sends on a fake transport. nina-testing's browser suite (fake, phone, voice; nina-testing 74842a8)
against the branch: 134 of 135 in a full run, the one a voice recording's likeness under load (0.60, wants 0.8); the
voice project alone 123 of 123 twice, and the settings and slot tests alone 17 of 17 twice. Main in the same full run:
128 passed, 2 failed (the settings screenshots and a slot's scroll, both under load), 5 did not run.

## Step 4, as done

**Her panel keeps one record** of what her screens show: `guests` (the tools' cards, their glyphs), `openGuest`,
`stg` (the stage). `POST /api/screen` (gRPC `Screen`) replaces the fields it names; each write takes the next revision
`rev`, its time `at`, the run `epoch` (when her panel started: a restart is told from a change), and the writer's
`from`, and is told to every screen as an event `screen` with the whole record, over HTTP and gRPC alike. `/api/state`
carries it (`facts.screen`) for a view starting. Her core writes it too (a host event `screen_set`).

**Two ways to write.** A write may name the `rev` it was made from: when that is no longer the last it is refused
(HTTP 409; over gRPC the answer `{error, screen}`) with the record as it is now. That is for a client that rebases
(a head unit, NPR-08's start). Her web screens write without it: the last write is the record.

**Her web screens** (`nina-presenter.js`): a page follows another screen's write or her core's (`nina-card follow`:
the glyphs, the open card, the stage; a stage that is the same plays on, another comes still, so a video plays where it
was asked, not on every screen). A page with a change of its own not yet told holds what it hears and tells its own;
what it held is shown only if it came after. A page that reconnects takes the record it missed; another epoch resets
its count. A glyph's tap is told too (it was not: the record missed it).

**The limit.** Each screen still draws a tool's card from her events by itself and tells it half a second later. A
person's change on another screen inside that half second can be overwritten by that write. It closes when her core
draws her tools' cards (step 5b: her tools' cards made by her core), and her screens only tell what the person did.

Checked: fsttm-live, a write told to two streams and kept, a stale write refused, fields merged, her core's write
naming no screen, the epoch (mutation-checked, `-race`, with and without `-tags grpc`); nina-kiosk, 165 unit tests
(`nina-screen-shared.test.mjs`: two pages on a fake panel, the race, the held record, the epoch); nina-testing,
`screens-shared.spec.mjs` (two real pages: docked on one, docked on the other and opened back; her core's write on both;
a screen starting later), 45/45 repeated, failing on nina-kiosk main as it should; the full suite 138/138. Found on
the way: a write's `from` stayed in the record, and the page that wrote before took her core's write for its own.

The payload type is settled: typed messages (the user, 2026-12-21; fsttm-live `a94b4cf`). The AGL image needs `qtgrpc`
(meta-qt6, PACKAGECONFIG qml) for a QML viewer. Open from nina-qt's review (s-79c601f9): a stream `seq` for gaps in the other events, health and reflection (step 6), the peer address across a VM.

## Step 5, as done

**The data.** `panel.proto` has `Card` (title, sub, icon, scene, alert, content) and `Element`, one of her catalog's
elements each: row, field (text, number, URL, secret, select), slider, toggle, choice, switch, button, note, warn,
heading, text, list (items with a time, a name, words, a mark, a button of their own), pill, empty, image, code. A
button or switch carries an `Act` (a path of the plugin's, and args). A tap calls the plugin (`plugin_call`, its path)
with the card's named values as strings, the act's args over them; the plugin answers with its card again. The event
`{ev: plugin, event: ui_card, …the card}` is typed over gRPC as `Event.ui_card` (`PluginCard{plugin, card}`).

**The host plugin first** (`cards/data`): `card.go` builds its card from its state in a buffer made once (a reading
still allocates nothing): its settings form, its sensors (the chosen one and those over the warning marked), the
owner's phone (each paired one with its Remove, Pair). Told as `ui_card` before `host_state` (her Sensors card reads
the state), and on `/ui/card`. A pairing's key is never in the card: a `code` element names the event that brings it
(`host_pairing`), shown while the pairing is open (tested: no key in any `ui_card`). `web/host-card.js` is retired;
`cards.json` names her `nina-plugin-card`. The card is pinned (`plugin/testdata/card.golden.json`); fsttm-live reads a
copy of it strictly against `Card`, so a key the proto lacks fails there.

**The web's view** (`nina-tree.js`, `nina-plugin-card.js`): the tree drawn with her sheet; a value being typed is kept
through a redraw (a reading every 30 s redrew the old form under the fingers) until an action is answered. Her
catalog gains heading, text, image and code. A Qt view draws the same data with a QML component per element.

Checked: fsttm-live, the host's real card typed (mutation-checked: a dropped field, the event left untyped); the host
plugin's Go tests (its card, golden, no allocation, the key not in the card; an alert mutation caught); nina-kiosk, 169
units (`nina-tree.test.mjs`: every proto element drawn and in her catalog, values, acts, escaping); nina-testing,
`plugin-card-data.spec.mjs` (drawn from data, Save with the card's values, Remove its own, typing kept, the code from
its own event; mutation-checked, failing without the card), the full suite 140/140, the settings and catalog looks
rewritten for the new card.

**No maps in panel.v1** (from the car client's review, 2026-12-21): QtGrpc makes a proto map a `QHash` QML cannot
read, and a tap needs `Act.args`. Each of her JSON's keyed objects is a list of a message with a string `key`
(`Arg{key, value}`, `Choices{key, values}`, `Guest` with its `key`); the adapter reads and writes them from the
descriptors, so her HTTP JSON is unchanged, and a test refuses any map in the proto.

Left: the other plugins' cards (tuya, prana, home-assistant, communication) move the same way, each with its golden;
her own cards (settings, models…) stay hers until a Qt view needs them; 5b, her tools' cards.

## Step 5b, as done

**Her core makes her tools' cards** (nina-live `guests`): a tool's event puts its card in the record (a `screen_set`
with `put` by key) and opens it; the radio's STOP drops its card; her explanation fills her narrate tool's card within
3 minutes; none of the weather while its graph is on her stage. The rules are those her web view had, moved unchanged.
No view makes a card of a tool any more; each shows the card her core opened its own way (over her face; beside her
pages only with a page of hers, else its glyph).

**Writes by what changed** (fsttm-live): a write may name guests by key against the record as it is (`put`, `drop`),
and its open card with the one it saw (`openWas`: taken only when the record's is still that one). Her web page tells
what the person changed that way, from the record it last heard; its own write told back is shown when it carries
more. So a card her core puts, and a person's dock on any screen at the same moment, both stay: step 4's limit closed.

Checked: nina-live, each rule (mutation-checked), `app` vetted; fsttm-live, put/drop and openWas (-race, both
builds); nina-kiosk, 170 units (the race: her core's card and a person's dock both kept; failing before the fix);
nina-testing, the fake panel with her core's rules (`fake/guests.mjs`), a two-screen spec (a tool's event alone makes
no card; her core's put on both screens; a dock meanwhile and her core's next card both kept, 3/3), the suite 141.

## Step 7: her Qt view

**Toolchain** (Pascal): Qt 6.12.0 at the revisions AGL's meta-qt6 pins, built from the local Yocto mirrors (no
network): qtbase, shadertools, svg, languageserver, declarative, grpc. CMake 4.3.1 (Qt 6.12 needs 3.25) is Yocto's
cmake-native, copied; protoc 3.12.4 with proto3 `optional` allowed. qtimageformats (WebP: her scenes) is not in the
mirrors, nor in the AGL demo image: her card's ground is shown until it is.

**The app** (nina-kiosk `qt/`): a view, no logic of hers. Its port reads panel.v1 over QtGrpc and gives the QML its
protojson (the fixtures `api/panel/v1/testdata`); one QML component per catalog element; her card frame; her tools'
cards from the record; her settings (prefs, the plugins' data cards); her pages' navigation. QtQuick.Controls Basic
under her own look; focusable cards (a car's rotary binding moves through them); the window's size followed
(1280×400 at first). A probe for the tests, on only with `NINA_QT_PROBE`.

**Tests**: nina-testing's `qt` project runs fsttm-live's `cmd/panel-bridge` (her panel's gRPC through the same typed
adapter, in front of the fake panel) and the app offscreen, a web page on the same panel: `tests/qt/views.spec.mjs`
(her core's card on both; docked on one, docked on the other; a preference; a plugin's card from data).

**Contract additions for it**: no maps (keyed lists); `Facts.plugins`/`Event.plugins` (a plugin's `cards.json`
`"data"` slots); `Event.code` (a Code element's image and text); ScreenWrite `put`, `drop`, `open_was`.

## Step 7b: one panel, her own core, her profiles

**One panel** (the user, 2026-12-21): her Qt app is one upright panel, her face's, as her web view upright: Home and
Settings lay her pages over her face, her name brings her back (and a page's stay, ten minutes, as shell.html).
1280×400 is the later infotainment port, not this design.

**Her own core** (the user: "the app open Nina core on Unix socket transport unique endpoint, and I can basically start
as many Nina app Qt UI as I want"; "if we still keep web transport … it should be in randomized port also. and
somewhere in the settings panel user can see the port"): the app starts her core (`--core`), on a socket in its
runtime folder (0700, the socket 0600) and HTTP on a random loopback port; her facts' `panel` (Endpoints, as bound)
shown in her settings ("Her panel"). The core dies with the app (PR_SET_PDEATHSIG), is stopped on its quit; a core
that cannot start says why in the panel. fsttm-live `web.Listen` (host:0, unix:/path), nina-live `nina` and
`nina-local` `-web`/`-grpc` (port 0 resolved once: her plugins' NINA_URL the same). Tested with a stand-in core
(nina-testing tests/qt/core.spec.mjs: two apps, two sockets, quit, kill, a fault).

**Her profiles** (the user: "each user profile get separate data. when i go trough setup i link app to account. account
create new data profile. when starting we create profiles launch in gnome. like right now i have few chrome
profiles"). The design proposed, not built yet:
- a profile is a folder that is her core's HOME (as Nina Pocket's app files: `nina-local -home DIR`, nina-live
  mobile/cmd/nina-local): her config, keys, Google token, log, plugins, catalog; nothing of another profile's or of
  the machine's own Nina. Under `~/.local/share/nina-qt/profiles/<id>/`.
- a new profile: made from Nina Pocket's config (run.sh prepare; later a template the app ships), her core started on
  it in setup (no keys yet), her guided setup opened (her settings' setup, in the browser at her random web port, or
  drawn by the Qt view later); her Google account linked there names the profile.
- each profile a launcher in GNOME (`~/.local/share/applications/nina-<id>.desktop`: Name "Nina — <account>", Exec
  `nina-qt --profile <id>`, StartupWMClass and the app's desktop file name `nina-<id>`, so its windows group apart).
  `nina-qt` with no profile: a picker of profiles and "Add", as a browser's.
- one core per profile: its socket is the profile's (`<runtime>/nina-qt/<id>.sock`); a second window of the same
  profile attaches to the core that answers there (web.Listen refuses a socket a live core answers on), a window of
  another profile starts its own core.
- open: two profiles' cores at once share the machine's microphone and speaker (each her own wake word): a profile not
  in front is quiet, or one profile hears at a time.

## Open questions

- **AGL's UI**: which release and which home screen (Qt or Flutter) do we target, and how does its app framework
  launch an app?
- **Where her core runs**: on the head unit (local audio; the view draws only), or elsewhere (the audio over the
  socket, as for the phone)?
