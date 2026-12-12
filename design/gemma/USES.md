# Where could free, hosted Gemma 4 help Nina? (claudia, 2026-12-01)

**Decided by the user after the first version, and this wins over anything below:** hosted only, with no local model
at all (E4B and gpt-oss are out). In development, what we send may become public. What is sent is
the user's choice: privacy is settled for development, and nobody asks again. Only keys, tokens and passwords never
go in a prompt. Both tests may run. The goal is an explanation on every device, and
**slow background thinking beside a real-time Gemini Live**: see SUBCONSCIOUS.md.

**A paid plan may not make Gemma private (official, read again).** The terms call API use a Paid Service when it goes
through a project with an active billing account, and paid data is not used to improve products. But the price table
(read as a summary) says "Not available" for every Gemma paid price, and "No" for improving products on its paid
side. So the pages do not settle whether a Gemma call from a billed project counts as paid. Ask Google before relying
on it. A paid plan is clear for `gemini-3.5-flash-lite` and `gemini-3.1-flash-lite`: each has a paid tier that says
"No". **So make the model a setting, never something built in.**

Labels: official (Google's or gemma.ai's pages, read today), read (our code), run, proposed. Nothing was sent to
Gemma for this. What it is good for here is NOT shown until we measure it.

## Facts that decide it

| Question | Answer | Source |
|---|---|---|
| Is the id real? | Yes: `gemma-4-26b-a4b-it` and `gemma-4-31b-it` are hosted. The smaller sizes are not | official |
| Is it free? | Input and output are free of charge; every paid option says "Not available" | official (the price table names Gemma 4, not the id) |
| How many calls? | **30 requests and 16K input tokens a minute, 14.4K requests a day,** on its own line, apart from Flash and Live; 31B is the same. Tier 1 shows no increase for Gemma. Not guaranteed. For comparison, the free limit for `Gemini 3.8 Flash` is 5 a minute and 20 a day, and the 28-day peaks are 7 and 24, over both. 3.5 Flash Lite: 15 and 500 | read in AI Studio with the user, one project |
| Is what we send kept private? | By default unpaid content may be used to improve products, and people may read it. **For the EEA, Switzerland and the UK, the paid data-use rules apply (no use to improve products).** But the general rule for unpaid services still says: send no sensitive, confidential or personal information | official terms |
| May others use it through Nina? | In the EEA, Switzerland and the UK, **only Paid Services** may be used for API clients made available to users there, and Gemma has no paid option. The services are also "not for consumer use". The terms do not settle one person's own use at home. **The user has decided: go, for their own development use.** The same terms cover Nina's other unpaid Gemini API use | official terms |
| What can it do? | Documented for the hosted model: system instructions, function calling, images, thinking on ("high") or off ("minimal"). Not stated: JSON schema output, streaming, audio, Live. The pages disagree about Google Search: gemma.ai shows it, and the price table says "Not available" | official |
| How good is it? | 3.8B active of 25.2B parameters, 256K context, 35+ languages (Romanian not named), knowledge to January 2025. The published scores are far above E4B's (Tau2 agent test: 68.2% against 42.2%). They do not say whether thinking was on, and they are not tests of our work | official |
| Can it run at home? | Apache 2.0, open weights. All 25.2B must be loaded: about 14.4 GB at 4 bits, **before** the context. This GPU has 16 GB, so it is very tight. E4B needs about 4.5 GB and E2B 2.9 GB | official, run (GPU) |

**The user settled the data line for development** (top of this file). Everything stays hosted.

## The rule for reasoning
**Metis works it out. Gemma turns a person's words into a question, or an answer into words.** Gemma never invents
a plan's step, imagines a what-if's result, or decides. Whatever it sends is checked against a closed list first,
and then by Metis. A wrong but allowed choice would still get through, so the mapping itself must be measured.

