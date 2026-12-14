# Narration in the loop

Subject s-102d2886. The maintainer, 2026-12-13: her agentic loop re-enters the model on the narration of what her
rules inferred, taken from the Metis model itself, in the same step. No side call to a narrator. Her host keeps no
hand-written sentence per predicate.

## The problem

Her loop (ontology/LOOP.md; core/loop.go, core/pursuit.go) asks her director a question at each step:

- the `consider` tool's lift;
- a level read anew;
- a pursuit's round.

The director answered with atoms only. Her host turned the atoms back into words itself:

- **`loopConcluded`** had about a dozen Go templates, one per predicate (`cause`, `carried`, `foreseen`,
  `threatened`, `at_risk`, `doubt`, `alert`, `because`, `stands`, `overruled`, `unsure`, `next_up`, `wanted_for`).
  It also had hand-made grades ("your own judgement", "a person's word") and a reason picker for each idea (`wanted`,
  `bears`).
- **`taskRound`** used its own words for each verdict ("what it was worth is spent", …).

Every rule already has its `%%` sentence in its source (146 of 146 ontology rules, including every rule that leaves
one of those predicates). metisc put it in the image's sidecar for stage rules only: the 19 `qui` rules of the
composed director (pursuit's verdicts, the director's ask, attention's it_nothing, agency's consent_*, remedy/offer's
steps) had `line: ""` (nina-controller's review). Fixed at the source, one reader, no host fallback: metis-lang and
metispy `sidecar/qui-lines` carry a `qui` rule's line as a stage rule's (byte parity kept; the images that hold one
get new hashes). So the templates were a second narration, kept by hand
beside the rules'. Logic to words is a function: one sentence per fired rule. The words to logic direction is the
lossy one, and it happens once, in the lift. Keeping the templates in step with the rules was the edge-case source.

## The mechanism

```
 her task's step ──consider/round──► loopTold ──► Link.question ──► director beat (Tick.Question)
                                                         │                   │ fired rows: rule[K=v], %% doc, P
                                                         ◄── Link.Fired ◄────┘
 her task's next step ◄── the tool result: the conclusions in the rules' own sentences, in order (loopNarration)
```

1. **The runtime** (metis-runtime `ontolink/fired-trace`):
   - Each director question keeps the rules its beat fired, in order. Each row has:
     - the ground rule (`local[Q=freshness,L=low,C=cooking]`);
     - its `%%` sentence (unbound, and bound);
     - its probability in its tier (`P`, the boxed weight of a weighted choice);
     - what it consumed and produced.
   - Rows come from the shell's rows since the question began (not capped at 40 as a trace reply is), and only from
     the question's own beat, not the beat that takes its atoms away again.
   - `Link.Fired(frame, cause, fired)` hands them to her host.
2. **Her host collects them** while her loop tells her director (`loopGot.fired`, as `carry` and `saids` are already
   collected). A question owed and told late (`Considered`) takes the last ones with it.
3. **Narration** (`loopNarration`, core/loopnarrate.go): each fired rule with a sentence, in the order fired, said
   once.
   - **Its slots are bound with the person's own words.** `wordFor` gives `called_<class>`, which covers the nameless
     classes `unnamed_a/b/c`, so a slot reads "the dog barking", not "unnamed a". A class with no word of the
     person's is said by its name in words (`plainWord`: "water heater", "service agent"), never with underscores.
   - **What is said: the why-cone of what the question left**, not the whole beat. A rule that left nothing of the
     asker's (the director's routing) is outside it. A `qui` rule (it fires when a stage is quiet: the director
     moving on, "the options are ready to price") is said only when it left a conclusion itself, as a pursuit's
     verdict does. A rule with no sentence stays in the cone (a chain passes through it) and says nothing.
   - **Where it came from:** a rule that consumed a person's word, not a reading, says so. This is generic, from the
     row's consumed atoms against what was said and not read. It replaces the per-predicate grade. Next: read it
     from the consumed atom's origin (ontology/evidence: sensed, reported, forecast, inferred, assumed) once the rows
     carry it, so that a forecast or an inference is marked by the same rule.
   - Her model's own judgement is already in the rule's sentence ("by my own judgement").
   - **Its probability is not said.** `P` is how likely that choice was among its tier's, not how sure she is that
     the sentence is true (two contenders at 0.6 and 0.4: the one chosen IS before them). The rows carry it; saying
     it is for rules whose weight port is epistemic, which the manifest's `beliefs:`/`levels:` would tell (open: the
     maintainer's decision). Until then doubt is in the rule's own sentence ("I suppose …").
