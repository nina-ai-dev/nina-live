# A plugin's cards on her screens (design, claudia, 2026-11-28)

The user: *"keep web cards in plugin. add them on nina screen when plugin added. same for google apps."*
docs/design/plugins.md already counts "setup and cards" among a plugin's parts; this is how the cards
travel with their plugin and appear on her screens (her own panel's side page, the tablet's settings and
pages) only when the plugin is in the deployment.

## What moves where

| Repo | Its `web/` | Today in nina-ha-integration `ha-ui/www/nina/` |
|---|---|---|
| nina-ha-plugin | the home's domain cards: lights (the bedroom light's swatches), air, media (the stage, videos), comfort, scenes; the sound bubble | `nina-domain-card.js`, parts of `nina-cards.js` (bubble, stage, media) |
| nina-google-plugin | agenda (calendar, lists), photos (the slideshow, Add photos / the Picker), YouTube's videos | parts of `nina-cards.js` (photos, the album card), the agenda domain card |
| nina-live (the persona's own presenter) | her face and conversation (`nina-card.js`), the shell, the side page's frame, the core pages: Home (clock), Settings (her settings, the guided setup, models, activity), Surprises; the shared look (`nina-shim.js`, the card scheme) | the rest of `www/nina/` |

The presenter UI that every deployment has (her face, the side page, the setup card) is the persona's, so it
lives with nina-live; nina-ha-integration keeps only what composes her with Home Assistant's dashboards.

## A plugin's web part

`web/cards.json` in the plugin, beside its card modules:

```json
{"plugin": "nina-google-plugin", "title": "Google",
 "modules": ["agenda-card.js", "photos-card.js"],
 "pages": [
   {"path": "agenda", "title": "Agenda", "icon": "mdi:calendar-heart", "cards": [["nina-agenda-card", {"view": "^(calendar|list|todo)"}]]},
   {"path": "photos", "title": "Photos", "icon": "mdi:image-multiple", "cards": [["nina-photos-card", {"album": "Nina's gallery"}]]}],
 "home": [["nina-agenda-card", {"compact": true}]],
 "tools": {"calendar": "agenda", "lists": "agenda", "screen": null}}
```

- `pages`: tabs it adds to her side page; `home`: cards it puts on her Home page; `tools`: which of its tools
  bring which page up (today's `views.json`, per plugin).
- Its modules import the shared look from her own UI (`/nina/nina-shim.js`, the card scheme), never a copy.

## The runtime (nina-live)

- The deployment names its plugins (the registry's list; until then, nina.yaml `plugins: [{name, path}]`).
- Her panel serves each plugin's `web/` at `/plugins/<name>/` (the web plugin's `static` map, set by the app).
- A sticky `plugins` event: `[{name, title, web: "/plugins/<name>/", cards: <its cards.json>}]`.
- The side page keeps its core pages and builds the rest from that event: it imports each plugin's modules,
  adds its pages and Home cards, and merges its tool→page map. A plugin added (its setup done, the app
  restarted) brings its tabs; one removed takes them away. No plugin: Home, Settings, Surprises only.
- The phone app ships the plugins it carries in its assets (`plugins/<name>/web/`), the same layout.

## Steps

1. nina-live: `plugins:` in the config, `/plugins/<name>/` served, the `plugins` event. (claudia, small)
2. side.html builds its pages from the event; the core pages stay. (claudia)
3. The cards move: HA's into nina-ha-plugin `web/`, Google's into nina-google-plugin `web/`, each with its
   `cards.json`; nina-ha-integration drops them. (claudia, with nina-lead's review: the plugin repos are new)
4. When the registry lands (nina-lead), it fills `plugins` instead of the config.

Tested: Pascal with both plugins (the pages as today); the tablet with Google only (no Light/Air tabs).

## Her page's look, a plugin's content (claudia, 2026-12-08)

The user, 2026-12-08: *"each plugin beside code and rules has a button in top bar, collapsed card for Nina home,
expanded card for Nina home, and settings card … plugins gives only the graphical elements and aligned card
structure, the styling and card positioning is handled in the main page. It also means that we provide catalog of the
common elements with the name selectors."* Today each card brings its own CSS (the Home Assistant plugin's whole), and
where a plugin's card goes is decided case by case in `side.html`. The contract:

**What a plugin gives** (its `web/cards.json`, all optional):

| slot | where | what the plugin gives |
|---|---|---|
| `button` | her card's top bar, beside the gear | `{icon, title, opens}`: `opens` a page of hers or of the plugin, or `settings` (its card there) |
| `home` | her Home page, collapsed | `[tag, conf]`: its card's element |
| `expanded` | over her face, large (a tap on the collapsed card's icon, or her tool) | `[tag, conf]`, or none: the `home` element with `expanded: true` |
| `settings` | her Settings, after her own cards | `[tag, conf]` |

Its elements extend `window.Nina.Base` and fill only the content: `this.frame(scene, frames, icon, title, sub)` returns
`.content`, made of the catalog's elements, with no `<style>` and no `css` of their own. Its scene is one of hers
(`scenes/`).

**What her page owns:** where each slot goes and in what order; the frame (`ha-card`, the scene `.bg`, the head
`.icon .title .sub`); the look of every element (`nina-ui.js`: one sheet, adopted first in every card's shadow root:
her page may change it, every card follows); collapsing and expanding.

**The catalog** (`nina-ui.js` `CATALOG`, drawn by `/nina/catalog.html`): `row` (`.row > label`), `field`
(`input`, `select`), `slider` (`input[type=range] + .val`), `toggle` (`input[type=checkbox]`), `button`
(`button`, `button.ghost`), `note` (`.note`), `list` (`.list > .item > .when + .what`), `pill`
(`.pill`, `.pill.open`, `.pill.ruled`), `empty` (`.empty`). An element missing from it is added to the catalog (her
page), never styled in a plugin.

**Steps**, each checked with nina-testing (`npm test`: her screens against a fake panel, screenshots card by card;
`tests/ui.spec.mjs` lists the cards not yet on her sheet, a list that only shrinks):

1. `nina-ui.js`: her sheet (the scheme from `nina-cards.js`, unchanged) adopted by every card on `Nina.Base` and her
   inline cards; `window.Nina.ui` (the sheet, the catalog); `catalog.html`. No change of look. (nina-kiosk)
2. Her own cards with their own style onto it: domain, weather, narration (and its settings). Their styles become
   catalog elements where they repeat.
3. cards.json's four slots read by `side.html` and her card (the top bar's `button`); the case-by-case code for
   plugins (`ours`, `mine`, the Home Assistant tab by name) goes.
4. Each plugin onto the contract, the smallest first: host, prana, tuya, then Home Assistant (its card rebuilt on
   `Nina.Base`), communication. The fake panel serves each plugin's `web/`: the tests run against its branch.
