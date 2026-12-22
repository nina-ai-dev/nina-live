# Nina for someone new, or a machine with another job

_When:_ setting Nina up for a new person or giving a machine a different job (a home, a studio's desk): her
per-machine configs (~/.config/nina), the plugins to install, and which accounts, calendars, lists and channels she
uses there. Also when a request works on one machine and not another because a plugin or a target is missing.

There are no roles (nina-narratives `methodology/PREMISES-AND-ROLES.md`, 2026-12-19). Nina is the same person
everywhere; what she can do on a machine is the plugins installed there, and the widest image among them runs. This
folder keeps its name; what it described as a role (a `role` file, a workspace per place, role dashboards) is history.

## The parts

1. **Configs** (the machine's `~/.config/nina`: the nina-ui package writes a pair at her first start, never again; start from
   it): `nina.yaml`, the core (catalog root, tasks, search, `agenda:` targets for this machine's calendars and lists,
   `music.languages`, `youtube`, its `plugins:`, where the nina-ui package lists her personality `shipped: true`), and
   `dialogue.yaml` (sound devices, models, vocabulary, wake word, panel). They are the machine's own (no repository
   holds them since 2026-12-10); keep a copy before a change. A `role:` line is no longer read (her log says so once).
2. **Plugins** (her skills, from her Plugins card or `nina-plugin install`): a device plugin for each kind of device
   there (Home Assistant, Tuya, Prana; each brings household, the rules for behaving with them); Google Services for
   the person's agenda, mail and documents; communication for a WhatsApp number; kitchen, travel, feeds, search as
   wanted. Her personality comes with her. A studio's desk and a home differ only in what is installed and in the
   accounts below.
3. **Accounts and credentials**: the place's own Google account and Cloud project, its own WhatsApp number if any;
   skills under `nina/credentials`.
4. **Screens**: her panel's pages (nina-kiosk `ha-ui/www/nina`) on a Pi kiosk, a tablet or a browser. Home
   Assistant's dashboards and the per-role dashboards are retired (nina-kiosk tag `ha-integration-last`).

## Decide with the person

- Which Google account (her calendar, the person's calendar read only, the task list)?
- Which lists exist? A target with no entity is refused, and said: a desk needs no shopping list.
- Which voice languages and radio station languages (`music.languages`)?
- WhatsApp: none, a spare number (`answer: named`, groups to `show`), or the person's primary number (`answer: self`
  only: the "Message yourself" chat).
- Greeting whoever comes in: her Settings card's switch (off until turned on); her mood decides how far she goes.

## Check

- Her log at start: `her rules: …'s image (the widest installed)` names the plugin you expect, and every installed
  plugin is `ready`.
- A silent wake-cycle round (persona-testing) for each skill the machine should have, and one it should not (with no
  device plugin installed, "turn on the lights": she says there is no such thing).
