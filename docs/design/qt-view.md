# Her screens on Qt: one presenter, pluggable views (proposed, 2026-12-21)

The user, 2026-12-20: *"Okay, we have quite stable test suite. do small refactoring. to deploy Nina into AGL linux with
QT interface. we need to refactor separates view from presentation. Then we can replace config cards and her view
deploy into car infotainment system. do analyze what it means and how we can do it. Right now everything is in web view
and model presenter is JavaScript. How would we change architecture to replace web view with Qt based UI?"*

And, the same evening: *"Also, I would prefer that communication protocol, now abstracted as JSON, can be pluggable,
that on the Qt platform we can reuse OpenQT transport. between presenter and view."* We read "OpenQT transport" as
**Qt Remote Objects** (QtRO: a source object shared with replicas over a local socket or TCP). This is to be confirmed;
the alternative, Qt WebChannel, is under Open questions.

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

**A view draws and reports; the presenter owns the state and every decision; the protocol between them is one
definition with several transports.** A Qt (QML) view on AGL is then a third view beside the web and the phone, and
needs no copy of the logic.

```
 her core (Go): rules, tools, her panel; the presenter's state ("what her screens show")
        │
   view protocol: one definition (model, events, actions)
        │                                   │
   transport: HTTP + SSE + JSON        transport: Qt Remote Objects
   (her panel, today)                   (a .rep generated from the definition)
        │                                   │
   web view (browser, Pocket's WebView)  Qt/QML view (AGL head unit)
```

## The pluggable protocol

**One definition, written once** (a YAML in nina-live: `docs/protocol/view.yaml`, proposed): the model's properties
(the conversation, her status and prefs, the open card and the docked glyphs, the page, the plugins and their cards),
the events (her event stream's kinds), and the actions (each `/api/do` action with its argument's type). From it:

- **JSON** (the web's): the JSON schema each event and action is checked against, in nina-testing's fake panel and
  in her panel's own tests. Today's wire stays as it is.
- **Qt Remote Objects** (the car's): a `.rep` file (`PROP`s for the model, `SIGNAL`s for her events, `SLOT`s for the
  actions), compiled by Qt's `repc` into a source and a replica. QML views use the replica: properties bind, signals
  arrive, slots send.
- **The port** in the browser (`nina-port.js`): its methods are the actions and reads. Generated later; written by
  hand now (step 2).

**Where the QtRO source runs.** Her core is Go; QtRO's wire format belongs to Qt, and no Go implementation of it is
known to us. So the first QtRO source is a **thin adapter** in C++ on the head unit (`nina-qt-bridge`, proposed). It
speaks the JSON transport to her panel and is the QtRO source to the QML views. It holds no logic of its own: each
property, signal and slot maps one to one onto the definition, and is generated from it. If the adapter proves to be
in the way (latency, one more process on the head unit), her core may speak QtRO itself later, behind the same
definition. The views would not change.

**The audio does not cross the protocol on the head unit.** Her core runs there with the car's microphone and
speakers (PipeWire on AGL; to be checked), so the Qt view only draws. The audio socket stays for a screen away from
her (the phone, the tailnet).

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
4. **The screen model in her core.** Her core publishes what her screens show as one sticky model (it keeps part of it
   already: `/api/screen`, `/api/conversation`); the JS presenter becomes an adapter. "Already open" is then true on
   every screen. *Medium.*
5. **Config cards as data.** The web draws the trees first, with the same look (screenshot tests). Then each plugin
   moves over, smallest first: host, prana, tuya, kitchen, communication. *Medium to large.*
6. **The Qt view.** First a QML app on a desktop against her panel through `nina-qt-bridge`, then an AGL image in an
   emulator, then the head unit. *Large.*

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

Checked: nina-kiosk's unit tests (159, including `nina-port.test.mjs`: the guard, and what each verb sends on a fake
transport); nina-testing's browser suite (fake, phone and voice projects) against the branch.

## Open questions

- **"OpenQT transport"**: Qt Remote Objects, as assumed here? Or **Qt WebChannel**, whose wire is JSON (her core could
  speak it directly, with no adapter) but which is untyped and meant for Qt and web content together?
- **AGL's UI**: AGL's recent demo images ship a Flutter home screen beside the Qt one (from memory, to check). Which
  release and which home screen do we target, and how does its app framework launch an app?
- **Where her core runs**: on the head unit (local audio, the Qt view draws only), or elsewhere (the audio over the
  socket, as for the phone)?
