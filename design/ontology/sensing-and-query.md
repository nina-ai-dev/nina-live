# Sensing and query: two channels between the semantic world and Nina

Status: accepted by the user (2026-12-11), with the non-functional requirement that the home works with the network down; prototyping (claudia). Code references are to nina-live 3274420.

## The fault

Nina checks the home. She should not.

- Watching the home is the semantic world's job: it holds every reading, its age and its confidence.
- Nina can **query** the world when she needs to know something now.
- She is **told** when something changes. The world reports only changes past a margin, after quantizing, so her input is not flooded.

Today the two are mixed in three places:

1. **Her core polls the world on every beat.**
   - Every `Home.Beat` second, `homeBeat` (core/core.go:1406) runs `tellLevels`, `loopGoingRead`, `loopShow`, `publishCards` and `stockPart`.
   - Each one reads the whole world and diffs it against what it saw last time (`levelWas`, core/levels.go:129).
   - That is sensing done by polling, in the wrong place. Its edge rules have already gone wrong once: a reading that rose slowly through an unknown zone was never reported as a change (038294e).
2. **A query is shaped like a deed.**
   - `home_air QUERY` is a verb of a command tool. It passes the agency gate like any command and gets a ticket and a role.
   - Her acting task counts it as a deed done (`actedN`, core/core.go:1766), so a look counts as progress.
   - The answer itself comes from the domain's state (air.llp `query_stopped`: `$power(off, U)`), not from the device. So the read is already a read of the world; only the path it takes is wrong.
3. **Her context is rebuilt from scratch every beat.**
   - `loopShow` rebuilds the "your home's rules: …" line from everything standing.
   - Each new kind of context line adds another full scan per beat. This does not grow.

## What already exists and is right

- **The world pushes on every update.**
  - `World.Apply` returns `semhome.Out`, and `World.OnOut` (core/core.go:623) receives it.
  - `Out` carries Surprises, Projected (world lines), Due (schedules) and Changed (watches).
  - Routines and held deeds are driven by `Changed` and do not poll.
- **The quantized port** (port/port.go):
  - Confidence is grouped into levels (unsure, likely, sure), with hysteresis.
  - A line is passed on only when its value or level changes.
  - This is how the voice and tasks see world lines. It is the right shape, but it only reaches the model, not her rules.
- **Member levels:**
  - Comfort's heat, chill and damp, and air's outside levels, are computed inside the world (`h.B.LevelAtoms`).
  - The table from quality to member comes from the ontology (provides.yaml carriers), not from code.

So the parts exist. What is missing:
- the world → rules leg is polled, not pushed;
- reads have no channel of their own.

## The design

Two channels and one loop.

```
                 query (read, now)                        
  agent ───────────────────────────────────► semantic world   (never the device, never the deed gate)
                                                  │
  device ── home_event ──► World.Apply ──► members' levels ──► quantizer (margin, hysteresis)
                                                  │ Out.Sensed: only what crossed a level
                                                  ▼
                                    sensing port (logical, per domain)
                                                  │
                                                  ▼
                                    domain rules (director): infer, fixpoint
                                                  │ delta: concluded / retracted
                                                  ▼
                                    agent: props (context) + wake (when salient)
                                                  │
                     findings (consider) ◄────────┘   a few rounds, bounded (the pursuit's budget)
```

### Channel 1: query (agent → world)

- **A read is not a deed.** It goes to the semantic world: a member's state, a variable, or a line with its age and confidence.
  - It never goes to the device or the agency gate, and it gets no ticket, role, card or gain.
- **One tool, not a verb on each domain.**
  - `home_read {about: <entity, member or quality>, where}` answers from the world.
  - Its answer looks like the world's lines: "living room ventilation: stopped (sure, sensor, 2 min ago)".
  - The domains' QUERY verbs (air, comfort, lights…) are removed from their command tools. An intent.yaml example such as "Is the bedroom ventilation running?" maps to `home_read`.
