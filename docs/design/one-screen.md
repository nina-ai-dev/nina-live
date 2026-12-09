# One screen for her, host and phone

The user, 2026-12-09: *"Check the Android implementation. We should share as much as possible with the host views
and pages, and the plugins of course. Survey what can be reused and what can be common, and how to organize the code
base for that reuse. Assets in the host and Android implementations."* The first example was the status line under
her name. On the host it read "asleep"; on the phone it read "asleep · listening for her name through Google". That is
fixed in nina-kiosk 3106413 (nina-testing d8b4842): one word, and a small cloud whose title says the rest.

This note covers what the phone already shares, where it still splits, and the organization proposed to close the
splits. It goes with [plugin-cards.md](plugin-cards.md), the card contract, and
[screens-presenter.md](screens-presenter.md).

## What is shared already

Nina Pocket (nina-pocket main 636d1d5) has very little UI of its own:

| part | host (a Pi, a desktop) | phone (Nina Pocket) |
|---|---|---|
| her screens | nina-kiosk `ha-ui/www/nina`, served by her panel (:8770) | **the same folder**, copied whole into the APK (`build.sh`: `assets/nina-ui`) and served by the same panel in the app |
| the page opened | `shell.html` (the kiosk) | `shell.html?remote&fps=20,8&lite&scale=0.7` (nina-live `mobile/persona.go`); `setup.html` in setup mode |
| her pages | `side.html`: Home, Music, Agenda, Weather, Communication, Surprises, Settings | the same `side.html`; the gear opens Settings |
| plugin cards | from her marketplace (`plugins-web/`) | the same files, shipped in the APK (`plugins/<repo>/web`) |
| plugin code | WASM modules in her process | the same `.wasm` files in the APK (nina-pocket unify/modules) |
| her persona | nina-live catalog, prompts | the same, copied in by `build.sh` |

So the phone's screen is already her screen. What remains are switches inside that shared code, one card that
stands apart, a second copy of some assets, and no tests of the phone's side.

## Where it still splits

