# Background thinking: Gemini Live talks, Gemma thinks, Metis decides

claudia, 2026-12-01, for the user. A design: nothing here is built. Labels: official (Google's pages, read today),
read (our code, main), proposed.

## The idea (the user's)
**Gemini Live stays in real time. Gemma thinks slowly in the background,** on Google's servers, so the laptop, the
tablet and the Pi can all have it with no GPU. Its thoughts reach the conversation when there is a natural place
for them. Live never waits for them. Metis does the reasoning: it finds the plans, works out the what-ifs and
checks each step. Gemma chooses WHAT is worth thinking about and puts the result into words.

## What the parts allow
- **Do not deliver thoughts as Live tool results.** fsttm-live's default voice model is
  `gemini-3.1-flash-live-preview` (read), and Google says its function calling is "synchronous only" (official), so
  a slow tool would hold up the conversation. `gemini-3.8-live` has async calls and scheduled results, but its
  extended-thinking version has no scheduling. Whether a late answer still matches its call after a reconnect is not
  stated (connections last about 10 minutes). So this design does not depend on any of that.
- **Nina has both ways in already (read).** `Context(key, line)` waits and goes in just before the next turn, without
  making her speak. `Note(level, text)` is spoken only when the floor is free and, unless urgent, after a gap that
  lets the person go on. What is below her set level, or comes while she sleeps, becomes silent context instead.
- **The link already has the model's turn (read):** `NextSlot` gives it the questions nothing explains, without
  holding the link while it thinks. nina-live does not call it yet.
- **Hosted Gemma (official):** system instructions, function calling, and thinking "high" or "minimal". Not stated:
  structured output, whether thinking comes back apart, or function calling together with thinking. The trial
  measures some of these, the rest need checking. Every answer is validated, whatever the API promises.

## What an earlier test already shows (metis-agent, October 2026; read, not rerun)
`docs/SPECIALIST.md` and `py/results/s1b`: 20 questions to the Metis shell (trace, why, what-if, necessity), with
small LOCAL Gemma 4 models. "Tool" means it got to the right Metis tool. "Faithful" means it then also reported
Metis's answer correctly. The bar for each was 16 of 20.

| Model | First run: tool / faithful | Follow-up: tool / faithful |
|---|---|---|
| E2B (thinking capped at 256 tokens) | 16 / 6 | 17 / 4 |
| E4B (thinking off) | 16 / 8 | 15 / 7 |
| Claude, for comparison | 20 / 15 (18 read by hand) | not run |

By the scorer, no Gemma passed on faithful reporting. Its scores can be low: Claude got 15, but 18 by hand. I found
no hand-read verdict for the follow-up. Necessity was the weakest kind. One cause of missed calls in the first run
was arguments in the wrong form, such as `on (b,c)`; the follow-up changed how the shell prints them. Its rule was
to stop that line of work if both models failed faithfulness again, as their scores did.
**This is not a result for hosted 26B:** it is much larger, and "high" thinking was not tried. But it changes the
design until 26B shows otherwise:
- **Gemma picks, Metis speaks.** The steps, "not reachable", what is missing, and "a person decides" come from a
  template, word for word. Gemma may add an introduction, and no sentence of Gemma's may replace a fact. Test with
  and without the introduction: if it adds errors, drop it.
- **Closed ids, not atoms.** Gemma never writes `pred(args)`, so a wrong form cannot become a refusal that it then
  reports as the answer. A check that fails ends the thought: the error never goes to Gemma as an answer.
- **The goal test must also measure what comes after:** the right question, and then every fact Metis gave kept as
  it was. One score must not hide the other. Necessity comes last.

## How a thought works
1. **Something to think about,** in this order: a person asks for a plan; a `why(..)` or `short(..)` nothing
   explains; something `coming` or `foreseen`. Later: an idle moment. A trigger is a typed event, never words found
   in a sentence.
2. **A snapshot:** an id, the beat, the world's revision, the director's image, and the facts that matter (what
   goes on, levels, what is coming). Memory or messages can be added later, as the user chooses.
3. **Gemma picks a question** from a closed list: a goal for `plan`, a change for `whatif`, or "nothing". It sends
   ids, never Metis text. Anything not on the list is dropped. "Nothing" is a good answer. Where a person asked and
   the goal is unclear, it can return a question for them.
4. **Metis answers** in a sandbox: the steps in order, what is missing, the alternatives, and the director's answer
   for each step. The real director's state is never touched.
5. **A template says Metis's answer,** with what is imagined called imagined. Gemma may only add an introduction, and
   only if tests show it changes no fact (above).
6. **Checked again just before delivery.** If what the thought rests on has changed, it is recomputed from the new
   snapshot once, then dropped if it changed again. It also ends after a set number of beats. A late answer never
   replaces a newer one. The log says why each thought was dropped.
7. **Delivered** as Context under the key `thought` (a newer one replaces it, and an ended one must be taken out of
   the waiting context, which needs a way to do it), or as a Note under the rules she has now. A thought is never
   urgent: an alert comes from the rules, not from here.

**Kept in the log** for each thought: what set it off, the snapshot's id, the model and its settings, what Gemma
chose, what Metis answered, the words, how long each took, and what became of it. "Why did you suggest that?" can
then point to the real steps. Gemma's private reasoning is not evidence. It is not shown as the reason.

## If it is slow or stops
**The budget (AI Studio, free tier, 2026-12-01):** Gemma 4 26B allows 14.4K requests a day, but only **16K input tokens
a minute**. So a thought's size matters more than how often she thinks. For example, four 3K-token prompts make 12K
in a minute. Narration and thinking share that, and the worker counts input tokens over the last 60 s before every
call. Paying (Tier 1) showed no increase for Gemma, so needing more means another model or smaller prompts. 31B has
its own line, but it is not a way to add quota without a test of its own.

One job at a time, with a short queue, a time limit, and no work inside a beat or the voice's loop. Order: a person
waiting, then narration, then her own thoughts. When calls run short, her own thoughts stop first. After a 429 she
waits as long as it says, or longer each time, with no retry storm. **With Gemma off, Nina's rules, voice and tools
work as they do today,** and narration uses the template. If a person asked and no plan comes in time, she says so
and never makes one up. The model is a setting: Gemma now, and perhaps a paid Flash-Lite later, tested again first.

## Stages, each behind its own switch, all off
| Stage | What happens | Before the next stage |
|---|---|---|
| **A. Silent** | thinks and logs. Nothing reaches the voice or the home | Useful, nonsense and late thoughts, each read by a person; calls and delay; Live, beats and hashes the same with it on and off |
| **B. She knows** | a checked thought becomes Context. She says it only if it fits | She does not tell an imagined effect as done, or use an ended thought. Compared with Context off |
| **C. She can bring it up** | a Note, under today's rules, limited per hour | The user finds it helpful and not annoying: they count |
| **D. She can act** | ONE step at a time becomes `idea(deed, class)`, as her own. The director weighs it, the plugin's rules decide, and a named target is needed where the rules ask for one. After the real reading, she plans again. Never a whole plan at once | The user turns this on, on its own. Your rule stands: her own ideas need no yes. A lasting idea that something speaks against becomes a suggestion, so one wrong idea can act |

## What to measure, in this order
1. **Does the plan help?** The trial (USES.md): Gemma "high", PLAN against FACTS.
2. **Can it choose the question?** The goal test: 40 requests in several languages, labelled before any call, a third
   of them unclear or impossible, and 10 kept apart. Closed list by function calling. The main error is a WRONG goal,
   which is worse than "unclear" or "none". Try "high" and "minimal". Without this, stage A can still word plans
   asked for by exact goal, but Gemma does not choose them.
3. **Stage A in the simulated home,** with recorded evenings: what it thinks, when it is late, and what it costs in
   calls. Controls: quiet evenings, where the right thought is "nothing"; something that changes while it thinks; no
   network; a 429; a thought that lasts past a restart.
4. **Then** what-if (about 20 requests), by the same method.

## Where the code would go (after 1 and 2)
- **The sandbox at runtime is the hard part.** `plan` runs only in the metis shell (metispy). On a Pi or a tablet it
  needs a Go port (with its own proof that its answers match the shell's) or a small Python service there. A remote
  Metis service is a third way, but it needs a place to run. Measure the plan's size and time first, then bring the
  user a comparison. **Until then, hosted Gemma alone does not bring planning to the Pi or tablet.** Narration has no
  such limit.
- **A worker in nina-live** owns the queue, limits, snapshots, checks and log. It uses the provider from narration
  step 2, `NextSlot`'s questions, and the view port for Context and Note. nina-lead and metis agree who builds what
  before any code.
