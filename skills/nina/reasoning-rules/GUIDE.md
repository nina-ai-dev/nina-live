# Her reasoning rules: rules that run on (multi-step members, choice points, recursion)

_When:_ Write or change the rules of her ontology (nina-narratives `ontology/`) so that they reason over several
steps on a state they keep: a pursuit, a remedy, anything that acts, waits for the world or a person, and goes on.
Also when a person's answer is to be a choice point, or her models are to be called from inside the rules' run.
For one card's commands (a verb, a refusal) read `persona-domains/GUIDE.md` instead.

Status (2026-12-14): the method is proved in an experiment, not yet in her director. The worked example is
nina-narratives `evaluation/loop/member/` (its README is the lab book: every finding below has a trace there).
Her deployed director still asks her rules one question a beat and takes the conclusions away. Carrying a unit
over is the last section. Say plainly which of the two a piece of work is.

## 1. Who thinks where

| | what it is | what it does |
|---|---|---|
| her voice (Gemini Live, inside FSTTM) | a full model: hears, decides what the turn means, calls tools, speaks | simple commands end here: card → rules → host |
| her task model (Flash or a local one; the pi agent, nina-live `tasks/`) | text only; started by the voice's `delegate`, by a rule, or by a typed goal | loops over tool calls; its end is a note her voice says |
| her rules (Metis) | under both: every tool call goes through them | today one question, one beat, nothing kept |

The direction (the maintainer, 2026-12-14): Metis is generative. A member runs many steps to quiescence on its own
state; the recursion belongs in the rules, and a model is what the member calls at a port when it needs reading,
wording or judgement. Do not put a loop in Go or in a prompt that the rules can run themselves.

## 2. Try it in the shell before anything else

    cd nina-narratives/evaluation/loop/member
    metis member-home.llp < 04-home-the-world-does-not-answer.repl     # metispy's shell; ontology/pysim.py says where it is

`assert ATOM`, `retract ATOM`, `run N` (stops at quiescence), `state`, `log`, `seed N`, `why ATOM`, `fork`/`whatif` (a branch
to think in), and **`query ATOM N`**: the exact chance that the atom is there after N events, from the state as it stands, before
anything runs. `query` is the test of whether rules can generate: as her rules stood, "can the air become fair?"
answered 0, "impossible, no event can produce it"; with the ways generated it answers 1.

