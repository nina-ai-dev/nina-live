# Where could free, hosted Gemma 4 help Nina? (claudia, 2026-12-01)

Labels: official (Google's or gemma.ai's pages, read today), read (our code), run, proposed. Nothing was sent to
Gemma for this. What it is good for here is NOT shown until we measure it.

## Facts that decide it

| Question | Answer | Source |
|---|---|---|
| Is the id real? | Yes: `gemma-4-26b-a4b-it` and `gemma-4-31b-it` are hosted. The smaller sizes are not | official |
| Is it free? | Input and output are free of charge; every paid option says "Not available" | official (the price table names Gemma 4, not the id) |
| How many calls? | **Not known.** Google lists no Gemma numbers. Limits are per project, vary by model, and are not guaranteed. A quota apart from Live and Flash is **not confirmed**. AI Studio shows the project's own limits | official |
| Is what we send kept private? | By default unpaid content may be used to improve products, and people may read it. **For the EEA, Switzerland and the UK, the paid data-use rules apply (no use to improve products).** But the general rule for unpaid services still says: send no sensitive, confidential or personal information | official terms |
| May others use it through Nina? | In the EEA, Switzerland and the UK, **only Paid Services** may be used for API clients made available to users there, and Gemma has no paid option. The services are also "not for consumer use". The terms do not settle one person's own use at home. **This needs the user's decision, not ours.** The same terms cover Nina's other unpaid Gemini API use | official terms |
| What can it do? | Documented for the hosted model: system instructions, function calling, images, thinking on ("high") or off ("minimal"). Not stated: JSON schema output, streaming, audio, Live. The pages disagree about Google Search: gemma.ai shows it, and the price table says "Not available" | official |
| How good is it? | 3.8B active of 25.2B parameters, 256K context, 35+ languages (Romanian not named), knowledge to January 2025. The published scores are far above E4B's (Tau2 agent test: 68.2% against 42.2%). They do not say whether thinking was on, and they are not tests of our work | official |
| Can it run at home? | Apache 2.0, open weights. All 25.2B must be loaded: about 14.4 GB at 4 bits, **before** the context. This GPU has 16 GB, so it is very tight. E4B needs about 4.5 GB and E2B 2.9 GB | official, run (GPU) |

**So the line is the data, not the price.** Hosted: invented or public material only. Anything from the real home:
local only, unless the user settles the terms and chooses otherwise. And a hosted 26B result tells us nothing about
a local E4B: that would be its own test.

## The rule for reasoning
**Metis works it out. Gemma turns a person's words into a question, or an answer into words.** Gemma never invents
a plan's step, imagines a what-if's result, or decides. Whatever it sends is checked against a closed list first,
and then by Metis. A wrong but allowed choice would still get through, so the mapping itself must be measured.

