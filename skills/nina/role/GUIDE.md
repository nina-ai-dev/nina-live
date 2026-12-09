
# Giving Nina a role

_When:_ Adapt Nina to a new role or place (a home, an office secretary, another person) — her per-machine configs (~/.config/nina), her role's workspace in nina-narratives (workspaces/<role>), and which Google account, calendars, lists and channels the role uses. Use when deploying Nina for someone new, giving a machine a different job, or when a request works on one machine and not another because the role lacks a target.

nina-live is the persona; a **role** is its adaptation to one place. The office machine
(`pero`, role `secretary`) is the worked example next to the home (`Pascal`, no role file).

## The four parts of a role

1. **Configs** (the machine's `~/.config/nina`: nina-core writes a pair at her first start, never again — start from it):
   - `nina-HOST.yaml`: the core (catalog root, Home Assistant url + token file, tasks, search, MCP,
     `agenda:` targets → this place's entities, `music.languages`, `youtube`, `whatsapp`);
   - `HOST.yaml`: the dialogue (sound devices, models, vocabulary for the place, wake word, panel).
   They are the machine's own (no repository holds them since 2026-12-10); keep a copy before a change.
2. **Dashboards** (retired with Home Assistant's dashboards, nina/ha-dashboards; at nina-kiosk's tag `ha-integration-last`): `ha-ui/roles/ROLE/dashboards/<name>.yaml` replaces `ha-ui/dashboards/<name>.yaml`
   of the same name; others stay the home's. `echo ROLE > ~/.config/nina/role` on the machine;
   `cmd/ha-ui` (and every update) reads it (`-role` overrides). The office drops the home's lights
   and air cards and shows its account's calendar, tasks and WhatsApp group.
3. **Rules** (her catalog for the role): not in the machine's configs. A role is a workspace of nina-narratives
   (`workspaces/home`, `workspaces/office`: its composition, capacity and director instance over the
   shared units), formalized and gated there. The core config's `home.root` points at it.
   (Until nina-live takes its members from a composition, every machine runs nina-live's
   `catalog/`; see nina-narratives `RUNTIME.md`.)
4. **Accounts and credentials**: the role's own Google account and Cloud project, its own WhatsApp
   number if any — skills under `nina/credentials`.

## Decide per role (ask the person)

- Which Google account (her calendar, the person's calendar read-only, task list)?
- Which lists exist? A target with no entity is refused, and said: the office needs no shopping list.
- Which voice languages and radio station languages (`music.languages`)?
- WhatsApp: none, a spare number (`answer: named`, groups to `show`), or the person's primary number
  (`answer: self` only — the "Message yourself" chat).
- Which screens: kiosk tablet (Pi + Firefox) or a desktop browser.

## Check

- `go run ./cmd/ha-ui` logs `role: ROLE` and the role's dashboards.
- A silent wake-cycle round on the machine for each capability the role should have — and one it
  should *not* (e.g. "turn on the lights" in the office: she says there is no such thing).
