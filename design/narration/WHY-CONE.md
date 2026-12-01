# The why-cone: review of metis's proposal, and the task

claudia, for the user and metis, 2026-12-01. Labels: run (I ran it), read (in metis-agent main addc63e or nina-live
main 6d1f969), proposed.

## What the user decided
- **Build the why-cone.** "Explaining only inside one domain is okay. For cross-domain understanding we have
  narration." So nothing crosses to the director or another domain, and no route rows are joined.
- **No word detection.** Finding "why" by English and Romanian words does not fit the multi-language Live API.
  Proposal 2 of the addendum is dropped. Do not replace it with more languages, a classifier or a pattern. No code
  here may look at the words of the question. How "why?" reaches explain stays as it is.

# Part 1: review

The idea is right. Walk back from the act through what its rule used, instead of taking every rule that fired
around the same time. Most of the parts exist, but the existing cone cannot be used as it is.

1. **The existing cone includes rows that are no cause (run, metis shell; causal.go says it ports the same graph,
   read).** It is a graph of conflicts, with `order` edges as well as `flow` and `read`. Toy: `turn_on`, then `look`
   (which only reads `$on`), then `turn_off`. `why 3` includes `look`. Looking did not turn the light off. `Cone`
   follows every edge (read).
2. **It brings in a light's whole history (run).** on, off, on, off, on, off: `why 6` gives all six, and nothing is
   pruned. Treating clock ticks as leaves does not help here, because this is ordinary state. The cone needs a
   stated place to stop.
3. **"The last writer of each atom" is not enough (proposed).** Tokens have no identity. If two rows each made an
   `on`, nobody can say which one was used, so both are possible makers. A consumer also writes the atom, but it is
   not a maker. The index must keep makers, not last writers.
4. **A row number alone can point at another event (read).** A new shell starts with no rows, so numbering starts
   again at 1. Nina logs `seq`, `rule` and `beat`, and nothing about which shell run it was. After a restart, or
   when a package is reloaded, old row 57 and new row 57 look the same. metishome's default `Session` has a
   resolution of one second and is per service, not per shell, so it cannot serve.
5. **Two different numbers are called seq (read).** `explain.Line.Seq` is the LOG's. The logged `data.seq` is the
   row's number in its domain's shell. Using the first for the second gives a convincing answer about something else.
6. **There are three places to hook, not one (read).** `Shell.Rows` grows in `Sample`, `Tick` and `Adopt`. Nothing
   trims `Rows` or `Fired`: that is an existing memory problem, not this task's to fix. Put it in the report.
7. **Already against the user's rule (read):** explain's `firedRules` looks for the word "director" in the question.
   That is an English word check, so it goes too (step 2).

Your benchmark matches the code: `CausalGraph` compares every pair of rows. I did not rerun it.

# Part 2: the task for metis

Build it in two steps. Report after each one, and do not start step 2 before step 1 is reviewed.

## What the cone means

For one fired rule row, the **root**: the rows that may have made the tokens it consumed or read, then the same
for those rows, inside one domain's shell.
- **Makers.** For each atom, keep the set of rows that may have made the tokens now there. Before a row's effects
  are applied, its parents are the makers of everything it consumes or reads (`$`). Then apply its consumes: when an
  atom's count reaches 0, its set is emptied. Then its produces: add this row. With several possible makers, keep all
  of them and mark that link `one of`. Never pick one.
- **Not causes:** order alone, rows that only read what a later row used, and stage changes. A link row counts
  only as the maker of atoms it produces.
- **Leaves:** an `exo` row (input: a request, a reading, a clock tick or a route; say only what its name shows), and
  the base state ("already so when this run began"). Take what an exo row did from the runtime's Event, and test
  retractions of more than there is. If the Event and the shell's counts disagree, the index is unavailable: do
  not guess.
