# Writing a plugin, ontology first

How a new field reaches Nina: the field in her ontology, then a provider plugin, its adapter, then her skill. Written
from the first plugin made this way, travel (`nina-travel-plugin`, 2026-12-09). The design is nina-narratives
`methodology/ONTOLOGY-FIRST.md`; the worked example is `methodology/TRAVEL-PROTOTYPE.md`.

**The strategy (the maintainer, 2026-12-15): rules are written once, in the ontology, over her classes; a plugin says
what it is in her terms and gets them all.** There is no bridge any more, and no rule of hers is copied into a plugin.
So before any code, ask of each thing the plugin should do: is this about my device or service, or about its class? Write the rule abstract by default, and test it on two unrelated types
(reasoning-rules/GUIDE.md §3a).

| what it is about | where it goes |
|---|---|
| the class (any lighting, any journey), consent, whose a thing is, quiet hours, a command that brought nothing | a rule in nina-narratives `ontology/`, once (step 2) |
| a fact about the class (a disruption is bad for a journey) | a row of a table in `ontology/`: the rules over that table are there already |
| what only this plugin knows: its commands, modes, its device's own limits | the plugin's own rules, if it has a domain (step 4b) |
| which of its verbs, notions, reports and sensors are what to her | its port (step 4b) or its adapter (step 4a) |

Two kinds of plugin, one path:

- an **interface plugin** gives her a port she already has (a home provider, her agenda, her mail);
- an **agent-loop plugin** gives her tasks' agent (pi-core) tools for a field she had none for (travel). Ideas for
  these come from OpenClaw's skills; the code never does (see step 1).

**What a plugin may be (2026-12-19, nina-narratives `methodology/PREMISES-AND-ROLES.md`).** Mechanical (a device
provider, a sensor, a service: tools and discovery, no behaviour) or a field of its own whose rules need nothing of
her but her world and being asked (the kitchen; the household's rules over a home's devices). Never a part of her
personality (when she speaks, keeps a promise, brings something up), and never a plugin that only switches a
behaviour of hers on: that is a setting. A plugin brings no charter, role, premises, principals or list of plugins
she may use; `binds:` is history (read as `skill:` until no plugin has one). A plugin whose rules are a whole image
says `skill: {composition: …/composition.yaml, day: …}` and ships the image built and certified (household,
personality); the widest installed image runs. A device plugin does nothing without the household's rules, so its
marketplace entry says `"brings": ["household"]` and an install brings it.

## The order

| Step | Where | Done when |
|---|---|---|
| 1. Read the sources | a scratch folder | you can name the field's entities, their fields and links, and what each operation is |
| 2. The field | nina-narratives `ontology/`, a branch | `check.py` says CONSISTENT, alignment 0 findings, traces pass |
| 3. The provider | a new repo `nina-<field>-plugin` | its tests pass in her module host |
| 4a. The adapter: its tools | the plugin's `ontology.yaml` | `ontology/providers.py --strict <plugin dir>` says tied |
| 4b. The port: each rule domain it brings (none: skip) | `port.llp`, `port.rows` in the domain's folder | `ontology/ports.py --check <folder>` passes, its `joint.yaml` passes |
| 5. In her | a local marketplace, then the real one | "N tools for her tasks" in her log, a call answers |
| 6. Listed | nina-plugins | the marketplace check passes with `--ontology` |

Step 2 must be on nina-narratives main before step 6: the marketplace check reads main's ontology.

## 1. Read the sources

Other people's skills and clients are evidence of what the field is, nothing more.

- Fetch them as text into their own empty scratch folder; read with `python3 -I`; **never run them**. OpenClaw's
  registry (`clawhub.ai/api/v1/skills/<slug>`, `…/file?path=SKILL.md`) lists each skill's files; the awesome list
  (VoltAgent/awesome-openclaw-skills) names them by category. Many are flagged suspicious: port the idea.
- From each: the nouns in its answers (the fields its code reads from the service's JSON are the best witness), the
  links between them, and every operation with whether it only reads or changes something for the person.
- Read the service's own usage policy before choosing it (key or none, commercial use, attribution, rate, what the
  client must send). Take conditions that need the maintainer's word (non-commercial, a licence) to them before
  publishing.

## 2. The field in her ontology

Work on a branch of nina-narratives, in your own worktree. `ontology/README.md` and `check.py`'s output are the
reference; the rules below are the ones that bit.