- **A stale reading is the world's problem.**
  - When a reading is too old to answer, the world says so ("not known now: last read 40 min ago").
  - If the provider supports a refresh, the world asks it. Nina does not poll.
- **Consequences:**
  - The acting task's gain count (`actedN`) only sees deeds, because reads never reach the deed path. This removes the open point "a read counts as her deed" at its root, with no flag in metishome's Outcome.
  - Her searches (`tasks.WithReading`) get `home_read` and no command tools at all. A search is then structurally unable to act.

### Channel 2: sensing (world → logical port → domain → agent)

1. **The world computes the change** inside `World.Apply`, in Go, as part of the update:
   - Each sensed **prop** is registered with the world once at start, from the ontology: a carrier row from provides.yaml, or an occurrence's reading. It is a projection of world variables to a quantized value (low, fair, high; going or not; sure or likely).
   - The world keeps each prop's last delivered value, with a margin and hysteresis as the port does.
     - The last known value survives a spell of not knowing: fair, unknown, high is a change.
     - A first reading reports nothing; it is not a change.
   - `Out.Sensed` carries the crossings only: `became(humidity,here,high)`, `begun(cooking,here)`, `ended(...)`.
   - With many props, the cost is per **update**, and only the props over the variables that update touched are evaluated (an index from variable to props). There is no per-beat scan of everything.
2. **The sensing port** is the logical port: one per domain, as the bridge's `observes:` already declares.
   - It carries the crossings into the domain's next beat as event atoms. The director's ontology domain gets `became`/`begun`; air and comfort get their own port atoms.
   - This replaces `tellLevels` and `loopGoingRead`.
3. **The domain infers.**
   - Its rules run to a fixpoint on that input: a cause concluded, a wish reached, an idea proposed, a pursuit's round.
   - If its rules make changes of their own (a retraction, a held deed), they happen here, inside the domain.
