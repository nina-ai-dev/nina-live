# Her screens on Qt: one presenter, pluggable views (proposed, 2026-12-21)

The user, 2026-12-20: *"Okay, we have quite stable test suite. do small refactoring. to deploy Nina into AGL linux with
QT interface. we need to refactor separates view from presentation. Then we can replace config cards and her view
deploy into car infotainment system. do analyze what it means and how we can do it. Right now everything is in web view
and model presenter is JavaScript. How would we change architecture to replace web view with Qt based UI?"*

And, the same evening: *"Also, I would prefer that communication protocol, now abstracted as JSON, can be pluggable,
that on the Qt platform we can reuse OpenQT transport. between presenter and view."* The car integrator's requirements, below,
settle it: the Qt side is the integrator's own adapter.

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

## The goal

**A view draws and reports; the presenter owns the state and every decision; the protocol between them is typed and
versioned, and its transports are plugged in, not built in.** A Qt (QML) view on AGL is then one more view beside the
web and the phone, and needs no copy of the logic.

## The car integrator's requirements (2026-12-21)

The car integration sent its requirements for the presenter the same night (the user: *"extra thing you can ignore,
but just for your information, please try to comply"*). They are adopted here. Their main point: **Nina's
presentation logic is independent of its transport and rendering technology**, and the integrator supplies its own
transport adapters.

**The presenter is its own process**, between her agent runtime and the views, with **two transport boundaries
plugged in independently and working at the same time** (NPR-02, the most important):

```
 Nina agent runtime (her core, Go): reasoning, conversation, tasks
        │  semantic presentation interface
 ┌──────┴──────────────────────────────────────────────────────────┐
 │ Nina Presenter (a standalone process, externally supervised)    │
 │   presenter core: presentation state · lifecycle · interactions │
 │   system adapter (pluggable)          view adapter (pluggable)  │
 └──────┬──────────────────────────────────────┬───────────────────┘
        │ e.g. the integrator's system bus      │ e.g. HTTP+SSE (web), the integrator's Qt RPC
 system orchestration (foreground,       renderers: web view, Pocket's WebView,
 attention, controls; the car's)         the integrator's Qt/QML
```

| ID | Requirement | In this design |
|---|---|---|
| NPR-01 | Transport-independent presenter core | the core is a Go package with no I/O; adapters call it |
| NPR-02 | System-facing and view-facing transports, independently pluggable, concurrent | two adapter interfaces; each may have several instances at once |
| NPR-03 | Standalone, externally supervised process | `nina-presenter` binary; start, graceful stop, readiness, restart by the supervisor |
| NPR-04 | Versioned, typed contracts | one definition (`docs/protocol/presentation.yaml`), a version in every message |
| NPR-05 | Asynchronous, non-blocking | every exchange a message; no call waits on a renderer |
| NPR-06 | Full snapshot and incremental updates | `PresentationSnapshot` on (re)connection, `PresentationState` deltas with revisions |
| NPR-07 | Session identity, revisions, correlation IDs, expiration | in every message's envelope |
| NPR-08 | Reconnection, restart, stale-event rejection | a renderer reconnecting gets the snapshot; an event for an old revision or past its expiry is refused |
| NPR-09 | Presentation requests apart from operation authority | a selection is an `InteractionEvent`; only an `ActionOutcome` says an operation happened |
| NPR-10 | Headless; deterministic simulator | the core runs with mock adapters and injected events; contract tests |
| NPR-11 | No mandatory GUI framework | no Qt, no browser in the presenter |
| NPR-12 | External configuration, structured logging, health | a config file, JSON logs, `PresenterHealth` |

**The interface primitives** (proposed names, theirs), and what each is today:

| Primitive | Direction | Today |
|---|---|---|
| `PresentationRequest` | Nina → system | her tools' screen events (`tool`, `view`, the `screen` tool): shown at once, unasked |
| `PresentationDecision` | system → Nina | none: accepted, deferred or rejected by the car's foreground and attention arbitration |
| `PresentationState` / `PresentationSnapshot` | presenter → view | the sticky facts (`/api/state`), `/api/screen`, `/api/conversation` |
| `InteractionEvent` | view → presenter | `/api/do` actions; the choice cards already carry `card` and `generation` |
| `PresentationFeedback` | view → presenter | partly: `shown`, `stage_closed`, `stage_audio` |
| `ActionOutcome` | system → Nina | her tools' results, the domains' confirmed state |
| `PresenterHealth` | presenter → supervisor | none (plugin health is the pattern) |

**States of a presentation:** requested → accepted (or deferred, rejected) → applied → visible → dismissed, or
failed. A request does not mean it was shown; a selection does not mean the operation it asks for succeeded.

**What stays out of Nina's repositories:** the integrator's interface definitions and its system-bus adapter, its Qt
RPC adapter and QML, its deployment manifest and supervisor configuration, attention arbitration and control
bindings, the car's native service adapters, and its integration scenarios. Nina publishes the contract, the adapter
extension points and **reference adapters** (HTTP+SSE for views, which her web screens use; a reference system
adapter that accepts every request, for a home or a desk where nothing arbitrates).

## The pluggable protocol

**One definition, written once** (`docs/protocol/presentation.yaml`, proposed): the envelope (contract version,
session, revision, correlation ID, expiry), the model's properties (the conversation, her status and prefs, the open
card and the docked glyphs, the page, the plugins and their cards), the events, the interactions (each `/api/do`
action with its argument's type) and the feedback. From it:

- **JSON** (the reference adapters'): the JSON schema each message is checked against, in nina-testing's fake panel
  and in the presenter's contract tests. Today's wire is its first version.
- **Any other transport** is the adapter author's: the integrator generates its own interface definitions and its Qt
  side from the same definition. Nina does not depend on Qt, its RPC or the car's bus.
- **The port** in the browser (`nina-port.js`, step 2) is the web renderer's client of the view adapter.

**The audio does not cross the presentation contract.** On the head unit her runtime has the car's microphone and
speakers; the views only draw. The audio socket stays for a screen away from her (the phone, the tailnet).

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

1. **The protocol written down.** `view.yaml` from today's panel; JSON schemas generated; the fake panel and her
   panel's tests check every event and action against them. *Small.*
2. **Every view through the presenter's port** (nina-kiosk `nina-port.js`, 2026-12-21, branch
   `refactor/view-presenter`). No view builds her panel's URL, opens a stream or posts by itself. The transport is
   pluggable (`use(t)`: `{stream, call, socket}`). A unit test fails on any direct call outside the port. No change of
   look. *Small; done on the branch, see below.*
3. **The presenter pure.** No `window`, DOM or audio inside it, only behind platform adapters (browser, `NinaApp`,
   Qt). It then runs under node without a browser. *Small to medium.*
4. **The presenter process.** `nina-presenter`: the core (state, lifecycle, the envelope's rules, stale and expired
   events refused) as a Go package with no I/O; the two adapter interfaces; the reference adapters (HTTP+SSE views,
   accept-all system); config, JSON logs, health, graceful stop. Contract tests on mock adapters, headless, with
   injected events. Her runtime sends `PresentationRequest`s to it instead of screen events; the web screens connect
   to its view adapter; the JS presenter becomes the web renderer's adapter. *Medium to large.*
5. **Config cards as data.** The web draws the trees first, with the same look (screenshot tests). Then each plugin
   moves over, smallest first: host, prana, tuya, kitchen, communication. *Medium to large.*
6. **The car.** The integrator builds its system-bus and Qt RPC adapters and its QML renderer against the contract;
   Nina's side is the contract tests they run, and a desktop check that both adapter kinds work at once (the web view
   and a second view adapter, one disconnecting while the other stays). *Theirs; ours to support.*

A shortcut for a first demo in a car: AGL can show today's web screens in a Qt WebEngine view, with no refactoring.
That separates nothing, so it is a stopgap, not step 6.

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

## Open questions

- **The Qt transport** is the integrator's adapter (their Qt RPC), not Nina's choice: the earlier reading of "OpenQT
  transport" as Qt Remote Objects is no longer Nina's to decide.
- **AGL's UI**: AGL's recent demo images ship a Flutter home screen beside the Qt one (from memory, to check). Which
  release and which home screen do we target, and how does its app framework launch an app?
- **Where her core runs**: on the head unit (local audio, the Qt view draws only), or elsewhere (the audio over the
  socket, as for the phone)?
