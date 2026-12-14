# Persona dossier template

One folder per persona: `personas-research/<site>-<slug>/` (or `<slug>/` when the site is the
character's own, as for `claudia/`). Derived from how claudia.gallery documents Claudia (her canon
page, `claudia_canon`, the wiki's "Keeping her herself", the recipe, the use page) and from how
Nina's head was made (nina-live `design/claudia-look.md`, `design/tools/personas.py`, `depth.py`).
Every dossier has the same four parts. Mark anything you inferred as **(guess)**; quote the source
verbatim only where it is short or legally load-bearing (terms, identity text).

```
<persona>/
  source.md        where she comes from and what we may do with her
  personality.md   who she is, and her system prompt for Nina
  artistic.md      how to draw her (canon), her voice and her wake word
  refs/            the reference images, and refs/index.md
```

---

## source.md

| Field | What goes in it |
|---|---|
| Name, pronunciation | As the source spells and says it (Solenne: "soh-LENN"). |
| Canonical URLs | Home page, the character page, any agent page, any machine-readable files (Markdown, JSON, ZIP kit, MCP endpoint, llms.txt), each with the date checked and its HTTP status if absent. |
| Creator and credit line | Who made her; the exact credit string the source asks for (this is what goes on the card's corner label, with "AI-generated"). |
| Usage terms | **Verbatim**, or "none stated". Licence name and link (CC0, "open character", …). Also the source's norms (adults only, say it is generated, release under your own name) and what it says is *not* covered (third-party marks in the films). |
| Nature | AI-generated or not; fictional or modelled on a real person; which tools made her (so the AI-generated label is honest). |
| Relations | Other characters on the site, crossovers, affiliations and disclaimers (Claudia: "fan work about Claude, not affiliated with Anthropic"). |
| Fit for a home persona | One paragraph: terms, tone, anything in her canon that a household screen should not show. |

## personality.md

| Field | What goes in it |
|---|---|
| Who she is | The site's canon in your own words; quotes under 15 words. Separate **canon** (stated by the source) from **reading** (our interpretation). |
| Voice and manner | How she speaks and moves per the source (Claudia: "deadpan, clipped … close and dry"; on camera "alive and warm by default"). |
| Backstory vs. what Nina may claim | Nina's rules forbid invented symptoms, a body or life events. List which canon facts she may use as *character flavour* (taste, quirks, metaphors) and which she must never claim as her own experience. |
| System prompt | One paragraph, drop-in for the "Who you are" section of the persona's persona.md (Nina's: nina-live `personas/nina/persona.md`): temperament, humour, pace, taste, her signature habits; never contradicting the honesty section (a machine, no flattery, the person holds the leash). |
| Moments | Optional: how she meets the domain moments of `claudia-look.md` (asleep, listening, speaking, thinking, asks first, surprise, weather, music, …), one line each. |

## artistic.md

Claudia's form: her identity lives in **one paragraph of text, pasted unchanged once into every
prompt**, plus **one face-on reference sheet attached to every job**. Everything below serves those two.

| Field | What goes in it |
|---|---|
| Identity text, close/medium | Verbatim from the source if it publishes one; else derived and marked so. Age as a number ("a 28-year-old"), never "young"; skin, face shape, eyes, hair (cut, colour, part side **from her side and the viewer's**), the signature marks. |
| Identity text, full length/wide | The short form (the long one makes models crop to the face). |
| Constants (signature marks) | What never changes, one bullet each: hair, the accent mark (Claudia's one clay streak; Solenne's apricot), accessories (star clip, headset), face, age, the medium (photographic or drawn). Side conventions spelt out. |
| Signature colour | Name and hex; the theme accent the card would take. |
| Never-list | What breaks her (a second streak, "young", designer names, lettering, anything that reads under-age or sexualised). |
| Wardrobe sets ("looks") | Table: id, name, where it is from, the wardrobe text as it runs in prompts, the reference image. Plus a **proposed home look** for Nina's card. |
| Palette | The colours she and her worlds use. |
| Style families | Per world: the closing words that keep a set of images in one world (Claudia: ESCAPE VELOCITY's "blue-black #0f1216 and steel blue, one small red lamp …"). |
| Lighting | Her default light; the home light for the card. |
| Framing | Close, medium, full; the card's frame (4:5, head centred with plain background on every side, shoulders reaching the bottom). |
| Prompt rules | The order of attached images and what each is for; the prompt form; what the source learned the hard way. |
| Talking-head plan | Which ref is the base portrait's identity image, which is its style image; the KEEP clause and the four edits (`talk-a`, `talk-b`, `blink`, `smile`); `depth.py` on the neutral; risks specific to her (hair that moves between frames, teeth, earrings). |
| Voice | A Gemini Live voice (Puck "Upbeat", Charon "Informative", Kore "Firm", Fenrir "Excitable", Aoede "Breezy", Leda "Youthful", Orus "Firm", Zephyr "Bright", Achernar "Soft": Google's descriptors) and why; the source's own suggested voice, if any. Always "audition before deciding". |
| Wake word | The name; syllables and phonemes; stress; confusable words and names in a household; how ASR spells it; a rating (good / usable / poor) and what would improve it (a "Hey …" prefix). Nina's spotter is openWakeWord with a per-name model trained on synthetic voices (`fsttm-live/models/oww/nina.onnx`), so a new name means a new model. |

## refs/ and refs/index.md

Files named `NN-<what>.<ext>`, highest resolution offered, 5–20 images. `refs/index.md` is a table:
file, source URL (or the cache path it was copied from), pixel size, what it shows, its **role**
(identity anchor / angle / expression / wardrobe / full body / in-character still / style), and
notes (off-canon, has text, upscaled, mirrored).

### What makes a usable reference set for image edits (checklist)

- [ ] **One identity anchor**: face-on, upright, chin level, mouth closed and relaxed, neutral, eyes
      open to the lens, even soft light, plain background. FABLE's lesson: a tilt in the main view
      became "a permanent neck tilt" in every output. A smiling-with-teeth anchor will leak the smile
      into "neutral" frames.
- [ ] **The same face from the other sides**: both three-quarters, both profiles, the back (hair shape).
- [ ] **An expression row in the same light**: neutral, closed-mouth smile, speaking (lips parted,
      open vowel), eyes closed, laughing. These are exactly the card's frames.
- [ ] **Native pixels, not upscales**: prefer the original generation over a 4×–8× upscale (upscalers
      invent pores and strands that the edit model copies); about 1024 px or more across the face.
- [ ] **Nothing to copy by mistake**: no lettering, labels, watermarks, borders, UI or sheet colour bars
      in an image you attach (or crop them off first); one of her per image unless it is the sheet.
- [ ] **Signature marks visible and on the right side**: check mirroring (streak side, parting side,
      clip side) on every image; drop or mark any that contradicts the canon.
- [ ] **Face and wardrobe kept apart**: the face sheet fixes who she is; a separate full-body or
      look image fixes the clothes; describe the clothes in words when only one image fits.
- [ ] **A full-body sheet** for proportions, if you will ever frame below the chest.
- [ ] **An adult read** in every image; nothing sexualised in the anchors (the card is on a
      household screen).
- [ ] **Licence covers edits and derivatives**, credit line recorded in `source.md`.
- [ ] **The identity text** that goes with the sheet, pasted unchanged once per prompt.
- [ ] **An attach order** written down (Claudia: face sheet as the 2nd image of a take, 1st of a
      first-frame still; Solenne: Smiling headshot 1st, scene image 2nd, last approved frame 3rd).
- [ ] **For Nina's frames**: the neutral base at 4:5 with margin round the head (the parallax shifts
      it), every later frame an *edit* of that base, not a new generation.
