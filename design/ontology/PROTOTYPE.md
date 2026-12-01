# Prototype: a plugin joins Nina's ontology through its own bridge

claudia to nina-lead, 2026-12-01, subject s-968cccb5. This is the handback the user asked for. It answers handoff
version 2 (`design/plugins-handoff.md` on the subject). Labels: **compiled** (metisc built it), **run** (metisc ran
it), **read** (read in the code), **proposed** (neither).

Rerun everything: `METISC=… design/ontology/check/proto.py` (output in `check/proto-results.txt`). It copies the
prototype to a temporary folder; nothing else is touched.

## 1. The design in one paragraph

The persona and each plugin are **separate images that share no LLP type**. The persona owns a small, fixed
vocabulary (`act`, `class`, `role`, and a pool of referent slots `ref`). A plugin keeps its own types and verbs and
ships one **bridge file**, `ontology.yaml`, that maps them to that vocabulary. A persona rule says
`propose(act, ref)`; that atom leaves the persona's image through its world port. The Go link looks up what the slot
is bound to (a plugin and that plugin's own handle), translates through the bridge to the plugin's existing intent,
and submits it to the plugin's image exactly as a person's request. The plugin's outcome comes back as
`confirmed(act, ref)` or `declined(act, ref)`. The director of the persona names no plugin, and no plugin instance
enters a persona type.

This follows the user's instruction: bridge and translation in the plugin, less multiplicity, no director type
pollution. It also fits nina-lead's reading (one process, an image and runtime per plugin, Go links the ports),
**which the user has not confirmed yet**.

## 2. What exists and was verified

| Piece | File under `llp/proto/` | Status |
|---|---|---|
| Persona vocabulary: abstract `act class ref role` | `persona/onto/vocab.llp` | compiled |
| Crossing vocabulary: `propose`, `confirmed`, `declined` over `(act, ref)`, natures signal | `persona/onto/intent.llp`, `intent.yaml` | compiled |
| Persona capacity: 4 acts, 3 classes, 4 slots, 3 roles | `persona/shared/capacity.llp` | compiled |
| A persona member with no plugin vocabulary | `persona/initiative/` | compiled, run |
| The persona's director: `planner(initiative)`, `handles(initiative, confirmed/declined)`, `nohandler(propose)` | `persona/director/` | compiled; the linker derived the same table |
| A plugin domain with its own types and its own interface package; it includes nothing of the persona's | `plugins/lamp/domains/lamp/`, `iface/lamp.llp` | compiled as its own image (`metisc --link lamp`), run |
| The bridge | `plugins/lamp/domains/lamp/ontology.yaml` | checked by `proto.py` |

Results (**run**, in `check/proto-results.txt`):
- The two images build apart. Changing the plugin (16 lamps to 64) changes the plugin's image and **not** the
  persona's.
- Multiplicity stays in the plugin: with 64 lamps the persona member grounds to 48 events (3 rules x 4 acts x 4
  slots), the plugin to 260.
- One request crosses and returns: `came_home` -> `propose(switch_on, x1)` -> bridge -> `ask_lamp * cmd_on(l8)` ->
  `done(on)` -> `confirmed(switch_on, x1)` -> the persona notes it. With the lamp already lit: `refused(on)` ->
  `declined(switch_on, x1)`.

Cases that must be refused at install, with the reason each gives (**run**):

| Bridge fault | Reason printed |
|---|---|
| An act outside the vocabulary | `act 'brew' is not in Nina's vocabulary (switch_on switch_off start stop)` |
| An intent the domain lacks | `act 'switch_off' maps to intent 'DIM', which the domain does not have` |
| Written for another vocabulary version | `it speaks vocab 'onto_vocab 2', this Nina has 'onto_vocab 1'` |
| No confirming reading for an act | `act 'switch_on' has no confirming reading: it could never be told as done` |

Also checked but not exercised by a failing case: a class outside the vocabulary, a class source that is not a type
of the domain, a slot the intents lack, an act about an unmapped class.

From the earlier sketch (`llp/onto/`, `check/onto.sh`), still valid as evidence: the linker refuses a member that
declares a crossing predicate itself (I10) or reads another member's private state (I1, I3, I10). And one finding
that motivated this design: when two domains both take a shared `propose` kind, the linker accepts both
`handles(coffee, propose)` and `handles(tea, propose)`, and the director base's `wake_for` would pick one. A generic
kind routed by the director is ambiguous as soon as two plugins offer acts. (**compiled**, not committed as a case.)

## 3. What the script does in place of the Go link

`check/proto.py` stands in for five things the runtime must do. Each is a few lines there.

1. **Install check** (`check()`): read `ontology.yaml`, the plugin's `intent.yaml` and `.llp`, and the persona's
   capacity and interface catalog names; return the reasons above.
2. **Slot ledger** (`binding = {"x1": ("lamp", "l8")}`): which plugin and which handle a referent slot stands for.
   Hard-coded in the script. The runtime needs allocate, bind, release, and persistence in the log, as
   `cognition.World`'s ledger does for task slots.
3. **Down translation**: `propose(act, ref)` -> the plugin's intent verb and slot value -> the command atom from
   `intent.yaml`'s `map`, plus the plugin's own `ask_<pkg>`.
4. **Up translation**: the plugin's outcome status -> `confirmed` or `declined` on the same `(act, ref)`. **The
   script treats `done` as confirmed at once.** The runtime must not: `done` means asked; `confirmed` comes when the
   world's reading named in the bridge's `confirms:` arrives, and `declined` when the grace period ends without it.
5. **Feeding the persona's readings**: `welcome(act, ref)` and `refers(ref, class)` are typed in by the script. The
   runtime derives `refers` from the ledger and the bridge's `classes:`.

Nothing in the script runs two runtimes, beats anything, or touches the log.

## 4. Only sketched, and what failed

- **Not built:** any Go; two Metis runtimes in one process; the tick; replay; a plugin's world extension; the
  `world` tool across plugins.
- **Not tested:** whether `metishome` can serve two images. I read that it takes one root and one composition.
- **Weak spot in the bridge:** it maps one intent slot per class. Commands with two slots (the infrared key, a
  timer's minutes) need payload mapping. Not designed.
- **Weak spot in the vocabulary:** four acts. Acts that carry a value (set a level, play something named) need a
  payload beside the atom, as today's cards have. Not designed.
- **Dropped:** the first sketch's shared `thing` type and a `propose` kind routed by the director. They work for one
  domain (`llp/onto/` builds) and fail the user's two requirements at the second.

## 5. Proposed answers to the handoff's eleven questions

All **proposed** unless a section above says otherwise.

1. **Boundary.** Core (nina-live, nina-narratives): persona packages, the persona's director, `onto/vocab` and
   `onto/intent`, the slot ledger, the link, the install check. Plugin: its domains, its own interface package, its
   intents, its bridge, its world contract, its binding. Deployment: which plugins are installed, the map. The
   `HomePackages` tables, `type domain {...}` in `home_map.llp`, and the per-package Go hosts for plugin domains all
   move to the plugin; the persona's `domain` type lists persona members only.
2. **Registration.** The director is not told. A plugin registers with the **link**, by its bridge. What the
   director of the persona knows per plugin: nothing. A plugin's own image keeps its own director, if it has more
   than one domain. A refusal returns as the plugin's `%%` sentence in the tool result, as now, and as `declined` to
   the persona. The bridge is certified by the install check plus the plugin's scenarios.
3. **Contract.** Compatible means: the bridge's `speaks:` matches the persona's interface catalogs (name and version
   now; the spec-03 key of each interface package is the better identity, see the architect's questions), every act
   and class is in the vocabulary, every intent and slot exists, every act has a confirming reading. Checked at
   install and again at start. Image hashes are not compared across images.
4. **Several runtimes.** One beat order: the world settles; the persona's image beats; the link carries its
   `propose` atoms down; each plugin image beats; outcomes are latched and enter the persona on its next beat. So a
   round trip costs at least one beat. Everything that crosses is a log event with the request as its `cause`. A
   missing or failed plugin: the link answers `declined` with the reason. A plugin removed with requests pending:
   the link declines them and releases their slots. Replay: the crossings are in the log, so each image replays
   alone.
5. **World extensions.** A plugin's contract (the cognition's `interfaces/world/*.yaml` form) names its entries,
   ports and edges. Ports are keyed by the plugin's handles on its side and by `ref` on the persona's side; the link
   translates keys the same way it translates commands.
6. **Arbitration.** Inside a plugin: its own rules. Across plugins: a persona package decides and proposes to each;
   no plugin addresses another. A scene is the persona's, concluded into the world and read by each plugin as a
   level, as today.
7. **Certification.** The plugin's certificate: its image, its scenarios with a simulated world, and its bridge
   against a named vocabulary version. The core's: the persona's image and scenarios with a stub plugin. Only a
   combined test shows timing across the link and the confirming readings. The cheapest one: `proto.py` grown into a
   scripted two-image run with no model.
8. **Third parties.** Smallest plugin with no Go: an image, `intent.yaml`, `ontology.yaml`, a world contract whose
   commands bind to an MCP server's tools. The link calls an MCP tool only for a command a fired rule produced and
   the contract names. A plugin needing custom Go is a binding, compiled in by the deployment, as today.
9. **The model's side.** Cards come from each plugin's `intent.yaml`, unchanged. The `world` tool reads the link's
   index: the vocabulary, each bridge, the ledger. `can` is asked of the plugin's image.
10. **Deployments.** Persona alone: the persona's image, no bridge registered, every `propose` declined with "no
    plugin offers this". Not checked: loading an image as data on Android.
11. **Moving there.** (a) Add the persona interfaces and the link beside today's single composition, with one bridge
    for one existing package and no behaviour change. (b) Route one persona package's proposals through it.
    (c) Split one plugin's domains into their own image. Each step keeps the old path as the fallback.

## 6. Next steps for the Go runtime, in order

1. `ontology` package in nina-live: load and check bridges (port `check()`), the index. Pure Go, no runtime change.
2. The slot ledger, logged and restored, modelled on `cognition.World`.
3. Down and up translation over **today's single composition** first: `propose` as a persona member's world
   command, `core.Call` to the card, the outcome back as an edge. This needs no second runtime and already tests the
   contract.
4. The confirming reading: connect the bridge's `confirms:` to the world's pending command and its grace period.
5. A second image in the process (the handoff's experiment). **This would show the approach does not work** if
   `metishome` or `rt` cannot hold two programs, or if replay differs after a restart. Fallback: keep one
   composition and keep steps 1 to 4, which still give the bridge and a clean director.

## 7. Draft questions for the Metis architect (not sent; the user decides)

1. Spec 17 refuses a message whose image hash differs. This design crosses between images only through each image's
   `world` ports, carried by the host. Is that outside spec 17's scope, as assumed here?
2. Can an interface package's spec-03 key be the compatibility identity between separately certified images
   (spec 15 I12 across images)?
3. `metisc build` wants a `direct` member. Should a persona composition whose only crossing is the world declare
   `nohandler(propose)`, as derived here, or is there a cleaner form for "leaves through the world"?
4. Two specialists that take the same kind are both given `handles`. Should the linker warn?

## 8. To confirm with the user

- nina-lead's reading: one process, an image and Metis runtime per plugin, Go links the ports.
- Which embedding example they meant.
- Whether the vocabulary (acts and classes) is owned by the persona and grows only at a persona release.

## 9. After nina-lead's review (review/nina-lead-prototype.md), 2026-12-01

Fixed in the prototype and rerun (`check/proto-results.txt`):
- **The class relation.** The persona owns `is_a(class, class)` and `within(class, class)` (`onto/vocab.llp`, facts
  in the capacity). The rule reads `$refers(X, C) * within(C, device)`. The run now feeds `refers(x1, light)`, the
  class the bridge gives, and fires. **run**
- **Reasons cross.** `declined(act, ref, reason)` with `type reason {already cannot unreachable not_allowed
  unconfirmed no_plugin}`. The bridge's `reasons:` maps each refusing rule to one; an unmapped rule is `cannot`.
  "Already lit" now ends in `fine`, not `sorry`. **run**
- **`speaks:` is required** for both interfaces; a reason outside the vocabulary and a reason for a rule the domain
  lacks are refused. **run**
- The persona member now grounds to 160 events (it was 48); still the same for 16 and 64 lamps.

Still open, as the review says:
- **A bridge with swapped meaning is accepted** (`switch_on` -> OFF). Proposed: each act gets a contract test in the
  plugin's certificate: on the plugin's own rules and a simulated world, after the act its `confirms:` reading holds.
- **Confirming readings are not checked against anything.** Needs the plugin's world contract in the prototype.
- A plugin with no acts should say its kind, so an empty bridge cannot pass by accident.

One more for the architect: `metisc` crashes (`Fatal error: exception Not_found`) on a rule that compares a variable
with a constant, `R <> already`. Spec 00's grammar allows `VARIDENT "<>" ident`. The prototype uses a table
(`failure(reason)`) instead.

## 10. After nina-lead's second check (d1fa1c6)

- **`within` was one step only**, as nina-lead read. Fixed: `within(X, Z) :- is_a(X, Y), within(Y, Z).` and a third
  level (`thing` above `device`). A rule that needs a `thing` fires for a `light`. **run**
- **The metisc crash, exact file:** `llp/limits/distinct_constant.llp`. `--diagnostics` is clean; `--run` and
  `--wire` end with `Fatal error: exception Not_found`.
- **Added to the open list:** a reason on a success rule (`turn_on: cannot`) and a misleading reason
  (`on_already: unreachable`) are accepted, and an empty bridge passes. The per-act contract test must cover each
  rule's reason as well as the confirming reading.

## 11. The kitchen prototype (after the user's answers), 2026-12-01

The user confirmed the architecture and corrected the design. `llp/kitchen/` replaces `llp/proto/`.
Rerun: `METISC=… design/ontology/check/kitchen.py` (output: `check/kitchen-results.txt`).

**The user's decisions:** one process, an image and Metis runtime per plugin, Go links the ports. The persona owns
acts and classes; plugins add nothing to them; a plugin's extra words go to the voice's intent vocabulary. Anything
that actuates goes through Metis; tools with no actuation may be called by the model alone. No enumeration or slot
reservation in the rules: instances are the semantic world's. Plugin reports are **not** a fixed persona vocabulary:
use intents and bridges, and correlate in the director. Timers, lists and semantic memory are the persona's own.
Plugins also bring settings cards and visual cards.

**What changed from `llp/proto/`:**
- No `ref` slots and no `thing` type. Crossing atoms are `(act, class)`. The referent and payload ride in the link's
  **frame**, as the director base's comment already assumes.
- Level 1 of the ontology is rules in the **director's** own program (`persona/director/director.llp`): `admit`,
  `admit_timer`, `admit_list`, `bar`, over the tables `within`, `applies`, `may`, `barred`, `hers`, `theirs`.
  **compiled** (the linker accepts a director with rules of its own) and **run**.
- The director writes `turned_away`, not `declined`: the linker's I4 refuses two writers of one predicate (the
  director and the world).
- A bridge now has `offers:` (her act on a class -> the plugin's intent), `asks:` (the plugin's outcome -> a request
  to the director, as role `agent`), `own:` (verbs that stay the plugin's), `words:` (for the voice), `reasons:`.
- Her timers and lists are members of the persona image; the director routes to them by class (`to_timers`,
  `to_lists`).

**What the script does in place of the Go link** (`check/kitchen.py`, class `Link`):
1. `check()`/`install()`: the bridge against the vocabulary, the ontology's `applies` and `may` tables, the plugin's
   intents, predicates and refusing rules.
2. `Prog`: each program's state from beat to beat; retracting one-beat atoms (`take`).
3. `ask()`: every acting request to the director first; then to timers, lists, or the one plugin whose bridge offers
   the act on the class; `no_plugin` and `ambiguous` are the link's own answers.
4. `call()`: a plugin's intent, its readings (`known`, `step_is`) from the recipe payload, its outcome, and each
   `asks:` entry turned into a request as `agent`.
5. Frames: the recipe, the item, and what a timer is for (`timer_for`, matched first in, first out).
6. `timer_due()`: the ring, then `resume` asked on the frame's origin.

**Cases that must be refused at install** are listed at the end of `check/kitchen-results.txt` (eight, each with its
reason).

**Open:** frames matched in order (two waits at once); level 2 not connected; swapped-meaning bridges; cards not
written; everything in section 4.

**Metis changes:** `METIS-CHANGES.md` (a grounder crash fixed on local branches of metis-lang and metispy).

## 12. Three data flows compared on the kitchen prototype, 2026-12-01

Rerun: `METISC=… design/ontology/check/flows.py` (output: `check/flows-results.txt`). No model, no Go. **run**

The user's three flows (not the measured arms of the same names; see nina-lead's mapping on the subject):
- **through**: every request through the director, then the specialist.
- **context**: the first request of a kind sets the director's context; later ones go straight to the specialist.
- **copy**: a person's request goes straight to the specialist; the director gets a copy of what was done
  (`noted(act, class)`), and who-may-ask is a table lookup at the port.

In all three, a request that does not come from a person is admitted by the director first. The director gained
observation rules (`see_start`, `see_stop`, `ring_resumes`): it now resumes the recipe from what it observed, so
the script's timer frame is no longer needed for that.

| Same evening | through | context | copy | copy, model proposes |
|---|---|---|---|---|
| Director beats | 11 | 4 | 6 | 6 |
| Specialist beats | 9 | 9 | 9 | 9 |
| Model turns for reports | 0 | 0 | 0 | 2 |
| Eggs reach her list; a timer starts | yes | yes | yes | yes |
| A visitor's stop is refused | yes | **no** | yes | yes |
| The director knows a recipe is on | yes | **no** | yes | yes |
| The ring resumes the recipe | yes | **no** | yes | yes |

**The user's proposal for reports** (2026-12-01): a report the specialist cannot act on goes to the model in the
next time slot; the model proposes a request; the logic decides. Run with a scripted stand-in for the model
(`PROPOSALS`): a sound proposal is admitted; `remove` (barred for an agent) is turned away; `add` on a procedure
(does not apply) is not admitted. In both bad cases nothing reaches her list.

For the Go side: in the copy flow the port needs the `barred` table (a lookup, no beat); the director's copy must be
an observation that no rule can turn into the same request again; requests from a plugin, a task or the model enter
as role `agent` and always pass `admit`.

## 13. The Go prototype: `portlink`, 2026-12-01

The user asked for a Go prototype of the port forwarding between certified runtimes, and for nina-lead to test it.

- **Where:** metis-agent, local branch `portlink-proto`, commit de141a0, `go/pkg/portlink/` (`portlink.go`, `link.go`,
  `portlink_test.go`). Not pushed. The checkout is back on `main`. It is in metis-agent because `internal/rt` cannot
  be imported from nina-live.
- **Rerun:** in `~/repo/perotheia-packages/metis-agent/go`, on that branch:
  `PORTLINK_PROTO=~/repo/nina-live/design/ontology/llp/kitchen METISC=~/repo/perotheia-packages/metis-lang/src/metisc ./build.sh test ./pkg/portlink -count=1 -v`
  (the tests skip without the two variables). 5 tests pass, three times in a row. **run**
- **What it is:** `Member` (one program on its own `rt` handle: `Open`, `Beat` to quiescence, `Take`), `ReadVocab`,
  `ReadBridge` (the install check, ported from `check/kitchen.py`), and `Link` with the copy flow: `Person`
  (table lookup, carry, observe), `Call` (a plugin's own intent), `admit` (the director decides for non-person
  requests), `NextSlot` (the model's proposals), `TimerDue`.
- **Shown:** four runtime handles in one process (director, timers, lists from the persona's image; kitchen from the
  plugin's), atoms carried between them, the whole evening, a bad proposal doing nothing, the persona alone, seven
  bridges refused with their reasons.
- **Not in it:** the tick and its clocks (each call is a beat to quiescence); the event log and `cause`; replay;
  metishome; the semantic world (readings come from a test callback); a model. It reads `barred`, `may`, `applies`
  and `is_a` from `persona/shared/capacity.llp` as text: an image should carry these tables, or the link should ask
  the director's runtime.
- **Found while writing it:** the sidecar's `init` is not applied by `rt.Load`; `Open` applies what is missing.
  A single-member image (`metisc --link kitchen`) lands under `kitchen/build/`, a composition's under `build/`.

**Asked of nina-lead (the user: "Subject owner agent for testing"):**
1. Review `portlink` for the Go runtime: where it should live, and what `metishome` needs to serve two images.
2. Run the copy flow in the SITL with a Flash model in the loop for the proposals (the user asked for a Flash model
   to check this; post the plan to the user before any model run, as you said).
3. Regression: the existing scenarios with the link switched off must be unchanged; with it on, say what moves.

## 14. Today's domains lifted to the ontology, 2026-12-01

The user: a regression check needs the golden to pass, which involves the Home Assistant and other plugins' domains;
so lift them to the new architecture first. Rerun: `RC=~/repo/redesign/rc2 METISC=… design/ontology/check/lift.py`
(output: `check/lift-results.txt`). **run**

- **`llp/lift/persona/`**: the lifted vocabulary (`onto_vocab 4`): 11 acts (switch_on, switch_off, start, stop, next,
  resume, add, remove, set, raise, lower) and 14 classes; the director with `admit`, `bar` and the observation
  rules. It builds. `level2` is a placeholder member (a composition needs one).
- **`llp/lift/bridges/<pkg>/ontology.yaml`**: one bridge for each of the twelve packages of the home composition
  (lights, air, media, comfort, scenes, timers, agenda, music, habits, glow, temperament, escalate) and the kitchen.
  **No rule file is changed.**
- **Coverage:** 54 verbs; 45 are offered as an act on a class, 9 stay the domain's own (comfort's question, the
  timers' question, habits' two replays, temperament's three, the kitchen's two). Every bridge is accepted.
- **Routing:** 45 offers, no two for the same act, class and condition. Seven act-and-class pairs have several
  offers told apart by the frame (`where:`), for example `set` on a ventilation by mode, `switch_on` on a
  ventilation by part (heater, winter).
- **Images:** all 12 package images are the same with and without their bridge; the five of nina-ha-plugin are as
  pinned in its `images.golden`; the home composition's image is d2fcfed3f8d9 with and without, as pinned.
- **Go:** `portlink` (branch `portlink-proto`, now c8bf8ac) reads these bridges: `where:` conditions, a class matched with those above it,
  `kind: reads | replays`. `TestTodaysDomainsLifted` accepts all twelve (set `PORTLINK_LIFT` and
  `PORTLINK_DEVICES`).

**Found while lifting:**
- media's volume and infrared verbs have no reading that confirms them: the bridge says `{by: rule}`.
- YAML reads a bare ON or OFF as a boolean (glow's intent.yaml has unquoted OFF): Python's reader needs care; Go's
  yaml.v3 keeps them as strings.
- habits' "again" replays an earlier request; the replay should enter as an agent's request and pass the director.

**To run the golden on this** (nina-lead): the bridges go beside each package's `intent.yaml` (they change no
image); the runtime's intake maps a card's verb to its offer and, in the copy flow, sends the director a
`noted(act, class)` after a done outcome. With the link off nothing changes. The golden then shows whether the
existing scenarios hold with the link on.

## 15. Which repository owns each domain (checked on disk), 2026-12-01

The user: use the plugin repositories' domains, not remnants in nina-narratives; check before trusting the documents.
`check/lift.py` now reads each domain from the repository that owns it and files the bridges by plugin
(`llp/lift/bridges/<plugin>/<domain>/ontology.yaml`). Checked on `~/repo/redesign/rc2`. **run**

| Owner | Repository | Domains | Its own golden |
|---|---|---|---|
| home-assistant | nina-ha-plugin `domains/` | lights, air, media, comfort, scenes | all five as pinned |
| google-services | nina-google-plugin `domains/` | agenda | as pinned |
| persona | nina-narratives `devices/` | timers, music, habits, glow, temperament, escalate (and the director) | see below |

- **No duplicates:** nina-narratives `devices/` holds **links** to the six plugin packages, not copies. The lift read
  the plugins' own files.
- **The plugins are not self-contained.** In both plugin repositories `domains/shared` and `domains/iface` are links
  back into nina-narratives `devices/`. So the home's types (rooms, lights, the list of all twelve packages) and the
  interface every package includes are owned by nina-narratives, and a plugin cannot be built from its own
  repository alone. Its CI builds it inside nina-narratives. This is the gap between the documents ("to move here" in
  `plugin.yaml`) and the code.
- **nina-narratives `devices/images.golden` is stale.** It was last changed on 2026-11-27, still lists `persona`
  (renamed `temperament`), and its hashes for timers, music, habits and glow differ from what builds today.
  temperament and escalate have no per-package golden. Only the whole composition's `image.golden` (d2fcfed3f8d9) is
  current, and that one matches.
- **Possibly misplaced:** `glow` (a colour light driven through Home Assistant) and `music` (a player reached through
  Home Assistant) live with the persona's packages. Whether they belong to the Home Assistant plugin is the user's
  call.

Adding the bridges changes none of the twelve package images or the composition image.

## 16. The link after nina-lead's review, and the user's decisions, 2026-12-01

**The user decided:** copy at the input, and hold irreversible acts until the director agrees. glow is the Home
Assistant plugin's; music is the persona's; YouTube, to-dos, the calendar and photos are the Google plugin's.

`portlink` (metis-agent branch `portlink-proto`, now 8ae7701) was rewritten for `review/portlink.md`:

| Review item | What changed |
|---|---|
| 1 concurrency | One mutex on `Person`, `Call`, `NextSlot`, `TimerDue`, `TimerDueID`. 40 concurrent requests pass with `-race` |
| 2, 4 who may ask | Read from the director image's ground `admit*` events (`Link.allowed`); a role no table names is declined; a source edited after the build changes nothing |
| 3 the card | `Call` takes only the bridge's `own` verbs; an offered verb comes through `Person` |
| copy timing | `Person`: table lookup, then the director's copy (`asked`) before the plugin is called; a plugin whose bridge says `effects: world` is held until the director agrees; then `noted` after it is done |
| T timers | `Ask.Frame` is read; `Link.Running` keeps `{id, for, minutes, what}`; `TimerDueID(id)`; only a timer for a procedure still under way reaches the director; a procedure has an instance id (`p1`, …) and its end cancels its timers |
| 7 two plugins | An act on a procedure goes to the plugin that owns that instance |
| 8 finished | The bridge's `ends:` outcomes end the procedure and tell the director `noted(stop, class)` |
| 9, 10 | `remove` edits her list; every decline is journaled |
| 11, 12 reports | A note carries its procedure; a note of an ended procedure is dropped; a report the model passes over is acted on by the bridge's ask when it says `must: true`, else dropped with a journal line; one note's error keeps the rest |
| 5, 6 | A plugin host's panic is an error; a failed beat restores the member's snapshot |
| 13 bridges | `then:` (some rule of the intent leaves that atom), `effects: world` needs `confirms`, repeated offers, a report that is the domain's own state |

**Results (run):** my 8 tests pass. nina-lead's 20: **17 pass, 1 fails, 2 skipped.** The failure is
`TestAnOfferOnAClassCoversTheOnesBelow`, which adds a permission to the source-read tables that the image lacks; the
review says refusing it is right and the test needs an image-built fixture. The skips: the tea timer (`TimerDue` names
none; my `TestATimerKeepsItsPurposeAndLength` covers it with `TimerDueID`) and concurrency, which passes when run
alone with `-race`.

**Not done:** `Open` takes no expected image hash; `done` is still answered as confirmed for a `state` plugin and
there is no confirming-reading path for a `world` one (it needs the semantic world); a proposal is not limited to
what its report is about; the journal is in memory, not her event log; the swapped-meaning bridge is caught only
where the bridge states `then:`.

**Ownership, as the user decided:** glow's bridge is filed under home-assistant (its package is still in
nina-narratives `devices/glow` and should move); music stays the persona's. YouTube and photos have no Metis domain
today (they are tools of the Google plugin), so they need no bridge until they act through rules.

## 17. Relations between classes, from eight public catalogs, 2026-12-01

The user asked what Schema.org, SAREF, SOSA/SSN, OWL-Time, PROV-O, FOAF, SKOS and Wikidata give the director and the
plugins. The page is `catalogs.html`. **Nothing here is agreed, certified or connected to Go.**

| Part | Where | What |
|---|---|---|
| Director | `llp/catalogs/persona` | Seven tables (`pushes`, `minds`, `eases`, `counters`, `guards`, `uses_up`, `drives`; 15 hand-written rows), four properties, and rules over them. The rules name one class (`activity`), no property, and four acts (start, stop, resume, add) |
| What it may do | same | If `may(agent, act)`: `propose`. If `barred`: `suggest`, for a person. At risk is always `suggest`. A property-based answer comes with `because(class, property, level)` |
| The hold | same | `weigh(act, class)` -> `doubt(act, class)`: a reason, from what is going on there, to hold an irreversible act (your review's question). The link must ask it, and silence must not count as agreement |
| Plugin bases | `llp/catalogs/bases` | `how_to_domain` (steps, supplies used up, tools given back) and `on_off_domain` (asked, then confirmed by a reading of that device). Neither lists instances. No package uses them |
| Words | `check/catalogs.py` | SKOS matches: only `exactMatch` and `broadMatch` may offer an act (our policy). All five kinds give words |

**Run** with `METISC=... check/catalogs.py` (metis-lang master, without the distinct fix; the rules only use `<>`
between variables). Results are in `check/catalogs-results.txt`:
- 17 director cases pass, 10 of them "do nothing". Laundry (one class name, five rows, no rule) passes 4 more.
- With one relation removed at a time, only the cases that need it fail.
- Steps base: one rule for each of 24 (state, input) pairs. On/off base: the same for 56.
- 379, 829 and 1,729 ground events at 18, 36 and 72 classes.

**Limits:**
- The same person wrote the rows and the cases, so this shows the mechanism, not accuracy. No model was used.
- The world's inputs (`why`, `there`, `felt`, `met`, `coming`, `short`) are made by hand. Nothing produces them yet.
- `counter` and `clash`, which act without asking, have no ground instance with today's rows, so they have not run.
- With two causes the choice is random: the 40 runs named cooking 14 times and laundry 26.
- `met` does not check the measured level. `awaits(class)` and `ongoing(class)` count activities; the link's frame
  must keep each one's identity.
- level2 is still a placeholder. Intent mapping is only in the Python check; `portlink` does not carry it.

**For the user to decide:** whether the persona owns a short property list; suggestions first for physical acts; who
approves rows; when the kitchen moves to the steps base; and what a `doubt` does.

**Still to do in `portlink`:** everything in `review/portlink-2.md`, including Ask and Done and a mark on each act.
None of it has been started.

## 18. The ontology top-down, by reasoning domain, 2026-12-01

**The user redirected section 17:** do not start from today's plugins. Build abstract knowledge that belongs to the
persona, per reasoning domain (not per catalog, no duplication), encode it in linear logic, check its consistency by
package-local and composition-local simulation, and only then connect plugins. It belongs in nina-narratives. A model
may supply more input; additions are approved. Section 17's seven tables and the earlier act and class vocabulary
are superseded by this.

**Built** in `llp/ontology/` (see its `README.md`): nine domains, each `<domain>.llp` plus `facts.llp`, composed by
`ontology.llp`: kinds, qualities, evidence, activity, time, resources, influence, agency, meaning. 203 rows.
- A sensor reading and a weather report are one notion: an observation of a quality, in a sphere (here, beside,
  outside), from a source. Weather is a phenomenon, an occurrence outside; what it pushes there is carried in.
- No table of remedies: a remedy is derived (a function that pushes the quality the other way, or draws from a
  sphere where it is better, or a deed that eases the cause or shuts it out).
- Deeds are on kinds (`begin airing`), not devices. Each deed is marked mild or lasting; an unmarked deed is not
  carried out. A lasting deed is held and weighed; `doubt` is the director's reason against it.
- All causes come out, not one at random: each reading is spent on one explanation.

**Run** (`check/ontology.py`, results in `check/ontology-results.txt`, metis-lang master):
- Each domain compiles with exactly the domains it lists under `% needs:`.
- 18 `flaw_*` relations (Horn rules) are empty; one bad row for each is caught.
- 63 simulated cases pass with 6 seeds agreeing: 46 package-local, 17 composed; 25 of them must conclude nothing or
  leave the question for the model.
- A gate for candidate rows: 3 of 6 tried are turned back (inconsistent twice, an unknown kind once).
- 3,599, 5,491 and 9,275 ground events at 44, 88 and 176 kinds.

**Limits:** I wrote the knowledge and the cases. The host must give one question a beat (`at`, `became`, `going`,
`level_is` are spent by one rule and read by another). "No objection" to a held deed is a `weigh` left over, which
the host must tell apart from a director that failed. No semantic world produces the inputs; no model; no Go.
Privacy, promises and delegation are not covered.

**Metis gaps:** no include-once (a file included by two files declares its relations twice), so domains cannot
include what they need; no test of absence.

**For the user:** whether these nine domains are right; moving it to nina-narratives `ontology/`; reviewing the rows
by domain; include-once in Metis.

**portlink:** still at 8ae7701. `review/portlink-2.md` is not started. When it is, `Ask` should speak deeds and kinds.

## 19. The ontology in nina-narratives, simulated in the metis shell and certified in the compositions, 2026-12-01

**The user decided:** any repository may be changed; a simulation per domain as scripts for the metis REPL; a minimal
set, then nina-lead tests it thoroughly; integrate into the nina-narratives composition and certify; fix what
explodes in size now; approve what is reasonable and consistent; **Nina may act on her own ideas** (the bar is gone).

**Where:** nina-narratives branch `ontology/top-down` (from `fix/rule-gaps` e8168bc), worktree
`~/repo/redesign/ontology/nina-narratives` (its siblings are links to `redesign/rc2`). Local, not pushed.
`ontology/README.md` is the guide. Section 18's copy in `design/ontology/llp/ontology` is superseded by it.

**Changed since section 18:**
- Eight domains, rebalanced: `time` and `resources` are in `activity`; `influence` is split into `influence` (causes,
  clashes, warnings, doubts) and `remedy` (what helps). Rules per domain: 0, 1, 3, 7, 9, 8, 6, 2.
- Size: 3,599 ground events came down to 1,588 (with 49 classes). `evidence` was 2,164 alone and is 20: what two
  sources disagree about now rides beside the atom.
- Names that clashed with the compositions: the type is `class` (the director has `kind`), `origin` (situations has
  `source`), the stage is `act`, `over` (the director has `ended`).
- Nina may do every deed but `remove`. Her idea of a mild deed is `propose`; of a lasting one, `suggest`.
- Classes added for the skills: timer, scene, task, entry, appointment.

**Run:**
- `ontology/check.py`: 18 flaws empty, each caught with a bad row; `skills.yaml` maps the 41 verbs of nine skills to
  deeds on classes (one is lasting: agenda REMOVE); comfort and temperament read, habits replays.
- `ontology/pysim.py`: 66 traces as REPL scripts (51 by domain, 15 composed), 3 seeds each, all pass.
- `sitl/certify.sh` (now also runs the two above): **certified, 37 scenarios the same.** Images: home
  d2fcfed3f8d9 -> 52ebe7eee976, live fa255781117b -> f869b63957e2, because both directors include the ontology.
- metispy (local master, 254029a, not pushed): an assert revives a quiet REPL world; without it a trace cannot have a
  second beat. Its fast suite has the same three failures as before the change.

**Not done, in order:**
1. Nothing feeds the ontology's ports at runtime. The 37 scenarios are unchanged because no rule of it fires. The
   host must turn a routed request into `asked(deed, class)` with `asker(role)`, a done one into `noted`, and the
   semantic world must give `became`, `level_is`, `at`, `joined`, `ahead`, `part`, `coming`, `short`, `differ`.
2. Scenarios that use it (the golden needs cases where the ontology concludes something).
3. Plugin domains (kitchen); situations onto `origin`.
4. The impossible catalog: it needs model runs, so it follows 1 and 2.
5. portlink's second review.

**For nina-lead:** more traces per domain and trace generation (`ontology/README.md` says how to add one); review
of the rows; then 1 and 2 with me.

## 20. The link after the second review, the kitchen on the ontology, the runtime design, 2026-12-01

**portlink** (metis-agent branch `portlink-proto`, 9f80e0b, worktree `~/repo/redesign/ontology/metis-agent`, local):
everything in `review/portlink-2.md`.
- The plugin and offer are chosen once (`choose`), so the hold is for the plugin that acts. Agreement is to this act.
- Held: any act not marked `state`. Marks are per offer (`effects:` on the offer) and per own verb (`own_effects:`),
  the bridge's `effects:` is the default. A bridge that offers acts and does not say is refused. An own verb that is
  not `state` is declined (`held`): it is no act of the ontology, so the director cannot agree to it.
- A director that fails: `Outcome{Status: failed, Reason: director_failed, Act, Class}`, nothing run, for Person;
  `ErrDirectorFailed` from `Ask`.
- `Ask(role, plugin, domain, verb, slots)` returns a `Ticket` (plugin, verb, act, class, procedure, held, read) and
  waits for nothing; `Done(ticket, outcome)` tells the director `noted` only for a done act, tolerates a second and
  a late call. A start begins its procedure in `Ask` and `Done` undoes it if it was not done. A question or a
  `state` own verb passes with `Read`; a replay is declined; no role is declined.
- Waits: a report with `for: this` opens wait `wN` of its procedure; its timer and note carry it; a resume closes it
  and cancels its timers; one timer for one wait (`already`); a ring or a note of a closed wait does nothing.
- `stop` of a timer that does not run is declined before any beat. `NextSlot` does not hold the link while the model
  thinks, and checks each note again afterwards.
- glow's lifted bridge says `effects: world` with its confirming readings.
- **Run:** my 11 tests pass; your 30 pass (against `PORTLINK_PROTO` = nina-live's `llp/kitchen`; the copy under
  `redesign/portlink/ontology` is older and fails four); `TestConcurrentRequests` passes with `-race`.
- **Not done:** I have not reviewed `link/metishome` 237325f. The link still speaks the prototype's acts and
  classes, not the ontology's deeds (RUNTIME.md, step 4).

**Kitchen** (nina-narratives `ontology/top-down`, `plugins/kitchen`): its rules (23 ground events; pause added, so
her "pause the cooking" has somebody to carry it out), `bridge.yaml` in the ontology's terms, 7 traces, and
`joint.py`: the bridge checked (14 points) and an evening across the two programs (13 points), all pass. In it a
report becomes edges and at most one idea (`wait_begun` -> `started_for(cooking)` + `idea(begin, timer)`), so the
timer is her proposal, with no model turn.

**Design for you to implement:** `ontology/RUNTIME.md`: who gives each atom, the world contract, the world's
register of what goes on, the beat, what the host does with each conclusion, the roles, five steps each behind a
switch; then ten scenarios with their silent counterparts, the monitors, the baseline, the golden and the
impossible catalog. Certification: certified, 37 the same, with the kitchen's checks in it.

## 21. The link in the ontology's terms, on one director, 2026-12-01

**The user decided:** one existing director (the composition's own), open permissions for now (a security ontology
later), a yes approves only the exact act asked about and expires.

**metis-agent branch `ontolink`** (fee5846, on your link/integrated d34cb08; worktree `~/repo/redesign/ontology/metis-agent`):
- `pkg/ontolink`: `Ask(role, plugin, verb, slots)` puts `asked(deed, class)`, `asker(role)` and the world's readings to
  the director and reads its answer: `go` -> admitted; `held` with `weigh` left -> admitted, Held; `doubt` -> for a
  person `doubted` with the reasons and a ticket `Confirm(ticket, role)` may release (that ticket only, two minutes,
  a role the image allows), for anybody else declined; `turned_away` -> not_allowed; no answer -> `unmarked` or
  `cannot`; an error -> `ErrDirectorFailed`. No table is read for permission and no bridge says what is held.
- `Done(ticket, outcome)`: `confirmed` -> `noted`; `sent` -> nothing noted until `Confirmed(ticket)`; anything else
  (declined, failed, expired) -> not done, a begun procedure undone. Second and late calls do nothing.
- `Tell(frame, edges...)`: the world's edges; `propose` is carried out (a plugin on its own runtime is run; a skill
  goes to the host's `Carry` with a ticket), `suggest` and `alert` go to `Say`, a `why` or `short` nothing explains
  becomes a note for the model, whose proposal comes back as `idea(deed, class)`: hers, never the owner's.
- `WaitOver(procedure, wait)`: only a wait that is still that procedure's open one reaches the director.
- `ReadTables` from the director image's ground events; `ReadBridge` (bridge.yaml) and `ReadSkills` (skills.yaml).
- `internal/dagent`: `DirectorLoop.Question` and `Tick.Question`, one question as a beat that is no arrival.
- **Run:** 14 tests against the real home image (its director includes the ontology) and the kitchen's own image,
  also with `-race`; `ONTOLINK_NARRATIVES=<checkout> METISC=...`. portlink's own tests still pass.

**What each portlink test checked, and where it is now:**
| portlink | ontolink |
|---|---|
| who may ask; the tables are the image's; an offer on a class covers those below | TestWhoMayAsk, TestTheTablesAreTheImages, `offering` (within) |
| the hold: a live director that does not agree; for the plugin that acts; agreement to this act; own verbs; a bridge says its effects | the director's `held`/`doubt` (TestAMildDeed..., TestADoubtedDeed...); marks are the ontology's, so a bridge cannot leave them out (TestABridgeIsRefused: not marked) |
| a director failure; Ask and Done; late, second, made-up Done | TestADirectorThatFails..., TestSentIsNotDone, TestABeginThatIsNotDoneIsUndone |
| timers and waits (five tests) | TestARingForAWaitThatIsOverTellsNothing, TestAnEveningWithTheKitchen |
| the model's turn; a person does not wait; a bad proposal | TestTheModelsTurn |
| bridges refused at install (seven and more) | TestABridgeIsRefusedWithItsReason (eight) |
| concurrency | TestConcurrentRequests, with -race |
| NOT carried over yet | a plugin removed and installed again; a member's state restored after a failed beat; a plugin's panic; a plugin that does not settle; a `must` report the model passes over (there is no `must` now: a wait's timer is her own idea, with no model turn) |

**Ontology** (ontology/top-down, see its log): a short supply wants `idea(add, entry)` (the list skill offers add on
an entry; nobody offers add on food); plugins/kitchen builds as its own image (`metisc --link kitchen` from plugins/).
Images: home 837ee1500b12, live 6d916bf7cbf9; certified, 37 the same.

**Open:** `Question` is not tested against a live tick; the gate still uses portlink and refuses RouteIntents; the
SITL needs the same question beat in Python; the five tests above.
