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