Two members for one design: one with the world imagined (the plan unit's effect rules: `imagine.llp`) to ask what
the rules can reach, and one with nothing imagined where the script plays her host (`done(..)`, a new reading) to
see that the member waits and goes on from where it stood.

- The shell takes 30 s to load her ontology; `metisc build .` on a composition takes 4 s and gives the same errors.
  A rule that grounds to every pair of things makes the shell hang with no message: build with metisc first.
- Run every case her tables can pose, not the one you thought of (`matrix.py`: five qualities, two levels, each
  cause). It found ten gaps the hand traces did not.

## 3. What the language makes you do

- **No "not".** Absence is a linear mark that is still there when the stage is quiet: `unexplained(Q, L)` is minted
  with the wish and consumed when a cause appears; a `qui` link that needs the mark is "no cause was found".
- **Priority is structure only.** A rule in a stage fires before any `qui` link of that stage; there is no order
  among links, and her own links (`start_remedies`, `consent_default`, the verdicts) fire at the same quiescence
  as yours. Never write two links that must not both fire: give each a premise that exists only when it is its
  turn. A mark that must outlive a pipeline is minted at the pipeline's end, not its start (`way_sought`).
- **Every rule consumes something.** A rule that only reads (`$atom`) fires for ever. The guard is a linear token
  (`idle(Q)`: a wish claims one way).
- **Never a Cartesian product** (the maintainer's rule). Every variable of a rule must be joined to the others by
  an atom or a table fact; otherwise the rule grounds to every pair. `contend` (two unjoined things) was 172,225
  of her director's 212,327 instances and most of her start time on a tablet. Split such a rule into steps, one
  thing each, joined by a token (`contend` then `defend`; `way_relook` then `way_again`). Bound deed and class by
  her tables (`applying(D, K)`, `way_for(D, K, Q, L)`). After a build: `python3 sitl/ground.py BUILD_DIR`
  (certification fails a rule above 10,000 instances; her largest honest one has 4,482).
- **To end a pursuit without a product**, the base case mints a small token (`ended(A, Q, L)`) and a second rule
  takes the budget and patience with it (`settle`); naming them in the base case multiplies it by every cause.
- **Names are one space.** Predicate and rule names must be unique across every included unit (clashes met:
  `left`, `waits`, `over`, `ask`, `declined`); a constant must be of the argument's type (`none` is no `gain`).
- **A seed is not a result.** Adding a rule changes which draw a seed takes. A trace that depends on a draw says
  its seed and why; a test sets the weights or tries seeds until the case appears and says so.
- **What her host used to wipe, rules must take away**: a wish that is over waits on nothing (`wish_rests`).

## 3a. Abstract by default (the maintainer, 2026-12-15)

Write a rule on the abstract type from the start. A rule written concrete and lifted later is the work done twice, and
the copies drift apart before anyone lifts them: that is how the ad hoc upcasting in the plugin ports came about. The
old reason to go concrete first was size, since an abstract rule was expanded into every combination. Under the
redesign it stays one rule, so that reason is gone.

- **Abstract from the start** when the rule would still make sense with another type swapped in. "Propose, ask
  consent, then act" is the same for a fan, a light or a calendar entry.
- **Concrete first** only when the idea is new and there is one example. An abstraction guessed from one case usually
  picks the wrong class. Lift it when the second case appears, before a second copy is written.
- **Differences between types are facts, not copied rules.** The plugin says what its thing is (`is_a(X, airing)`) and
  states its limits and costs as table rows; the rule reads those.
- **Keep it honest:** test each abstract rule with at least two unrelated concrete types. If it needs an exception for
  one of them, the class is wrong, or that part is concrete.

For Nina: shared behaviour goes in her ontology; plugins contribute mostly types and facts.

## 4. The patterns of a run that goes on

- **State in place.** One token a quantity, taken and given back changed (`budget`, `patience`). Two names for one
  token (`budget` told, `budget_now` concluded) are the mark of a rule written for a wiped member; so is the same
  rule twice "for a later beat".
- **The tie.** What acts for a purpose is tied to it when it is made: `waits_on(Q, D, K)`. Everything after is per
  purpose: the world's answer, the round, the way closed. Test the tie with what her own rule tests (a deed that
  draws from outside is a way only if it reads different there), not with a looser table.
- **A round has sources.** Her model's (an edge from her host, with what it gained) and the member's own: the world
  answered a deed that was out, and the purpose is still open. Both are judged by the same verdict rules.
- **Ways are linear.** A way that brought nothing, or that a person refused, is closed for that purpose
  (`closed(D, K, Q, W)`) and dropped where the ways are pooled. Her rules look again by being given the occurrence
  back, not by a copy of them.
- **A stop is said.** When a look ends with no way, the stop is concluded at once (`given_up`); silence is a bug.
  A matrix row that ends with "nothing" is a gap to report.
- **The budget is a price, not a bound.** Inside one run quiescence ends everything. Only what comes back from
  outside can go on without end, so budget and patience count the world's answers that left the purpose open.
- **Mild is done, lasting is asked.** A mild deed her agency made her own goes out at quiescence; a lasting one is
  left to her agency, which makes it a suggestion. In her tables every way for a quality is mild: to exercise a
  person's answer a test needs a fixture fact, in its own file, marked as not her knowledge.

## 5. A person's answer is a choice point

Two clauses compete for the question (`imagine-person.llp`: `imagine_yes`, `imagine_no`). That is what lets a
query, a plan or a `whatif` go through the answer (0.5 where a reading alone gives "impossible"). The runtime's
choice port binds it (metis-lang spec 17 "runtime choice declarations"; metis-runtime `pkg/metishome/CHOICE.md`):

    # <member>/choices.yaml, beside domain.yaml; host configuration, not in the image
    port: choice
    stages:
      act:
        rules: [imagine_yes, imagine_no]
        when_isolated: refuse      # the answer authorizes: a home that cannot ask must not draw a yes
        mode: async

- Bound, the listed clauses are masked and the member goes on; her host projects the settled counts to cards
  (`ChoiceHooks.Offers`), and the answer comes at the next beat as ONE ground reading the member's rules consume:
  `chosen(..)`, or `declined(..)` for a no (metis-runtime 0ff8723). The reading must be an atom some ground rule
  consumes, or the binding refuses it.
- Reuse her offer unit's reading for a yes: `chosen(D, K, Q, L)` carries the tie, and her `withdraw_choice` takes
  the answer back when the reading has changed.
- `when_isolated: sample` only where a draw may act (which mild way of several). The draw of a person's answer is
  for thinking ahead: a query, a fork, the planner. Never in a home.
- The test is Go, against the real runtime: nina-narratives `evaluation/loop/member/port/port_test.go` (build the
  image in the test: `Open` does not; give atoms with `Service.Question(owns, keep, ..)` and `keep`: everything, so
  nothing is taken away; read the member through the `Offers` hook's counts). Assert the control too: unbound it
  does not start; a guest cannot answer the owner's card.
- Open: "which way" (her offer card) and "whether" (a suggestion) are asked one after the other today; her live
  host asks a suggestion through its own held calls. One card, one mechanism is the aim; neither is joined yet.

## 6. Her models inside the run (recursion in the loop): decided, not built

The maintainer, 2026-12-14: a fallback, for a task that is not fully defined and for contradictions. Most of the
work is the rules': they are consistent with her semantic world by design. So the member, not a model, starts it,
and only on one of three conclusions of her rules:

| trigger | what her rules concluded | what the model is asked |
|---|---|---|
| not defined | her meaning rules cannot place what was said (no aim, quality or deed) | read it: a wish, a direction, a question for the person |
| nothing known | a pursuit reached its own stop with no way (no cause known, or every way closed) | suppose a cause, or a way, from what it can read |
| contradiction | two things held cannot both stand: a word against a reading; two open wishes whose ways oppose; a deed whose effect her tables promise and the world twice did not give; a no to the only way | weigh them; what lasts goes to the person |

- The request is typed and answered in the port's vocabulary. The model's step comes back as a round (`round(..)`,
  `gained(..)`) and the verdict rules judge it; the member holds the budget and decides whether there is another.
  One request out at a time for a pursuit.
- Its judgement is a graded reading (`supposed`, `guess`): it may explain and may move a mild deed, never a
  lasting one (`not_on_a_guess`).
- A case the rules decide never reaches a model. A trigger that fires often is a gap in the rules: count them.
- Enabled only when the member is in her director and tested (section 7); until then her agent loop stays as it is.
- Not designed: the request port's shape, what the member does while a request is out. Experiment first (section 2).

## 6a. Who is handed what (her voice, her rules, her tasks)

Not a decision per tool, and not her voice's judgement where a rule can make it:

| what was said | where it goes |
|---|---|
| a command: one named deed | her voice's card → her rules decide → her host acts |
| a question on a reading her voice has | her voice's read tool |
| a wish: a state wanted, no deed named | her rules (`consider`): the member runs the ways. Not a task |
| an errand: steps that depend on each other's results, the person's own things, search, text work | a task (`delegate`) |
| what must outlast the conversation, or happen at a time | a routine (a task her rules start) |

Reach and time are a property each card declares, not a choice made per turn: a tool that does not answer within a
turn, or that only her tasks hold, runs as a task whoever asked for it.

## 7. Carrying a unit into her ontology

First, before new rules: nina-live's Go carries ad hoc fixes for corner cases (word lists, an exception for one
named thing, guards against saying or asking twice, tie-breaks, sentence patches). Each has a history and a test.
Move the fix into a rule or a table fact, keep its test as the contract, delete its Go lines in the same change;
one that needs state the rules do not keep yet moves when they do. The inventory is on subject rules-run-on.

Three things change together, or nothing works: her rules (`ontology/behavior/..`), her director's binding (what
stays between beats: metis-runtime `ontolink`'s keep, today almost nothing), and her host (nina-live `core/loop.go`,
`core/pursuit.go`: it stops telling the state again and gives `done` and the answers). Each is its own change with
its own tests; they merge as one batch, the rules first.

