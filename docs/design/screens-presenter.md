# Her screens: one presenter, two layouts (proposed, 2026-12-02)

The user, 2026-12-02, after the portrait/landscape switch: "mic and voice state not inherited when I change it to
portrait; the first time the weather was a black card; she said the weather was already open, but moving between
screens doesn't preserve the card; the chat disappeared. Probably it's worth doing the proper design between view and
presenter. Then we can reuse the presenter in Android."

## What happens today (read)

Her screens are nina-kiosk's `ha-ui/www/nina`: `shell.html` (her panel and the side page, the layout), `nina-card.js`
(1,277 lines: her face, the conversation, the cards over her face, the stage, this device's audio), `side.html`
(her pages, the breadcrumb), the domain and weather cards. The Android app copies the same files and loads
`shell.html?remote` in a WebView, with a bridge (`NinaApp`: say, hush, open, get and set mic and voice).

Each page holds its own state in memory, and each view holds part of it:

| State | Where it lives | What the switch does to it |
|---|---|---|
| the conversation | `__ninaHub` in the page | gone (the page reloads) |
| the cards over her face, their glyphs, the stage | `nina-card` | gone |
| the side page's breadcrumb | `side.html` | gone |
| mic and voice | the panel (the room's) in landscape; this device's (`remote`) in portrait | another pair of switches |
| what she showed | her conversation only (the server keeps no screen state) | she says "already open", the page shows nothing |

Two causes:

1. **State lives in views**, and the switch reloads the page.
2. **The layout and the audio are one switch.** `REMOTE` means both "her screen alone" (portrait) and "this
   device's microphone and speaker" (away from her). On a desktop next to her, portrait should keep the room's
   mic and voice.

The black card is a third, smaller thing. In portrait, "show the weather" opens the stage, whose background is
black, and the weather card is now see-through.

## Proposed

**A presenter per page** (`nina-presenter.js`): the one state of her screens, and the only thing that talks to her
panel. Views render it and send it intents; they hold no state of their own.

- **State:** the conversation; the open card and the docked glyphs (each tool's, the stage's); the side page's page
  and breadcrumb; the layout (portrait or landscape); where the audio is (the room, this device, her app); the
  plugins and the settings.
- **Intents:** `say(text)`, `open(card)`, `dock(card)`, `close(card)`, `go(page)`, `turn(layout)`, `mic(on)`,
  `voice(on)`.
- **Events:** one `change` with what changed; views re-render that part.

**Views** are the face and chat (`nina-card`, its rendering only), the pages (`side.html`), and the cards (domain,
weather). Portrait and landscape are two arrangements of the same views. The switch re-arranges them without a
reload, so nothing is lost.

**What must survive a reload or another device comes from the server**, not the page:
- **The conversation:** her panel answers the last turns from her log (a new read-only endpoint), and a page
  starting loads them.
- **What her screens show:** a sticky fact on her panel (as `view` and `narration` are now): the open card, the docked
  ones, the side page's page. A page starting restores it, and Nina's "already open" is then true on every screen.

**The audio is its own setting, apart from the layout**:
- **The room's:** a screen next to her, either layout.
- **This device's:** a screen away from her (the tailnet, a phone).
- **The app's:** Android.

The presenter picks it once, from the place (`?remote`, https, her app), never from the layout, so mic and voice
keep their state across the switch.

**Android** keeps the same presenter in its WebView. `NinaApp` becomes the presenter's platform adapter (audio, say,
open), next to the browser's (the panel's prefs, or `getUserMedia` away from her). One presenter, two platforms, two
layouts.

## Steps (each its own commit, checked in the browser in both layouts, and on the tablet before a release)

1. **The presenter, the switch without a reload, the audio apart from the layout.** Fixes mic and voice. The
   conversation and the cards move into the presenter, so they survive the switch. The stage's background follows
   the card's veil, which fixes the black card.
2. **The conversation from her panel:** nina-live's endpoint, with a test, and the presenter loading it. Fixes
   the chat after a reload or on another screen.
3. **What her screens show, kept on her panel:** the sticky fact, the presenter restoring it. Fixes "already
   open" on a screen that shows nothing.
4. **Android:** nina-pocket's PINS moved to these commits, the app built, and the tablet checked upright and on
   its side.

## Not changed

Home Assistant's dashboards (`nina-domain-card` inside Home Assistant), her panel's API apart from the one new
endpoint and fact, and the cards' look.
