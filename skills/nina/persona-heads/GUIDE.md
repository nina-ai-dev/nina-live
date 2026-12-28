
# Nina's personas: from an open character to a talking head

_When:_ Make a Nina persona (a stand-in for the day) from an open character site — claudia.gallery, solenne.gallery, slopcore.fun or a new one — as a dossier (source and terms, personality and system prompt, artistic identity, reference images), then her talking head (neutral, talk-a, talk-b, blink, smile, depth) with Codex's image generation, her wake word, and the persona plugin. Use when adding or regenerating a persona, its face frames, its voice choice or its wake word.

A persona is a stand-in for Nina ("Nina is out today"): the same house, memory and rules; another
name, face, voice and manner. She says who she is and never claims to be Nina, a real person, or to
have a body or a past. Proposal and decisions: `~/repo/nina-ai-dev/personas-research/PROPOSAL.md`; dossiers
beside it (a private folder, never a repo).

## 1. The source and its terms (before anything else)

Sources come in different shapes (a gallery with a canon, a JSON cast, plain files, a bare page): what to take
out of each, and how to write an identity text when the source has none: `references/sources.md`.

Quote the terms verbatim in the dossier's source.md; no stated terms → do not use the site's images.

| site | how to read it | terms |
|---|---|---|
| claudia.gallery (Nina's own face) | the `claudia` skill; https://claudia.gallery/llms.txt, use.md | any use, adults only, say it is AI-generated, credit appreciated |
| solenne.gallery | plain files: open-use.txt, solenne-creator-prompts.md, solenne-spoken-voice.json, /agents/; native JPGs (the "6K" PNGs are upscales) | CC0, credit optional |
| slopcore.fun | `scripts/slopcore.py list` / `get model-NN DIR` (cast/index.json, cast/model-NN/character.json: prompts.identity/outfit/negative/houseStyle, refOrder, references, sheet, rules) | free, also commercially; tag #slopcore; keep the face; never a real person; no sexual content; no token promotion |
| slopcore.nader.io | an unofficial fan diary (transmissions.json); study only | none stated |

The models chosen are the maintainer's: do not filter them by taste (people pick their own).

## 2. The dossier

`references/dossier-template.md`: source.md, personality.md (canon in your own words, quotes
under 15 words; the system-prompt paragraph for her persona plugin's persona.md "Who you are" (Nina's: personas/nina/persona.md)), artistic.md
(identity text in claudia.gallery's form, the marks that never change with left/right spelled out,
wardrobe, palette, the source's own style; the voice; the wake word), refs/ with index.md.

## 3. The head (Codex image generation)

Same framing as Nina's frames so the card needs no change: 896x1120 (4:5), head in the middle with
plain background on every side, shoulders to the bottom edge, no border, no text, the source's own
photographic style (the maintainer, 2026-12-05). Never mirror a reference.

Scripts beside this guide (each takes the persona's head folder; none has a built-in cast): `scripts/heads/neutral.sh
DIR` (needs identity.txt and the references), `scripts/heads/edits.sh DIR` (needs neutral.png and keep.txt).

1. **neutral**: `codex exec --skip-git-repo-check -s workspace-write -C DIR -i front -i three-quarter -i sheet "…"`
   asking its image tool for two candidates (neutral-1.png, neutral-2.png), each copied from
   ~/.codex/generated_images. Prompt: the identity text, the outfit, "faces the viewer, eyes open,
   mouth closed and relaxed, a calm face", the framing above, the negative. **The maintainer picks
   one by eye** before any edit; it becomes neutral.png.
2. **talk-a, talk-b, blink, smile**: edits of neutral.png only (never a fresh generation), as
   nina-live `design/tools/codex-frames.sh` does: "Edit the attached image. Keep everything else
   exactly…", naming the persona's own keep-marks (hair as it falls, earrings, scar, goggles…).
   talk-a: lips slightly parted; talk-b: mouth open mid-word, teeth not bright; blink: eyes closed;
   smile: a closed or small smile.
3. **depth**: nina-live `design/tools/depth.py` (Depth Anything V2 Small on Pascal's GPU) → depth.webp.
4. webp (quality 85) into the plugin's face/; check in the card with `?persona=`.

Codex's usage is shared with its fix work: run heads in a fresh 5-hour window, a persona per
`codex exec`, and look at `tmux capture-pane -p -t codex` limits first.

## 4. The wake word (Pascal)

`scripts/wake/train.sh name` (clips with `gen_name.py`, augment, train; OWW_DIR, WAKEWORD_DIR), then
`scripts/wake/eval.py name...` for recall, cross-wakes and false wakes per hour. Built on fsttm-live
`scripts/wakeword` (gen_clips.py + openWakeWord train.py, nina.yml as the model): the
persona's name, all of Paradee's voices (more voices beat more steps: models/oww/README.md),
speeds 0.7–1.4, pitch ±12 %. Ship only with 5 of 5 of the person's own tries, under 1 false wake per
10 h of the validation audio at 0.5, and none from the other personas' names.

## 5. The plugin

`scripts/bundle/assemble.sh HEAD_DIR OUT_DIR` makes the bundle (bundle.env: SAID, CREDIT, TERMS).

plugin.yaml (name, kind: persona, the source, terms and credit line), persona.md, voice.yaml (the
recommended Gemini Live voice and one alternative), face/, wake/<name>.onnx with its README,
LICENSE/CREDIT verbatim. The card's corner label: "<name> by <creator> · AI-generated" (#slopcore
for slopcore models).