4. **The same step:**
   - The tool result is these sentences, introduced as "what your rules concluded, in your own words". Her task
     model (or the voice) says them, in its own words, in its next turn: no extra model call.
   - A pursuit round's verdict is the sentence of the rule that gave it (`stuck`, `spent`, `explained`, `enough`,
     `asked_a_person`, …), followed by what her host requires of the task (end with one line; steps left). That
     requirement is control, not narration.
5. **An idea's reason** is the chain of fired rules that led to its `propose`/`suggest`/`guessed` row. The chain is
   walked back through what each row consumed that an earlier row produced, the beat's own why-cone. It replaces the
   `wanted`/`bears` picker.

## The path, for her task (2026-12-14)

The maintainer, 2026-12-14: her task's model is given what her rules did as they did it, the trace of the director's
last path and the part of the rules it used, and its system prompt explains how to read them, with examples. The rules
already in the task's context from an earlier step are not sent again.

- **Who gets what.** Her voice is told in sentences, as above: it keeps no step's context to look a rule up in. A
  task of hers (the caller of `consider` with a task id, and a pursuit's body after each round) is told:
  - `RULES`: each rule of the path as it is written, its name and its `%%` sentence with the slots unbound;
  - `PATH`: the rows said (the same cone, the same rows the sentences came from), in order: the ground rule, what it
    took and what it left; a row that rests on a person's word is marked;
  - `WORDS`: the person's own word for a value a row binds (a nameless class's).