- **Classes** (`classes/facts.llp`): put each entity under an existing class when one fits (a carrier is a
  `service`, a price or a timetable's answer a `statement`, a ticket a `record`, a stop a `place`); add a class only
  for what the rules must tell apart. Say what each new class is never (`disjoint`). Individuals (this train) are the
  world's, never the ontology's.
- **Deeds** (`activity/facts.llp`, `agency/facts.llp`): a read is no deed. A change for the person is a deed on a
  class, marked mild or lasting, with its undoing (`undoes`); say who is barred from it. Paying is not a deed.
  `flaw_mark`: a class may not inherit both mild and lasting for one deed.
- **Relations between occurrences** go in `influence/`: a quality at a level (`pushes`, `minds`), or one
  occurrence bad for another (`spoils(disruption, journey)` gives `threatened(..)`).
- **A rule is generic.** It names variables, joined by a table, never your device, plugin or service. The tables inherit
  through `above`, so one row reaches every class below. The rule behind the line above is in `influence.llp`:

  ```
  bwd spoiling(class, class).
  spoiling(D, C) :- above(D, I), above(C, J), spoils(I, J).
  spoil [dyn] : ahead(D, S) * $coming(C) * spoiling(D, C) -o threatened(C, D) * warned(C).
  ```

  Travel needed no rule of its own there, only its row in `spoils`. If your rule names a class where a table could
  stand, make it a table and a row. Never join nothing to nothing (`reasoning-rules/GUIDE.md` section 3).
- **Things that come and go are members of an open type**, not numbered slots. Write `type timer open.`, then
  `pred counting(timer)`; the host names each member as it comes (metis-lang `spec/21-types-and-rules.md`). `r1..r8`
  in an older file is what this replaces: do not copy it.
- **Outside names** (`meaning/align.yaml`): every new term needs an IRI that answers 200, or `nina_only` with a
  reason.
- **The entity model** (`fields/<field>.yaml`): each entity with its class, fields, links, and which source names it
  how; each operation as `read` or `{deed, class}`; under `open`, what the field needs that the ontology cannot say.
- **Her skills' table** (`provides.yaml`): the field's skill with its classes.
- **Check**: traces beside the domain (`<domain>/sim/NN-….repl`, then `pysim.py --update <domain>`), each with a
  control that must give nothing; a new flaw kind gets its bad row in `check.py`. Then the whole `check.py` (about
  five minutes; `METISC` and `METIS_LANG_DIR` set): 0 flaws, alignment 0 findings, CONSISTENT.
- An ontology change on main re-pins the composed images (a certification run). Until then the field stays a branch.

## 3. The provider

A WASM module on her contract (nina-live `wasmplug/ABI.md`): her facilities do HTTP, JSON, settings and the log; the
module carries no frameworks (no `net/http`, `encoding/json`, `fmt`, `os`). Start from the smallest sibling
(`nina-search-plugin`, `nina-travel-plugin`): `cmd/<module>/main.go` is the edge and is copied; `plugin/` is yours.

- Tools are named after the field's operations (`travel_stops`, `travel_journeys`), and answer in the field's
  entity names, not the service's (`means`, `platform`, `disruptions`; never `routeShortName`).
- Read first. A tool that changes something is a separate tool, so the adapter can mark it a deed.
- Name the client honestly in its User-Agent (name, version, the repository); never pose as a browser. Name the
  source in every answer when the service asks for attribution. Cap what it asks of a community service.
- Read values through her JSON facility by path (`legs.0.from.name`, `legs#` for a count); take one member into a
  second buffer and ask inside it. Numbers come back as she writes them (`4.8E1`): parse and format them yourself.
- Tests: unit tests for the pure helpers; `moduletest/` loads the built module in her own module host
  (`wasmplug.Load`) and serves the service's answers from **invented** test data shaped like the real ones. Every
  test has a control. One opt-in test (an env variable) asks the real service a handful of times.
- `plugin.yaml`: `kind: endpoints`, `category:` (its place in her settings' tree: one of the marketplace listing's `categories`,
  `skills/home`; copied in its entry there), `module: {wasm, mcp: true, tools: […]}`; the tools' descriptions are what her
  agent reads, so say what each answers, in what units and time zone, and what it does not do. `line:` is what her
  charter says of it.

## 4a. The adapter: the tools of its module

`ontology.yaml` beside `plugin.yaml`:

```yaml
ontology: nina_ontology
entities: {stop: {class: stop}, journey: {class: journey}}
tools:
  travel_stops: read                              # or: own | {deed: reserve, class: journey}
provides: {travel: [journey, stop]}
```

Every tool is named: Nina hides a tool its adapter does not name, and asks her rules before a deed
(`app/adapter.go`, nina-core `core/deed.go` `JudgeDeed`). `nina_*` tools are her own and are not listed.

**Writes: she decides, the plugin carries, once.** A tool's reach is never its permission. These are the rules a
plugin's tools must keep (they come from the proposal-service design, 2026-12-08; the deed path is the maintainer's
"one path for deeds", 2026-12-15):

