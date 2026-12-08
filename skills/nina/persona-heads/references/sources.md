# Reading a character source

A persona starts from an open character somebody else published. Sources come in different shapes; whatever the
shape, take the same five things out of it before any image is made:

| what | why | where it ends up |
|---|---|---|
| the terms, verbatim | no stated terms, no use of its images | dossier `source.md` (`## Usage terms`), then the bundle's CREDIT.md |
| the identity text | the words that make every image the same person | `identity.txt` beside the references (heads/neutral.sh reads it) |
| the marks that never change | hair, scars, jewellery, with left and right spelled out | `keep.txt` (heads/edits.sh reads it), dossier `artistic.md` |
| reference images | the face, front and three-quarter, and a sheet if there is one | the head folder: `*front*`, `*three-quarter*`, `*sheet*` |
| personality and voice | her persona.md and the Gemini Live voice | dossier `personality.md`, `voice.yaml` |

## The shapes

**A gallery with a canon (claudia.gallery is the model).** The site states the character's constants, an identity
text to paste into prompts in a long form (close and medium shots) and a short form (full length and wider), face-on
reference sheets, a never-list and the terms. Read its llms.txt or the canon page; its MCP server (`claudia`, kept
configured for later use, not needed for a persona) gives the same as `claudia_canon`. Copy the identity text word for
word; do not paraphrase it.

**A JSON cast (slopcore.fun).** A machine-readable index of characters: `scripts/slopcore.py list`, then
`get model-NN DIR` (cast/index.json, cast/model-NN/character.json: prompts.identity / outfit / negative / houseStyle,
refOrder, references, sheet, rules). The identity text is `prompts.identity`; the negative and the rules go into the
dossier and into every prompt.

**Plain files (solenne.gallery).** A folder of text and images: open-use.txt (terms), the creator's prompts, a spoken
voice description, native images (prefer them over upscales). Write the identity text yourself from the creator's
prompts and the images, in the canon's form below, and show it to the maintainer.

**A page with no canon at all.** Pictures and a bio only. Possible, but the identity text is yours to write and the
maintainer approves it before any generation; no stated terms means stop.

**Study only.** Fan pages and unofficial diaries (slopcore.nader.io): read for manner and voice, never use their
images.

## Writing an identity text (when the source has none)

From what kept Claudia one person across ten films (claudia.gallery, "Keeping her herself"):

1. One paragraph, written once into every prompt, in the same words. Two lengths: the full one for head-and-shoulders
   (the talking head), a short one for anything wider.
2. Pin age and ethnicity in plain words ("a woman in her late twenties with an angular adult face"). Never write
   "young": image models drift toward a teenage face.
3. Name the constants that carry identity (hair shape and colour, one distinctive mark, a signature accessory) and
   where they are, left or right of the person, not of the viewer.
4. Clothes may change; the head never does.
5. Describe what the face does ("a calm face with a little warmth in the eyes"), not mood adjectives: models obey
   "deadpan", "knowing" or "dry" literally and the face reads unhappy.

## Checking every frame

Before a frame goes into the head: the marks all there and on the right side, an adult face, one person (no sheet,
no grid), no text or logos, no mirroring, the same framing as neutral.png. A bad frame is made again from neutral.png;
nothing is painted by hand.
