# Plugins: Nina's competences, and the knowledge that transfers (2026-11-28)

The user's architecture, agreed on 2026-11-28. The runtime is nina-lead's; the user gives the
architecture.

> **Since 2026-12-19: one Nina, many skills** (nina-narratives `methodology/PREMISES-AND-ROLES.md`). There is no
> place or role, so the "Deployments" below are sets of plugins, not kinds of Nina. Office Worker is gone: its
> repository is nina-personality-plugin, the `personality` plugin (her cognition over her own domains, shipped with
> her in nina-core), and its twenty-member image is the household plugin's (how she behaves with a home's
> devices). A plugin is mechanical (a device provider, a sensor, a service) or a field of its own (the kitchen, the
> household); her personality is never split into one. Every plugin is a WASM module in her process
> (plugin-unification.md); every installed plugin's tools are hers; the widest installed image runs.

## Three layers

**1. The persona: who she is, the same everywhere.** The generalist Nina has:

- her voice and character;
- her memory (the log) and a world rebuilt from it;
- her own clock (timers, routines, waking herself);
- her cognition (attention, what she keeps, escalation).

She talks and reasons about anything, and acts in no particular field. Her semantic world is the
generic one: people, time, her schedule, her own things (metis-worlds `semworld`). She alone is a
deployment, tested on the tablet.

**2. The plugin: a competence, and the knowledge that transfers.** A plugin is a field of work,
packaged:

| Part | What it is | Transfers |
|---|---|---|
| **Domains** | certified, precompiled Metis packages: what the actions mean, what they need and use up (linear logic: resources consumed and produced), what must stay true | yes: the knowledge |
| **Interface** | what the domains ask of the world: the ports, devices and lists they read and command (an interface package) | yes: the contract |
| **World extension** | what it adds to her semantic world: Home Assistant's is the flat's topology and its set of sensors and devices; a kitchen's, its inventory and tools | yes: its schema; each place supplies its own instance (the map) |
| **Skill** | for the LLM: when and how to use it (pi's skill format) | yes |
| **Certificate** | the composition the plugin's owner certified: the image hashes and the scenarios passed (its book, the SITL) at this version | yes, as evidence |
| **Bindings** | connectors that meet the interface: MCP to Home Assistant, Google's APIs, WhatsApp, a recipe library | no: one per backend, replaceable |
| **Setup and cards** | how a person connects it (the guided steps, the keys) and its cards on her screens | with the binding |

The domains, their interface and the world's schema are the knowledge. A binding is plumbing:
the Home Assistant plugin's knowledge (devices, sensors, rooms, scenes, what is safe) works against
another home hub with another binding. Some plugins have no binding at all: Office Worker was
knowledge of how to work with people (now her personality and the household: see the note at the top).

**3. The deployment: where she works, and for whom.** The persona, the chosen plugins, their
bindings' credentials, and the place (a home map, an office's calendars, a kitchen's inventory).

## Three kinds of plugin

| Kind | Has | Example | Certified by |
|---|---|---|---|
| **Knowledge** | domains, a world extension, a skill; no binding | Office Worker | its scenarios (its book), through the composition |
| **Endpoints** | tools and their skill; no domain | Android | its tools' tests with fakes (level 2), and its interface checked at install |
| **Full** | both | Home Assistant, Google Services, Communicator, Chef | both |

An endpoints plugin's tools reach the agent (the voice, the tasks), not the rules: nothing in it acts
on the world without the LLM asking. Where one of its endpoints is the device behind a certified
domain, it is that domain's binding instead of a free tool. On the tablet, the media player is the
music domain's binding and Android's alarms are the timers domain's, so what she sets by voice is in
her world there too, as at home. Its tools open other apps and pages, and they do nothing that
needs the rules' gate: no calls, no messages sent, no payments.

## The plugins

| Plugin | Domains | World extension | Bindings | Status |
|---|---|---|---|---|
| **Google Services** | her agenda's and photos' use (the agenda domain) | calendars, lists, albums | Google's APIs (Workspace MCP before 2027-02-01), YouTube, Gemini; OAuth ours, the user's own project | first, on the tablet (claudia: `creds`, the guided setup) |
| **Home Assistant** | the home's domains (nina-narratives `devices/`: lights, air, comfort, scenes, media, …) | the flat's topology and its sensors (`home.map.json`, the `home` adapter) | MCP to Home Assistant (ha-mcp) | runs today: Pascal, the Pi |
| **Communicator** | social communication: who to answer, when to stay silent, what she keeps | chats, groups, people | WhatsApp (linked device) | the channel runs; its domain to write |
| **Office Worker** | communication skills: working with the people who come and go (book 2) | people, their requests | none (it uses Google Services and Communicator) | from the books |
| **Android** | none | none | intents: open an app, a page, a share; the media player and the alarms as the music and timers domains' bindings | the tablet (claudia's interim `Backends.Tools`: radio, alarms, timers) |
| **Chef** (experimental) | cooking as resource handling (ingredients, tools, heat, time) in linear logic | inventory, utensils, recipes in progress | recipe libraries; no manipulator: she plans and guides | experimental |

## Deployments

| Deployment | Plugins | Where |
|---|---|---|
| Nina alone | none (the persona); on the tablet Android, and Google Services when given | the tablet |
| **Nina with Home Assistant** | Home Assistant, Google Services, Communicator | Pascal, the Pi |
| Office | Office Worker, Google Services, Communicator (since 2026-12-19: the same plugins as anywhere; her personality ships with her) | the secretary |
| Kitchen | Chef | experimental |