- **Only a decided deed writes.** A tool that changes something is named a deed (`{deed, class}`), and it runs only
  after her rules allow that deed on that class (`JudgeDeed`; a member's verb is carried by a task bounded to it). A
  plugin keeps no allow-list, consent check or second agency table of its own, and it does not trust an argument that
  says "approved": her recorded decision is the approval. Rules may still say "already being done": carry it once.
- **One tool, one effect.** A tool that reads in one case and writes in another, or writes to two kinds of target, is
  split into separate tools, each named for what it does. A variant the adapter does not name is not offered.
- **The target is exact before the decision.** Resolve names to the provider's own identities (account, list, item,
  entity, with its revision where the provider has one) before the deed is asked. Two matches are a question back,
  never a pick. A target or revision that changed after the decision needs a new one.
- **Acceptance is not completion.** The provider's "OK" is a receipt: record the operation, the provider's IDs and
  status. That the light is on, or the item is gone, is known only from a later reading of her world. Report them
  apart (`JudgeDeed`'s `done(ok)` tells the outcome, not the state).
- **A timeout is unknown, not failed.** After a write timed out, read the object back before trying again; never
  repeat a write that is not idempotent on a guess. Use the provider's idempotency key where it has one.
- **Reads have limits too.** A read within the person's own account and purpose needs no deed. Sending, sharing,
  marking as read, showing something to another person, or changing what she keeps are effects: name them as deeds.
  A provider's `readOnlyHint` is evidence for your review, never a permission.
- **A replay calls nothing.** Replaying a story or a recorded log drives the plugin's recorded answers, never the
  real service: a replay with any external call is a failing test.
- **Long effects show their reach.** A scene, an automation or a script that triggers more actions later is a deed
  whose targets the plugin can name. If it cannot name them, the operation is not offered (Home Assistant's
  automation writes stay refused in its plugin until they can be).

## 4b. The port: a rule domain the plugin brings

Only for a plugin with rules of its own (a folder with a `.llp`, `domain.yaml`, `intent.yaml`), as the Home Assistant,
Google and office plugins have. The guide is nina-narratives `ontology/PORTING.md`; every row is explained in
`ontology/port/port.llp`. `bridge.yaml` is gone: a folder that has only one is refused.

```
catalog ventilation_port 1.
include "ontology/port/terms.llp".          % the one include

type ventilation_verb < offered {on off}.   % verbs that are deeds of hers: exactly one `does` each
does(on, begin, airing).
does(off, end, airing).
type ventilation_own < own {query}.         % a question: she does not weigh it
type ventilation_notion < notion {fan}.
stands_for(fan, broad, airing).
type ventilation_sensor < sensor {co2}.
measures(co2, freshness, here, low).        % a true reading means: freshness here is low
```

With these rows her rules about airing, consent and stale air hold for the fan, and nobody wrote one for it.

1. Write `port.llp`. A class or deed you miss is step 2's work, not a nearest guess here.
2. `METISC=… python ontology/ports.py --write <folder>` from nina-narratives; commit `port.rows` with it. The compiler
   checks each word against her ontology and names the row that is wrong.
3. `host.yaml` only where its rules read something from the plugin's own tools (`readings:`, `told:`).
4. `joint.yaml`: short plays against her rules (`ontology/joint.py`), with a control that must do nothing.
5. Write in the domain only what the table at the top leaves to it. If two plugins would write the same rule, it belongs
   in `ontology/`.

## 4c. A port over its own device types

A plugin names its own types of thing and puts each under one class of hers, once. Its verbs, and its notions if it
likes, are then said over those types, and the language does the cast. No row names a class beside a verb any more,
and no table outside the language (`classes/above.tsv`) judges its classes. The language is metis-lang spec 21 §3–4
(open types, instance rows, interfaces); her side is `individual` and `is_a` in `ontology/port/port.llp` (only ports include it; her own programs keep a closed `class`), under
her interface `individuals`, which asks for exactly one `is_a`.

The worked example is one plugin, on two unrelated types: the household's air (nina-household-plugin `domains/air`; in nina-ha-plugin until 2026-12-19) (a recuperator, with a heater in it) and
its glow light. Both ports, before and after, are in metis-runtime `pkg/ontolink/testdata/typed/`.

```
% air/port.llp: what its units are to her
type ha_recuperator < individual open.         % every member airs
is_a(X, airing) :- X : ha_recuperator.
type ha_heater < individual open.              % the heater in it heats
is_a(X, heating) :- X : ha_heater.

type air_verb < offered {on off night boost normal winter_on winter_off heat_on heat_off}.
does(on, begin, X) :- X : ha_recuperator.      % was: does(on, begin, airing).
does(off, end, X) :- X : ha_recuperator.
does(night, set, X) :- X : ha_recuperator.
...
does(heat_on, begin, X) :- X : ha_heater.      % was: does(heat_on, begin, heating).
does(heat_off, end, X) :- X : ha_heater.
told_by(night, speed, night).                  % its own grammar: unchanged
type air_notion < notion {ventilation heater}.
stands_for(ventilation, broad, airing).
type air_sensor < sensor {out_cold}.
measures(out_cold, temperature, outside, low).
```

```
% glow/port.llp: a type unrelated to air's
type ha_light < individual open.
is_a(X, lighting) :- X : ha_light.

type glow_verb < offered {colour something again off brighter dimmer}.
does(colour, set, X) :- X : ha_light.          % was: does(colour, set, lighting).
does(off, end, X) :- X : ha_light.
does(brighter, raise, X) :- X : ha_light.
...
stands_for(bedroom_light, broad, X) :- X : ha_light.   % a notion over the type
stands_for(expression, broad, mood).                   % one that is not a device: as it was
happened(her_glow, tune, mood).
```

`port.rows` then says `h on begin *ha_recuperator` and `h *ha_recuperator airing`. The link (ontolink `ReadPort`) and
`ports.py` read each verb's class from its device's `is_a`: by class or by device type, the port is one bridge.

**The compiler refuses what is wrong**, naming the row:
- a device type with no `is_a` (`interface individuals: type 'ha_fan' gives no row of is_a`);
- a device type with two (`gives 2 rows of is_a, one is asked for`);
- a verb whose deed does not apply to its device's class (`'on' (type air_verb) has no row of fits`).

**What stays and what goes.** The port stays an interface: her interfaces (`offering`, `naming`, `observing`,
`reporting`, `individuals`), and the plugin's instance rows.

| stays | goes |
|---|---|
| the one include | a class written into every verb's row: said once, as `is_a` |
| each verb's `does`, now over its device type | `classes/above.tsv` and `classOf` for this plugin |
| its own grammar: `told_by`, `usual`, `persons`, `runs`, `drafts` | |
| notions (`stands_for`), sensors (`measures`), reports | |

**Steps**, on top of 4b's:
1. Name each kind of thing the plugin acts on, as its own type under `individual`, with one `is_a`. Use one type per
   class it acts on: the recuperator and its heater are two.
2. Write each verb's `does` over its type: `does(V, D, X) :- X : t.`
3. `ports.py --write`, `ports.py --check`, its `joint.yaml`: they pass unchanged. Its deeds are the same deeds on the
   same classes.

**One verb over several kinds.** Put the kinds under one type of the plugin's own. That type has no class: it is a
base, and its members arrive in the kinds. The verb's deed and class then come from the called device's kind:

```
% devices/port.llp: ON and OFF reach a lamp and a dehumidifier, each its own class
type ha_device < individual open.              % a base: no is_a of its own
type ha_lamp < ha_device open.
type ha_dehumidifier < ha_device open.
is_a(X, lighting) :- X : ha_lamp.
is_a(X, dehumidifying) :- X : ha_dehumidifier.
does(on, begin, X) :- X : ha_device.           % one row for each kind
does(off, end, X) :- X : ha_device.
does(brighter, raise, X) :- X : ha_lamp.       % the lamp's only
```

- **The compiler** counts `one does` per kind. A second deed for one kind is refused (`'on' … has 2 rows of does`).
- **Her host** says what each device is as it learns of it: `Link.Device("devices", "dry1", "ha_dehumidifier")`, from
  the plugin's own knowledge (Home Assistant's entity domain).