- **Each rule once in a task** (`loopPath`, the task's given rules): a pursuit's rounds fire the same few rules step
  after step (`no_progress`, `progress`), so from the second time a round is one PATH line. A rule's sentence costs
  its tokens once; another task is given it anew.
- **How to read it** is in the task runner's charter (`app.go taskCharter`): what the blocks are, that the lines are
  one chain, that only what the last lines left is said, and two worked examples taken from localhost traces (a
  round's verdict; a cause and an idea).
- **An idea's reason** is not said twice to a task: its chain is the path's lines.
- **Another pursuit's count is not a question's to say.** A thing a person says is a round of every pursuit with no
  body (`pursuitSaid`); what that round left of its budget and patience is not in the cone of the question that only
  passed it. Its end is.
- **Her memory** (`EARLIER`, tasks.Mechanisms.Recall) is not put before the requests of a task her rules started: its
  goal is her host's words. A person's task has it as before.

Found by one traced case on localhost (nina-narratives `evaluation/loop/trace.py`), fixed with it:
- a wish taken up: her voice is told a task of hers acts on it, and neither asks what to do nor does it itself;
- the acting task's goal gives her planner's way and recommends nothing her rules refuse;
- its end reaches the person as news; a wish no reading shows as reached is asked about, and awaits their word.

## What stays in Go (control, not narration)

- **Routing a deed to its tool**, held and asked deeds, the card, carried-out proposals: `loopRoute`, `loopAskPerson`,
  `loopCarry`.
- **Whether a question was answered:** `cause`/`carried` for its quality and level. It decides whether a pursuit
  starts, and is never said.
- **How long a line stands**: the world's end (`holdStands`), see "The semantic world". Her host's own lines (a
  stopped search, a wish reached) are still kept in `holds`/`holdOn`: they are made in Go, not by a rule.

## The semantic world

The lift writes what a person said (`level_`, `going_`, `coming_`, `called_`, `supposed_`) and the pursuits write
their state as statements by "her rules" (`pursuit_`, `budget_`, …). Her rules' conclusions were only in her host
(`holds`: line → until; `holdOn`: line → "Q,L"), unseen by any later question, and kept as finished words
(nina-controller's review, part 2). A restart is no concern (the maintainer): after one no conversation goes on,
and the work is repopulated and starts anew. Now:

1. **A conclusion that stands is a statement in the world, by her rules**: relation `concluded_<ground rule>`,
   value the ground rule and the atoms it consumed, its end the world's (`loopConclude`).
2. **The world keeps the rule, not the sentence.** It is said from the director's sentence of the rule
   (`Link.Sentence`, one per rule, from the program's docs), bound when it is read (`loopConclusions`). A word the
   person gives later reaches a conclusion that already stands; a sentence mended in its rule is mended for it.
3. **Order within the step:** what the lift learned is written first, the question is asked second, the narration
   is bound last, from the world. That is how "the dog barking" reaches a slot in the same step.
4. **"Only while Q is at L"** is checked when the conclusion is read: a level read anew that moved takes the
   statement back (`Untell`). It is still Go, at the reader; a condition the world's own reduction checks is the
   next step (the semantic world has none today).
5. **Not kept:** the beat's passing rows (routing, the chain's inner steps). Only what the question left.
6. **Origin:** a statement keeps its maker (`Who`: a person, her rules), so a conclusion is marked "on a person's
   word" from what it consumed that stands on a person's word and no reading. Reading it as ontology/evidence's
   `origin` (sensed, reported, forecast, inferred, assumed) is the next step, when the world's statements carry it.

## The ports

- **The trace port** (`Link.Fired`): the rows of the question's own beat only, in firing order, uncapped, each with
  its ground rule, its sentence unbound and bound, P, what it consumed and produced. Called with the question's
  frame and cause. nil: the director is asked as before and nothing is collected (Pocket pays nothing).
- **The sentence port** (`Link.Sentence`): a rule's sentence by its name or a ground name, unbound, "" none.
- **Whose question the rows are:** while her loop tells her director, only its own question's ("the world") join
  what it says; a request her link asks meanwhile does not. A question told late keeps its rows with its cause for
  its `Considered`, which takes only its own; a late question with no `Considered` is replaced by the next, so two
  late questions never mix.
- **Weight ports** (w_remedy, w_attend, the person's notches): `P` is the fired row's weight over the sum of its
  tier's contenders at that beat, the weights as her host bound them then. The narration reads it from the row,
  never from the port, so a weight re-notched changes what is said from the next beat on and nothing that stands.
  It is a preference, not a belief, so it is not said. A conclusion that stands is not asked again when a weight
  is re-notched.
- **The sensing port** (a level read anew): its questions go through `loopTold` like any other and carry their
  rows. With no task running, what they conclude is kept in the world and shown in her context line; no one is
  told it aloud.

## Memory

The sidecar repeats a rule's line on each of its ground events (51 MB of JSON for this director, 154 distinct
sentences). The runtime does not narrate from the sidecar's events: it keeps one sentence per rule (`rt.Program`'s
distinct docs, `Replier.Docs` by rule) and binds it from the ground name of what fired. Pocket (arm32) is the
reason. A sidecar that keeps one line per rule is metisc's format change, not this one.
- **The instructions to her task:** what to do next, steps left, ask no person.

## What the person's words still need

A name outside her vocabulary still needs a small carry: `called_<class>` and the three nameless classes. The
narration binds it into the sentences; it is no longer a separate template's job.

## Tests

- **metis-runtime** `TestAQuestionsFiredRulesReachItsHost`: the rig's real director; the rules in order, bound,
  with P; the proposing rule among them. Controls: a bound sentence keeps no slot; without the hook the answer is
  the same.
- **metis-lang** ci/check.sh passes (gate 18: metisc's sidecars byte-equal metispy's, 16/16, regenerated).
- **nina-live core** (the real composition, its image built with metis-lang `sidecar/qui-lines`):
  - `TestTheNarrationIsTheRulesOwnSentences`: the person's words in a slot (a nameless class's too), no underscore,
    no probability, the cone only, no stage step, an idea's reason without itself;
  - `TestEachIdeaIsOfferedWithItsOwnReason`: the localhost case through real questions: each idea's reason is its
    own chain;
  - `TestAConclusionStandsInTheWorldAsItsRule`: the statement holds the rule and what it consumed, not a sentence;
    a word the person gives later reaches it; a level that moved takes it back;
  - `TestFiredRulesAreKeptWithTheirQuestion`: a request's rows do not join her loop's; a late question's
    Considered takes its own, never another's;
  - `TestARoundsVerdictIsSaidByItsRule`: the pursuit's verdicts in pursuit.llp's sentences, to its stop ("I am not
    getting further with the humidity"); it fails with an image whose `qui` rules have no line;
  - the template cases of `TestWhatIsSaidOfTheWorld…`, `TestAQuestionIsPursued…`, `TestOpenWords…` in the rules'
    sentences.

  Controls, each failing: the level not checked; the sentence stored in place of the rule; the late rows taken
  whatever their cause; a request's rows joined to her loop's; slots not in the person's words; the whole beat said, not the cone; stage steps said; the
  idea's own sentence in its reason; a person's word not marked; the verdict without the rules' sentences.
- **nina-narratives SITL** `sitl/narration_cases.py` (in certify.sh's SITL tests): every recorded trace through the
  SITL's priced sampler; all 17 predicates the templates said are met, by 47 rules, each with a sentence that binds
  whole (no slot, no underscore), each beat's conclusions sayable through their cone; no model called (23 s).
  Controls, each failing: a `qui` rule's sentence lost; a slot left unbound; a name kept with its underscores.

## Not changed

nina-narratives `ontology/agency` rules and escalate's deed mapping (the maintainer: real decisions depend on them).
The rules' sentences are read as they are. A sentence that reads badly ("A airing") is the rule's to fix in its
`%%` line, once, for every reader: her voice, "why?", and the loop.