**1. Branches on `window.NinaApp` in her shared code** (the app's Java bridge: `MainActivity.NinaApp`). There are 28
places in nina-kiosk today:

| what | where (nina-kiosk `ha-ui/www/nina`) | the three ways it is done now |
|---|---|---|
| her mic, her voice | `nina-card.js` 288, 1158–1174; `nina-presenter.js` 199 | phone: `NinaApp.get/set`; remote screen: the browser's own mic (`remote`); room: her panel's prefs |
| the radio | `nina-card.js` 375, 412 (`musicFollow`), 678, 891 | phone: the app's media player (`NinaApp.set("radio")`); host: MPD through her panel |
| opening a page | `nina-cards.js` 1271, 1343 | phone: `NinaApp.open` (the system browser); host: `window.open` |
| reading text aloud | `nina-cards.js` 1293, 1330 | phone: `NinaApp.say/hush` (Android's text-to-speech); host: `speechSynthesis` |
| turning the screen | `shell.html` 96–97, 277 | phone: `NinaApp.rotate`; host: the layout kept in `localStorage` |
| Home Assistant's button | `nina-card.js` 312, 403, 407 | phone: hidden, or it opens Settings; host: Home Assistant |
| guests over her face | `nina-card.js` 527, 665, 747 | phone: always; host: when configured (`guests`) |
| full screen, the listening bubble | `nina-card.js` 915, 1103 | phone: neither; host: both |
| pairing with a place | `MainActivity` `near*`, setup card | phone only |

Each branch is small. Together they mean the same card behaves three ways, and nothing tests the phone's way.

**2. The Android plugin's card** (`nina-pocket/plugin/web/android-card.js`) has its own `<style>` and its own card
layout. It does not use her frame (`Nina.ui.Base`), and its two settings are native checkboxes: "Running in the
background" and "Listening in the background". Her switch (nina-kiosk 8b0cdc2) reaches it only because her sheet is
adopted; its own layout still differs from the host card beside it. It is in no test fixture.

**3. The app's own Java views** are few and mostly belong there: the notifications ("Nina is online", "Her setup",
the background service), the mic and audio, and Android's intents. One is a page: "Nina did not start" is HTML written
inline in `MainActivity.startGo`, with her colors copied there.

**4. Assets**
- The APK copies all 9.7 MB of `www/nina`. That includes the development pages (`catalog.html`, `preview.html`,
  `scenes.html`; only `parallax-test.html` and `_test-*` are removed). The scenes and personas are 9.2 MB of it.
- nina-pocket `build.sh` re-encoded the faces and scenes at WebP quality 72 for the phone (IzzyOnDroid's 30 MB
  limit). The user, 2026-12-09: smaller phone images are not a target any more. The phone ships nina-kiosk's own files
  (nina-pocket 35ce49c).
- Her logo exists twice: nina-kiosk `ha-ui/kiosk/logo.png` (the kiosk) and nina-pocket `res/mipmap-*/ic_launcher.png`
  (made by hand 2026-11-27). Nothing keeps them in step.

**5. Tests**
- nina-testing drives the host's pages only.
- The phone's query (`remote&lite&scale=0.7`), its size (387 px wide on the Pixel) and `window.NinaApp` are never
  exercised.
- The status line was the first phone regression the user saw. Its test now runs at the phone's size, but the
  branches above still have none.

## The organization proposed

**A. One device layer in nina-kiosk: `nina-device.js`, exported as `window.Nina.device`.** Cards ask the device; they
never test `window.NinaApp`.

```js
const d = Nina.device;            // made once by shell.html / side.html from what is present
d.kind                            // "room" (her panel's own mic and speaker), "screen" (a browser remote), "app" (Nina Pocket)
d.has("homeAssistant")            // capabilities: homeAssistant, fullscreen, mediaPlayer, speech, near, rotate, guests
d.get("mic"); d.toggle("voice")   // her mic, her voice, the radio: one call, three backends
d.say(text); d.hush()             // the device's own text-to-speech
d.open(url)                       // the system browser on the phone, a tab elsewhere
d.turn("landscape")               // the screen's shape
```

- **Three backends.** `room` uses her panel's prefs, `screen` uses `remote.js`, and `app` uses `NinaApp`. Each sits
  in the one file, beside the others. A phone-only behavior is then a capability declared there, not an `if`
  inside a card.
- **The Java bridge stays as it is.** `NinaApp`'s methods are the `app` backend's whole surface, and that list is
  the contract between nina-kiosk and nina-pocket.
- **The steps.** The 28 branches move one area at a time: the toggles, the radio, opening pages, speech, turning,
  then the rest. Each step leaves the screens as they were, as the screens refactor did.

**B. The Android plugin's card onto her frame.** It becomes a `Nina.ui.Base` card built from the catalog's rows, as
the host card is, with the switch and no `<style>` of its own. It then wears her look on the phone as the host
card does on the host. (Step 3 of the screens refactor, plugins one at a time: this is the phone's plugin.)

**C. The phone in nina-testing.** A `phone` project:
- the Pixel's size, portrait and landscape;
- `shell.html` opened with `persona.go`'s query;
- a fake `window.NinaApp` (an init script) that holds mic, voice and radio and records `open`, `say` and `rotate`;
- the Android plugin's card in the fixture, read from a nina-pocket checkout.

Every device branch is then tested both ways at each change. This comes first, before A moves anything, as with
the screens refactor.

**D. One asset recipe, in nina-kiosk.** The images and how they ship belong together:
- **A list of what a device gets.** It is `ha-ui/www/nina/ship.txt` (or a `dev/` folder for the development pages).
  nina-pocket `build.sh` copies only what it lists.
- **One set of images.** The phone ships nina-kiosk's own (nina-pocket 35ce49c); no second variant.
- **Her logo from one source in nina-kiosk** (an SVG, or the kiosk PNG). The app's mipmaps are generated from it.
- **The "Nina did not start" page.** Optionally, it becomes a static page in the same folder, loaded from the APK's
  assets, so it keeps her look without copying her colors into Java.

**What stays separate on purpose**
- The app's Java: audio, the mic, notifications, intents, pairing.
- The phone's config (`mobile/nina.yaml`), which names its plugins: google-services and nina-android.
- The phone's own plugin data (`intents.json`).

## Order

1. nina-testing's phone project (C). It records today's phone behavior and must pass on nina-kiosk main as it is. Done:
   nina-testing a11eb07 (`tests/phone/`, `npm test`). The same tests against the real app on a Pixel 7 emulator
   come next.
2. `nina-device.js` (A), area by area, each with its tests first.
3. The Android plugin's card onto her frame (B), in nina-pocket. It reaches phones with the next app release, which
   the controller makes.
4. The asset recipe (D), in nina-kiosk first, then nina-pocket `build.sh` uses it.

nina-kiosk changes reach the phone only through a new APK build, so each step lands on the host first (Pascal's screens)
and on the phone with the controller's next Nina Pocket release.
