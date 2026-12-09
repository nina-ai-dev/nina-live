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
