# A person's touch on her cards (design, nina-controller, 2026-12-13)

**Status: accepted by the maintainer 2026-12-13 with the decisions below. The rules are written and traced on their
own (nina-narratives `ontology/attention`, not composed yet); the host and the cards are not built.**

## Decided (the maintainer, 2026-12-13)

1. **A touched contact is silent.** "Selecting the address and saying send the message. The context already should be
   clear, and attention on this address. No need to ask aloud for the contacts." A thing touched that has a level to
   tell (the ventilation, a room's reading) is narrated, and she asks whether it is comfortable.
2. **The attention rules are accepted**: "It's exactly what we need. We need attention and context for actions. Check
   where else can we use this." (the section "Where else attention serves").
3. **A touch on a shared screen is any present person's.**
4. **A message's text: a text field on the card, dictated by voice.**

Where this section and the text below differ, this section holds.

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
                                       │ /api/do gesture {item}     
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
- A name no entry answers to, but close to some (misheard: "Parul Taiya" for the group Pero Theia, Pascal
  2026-12-13): the close ones are the options (letters a few off, or alike in sound; at most three), one of them
  asked as "do you mean …". Her WhatsApp book: chat_send (chat.Near); Google's: google_contacts_find's "close to it".

"Find a contact" asked by the person shows the same list on the People card, with nothing waiting: a touch there is
a pointing (C).

### B. A request: the control names a deed

A button whose label is a deed on the item (the music card's Stop, a list item's Remove) is the person asking for
exactly that deed: `asked(D, K)` with the screen as its source, to her rules, no model. This is what the home cards'
buttons already are; it is listed so that a new card does not route a deed button through the task runner. Text the
deed needs (the message to send) goes in a text field on the card, dictated by voice (decided).

### C. A pointing: the person touched a thing and asked for nothing

This is the new part.

1. **The gesture.** The card sends the item's reference, `{skill: contacts, class: person, id: "g-41c2", part:
   "mail"}`, never a name or an address as text. Her host reads the entry again from its provider by that id (a
   card is a plugin's web code, and a page's text can be stale or wrong).
2. **Kept.** The semantic world keeps "the person at <device> is pointing at <entry>" with its source (screen) and
   an end (a few minutes, or the next pointing). It is a statement, like what `consider` lifts: it names no deed, so
   her agency has nothing to admit or refuse, and **the agency rules are not touched**.
3. **Before them, and told of or not: her rules** (`ontology/attention`, below). `drawn(class, touched)` makes it
   what is before them (`attend`), or leaves it beside something that rang. A contact, an event, a message: that is
   all, in silence; the person's next words are about it. A thing with a level to tell (the ventilation, a room's
   reading) not told of a moment ago: `tell_of(class)`, and agency says now or later. Touching the same thing again,
   or browsing, tells nothing twice.
4. **The reading task.** On `tell_of` her host starts a task with the force of a question (`tasks.WithReading`: it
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
   | `say` | a line through the view port (`View.Say`): "The ventilation is on low and the air is fresh. Is that comfortable?" | her voice decides (awake, her floor, do-not-disturb) |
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

## The rules: `ontology/attention` (nina-narratives; composed into her director)

Attention is what a person and she have before them now. It is drawn to a thing in one of five ways (`rang`: the thing
itself, a timer rings; `touched`, `named`: a person; `told`, `shown`: her), and one thing is before them at a time.

**Which one is a weighted choice, not an order** (the maintainer, 2026-12-13: "generic rules with a weight and a
weighted port from the plugin, which form the choice in preferences; the probability assigned to the most important
events"). When a thing is drawn while another is before them, the two contend and the weight port
`w_attend(class, draw)` prices each. Her host binds it, in this order:

1. the person's preferences: her settings' `attention` action, `{"timer rang": 0.95, "place touched": 0}`;
2. the plugin's weight: its plugin.yaml's top-level `attention:` with the same keys (two plugins weighing one kind:
   the higher stands);
3. the runtime's base (`dagent.AttendBase`: rang 0.9, touched 0.8, named 0.8, told 0.3, shown 0.3; anything else 0.5).

The one not taken waits beside what is before them (`beside`), and the world brings it back when that is over. A
contest that every weight leaves at zero keeps what was before them.

| the host gives | her rules conclude | the host then |
|---|---|---|
| `drawn(K, S)` with `unattended`, or `attending(J)` + `held_by(T)` | `attend(K, S)` or `beside(K, S)` (weighed) | keeps it; the voice's `pointing` context line; her task's world line `before them: …` |
| ... `drawn(K, touched)` and `anew(K)` | `tell_of(K)` when K has a level to tell, and agency's `say_now(K)` or `say_later(K)` | she narrates it and asks whether it is comfortable |
| `bare(D)`, `attending(K)`, `single`, `lately` (drawn less than **two minutes** ago) | `meant(D, K)` | **fills the target** with the entry's address (below) |
| ... `long_ago` (two to ten minutes) | `ask_meant(D, K)` | her task asks first, escalated to her voice: "do you mean Erin?" |
| ... `rivalled` | `which(D, K)` | she asks which |
| ... nothing before them, or the deed fits nothing there | `no_thing(D)` | she asks whom or what they mean |

After **ten minutes** the line is dropped: nothing is before them any more. A deed fits a thing when it is done on it
(`applying`) or reaches it as a party (`reaches`: a record shared with the person before them).

### The bare deed: her reasoning task, her host fills it

The maintainer, 2026-12-13: "bare request should go to her reasoning task; then reasoning can raise, escalate to her
voice", and "host fill the target".

1. The voice's `pointing` line tells it: words that name no one or nothing ("send the message", "invite her") go to
   her task as they were said, with `it` where the thing goes; never a name heard again.
2. Her task's world has the line `before them: Erin Cooper (a person, touched 40 s ago)` and the same instruction:
   write `it` in the tool's argument.
3. Her host (`core.ItFor`, `app.fillIt`), on any tool tied by its plugin's adapter, and on `chat_send`, sees `it`,
   asks the rules above with the tool's deed, and either fills the argument with the entry's address (a mail address
   in full, a WhatsApp entry's id, a room's name) before her rules judge the deed, or refuses the call with what the
   task is to ask the person first.
4. The address never reaches her voice: it reads, of an address, only what comes before the @, and of a number only
   its last four digits.

No individuals in the rules: which person, which room, which timer rides beside the atom in the semantic world. Agency
is untouched: attention only produces its edges. Twenty-two traces (`ontology/attention/sim`, three seeds each; a
contest records both outcomes).

**Her home's own cards** (timers, …) have typed slots (a timer's `number`), so her task cannot write `it` there:
every home tool takes `it: true` instead. Her host finds the verb's deed in her gate's bridge (`offers:` in the
card's bridge.yaml: CANCEL is `end` on a `timer`), asks the rules as above, and fills the card's own slot from what is
before them, read now (`core.homeSlots`: a timer's number while it is set). A thing that is no longer there (a
countdown that rang once and is over) is said to be over; nothing is called.

**A ring draws attention by itself** (`core.Rang`, from the timers' host on `rang` / `rang_every`): the timer is
before them, drawn `rang` (weighed 0.9 by default), so "cancel it" or "stop" right after an alarm is that alarm.

Still to feed from her host: `told` (a message she read out), `shown`, `named`.

Also for nina-narratives: the `contacts` skill in `ontology/provides.yaml`.

## Where else attention serves

The same reading answers these, each of them handled apart or not at all today:

| today | with attention |
|---|---|
| the voice's attended card (`app/cards.go`: `at`, moved by each call) | the attended class: one notion for the voice's card and the person's touch |
| "stop" while a timer rings and music plays: the voice model picks a tool; a person's cancel ends every timer (`CANCEL_ALL`) | the ringing timer is before them (`rang`): "stop" is that timer |
| a WhatsApp message she reads out, then "answer: on my way": the name is heard again and looked up | the sender is before them (`told`): the answer goes to that entry; with a touched contact also there she asks which |
| what her stage shows (a video, photos): "pause", "next", "bigger" | `shown`: the deed is on what is shown |
| "warmer", "a bit more", "enough" with no quality named: her model supplies the quality | the place or the function before them carries it to pursuit's `toward` |
| "do it" after an idea she told ("I could air the room") | the idea's class is before them (`told`), and the deed is asked on it |
| somebody comes in at the office and is greeted: "tell him I'm in a meeting" | the arrival is before them |
| "again", "the same" (`devices/shared/again.llp`: what may be asked for again, by domain) | the last deed's class is before them |

Each is a host feeding `drawn(..)` at the place where the thing happens; the rules are the same.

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
3. **The gesture port**: the panel's action `gesture` (`/api/do`, as `choice_answer`), the entry re-read, kept in the semantic world, the voice's `pointing`
   context line. No task yet: already "tell her I'm late" after a touch binds to the right entry.
4. **The reading task**, `ontology/attention`, the four outcomes. The contact address first, then the sensors card.

Each step is tested on the harness first (a fake book, invented people), then by claudia on Pascal and the phone.

## Who builds what

- nina-controller: the rules (`ontology/attention`), their traces, their composition and golden; steps 1, 3 and
  4's host (the maintainer, 2026-12-13: claudia was busy testing the contacts).
- plagiator: step 2 (the People card, the contacts facility, `provides: contacts` in the plugins).
- claudia: the live tests on Pascal and the phone, and the releases.

Built (2026-12-13): step 1 (core/which.go, the kiosk's choices card), step 2 (app/contacts.go,
nina-people-card.js), step 3 (core/attention.go, app/gesture.go; a card's `nina-gesture` event is posted by her face
card).
