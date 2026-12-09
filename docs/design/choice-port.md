# The choice port in Live

**Live mode (2026-12-09).** The remedy choice is the ontology's own now (nina-narratives `ontology/remedy/offer.llp`,
with `choices.yaml` beside the director). Set `home.choice_addressees` (roles or persons, for example `[owner]`) and
her director offers the ways that would help instead of drawing one; the voice asks, and `choose` hands the person's
answer to the runtime (`Service.Choose`), which gives it to the member as a reading at the next beat. Her rules then
check the premise again and agency judges the way chosen as any idea of hers. Where the voice names no speaker, the
person here answers in their role, as a spoken yes is taken. An offer nobody answers stays open until her rules
withdraw it (the reading changed, its cause ended): nothing is drawn meanwhile. Without the setting nothing changes:
the choice is drawn by weight. The shadow trial below is kept: `home.choice_shadow_addressees` alone records answers
and hands none over.

**Her plan's ways on the same port (2026-12-09, core/ways.go).** When her planner (`plan`) finds two or more ways
in a person's turn, the ways are one card (`ways`), each option a way in its steps' words, addressed to who asked.
The voice asks, and `choose` is judged by the same gate. Choosing a way does nothing and allows nothing: she is given
its steps to take through their own tools, each asked of her rules then. One card at a time; a newer plan replaces
it, an answer or ten minutes end it. One way is no card, and a step that needs a yes is asked back by its own tool
when taken. This needs no setting: `choose` is live wherever she plans, unless a shadow trial is configured. A thing
held that her rules call threatened (held/) is replanned to "safe", and the way is part of what she is told to say.

**A plan's steps as her tools (2026-12-10, core/plan_steps.go).** Each step of a plan (a deed on a class) is told
with the tools that are that deed on that class here: a home card's verb (its bridge's offers) or a plugin's tool
(its adapter). A step no tool does is told as the person's own to do, so she does not promise it (a journey is not
hers to reserve: travel only reads). The match is the pair as written. Naming a tool allows nothing.

# Live choice-port shadow trial

The Metis member owns which options are available and when they expire. Live
narrates the open generation. The dialogue gate checks the answer, then the
binding records a validated shadow answer in the native `tick-choice` stream.
In shadow, the offer stays open and the member receives zero `chosen` readings.

## Trial configuration

Use an experimental catalog composition with the async remedy extension from
[nina-narratives](https://github.com/nina-ai-dev/nina-narratives/blob/experiment/interactive-dialogue/experiments/interactive/CHOICE-PORT.md).
Add this sidecar at `<root>/domains/<director>/choices.yaml`.

```yaml
port: choice
stages:
  price_remedies:
    rules: [choose_remedy]
    when_isolated: sample
    mode: async
```

In the Live trial's configuration, set `home.composed: true` and give
`home.choice_shadow_addressees` the person IDs to whom the cards are addressed.
The installed catalog uses the isolated path by default. The opt-in masks the
declared rules in the experimental composition, so it changes how that
composition samples remedies. The binding requires the
[metis-lang runtime mask](https://github.com/metis-lang-dev/metis-lang/pull/1).

## Evidence and trace

Open generations appear in the voice's `choices` context. A note asks Live to
speak each option's label. The dialogue gate credits delivery after a matching
note's completed audio reply contains all of those labels. A barge-in cancels
pending delivery, and a withdrawal or replacement invalidates the old
generation immediately. The exact-label check is deliberately conservative.

`choose` takes the card, generation, option, evidence quote and any other
option the speaker mentioned. The gate logs its verdict, and the runtime
revalidates accepted answers before writing the shadow record. The current
fsttm-live turn events lack trusted speaker and role fields. On that feed a
fully delivered card therefore yields `clarify: who is answering`. The tests
exercise the successful shadow path using trusted IDs supplied by a fixture.
Playback proof and turn correlation across a real reconnect remain to be
measured on the audio path.