- Her traces (`ontology/behavior/<unit>/sim/*.repl`) and generated cases (`ontology/gen.py`) are the unit's
  contract: rewrite them with the unit, never around it. Do not change a canonical rule to make a test pass.
- Certification is `sitl/certify.sh` with the tools the workflow pins (`.github/workflows/catalog.yml`: metis-lang
  by `METISC`; the plugin checkouts beside the repository at their main). An hour or more. ONLY NINA-CONTROLLER
  RUNS IT on the shared machine (the maintainer, 2026-12-14: runs of several agents overlap and nothing finishes).
  An implementer reports with quick checks: the composition builds and its image hashes (a rule change in the
  ontology changes five goldens: devices, workspaces live, persona, persona-kitchen, office; on untouched main
  they must match first, or the tools are wrong), the touched unit's own traces, `sitl/ground.py`, the Go tests of
  the touched package. The controller reviews, merges, certifies when it judges a change needs it, and the
  corrections follow. GitHub's catalog workflow certifies every push by itself.
- `evaluation/**` is outside the catalog's CI: an experiment's own tests are run by hand and said so.
- No release of the app or her core carries such a change before the maintainer says so.

## 8. Who does what

nina-controller owns the design, reviews, merges and certifies, and keeps the lab book. An implementer (plagiator) takes one
step at a time from the subject, on a branch, with its checks. Tests on her as she runs (localhost, the Android
emulator) are claudia's: send her the cases (`test-suite/GUIDE.md`). Metis releases and the Fire tablet are
metis-releaser's. A finding that is a gap in her rules goes into the lab book and the subject, not into a patch of
the case that showed it.