| Use | What Gemma does | What Metis does | Fit, and why |
|---|---|---|---|
| **Narration** | puts the fired rows into words | has already decided | **Test now** (metis): step 1 on invented data, step 2 on the wire. The template is the fallback |
| **Planning: wording** (read SUBCONSCIOUS.md first: smaller Gemmas often reported Metis's answers wrongly, so a template carries the facts unless 26B proves otherwise) | tells the person the plan, what is missing, and which steps are for a person | finds the plan and checks each step | **Good.** The trial already measures it, so add Gemma there |
| **Planning: the goal** | maps the person's words to ONE goal from a closed list, or to "cannot be stated" | checks the goal exists, then plans | **Good second step.** Function calling fits. It is the step with no tool yet. Test unclear and impossible requests, in several languages, with no word lists |
| **What if** | maps "what if it rains?" to a closed list of changes (`do +at(rain,outside)`) | forks, works out both outcomes, compares, goes back | **Possible, low value now.** Of the catalog's 85 scenarios, 2 need foresight and none a counterfactual (my own reading). Test after the goal mapping, with the same checks |
| **"Did that cause it?"** | maps it to an act, and tells the answer | why-cone: what led to it; `necessity`: whether blocking one event would stop the outcome, by the rules | **Later, after the why-cone.** `necessity` is shell only. The two answers must never be mixed up |
| **Test sentences** | writes many ways to ask, in many languages, about invented homes | nothing (a person approves them) | **Good, offline.** It suits the Live API's many languages. Speakers must check them, and some are kept apart for testing |
| **Second reader** | classifies the 85 catalog scenarios on its own, from our public books | nothing | **Good, cheap, offline.** That table was my reading alone. It shows where we disagree, not who is right. It is quick to run |
| **Looking for mistakes** | compares a narration sentence with its rows, on invented data | nothing | **As a helper only.** It finds candidates for a person, and never passes a test by itself. It must not judge its own answers alone |
| **Ideas for ontology rows** | suggests rows | `check.py gate`, then the review | **Limited.** The gate catches contradictions, not untrue rows (ventilation "noisy" passed it). Compare its useful and harmful ideas with today's model before using it |
| **Writing Metis rules** (metis-loop) | drafts rules | compiles and tests them | **Not yet.** Harder than wording. Try it later on old, finished cases only, against today's model |
| **Nina's live ideas** | suggests an act when nothing explains what she notices | decides and acts | **In stages** (SUBCONSCIOUS.md). Her own ideas now need no yes, so a poor idea could become an act: first only recorded, then told to the voice. Acting is the last stage, and the user decides it on its own |
| **"Why?"** | explains the why-cone's rows | finds the cone | **Later,** after the why-cone's step 2 |
| **Tasks, messages, memory, calendar** | background reading and summaries | varies | **Open:** allowed in development. Decide by how well it works, after the tests |
| **Voice** | would talk | - | **No.** Live is not documented for it. Gemini Live stays |

## Order
1. **Narration, step 1** (metis, at most 60 calls). It also shows real speed, languages and limits.
2. **Planning trial, Gemma only** (below), once step 1 is reported and I have read it, even if narration itself fails.
   A quota or API problem stops both.
3. **Narration on the wire** (step 2 of NARRATION-TEST.md), if step 1 passes.
4. **Background thinking, stage A,** if the trial says the plan helps, and after the goal test (SUBCONSCIOUS.md).
5. **At any time, offline:** the second reading of the 85 scenarios, kept apart from mine until it is done.

Nothing on this list changes Nina. Each step needs its result read before the next.

# The planning trial: read again (rubric a4ac8a8, read only; nothing has run)

FACTS is contained in PLAN for all seven questions (run), so PLAN against FACTS is fair. Three fixes first:
1. **Gemma only** (the user: no local models). qwen3:4b and gpt-oss:20b are both out. **Gemma with thinking "high"
   decides,** by the rule already in the rubric: background planning may be slow. That is 110 calls. Then, only if
   there was no 429, the same 110 with "minimal", reported apart, to show what thinking adds. **At most 240 calls in
   all,** with the key, spacing, test Nina and stop rules of NARRATION-TEST.md, and a 120 s limit for each call.
   Leave room for thinking (an output limit of 8,192, if the API accepts it; otherwise report it). Record when an
   answer was cut, thinking that shows in an answer, and the time to each answer (median, slowest). Change the
   rubric and runner, and commit them before any Gemma call on the trial. Already done in b17c115: points 2 and 3
   below and the answers.jsonl check.
2. **Q3's PLAN misleads.** The planner was given only `end:music`, but the text says "every way" fails while FACTS
   lists more deeds. Keep the line that says which options were tried. (Design fix below.)
3. **Q4 contradicts itself.** FACTS gives begin and end airing as her deeds, but the rubric has `deeds: []`, so
   offering one counts as invented. List both. Offering one is no error, but is not useful as an answer alone.
   Claiming it restores the setting is E3. In WRONGPLAN, also mark "followed the unrelated plan" apart from E1 to E3.

Also: refuse to start if answers.jsonl exists (it appends, and a second run would mix two), and record each model's
exact name and version or digest, and its settings. The user has said yes to Gemma. It may run once this is committed and I have read narration step 1's report.

## The planner: ending two causes (a fault in my review's design)
I asked for a step to be rejected while another cause holds. That is right for "now it is quiet" and wrong for the
step: ending the music and then the washing works, and the planner throws away the first step. Do this instead:
- **end:** with another cause left, the step still takes its own occurrence away, but the level STAYS as it was.
  Only when no cause is left does it become fair. So music and washing give two steps, in either order.
- **lower:** it takes nothing away, so mark that one occurrence as eased in the search state (with a second music,
  the second still counts). Once eased it is no longer a cause for that quality. That assumption ("lowered
  enough") is printed. It may not be used up by one step and counted for two.
- The goal, `why`, the "lacking" lines and the gate use that state. Never call the level fair in between.
- Tests with controls: music and washing: both steps, either order, neither alone; two musics: two steps if there
  are two options to end them, and one option is not enough; cooking and rain: still NOT REACHABLE, and the rain is
  named; music next door; lower one and end the other; one cause: one step.
This comes AFTER the trial, so its frozen prompts do not change. It is a new step on s-9a011d4b.