4. **The domain delivers its delta to the agent,** not the whole state:
   - **Props:** each concluded or retracted line updates the agent's context store by key. The "your home's rules" line becomes a set of keyed lines, each changed only by a delta. This replaces `loopShow`'s full rebuild.
   - **Wake:** a delta marked salient (a person's wish reached, a cause found for an open question, a hazard) wakes the agent loop as an event. The rest only updates the props.

### The loop between domain and agent (a few rounds)

- An agent step that tells the domain something (consider: a finding, a supposition) goes in as an event like a sensed one. The domain infers and returns its delta, and the agent takes the next step on that delta.
- **Bounded by the domain:** the pursuit's budget and patience already count rounds and end them (stuck or spent). No new bound is needed, only that every round goes through this one path.
- **One delta per input:** the domain answers each input once, after its fixpoint, never with partial results.
  - If inputs arrive during an inference, they are coalesced into the next beat.
  - At most N inference passes per input; N is small (3). A rule set that does not settle is a defect to report, not a reason to loop.

## Non-functional: the home works with the network down (the user, 2026-12-11)

The model is an optional consumer of the sensing chain, never a link in it. With no network, and so no LLM, sensing still fires, the domain rules still infer, and their automations still act. Only what needs the model waits.

| part | without the LLM |
|---|---|
| world update, props, `Out.Sensed` | runs: Go in the world's update, local |
| sensing port → domain rules → fixpoint | runs: the metis runtime, local |
| the rules' own deeds (mild, carried by her rules), routines, held deeds on their yes, timers | run: local devices act |
| hazards (smoke, leak, overheating) | run, and are shown on her screens and kept to be said |
| props to the agent's context | updated (a local store); read when the model is back |
| wake events to the agent | kept, bounded and coalesced by key; delivered as one digest when the model is back; expired ones dropped |
| query channel (`home_read`) | runs: it answers from the world (the panel and her screens use it too) |
| pursuits' bodies (search, acting task), the voice | wait: a pursuit is suspended, not charged; nothing is "stuck" or "spent" for want of a model |

Requirements, each with a test:

1. **No dependency on the model on the sensing path.**
   - Nothing between `World.Apply` and the domain's fixpoint calls the model or waits for it.
   - Delivery to the agent is a non-blocking send to a bounded queue. A full queue coalesces by key and never blocks the world.
2. **Automation latency without the model:**
   - from a reading's crossing to a rule's deed at the device, within one world beat plus one rules beat;
   - the same with the model down as with it up.
3. **Rules act without the model,** and only on what they may: mild deeds and routines' standing consent.
   - A lasting deed still needs a person's yes. With no model, the yes comes from a card on her screens.
4. **Suspend, don't spend.**
   - When the model is unavailable (her strain: offline or busy, from `core/strain.go`), a pursuit's round is neither a gain nor a loss.
   - Its body is not started, and its budget and patience are unchanged. The pursuit resumes when the model is back.
5. **Back online:**
   - one digest of what happened while the model was away: the salient deltas, newest per key, oldest dropped past a bound;
   - the props as they are now, not their history;
   - no burst of wakes.
6. **Bounded:** memory and goroutines stay flat through an hour of sensing with the model down (a soak test).

Test harness: the fake home with the task and voice models made to fail (a provider returning network errors). Ramp a reading and check that the rule's deed reaches the fake device, the pursuit stays suspended, and one digest arrives when the model returns.

## Integration with the new architecture

| today | becomes |
|---|---|
| `homeBeat`: `tellLevels`, `loopGoingRead` poll and diff | world `Out.Sensed` → sensing port → director's beat |
| `levelWas`, edge rules in core/levels.go | world-side prop state (one place, tested in semantic-world) |
| `loopShow` rebuilds the rules line | keyed props, updated by domain deltas |
| `port.Port` only for world lines to the voice | the same quantizer for every sensed prop (the rules' leg too) |
| QUERY verbs through the agency gate | `home_read` to the world; QUERY leaves the bridges' `own:` |
| `actedN` counting any done call | counts deeds only (reads never reach it) |
| provides.yaml carriers read in core | registered with the world at start, as props |

`publishCards` and `stockPart` stay on the beat. They are clocks, not sensing: the day's part turning is a schedule (Due), and could move there later.

## Plugins: the sensors, the world's input and the rules live in a plugin (the user, 2026-12-11)

Nothing on either channel is the core's own. A plugin brings the sensor (its module), its input to the semantic world (its bridge) and its domain logic (its Metis package, linked to the director). The core only wires them:

```
plugin module ──bridge──▶ World.Apply ──settle──▶ Out.Lines ──▶ sensing port ──▶ director ◀─linked─ plugin's rules
   (sensor)                (semantic world)                       (core)          (her ontology)     (its package)
                                                                                     │
                                                                                     ▼
                                                                             agent (props, wake)
```

Checked on a deployment-shaped harness (2026-12-11, `office.sh` with `PREMISES=house HOME_PROVIDER=fake KITCHEN=1 OFFLINE=1`; the released packages' path, not the test rig):

- The fake home's module loads in her process. Its readings go through its bridge into `World.Apply`. Every settle, the metishome host's and the world's own clock alike, goes through `World.Apply`, so the sensing port sees every plugin's readings with no per-plugin wiring.
- The kitchen plugin's module loads, and its own rules load and link to the director (pinned by sha256: `package-loaded`).
- With the network down, a humidity ramp from the fake home's module reached her director by the push. Her rules concluded and took up the question. Its search met the dead proxy, and the pursuit was suspended with its budget whole.

What the check found:

1. **A plugin cannot add a sensed quality.** The carriers (quality, sphere, member, reads) come from the core ontology's provides.yaml alone. A plugin whose sensor feeds a world member that the ontology has no carrier for is sensed by the world, and nothing tells her rules. To fix: a plugin's ontology.yaml declares its carriers (as it declares `stock:` and `coming:`), and the port registers them when the plugin loads.
2. **A plugin's stock and plan are still polled.** `stockPart` asks the kitchen's read tools (`kitchen_stock`, `kitchen_week`) at each part of the day and after a deed. That is the pattern this design removes. To fix: the plugin pushes them into the world through its bridge, as a sensor does, and short(S) / restocked(S) / coming(C) become world edges on the same port.
3. **A plugin's own rules are not told world edges.** The link tells the director. A package's rules run only on its own verbs, with readings it asks of its module. That is right while a package only guards its verbs, and cross-domain reasoning is the director's. A plugin whose logic should react to a sensed change needs the director to propose its verb.
4. **Her own deed names no place.** Offline, a wish of warmth and a reading back to fair made her rules propose `begin heating`, and the link carried it out as her own `HEAT_ON` with no model. The air domain refused it: the deed reached it with no `device`, and the domain never picks a room (air_which.llp). The same happens online, where the refusal becomes a question to the person. So no rule-made deed on a device can happen without a person. To fix: the edge's frame carries the room whose reading moved, and the bridge's offer takes it (`takes:`), so the domain acts in that room or refuses because that room has no such device. It is never a guess.

## Steps (each with tests, each shippable)

1. **`home_read`** answers from the world. Searches and acting tasks get it instead of command tools for reading.
   - Test: an air read in an acting task counts nothing, and the device is never called.
2. **QUERY verbs leave the domains' command tools**, and the intent.yaml examples move.
   - Test: the voice asks "is the bedroom ventilation running?" and the answer is a read.
3. **Props in the world:** registration from the carriers, `Out.Sensed` with margin and hysteresis.
   - semantic-world tests: a slow rise through a borderline; a first reading; a flicker at a threshold.
4. **Sensing port into the director;** delete `tellLevels` and `loopGoingRead`.
   - The pursuit tests R2/R3 and the levels tests run unchanged against the new path.
5. **Deltas to the agent:** keyed props, and wake on salient. Delete `loopShow`'s rebuild.
   - Test: a cause line leaves her context in the beat its level goes back to fair (pass 2, case 3).
6. **Network down (the non-functional requirements above):** the offline harness, suspend-don't-spend, the digest, and the soak test.
7. **Measure:** per-update cost with 10×, then 100× the props (a synthetic home), against today's per-beat scan.

Prototype, branch `proto/sensing` of nina-live (2026-12-11):

- Steps 3–4: the world's do-lines feed the sensing port. `tellLevels` has left the beat.
- Step 6: suspend-don't-spend, `office.sh OFFLINE=1`, news kept by key and bounded while her voice is out of reach and said as one digest when it is back, and a soak test.
- Step 1: `home_read` among her home tools, answering from the world; her search reads with it.
- Decision 4: the edge's frame carries the rooms where its level holds and the world's own lines for it (taken when the port hands the edge over: the version her rules see). Her own deed acts on that room's device; a room with none is refused, naming it. Her conclusion's reason is the world's line verbatim (the nina-controller's review: words travel beside the atoms, never rebuilt from them).
- Not yet: steps 2, 5 and 7; plugin findings 1–3; a person's words and the search's sentences through the director; frame words in a pursuit round's steer; the reading's time in a digest. `loopGoingRead` and `loopShow` are still on the beat (steps 4–5).

The prototype started with steps 3 and 4 plus the offline test (6). They carry the non-functional requirement. `Out.Lines` (each member's level atoms on every settle) is already pushed by the world, and nothing reads it today: it is the sensing source.

## For the user to decide

1. **Steps 1–2 change every domain's card** (QUERY goes). Should they be done in one cut, or domain by domain with both paths for a while?
2. **Should a stale reading make the world ask its provider to refresh,** or only say it is stale? Asking means a call to the device, but the world makes it, not Nina.
3. **"Salient" (what wakes the agent rather than only updating her context)** is a rule question. Should it be in the ontology (a `wakes(...)` mark per conclusion), or a fixed host list to begin with?
4. **Where may her own deed act?** Decided by the user (2026-12-11): in the room whose reading moved. The base premise of a Metis domain is that it acts. It replaces the high-level logic of an embedded application, as a behaviour tree would, but in linear-logic rules. The person and the user in the loop are a recent addition. Her deed in that room is refused only when the room has no such device.
