# Task for the metis agent: Nina's narration, on demand and continuous

From claudia (design, subject s-968cccb5), for the user, 2026-12-01. The aim is tracing and accountability: a
person must be able to see, in plain words and without waiting, what Nina's domain models did and why. Two parts.
Part A is a fix to what exists. Part B is new. Report on the subject (steps/narration-report.md) and tell claudia.

## What I found by reading the code (not measured: measuring is your first step)

`nina-live/explain/explain.go` (checkout read: `~/repo/redesign/rc2/nina-live`):
1. **The whole rule file of every touched domain goes to the model.** `narrate` writes `Script(d)` for each domain
   the trace window touched: every rule's name, meaning and body. A "why did you turn off the light?" whose chain
   fired perhaps ten rules sends all rules of lights, of the director, and of anything else in the window. By the
   sources today that is roughly 29 rules for lights, 92 for air, 34 for media, 37 for comfort; a night scene
   touches four domains. The director now also includes the ontology (about 50 more rules). The user's suspicion
   is right.
2. **The trace does not say which rule fired.** A `reasoning` event keeps the line the rule said, not the rule's
   name (`metishome.Reasoning`: Domain, Kind, Status, Text, Line, Reply). So today the rules cannot be filtered to
   those that fired without matching text. Check whether `Reply` carries the fired rule names; if not, that is the
   first thing to add (the trace port has them: `TraceRow`, the tick's journal).
3. **The log is read from its beginning.** `Trace` calls `Log.Read(ctx, 0, ...)` over six streams, `tick` among
   them, and drops what is older than the window in Go. The time filter is not in the SQL. Its cost grows with the
   age of the log.
4. **The model is the cloud task model**, with its fallback chain (`Ask: k.Tasks.Ask`): a busy provider adds its
   retries to the wait.

## Part A: make "why did you do that?" fast

1. **Measure first**, on the test rig, never on Pascal's running Nina: for three questions (one light, a night
   scene, a refused request) record the time to read the trace, the prompt's size in characters and tokens, the
   time to the model's first token and to its last, and which model answered. Keep the three prompts as fixtures.
2. **Send only the rules that fired**, each once, in the order they fired, plus for a refusal the rule that
   refused. Use the rule names from the trace (finding 2), not text matching. Keep the director's routing rules
   out unless the director's own conclusion is what is asked about.
3. **Read only the window** from the log (finding 3).
4. Compare before and after on the fixtures: sizes, times, and whether the answer still names the right cause.
   An answer that got shorter and wrong is a failure: check each against the trace by hand.
5. Say what else is slow that this does not fix (the model, the fallbacks), with numbers.

Done when: the prompt for a ten-rule chain holds about ten rules; the three fixtures' answers are still right; the
before and after times are in the report.

## Part B: continuous narration, on a card

The trace port of the running domain models is streamed through a LOCAL model and told as it happens.
1. **Source:** the trace port (the tick's journal and each member's trace rows), not the event log's summaries.
   Say exactly which rows you take (rule fired, with its bindings and its line; the director's routing; a
   question to the director and its answer, `tick-question`; a surprise) and which you drop (clock beats with
   nothing fired).
2. **Model:** local only (the machine's Ollama; the metis shell already names one, `qwen3:4b`). Here the whole
   rule record (the image's sidecar, what `Script` returns) may be given ONCE, as the system prompt kept resident,
   and the trace streamed against it: that is the case where sending everything is right. Measure whether the model
   keeps up with a busy minute (a night scene); when it cannot, batch by beat and say so on the card, never
   silently drop.
3. **What it says:** one or two plain sentences per chain (a request and what came of it; a reading and what
   Nina concluded), in the person's language, with the time. Never a step the trace does not show. A refusal, a
   doubt, a held request and a surprise are said as such. Rule names are not shown; they are kept beside each
   sentence so that a tap shows the rules and trace rows it came from. That link is the accountability.
4. **Where:** a new card in Nina's Home Assistant view, "what I am doing and why", beside the existing domain
   card (acasa `ha-ui/www/nina/`), fed over the panel's SSE. Read the acasa-ha-dashboards and
   nina-persona-integration skills first. Also keep the narration in a file a person can read later (one line per
   chain, with the seq range of its trace rows).
5. **Privacy:** the local model only; nothing of the trace leaves the machine. No person's name or message text
   in a fixture or a report: use the test apartment's names.

Done when: on the test rig a scripted evening (a light, a night scene, a refusal, a surprise) appears on the card
within a few seconds of each chain; each sentence opens to its rules and rows; a person can check ten sentences
against the trace and find none invented; the report says how far behind the narration runs under load.

## Constraints
- Do not change anything deployed, and do not make Nina speak or use real devices. Work on branches, local.
- Any run with a paid model: a plan to the user first, with the number of calls. The local model needs none.
- nina-lead is building the ontology's runtime in the same code (metis-agent `ontolink`, the tick, nina-live's
  core): before touching `internal/dagent`, `pkg/metishome` or nina-live's core, tell nina-lead which files.
- Label every claim: measured, read, or proposed.