**The devices a plugin is deployed on (2026-12-19).** The user: "we need the tag in plugin, which is reflected in
marketplace, and installation on device should match this tag." A plugin's `plugin.yaml` says `targets`: `host` (a
computer of her own, a Pi or a PC: cmd/nina), `android` (her app on a phone or tablet), `ios` (her app on an iPhone or
iPad, when she runs there). Its marketplace entry carries a copy (nina-plugins check.py keeps the two the same). A
deployment says what it is (`Backends.Target`); her store offers only the plugins for it and refuses another's
install, by its entry before the fetch and by its plugin.yaml after (market/targets.go). Today `host` is for a computer
only, `nina-android` for Android only, the rest for both. `needs` stays for what a deployment has (a Home Assistant,
Android's action set), not for which device it is.

**Nina with Home Assistant is a deployment variant, not a change to Home Assistant.** Home
Assistant runs as it is. acasa, renamed nina-ha-integration (2026-11-28; nina-kiosk since 2026-12-09), becomes that variant's pages, which compose Nina (the presenter: her
face, voice, cards) with Home Assistant's dashboards, plus its install scripts. What it holds of
the Home Assistant plugin today (the MCP client, the device, the home map's reading) moves into the
plugin, nina-ha-plugin.

## Certification

The plugin's owner certifies its composition: its domains together with the persona, and with the
plugins it builds on, by its scenarios (its book, the SITL), at a version. The certificate is the
images' hashes (the goldens) and the scenario results. A deployment pins plugin versions with their
certificates, and an upgrade is a gate. A plugin without that evidence stays experimental.

## How knowledge moves

- **Down, by install:** a deployment installs a certified version, and its precompiled domains join
  her composition under the director; its world extension joins her world.
- **Up, by learning:** what surprises her in one deployment becomes a candidate rule for that
  plugin's domain (metis-loop). Re-certified against the plugin's scenarios, it reaches every
  deployment with the plugin at its next version. Knowledge is never copied between deployments by
  hand.

## What exists already

| Concept | Today |
|---|---|
| Domains | nina-narratives `devices/` (the home's), `cognition/` (the persona's) |
| Interface | nina-narratives `interfaces/` (`iface/home.llp`) |
| World: core and extension | metis-worlds `semworld` (generic) and `home` (the adapter) |
| Certificate | the image goldens, the SITL's scenarios and gates |
| Deployments | nina-narratives `workspaces/` (`home`, `office`, `live`) |
| Bindings | nina-ha-integration's Home Assistant over MCP, nina-google-plugin `binding/` (Google's, 2026-11-28), nina-live `whatsapp/` |
| Setup and cards | nina-live `setup/`, nina-kiosk's `nina-cards.js` |
| Credentials | nina-live `creds` (claudia, 2026-11-28) |

Missing: the runtime that installs a plugin's domains and bindings (the registry). Its manifest is `plugin.yaml`; installing from marketplaces: [marketplace.md](marketplace.md).

## The runtime's questions (nina-lead)

1. **Composing precompiled domains.** Each plugin's image joins one composition under the director
   without the catalog compiled again per deployment (metis-lang's specs 15 and 17, its link of
   roles).
2. **The world extended.** A plugin's world extension joins the persona's world: its schema at the
   build, its instance (the map) from the deployment. The members' manifests already join the board
   (`HomeSem.Join`); the adapter becomes one extension among others.
3. **Two plugins over one resource** (her calendar for Office Worker and Home): the composition's
   rules arbitrate, not the bindings.
4. **A binding meets its interface** at install: its ports and commands checked, not found missing at
   the first call.
5. **Versions:** a deployment pins each plugin and its certificate.
6. **Loading:** for now, bindings and world extensions are Go packages compiled in, their parts
   behind one registry (each brings its setup steps, cards and tools). The agent's side is open in
   pi's standard formats: skills, and MCP servers through a newer Go port of pi.

## The way there

1. **The persona alone on the tablet** (claudia: `app.NoDevice`, an empty map), with **Google
   Services** (the guided setup, `creds`) and **Android** (`Backends.Tools` today: the plugin's first
   form).
2. The plugin manifest, and the registry in nina-live: Google Services, then Communicator, behind it.
3. Home Assistant as a plugin: acasa's binding into it, the `home` adapter as its world extension,
   its domains certified as the home's goldens are today. acasa then holds the deployment's pages.
4. Office Worker from book 2; Chef as an experiment.

## Where they live (the user, 2026-11-28)

The GitHub organization `nina-ai-dev` (its site: https://nina-ai-dev.github.io/). Metis stays in
`metis-lang-dev`: Nina uses it.

| Repo | Holds |
|---|---|
| nina-live | the runtime, the plugin registry |
| fsttm-live | the voice |
| nina-narratives | the persona's book and domains, the SITL, the deployments' compositions and certificates |
| nina-pocket | the tablet app, Android built in as its plugin |
| nina-ha-integration (was acasa; now nina-kiosk: her screens and the Pi's kiosk) | the "Nina with Home Assistant" deployment: its pages, its install |
| nina-ha-plugin | the Home Assistant plugin |
| one repo per other plugin | Google Services, Communicator, Office Worker, Chef |

A plugin repo: `plugin.yaml` (the manifest), `domains/` (its packages, scenarios, golden), `world/`,
`skill/` (SKILL.md), `binding/` (a Go package, compiled in for now), `setup/`; its CI is the catalog's
certification and the binding's tests, and a release tag carries its certificate.