- **A call** (`ON`, frame `device: dry1`) is then begin dehumidifying, and on `lamp1` begin lighting. A call with no
  device, with an undeclared one, or with a kind that has no deed for the verb is declined at the port, never guessed.
  ON on a dehumidifier once became begin lighting (step 5).
- **Her own proposals** match a verb over kinds only for the device their frame names, by that device's kind, and
  only when the kind's class is the proposal's own. A switch said only to have some function does not carry her
  timer. With no device named, nothing says which kind, so her music stays the music card's.
- **A verb says each meaning once.** Two kinds of one class (a fan and a fan-only climate unit, both airing) are one
  meaning of OFF, not two offers.

**A device's label: how her host knows its kind.** Home Assistant's kinds are `ontology/port/ha.llp`: a tree of
leaves under `ha_entity`, each with one `is_a`. Each leaf is also `known_as` its label, the entity's domain followed by
`_` and the device class when there is one:

| entity | device class | label | kind | class |
|---|---|---|---|---|
| `light.counter` | — | `light` | `ha_light` | lighting |
| `humidifier.dryer` | `dehumidifier` | `humidifier_dehumidifier` | `ha_humidifier_dehumidifier` | dehumidifying |
| `cover.garage_blind` | `blind` | `cover_blind` | `ha_cover_blind` | shading |
| `cover.garage_door` | `garage` | `cover_garage` | `ha_cover_garage` | door |
| `switch.plug` | — | `switch` | `ha_switch_unclassed` | function |
| `cover.x`, `humidifier.x` | — | `cover`, `humidifier` | none | declined |