- **What it claims:** "led to" or "relied on". It does NOT show necessity ("without this it would not have
  happened"). Neither the code, the prompt nor the answer may say so.

## Where it stops
Nothing may be left out silently. Every place it stops is a visible entry that says why, with a count if several
rows are behind it: `input`, `start`, `earlier (not kept)`, `already so (made by rule R, row n)` or `limit`. Compare
at least these three on the labelled cases below, before choosing:
- **full**, up to the limit;
- **window:** a maker from before the act's chain (as explain finds it today) is shown with its rule as "already
  so", and not expanded. Define the boundary in beats or rows and say how you get it; not from the wall clock alone;
- **repeat:** walking from newest to oldest, a ground rule already in the cone is shown again but not expanded, and
  the count of its firings is kept. Test a counter that needs three inputs. This rule can hide two of them.

The choice must miss no labelled cause. Showing one as a stop entry is not a miss if its rule is named. If none
does that, use full up to the limit and say so.

## Step 1: metis-agent (from main addc63e or later)
1. **A new file beside causal.go.** Do not change `causal.go`, `Reads.Why`, or their goldens: they are the port of
   metispy's `why`, which is a different question.
2. **One place to add a row.** Sample, Tick and Adopt all call it, so none can skip the index. Test that each of
   the three paths leaves one index record per row.
3. **A run id for each shell,** made when the shell is made: unique across restarts and reloads, even within a
   second, and never reused. It goes into the reply's `ref` beside seq, beat and event, as an added field, so old
   readers still work. It must never reach the rules, the sampler, replay decisions or a hash. If replies are in
   goldens, inject a fixed id there. Do not drop the field or loosen the comparison.
4. **Bounded and cheap.** The walk must not go over the whole history. Keep a bounded number of records for each
   shell (start at 5,000 and measure), with a limit on makers per atom. Past either limit, say so (`earlier`,
   `limit`). Never rebuild the graph from all rows on request.
5. **It must never hurt a beat.** If the index fails or panics, it turns itself off for that shell, journals it
   once, and the beat goes on exactly as without it. With it on or off, the rules fired, counts, random choices and
   hashes are the same.
6. **`metishome.Service.Why(domain, run, row, rule)`** returns data, not text: the entries (row, rule with its
   bindings, kind, the atoms each gave to which row, `one of`), the stops, and a status. It checks run, row AND
   rule. If anything differs, it returns a reason (`another run`, `not kept`, `not that rule`, `unavailable`), never
   a nearby row. Copy the result under the service's lock. No model, log read or text formatting under the lock.

**Tests, each with a control:**
- the toy above: `look` is not in the cone of `turn_off` (control: a rule that consumes what `look` made has it);
- the six on/off events under each stop rule;
- two makers of one atom, then one token used: both are `one of`; after the count reaches 0, a new maker is alone;
- a rule that consumes and makes the same atom, with a count of 1 and of 2; a read only; consume and read together;
- exo rows: assert, retract, retract too much, and both in one row; a base atom; a link row;
- the limits for records and makers; a fault in the index while beats go on;
- two shells with the same row numbers, within one second, and a reloaded package: the old reference is refused;
- director questions in between (`Tick.Question`), including one put back: the cones of other rows are the same;
- concurrent Why and beats, with `-race`;
- random small programs: the index against a separate, slow, simple recomputation from all rows, over many seeds.
  Write it from the definition above, sharing no code with the index.

**Measure:** the added time per row (median and p99), memory per 1,000 records, and Why at 500, 2,000, 8,000 and
20,000 rows, also with long state chains and an atom whose count never reaches 0. Targets: Why below 10 ms at p99,
whatever the age of the shell; adding a row below 5% of the beat's time, against the index off. If a target is
missed, report it. Do not change the target.

## Step 2: nina-live explain (from main 6d1f969 or later)
1. **Log `run`** beside `rule`, `seq` and `beat` (added, in `reasoning()`). In explain, give the shell's number its
   own field, `Row`. `Line.Seq` stays the log's. A test must fail if the two are swapped, so use values that differ.
2. **The explainer picks the act as it does today.** If the act is a rule row and Why gives its cone, the model gets
   that domain's rules in the cone, the cone's rows in order, and the stops. It does NOT also get the whole time
   window, or the unrelated rows come straight back. A request that today's code already ties to the act may be
   given as "the request before it", not as a cause unless the cone has that input.
3. **One domain only.** An input from elsewhere is told as "came from outside this domain". Where it came from is
   for narration, which does not change.
4. **Otherwise, today's window** (an act that is not a rule row, an old log, another run, not kept, unavailable).
   The log says which way was used and why. Explain still works after a restart.
5. **No word checks.** Remove the "director" check in `firedRules`: the director's rules are included only when the
   act itself is the director's. Test that the same act gives byte-identical rules and rows for a question in
   English, Romanian, Japanese and Arabic, for an empty question, and for one with the word "director" in it. Only
   the question's own text may differ. The answer's language is the model's job, as it is today.
6. **A switch, off by default.** Off: the same prompt bytes as today, except for that "director" question.

**Compare it with today's window.** Take at least 20 acts from the test apartment, spread over the domains: lights,
air, scenes, timers and music at least, with refusals, waits, a long on/off history, two things at once and a
restart. Keep some apart until the stop rule is chosen. Before any run, write down the in-domain causes of each act
by hand, from the rules and rows, and commit them. Report for each act, both ways: causes missed, rules and rows
that are not causes, prompt tokens, and time without the model. Then answer the three Part A fixtures with the
LOCAL model, 5 runs each, both ways, read by hand against the rows. Show every wrong answer.

**It may be switched on only if** it misses no labelled in-domain cause, including the acts kept apart; has fewer
unrelated rules than the window in total; gives no act a wrong root; and its answers on the three fixtures are no
worse. Otherwise it stays off, and that is the result. Passing does not switch it on: the user decides.

## Known limits, to keep in the report
- It explains the act that explain picks (the latest one, as today). If the person meant an earlier one, the cone
  is right about the wrong act. That is not solved here, and not with words from the question.
- It does not change whether the voice model calls narrate. The 1 in 6 was measured with `gpt-oss-20b` in text chat,
  NOT with the Gemini Live API, so it says nothing about Live. Measuring Live needs a plan to the user first.
- A cone is lost at a restart. It shows what a rule used, not whether a reading was true.

## Working rules
- Local branches. Nothing is pushed, deployed or switched on, and no paid model is used. Do not touch acasa-nina or
  any running Nina. Isolated runs only, with test apartment names.
- **The user gave this coding task to you.** nina-lead is working in metis-agent now (receipts, metishome), so
  before you edit, tell nina-lead which files and agree on who goes first in metishome.go and core.go. Keep your
  changes there small. nina-lead merges. Do not edit their checkouts.
- Run the full suites of both repositories, and compare the failing tests by name with main. Label every claim run,
  read or proposed, and quote the commits.
- The plan(goal) trial still waits for my answer. This task does not need it.