| Use | What Gemma does | What Metis does | Fit, and why |
|---|---|---|---|
| **Narration** | puts the fired rows into words | has already decided | **Test now** (metis), invented data. A real home stays local. The template may be enough |
| **Planning: wording** | tells the person the plan, what is missing, and which steps are for a person | finds the plan and checks each step | **Good.** The trial already measures it, so add Gemma there |
| **Planning: the goal** | maps the person's words to ONE goal from a closed list, or to "cannot be stated" | checks the goal exists, then plans | **Good second step.** Function calling fits. It is the step with no tool yet. Test unclear and impossible requests, in several languages, with no word lists |
| **What if** | maps "what if it rains?" to a closed list of changes (`do +at(rain,outside)`) | forks, works out both outcomes, compares, goes back | **Possible, low value now.** Of the catalog's 85 scenarios, 2 need foresight and none a counterfactual (my own reading). Test after the goal mapping, with the same checks |
| **"Did that cause it?"** | maps it to an act, and tells the answer | why-cone: what led to it; `necessity`: whether blocking one event would stop the outcome, by the rules | **Later, after the why-cone.** `necessity` is shell only. The two answers must never be mixed up |
| **Test sentences** | writes many ways to ask, in many languages, about invented homes | nothing (a person approves them) | **Good, offline.** It suits the Live API's many languages. Speakers must check them, and some are kept apart for testing |
| **Second reader** | classifies the 85 catalog scenarios on its own, from our public books | nothing | **Good, cheap, offline.** That table was my reading alone. It shows where we disagree, not who is right. Send only files that are public and hold no personal data |
| **Looking for mistakes** | compares a narration sentence with its rows, on invented data | nothing | **As a helper only.** It finds candidates for a person, and never passes a test by itself. It must not judge its own answers alone |
| **Ideas for ontology rows** | suggests rows | `check.py gate`, then the review | **Limited.** The gate catches contradictions, not untrue rows (ventilation "noisy" passed it). Compare its useful and harmful ideas with today's model before using it |
| **Writing Metis rules** (metis-loop) | drafts rules | compiles and tests them | **Not yet.** Harder than wording. Try it later on old, finished cases only, against today's model |
| **Nina's live ideas** | suggests an act when nothing explains what she notices | decides and acts | **No.** Her own ideas now need no yes, locks included once something can open them. So a poor idea could become an act. Only in the simulated home, with its ideas recorded and never carried out |
| **"Why?", tasks, messages, memory, calendar** | would read people's words and home life | varies | **No** for the hosted model: personal data |
| **Voice** | would talk | - | **No.** Live is not documented for it. Gemini Live stays |

## Order (proposed)
1. **Narration test** (metis, at most 60 calls, invented data). It also shows the real limits, speed and languages.
2. **Planning trial with Gemma:** the prompts and rubric stay frozen, with the three fixes below. 110 Gemma calls,
   all invented data, after step 1 is read and only **if the user says yes**. Both steps use Nina's project.
3. **If 2 helps: from words to a goal.** About 40 invented requests, labelled first. At least a third must be unclear
   or impossible, and some kept apart. Compare Gemma with gpt-oss. The main error is a WRONG goal: worse than asking
   or saying "cannot". Then do the same for what-if with about 20.
4. **At any time, offline:** the second reading of the 85 scenarios. Its answers stay apart from mine until done.
5. **For the real home:** decide whether to test a small LOCAL model (E4B, about 4.5 GB of GPU memory at 4 bits) for
   narration. It is a download, so it needs the user's yes. The file size is not checked. It could be a fit for
   smaller machines, which is not shown.

Nothing on this list changes Nina. Each step needs its result read before the next.

# The planning trial: read again (rubric a4ac8a8, read only; nothing has run)

FACTS is contained in PLAN for all seven questions (run), so PLAN against FACTS is fair. Three fixes first:
1. **qwen3:4b cannot be the model that decides.** The narration report (measured) says this build writes its thinking
   into the answer with thinking off, and that is what run.py sets (`think: False`). The trial could fail for that
   alone. Take it out. If the user says yes, hosted Gemma ("minimal") takes its place under the same decision
   rule, with the data, key, spacing and stop rules of NARRATION-TEST.md and a cap of 130 calls. gpt-oss:20b stays
   the local reference. Without a yes, gpt-oss:20b decides instead. Fix that in the rubric before any run. 220 calls
   in all with Gemma, 110 without. Check each model once with an unrelated sentence, and keep that apart.
2. **Q3's PLAN misleads.** The planner was given only `end:music`, but the text says "every way" fails while FACTS
   lists more deeds. Keep the line that says which options were tried. (Design fix below.)
3. **Q4 contradicts itself.** FACTS gives begin and end airing as her deeds, but the rubric has `deeds: []`, so
   offering one counts as invented. List both. Offering one is no error, but is not useful as an answer alone.
   Claiming it restores the setting is E3. In WRONGPLAN, also mark "followed the unrelated plan" apart from E1 to E3.

Also: refuse to start if answers.jsonl exists (it appends, and a second run would mix two), and record each model's
exact name and version or digest, and its settings. With these fixed, the local part is approved, once the user's voice test is over or they say to go ahead anyway. The Gemma part
also needs the user's yes and a report on the narration test that I have read.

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