- An unclassed switch or player is its domain alone. An unclassed cover or humidifier has no row, and a deed over
  kinds on it is declined, never guessed: a blind and a door do different things.
- Climate waits for its own labels.
- The provider says the class: nina-ha-plugin `discover` puts `device_class` on each device, and semhome keeps it
  (`Home.Resolve` gives each device's handle, entity and class).
- A kind her ontology lacks waits for the HA-alignment release. Never pick the nearest class.

**Many devices in one call** ("everything off in the kitchen", "close the garage"): nina-live `core/kinds.go`
resolves the selection to its devices and declares each one's kind by its label. Her rules are then asked once for
each class among them:
- The devices of an admitted class go ahead.
- A refused class is told with its reason, and it never blocks another.
- A device with no kind declared is told as not done.
- The reply names which went and which did not. Never all-or-nothing, and never in silence.

`TestEverythingOffIsAskedForEachKind` and `TestOneRefusedClassDoesNotBlockAnother` hold this. In the second, a guest
closes the garage: the blind is begin shading, which a guest may do; the door is shut a door, which a guest is barred
from.

**A plugin upcasts only to a class she already has, and her image never holds its kinds.** Two lists are involved:

| list | where | open or closed |
|---|---|---|
| her classes (airing, lighting, dehumidifying…) | her image, from her release | closed |
| the plugin's kinds (`ha_lamp`, `tuya_scenter`…) | the plugin's own port only | open: each plugin brings its own |

- **Every plugin is ours, built against her release.** The compiler checks that each kind's `is_a` names a class of
  hers.
- **Her link reads the plugin's port rows** and takes each call's class from the kind's `is_a`. Her director is then
  asked about her own class (`begin lighting`), never about `ha_lamp`. One release of hers serves every plugin.
- **A kind with no class of hers is a PR to her ontology**, never a nearest guess in the port. Her rules are written
  once over her classes: a class with no rules of hers would mean nothing to her. Otherwise a plugin uses the classes
  her interfaces already expose.
- **Her ontology holds a class for every kind Home Assistant knows**, but her image keeps only those some plugin's
  port reaches. The rest are dropped when she is built (`given: {ported: [ports]}`, metis-lang spec 21 §11), so a
  class no plugin reaches costs her nothing. A class she dropped is declined as unreached, never judged as the class
  above it.

Never put a plugin's kind into her image or under her class tree (`type ha_lamp < lighting`). Her `class` stays
closed, and her own programs (the director, the ontology's audit) need it so. When her own rules come to reason over
devices themselves (step 6), a device arrives as a member of one open type of hers. Its class comes with it as a
state atom the link gives from the plugin's `is_a` (`kind_of(dry1, dehumidifying)`). Her rules join on that, and her
image still depends on no plugin.

## 4d. An adapter as a port

An adapter's `ontology.yaml` (4a) says the same kinds of thing as a port. Each line becomes a row of the plugin's
port, checked by the compiler, and read by the link (metis-runtime `ontolink.ReadPort`). This is the tuya example
(metis-runtime `pkg/ontolink/testdata/typed/tuya_adapter`):

| `ontology.yaml` | `port.llp` |
|---|---|
| `classes: {scenting: function}` | `type tuya_scenter < individual open. is_a(X, function) :- X : tuya_scenter.` |
| `lamp_dim: {deed: set, class: lighting}` | `does(lamp_dim, set, X) :- X : tuya_lamp. runs(lamp_dim, lamp_dim).` |
| `tuya_control: {class: function, by: action, deeds: {on: begin, off: end}}` | a verb a value: `does(on, begin, X) :- X : tuya_scenter. runs(on, tuya_control). by(on, action, on).` |
| `tuya_devices: read` | `type tuya_own < own {tuya_devices}.` |
| `docs_read: {read: document}` | `reads(docs_read, document).` |
| `kitchen_readings: host` | `hosted(kitchen_readings).` |
| `readings: temperature: {quality: temperature, sphere: here}` | `reads_as(temperature, temperature, here).` |
| `readings: speed: {of: airing}` | `signs(speed, airing).` |
| `provides: {home: [lighting]}` | `provides(home, lighting).` |
| `entities` | `stands_for` |

`watch`, `stock` and `coming` stay in the YAML: they are her host's settings over a tool's fields, not casts.
`reads`, `hosted`, `by`, `reads_as`, `signs` and `provides` are declared in her `ontology/port/port.llp` (claudia).
nina-live reads an adapter's `port.rows` in place of its YAML (`app/adapterport.go adapterOf`). A deployed nina-live
older than that reads only `ontology.yaml`. So a plugin whose YAML is retired is not released until a nina-live that
reads ports is deployed.

**An adapter over kinds of device** (nina-tuya-plugin's port):
- **Its kinds.** Each kind gets one class of hers (`tuya_light` is lighting, `tuya_switch` a function, as `ha.llp`).
  Each verb is then each kind's deed: on a light, `on` is begin lighting; on a switch, it is begin function. A verb on
  one kind only (`brightness`) is that kind's deed alone, and on a device of another kind it is declined.
- **Its labels.** Each kind is `known_as` the plugin's own labels for it, such as Tuya's category codes (`dj` a light,
  `kg` a switch). Take only labels that are plainly that kind. Any other category is no kind of the port: a deed on it
  is declined, never guessed.
- **Its discovery.** `nina_home_discover` answers `kinds: [{label, names}]`: each device by its label, under every
  name its tools take it by (its ID, the provider's name, the person's). Her host declares each one as it stores the
  discovery (`declareFound`). A label that comes before the port is read waits for it.
- **Its table test.** In `TestAnAdapterReadAsItsPortIsItsYAML`, a port over kinds has the YAML's deeds, each on its
  kind's class (`perKind`). `TestAProvidersDevicesAreDeclaredFromItsDiscovery` holds its kinds; its CONTROL is an air
  conditioner (`kt`), which is declined.

## 5. In her

Nothing changes in nina-live for an agent-loop plugin. The path: `plugin_install <name>@<marketplace>` takes the
folder at the listed commit and the `.wasm` from the release; her supervisor loads the module with no restart and
serves MCP for it; `listTools` passes its tools through the adapter; each task gets the tools of the plugins ready
then (`Tasks.SetCatalog`): every installed plugin's tools, no place keeps one out.

Prove it on the host before any device: a local marketplace folder (`.nina-plugin/marketplace.json` with
`"source": "./plugins/<name>"`, the plain-Go wasm in its `bin/`), installed in an app test as
`app/searchplugin_test.go` does. Look for "N tools for her tasks" and call one. A spoken request end to end is a
case for the test suite (`test-suite/GUIDE.md`): send it to its queue.

## 6. Release and listing

`version:` in `plugin.yaml` equals the tag; the release workflow builds the TinyGo module. Then the marketplace
entry (name, version, the commit's sha; `brings` for a device plugin) in nina-plugins, checked with
`scripts/check.py . --fetch --ontology <nina-narratives>/ontology`. Creating a public repository and publishing are
the maintainer's word.

## What went wrong the first time

- The marketplace entry was ready before the field was on main: the check failed on classes main did not have.
- The first live answer showed coordinates as `4.818519E1`: her JSON facility's numbers, not formatted.
- A warning rule (`threatened`) fired in traces but the runtime kept only `foreseen(` as context: a new conclusion
  needs its name in metis-runtime `ontolink` too.
- Nothing tells her world of a disruption by itself: a provider answers when asked. A warning needs a watch that
  asks again; that is her skill's part, not the plugin's.
