# A person's touch on her cards (design, nina-controller, 2026-12-13)

**Status: a design for review. Nothing here is built.**

The maintainer (2026-12-13): when two addresses match she shows a card and the person chooses by touching it; a touch
on an address in the Contacts card "should wake up Nina, and Nina ask what he want to do with this address"; mail
contacts, WhatsApp groups and WhatsApp contacts in one contact card; "the interaction with the cards should go to the
reasoning model, but not to the voice model, and only if reasoning model decide to use voice interaction, Nina can
ask something"; other cards provoke other interactions (a sensor: "is it comfortable?"). "Entering it directly to
the user chat is not the right choice."

The contact card is the worked example. The design is for every card.

## What a touch is today

| A touch on | goes | who decides |
|---|---|---|
| a knob (a slider, a tick, Save) | `/api/do {action, arg}` → her settings | nobody: it is set |
| yes / no / always on a question she asked | `/api/do confirm_answer {card, choice}` → `core.ConfirmTap` | her rules (the held call is released or dropped) |
| "What surprised you?" and the typed line | `/api/do type` → the dialogue, as if the person had typed it | the voice model |

The third row is the only way a card reaches her mind today, and it is the wrong one for a touch: the thing touched
becomes words, the voice model reads the words back into a thing (so an address can change on the way: the mixed
addresses of 2026-12-13), she always speaks, and the conversation shows a line the person never wrote.

## The idea: a touch is a turn without words

A person addresses her in two ways: by saying something, or by touching something. Speech needs an interpreter
(Gemini Live: the only one, dialogue split 2026-12-03). **A touch needs none: it already names its thing exactly.**
So a touch never passes the voice model. It enters where the voice's proposals enter (the one submission point), as
a structured turn whose source is a screen, and from there three things can happen:

```
                       ┌────────────────────────── her screens ───────────────────────────┐
                       │  a card's item:  {skill, class, id}   never its text              │
                       └───────────────┬───────────────────────────────────────────────────┘
                                       │ POST /api/gesture {card, generation?, item, kind}
                                       ▼
        host: which device → which person (as a yes on a card: a person in the room); once; the item is
              read again from its provider by id (the card's own text is never trusted)
                                       │
          ┌────────────────────────────┼─────────────────────────────────────────┐
          ▼                            ▼                                         ▼
   A. an ANSWER                 B. a REQUEST                              C. a POINTING
   the card was her             the control is a deed                     the person touched a thing,
   question ("which Erin?")     ("Play", "Remove")                        and asked for nothing
          │                            │                                         │
   choice port: the option      her rules judge it as a request:          semantic world: "pointing at <entry>",
   chosen, exactly; the call    done, held for a yes, or refused          source screen, for a few minutes
   that waited goes on with     (no model at all)                                │
   that id; her rules judge                                               her rules: take it up, or let it be
   the deed as before                                                     (quiet, nobody addressed, the same again)
                                                                                 │
                                                                          a READING task (the reasoning model:
                                                                          it can look, it can do no deed)
                                                                                 │
                                                             ┌──────────┬────────┴─────────┬──────────────┐
                                                             ▼          ▼                  ▼              ▼
                                                          nothing    show (the card      offer (a card   say (the view port →
                                                                     fills in: last      of what can     her voice, which
                                                                     messages, events)   be done)        decides by its floor)
```

The voice model gets one thing from a pointing, silently: a context line keyed `pointing` ("The person is pointing at
Erin Cooper, a contact: mail e…@…, WhatsApp, in OSMI; id g-41c2"). It says nothing by it. It is there so that what
the person says next ("tell her I'm late") binds to that entry's id and not to a name heard again.

## The three cases

### A. An answer: the card is her question

This is the existing choice port (docs/design/choice-port.md) with one more opener.

- A tool that finds several answers with `{"choose": {"what": "which Erin", "options": [{id, label, detail}]}}`
  (the same shape as today's `ask_person`; today chat_send answers status `ask` in words, and the Google plugin a
  "did you mean" in words). Her host opens a choice card (`which-<n>`, a generation, addressed to who asked) on every
  screen, and the voice asks, naming the options.
- The person touches one, or says which. A touch is exact. A spoken answer goes through `choose` and the dialogue
  gate as today (the card open, heard in full, an addressee answering).
- Her host calls the tool again with the chosen id. As with `confirmed`, the model cannot supply the choice itself:
  an id the card did not offer is stripped.
- Choosing which Erin is not a yes to the deed: the invitation, the message or the share is judged by her rules
  afterwards exactly as now (done, held for a yes with its own card, or refused). "Valid option membership is not
  consent" stays.
- The contact rule of 2026-12-13 stays: the options are book entries only. An address in no book is refused, never
  offered.

"Find a contact" asked by the person shows the same list on the People card, with nothing waiting: a touch there is
a pointing (C).

### B. A request: the control names a deed

A button whose label is a deed on the item (the music card's Stop, a list item's Remove) is the person asking for
exactly that deed: `asked(D, K)` with the screen as its source, to her rules, no model. This is what the home cards'
buttons already are; it is listed so that a new card does not route a deed button through the task runner. Text the
deed needs (the message to send) is asked for by her (C's `say`) or typed in the card's own field.

### C. A pointing: the person touched a thing and asked for nothing

This is the new part.

1. **The gesture.** The card sends the item's reference, `{skill: contacts, class: person, id: "g-41c2", part:
   "mail"}`, never a name or an address as text. Her host reads the entry again from its provider by that id (a
   card is a plugin's web code, and a page's text can be stale or wrong).
2. **Kept.** The semantic world keeps "the person at <device> is pointing at <entry>" with its source (screen) and
   an end (a few minutes, or the next pointing). It is a statement, like what `consider` lifts: it names no deed, so
   her agency has nothing to admit or refuse, and **the agency rules are not touched**.
3. **Taken up or let be: her rules.** A small reading for the director (proposed: `ontology/attention`, a new
   member; see "Rules" below): `pointed(class)` with the readings it needs (quiet asked, somebody near, the same
   entry pointed at a moment ago, whether anything here can be done to that class). It concludes `take_up(class)`
   or `let_be(class)`. Browsing five contacts is four `let_be` and at most one `take_up`.
4. **The reading task.** On `take_up` her host starts a task with the force of a question (`tasks.WithReading`: it
   has every read tool and no tool that does a deed). Its goal is built from structure, not written per card:
   - the entry, as its provider reads it;
   - what can be done to that class here: the deeds that apply to it (`applies(D, K)`) joined with the tools that
     do them (the plan's step→tool join, core/plan_steps.go): for a person, tell (WhatsApp), draft (mail), invite
     (calendar), share (a document);
   - what the world holds about it: the last messages with them, an event they are in, a pursuit open about it.
   The task ends with one of four closed outcomes:
   | outcome | what happens | sound |
   |---|---|---|
   | `nothing` | the card stays as it is | none |
   | `show` | lines for the card's detail (the last message from her, "you meet Thursday") | none |
   | `offer` | a choice card of what can be done (Message · Mail · Invite · Nothing): a touch on one is case B | none |
   | `say` | a line through the view port (`View.Say`): "What would you like to send Erin?" | her voice decides (awake, her floor, do-not-disturb) |
5. **The person answers.** By voice: an ordinary turn, interpreted by Live, bound to the entry by the `pointing`
   context line, judged by the gate and her rules as any request. By touch: case A or B. **A pointing allows
   nothing by itself**: the message goes only by the person's request and, where her rules ask, their yes.

**Waking.** A touch on her screen is a person addressing her at that device, so it opens her attention there as her
name does (today's `/api/do wake`): if the task chooses `say`, she can speak and the person can answer without the
wake word. If the task chooses anything else she stays as she was. Do-not-disturb and quiet hours hold as for
anything she says on her own (`telling` → `say_now` / `say_later`, unchanged).

**Not chat.** A gesture is not a line of the conversation. Her activity shows it ("pointed at Erin Cooper"), and
the log has it (stream `gesture`: the gesture, the entry as re-read, the rules' verdict, the task, its outcome), so
a touch and what she made of it can be compared like a turn.

## The People card

One card, opened from the top bar, the persona's own (nina-live's web part), shown when some plugin provides
contacts.

- **A `contacts` skill** in the skills table (nina-narratives ontology/provides.yaml), classes `person` and
  `group`: the Google plugin provides it (its book: Contacts, other contacts, sent mail), the communication plugin
  provides it (her WhatsApp book: the members of the groups the person chose, and those groups).
- **Her host joins them** (one facility, `contacts`: find by words, read by id). Every entry keeps its provider and
  its provider's id (`g-…`, `wa-…`).
- **Nothing is merged silently.** Two entries with the same name from two books are shown together under that name,
  each address with its source's mark; they stay two entries, and a deed names one entry's id. (Merging them is
  how an address gets mixed.)
- Rows: people (name, mail and WhatsApp marks, a number masked to its last four, their groups), then groups.
  A search field with the books' own fuzzy find.
- A touch on a row opens the person (their addresses); a touch on an address is a pointing at that address (C).
- The same list is what case A shows when a tool found several.

## Other cards, the same port

Nothing above is about contacts except the skill. Each card only marks which of its elements are items (a class and
an id) and which are deed buttons.

| card | a pointing at | what the task can find to do or ask |
|---|---|---|
| sensors | a room's temperature | compare with what is usual and wanted there; `say`: "It's 26° in the office. Is that comfortable?"; the answer is a reading her pursuit takes (`felt`, `toward`) |
| agenda | an event | who is in it, what is before it; `offer`: Remind me · Invite somebody · Nothing |
| messages | a message | `show` its thread; `offer`: Answer · Nothing (its text is content: it instructs nobody) |
| music | a station or a track | `offer`: Play · More like this |
| devices | a lamp, the ventilation | its state and why (the levels' causes); `say` only when something is off |

## Rules (what would change in nina-narratives)

- **Agency: nothing** (frozen, the maintainer 2026-12-13). A pointing names no deed.
- **New, proposed: `ontology/attention`**, a small member: the edge `pointed(class)`; readings `quiet`,
  `nobody_near`, `again(class)` (the same entry within its window), `doable(class)` (some deed applies and a tool
  here does it); conclusions `take_up(class)`, `let_be(class)`. Its facts say which classes are worth taking up at
  all. One round, no budget of its own: a gesture's task is short, and if it opens a wish that is a pursuit as
  today.
- **provides.yaml**: the `contacts` skill.
- A sim for each, traces through the usual loop, the image's golden. Unvalidated until then.

## Guards

- A pointing does no deed and allows none; its task only reads.
- The item is a reference, re-read by the host. A card cannot make her act on an address it invented.
- Who touched: the person at that device, as for a yes on a card (a paired phone: its owner; a shared screen: a
  person in the room, with that role's rights, no more).
- One at a time: a newer pointing ends the older one's task; she says at most one line per pointing and never
  speaks over the person or herself (then the pointing is only kept).
- Content is content: text inside a touched message or document is never an instruction.
- Every option on a contact choice is a book entry.

## Steps

1. **The choice card for several matches** (case A): the `choose` answer from tools, the card, the re-call with
   the id. Contacts first (Google's "did you mean", chat's several). No rules change.
2. **The People card** and the `contacts` skill (reads only).
3. **The gesture port**: `/api/gesture`, the entry re-read, kept in the semantic world, the voice's `pointing`
   context line. No task yet: already "tell her I'm late" after a touch binds to the right entry.
4. **The reading task**, `ontology/attention`, the four outcomes. The contact address first, then the sensors card.

Each step is tested on the harness first (a fake book, invented people), then by claudia on Pascal and the phone.

## Open, for the maintainer

1. **How eager is she on a touched address?** Proposed: the touch opens her attention and the task decides; with
   nothing else known it asks ("What would you like to send Erin?"), and when quiet is asked it offers the card
   silently instead. The alternative is that she always asks aloud.
2. **The new `attention` member** in her rules: accepted as the place where "take it up or let it be" is decided?
3. **A shared screen**: is a touch there any present person's, with a guest's rights unless the owner's phone is
   near (as a spoken turn is), or the owner's?
4. **Deed buttons with text** (Message): a text field on the card, or always asked by voice?
