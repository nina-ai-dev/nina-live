# Her Google panels: Calendar, Tasks and Keep in the Agenda card, People and Mail in Communication, a Desk card (design, claudia, 2026-12-13)

The maintainer, 2026-12-13, on Pascal: the Agenda card "Open large" is to show Google's calendar
(`calendar.google.com/calendar/embed`, today's dates); "spread the same idea on the other cards: communication, open
it, contacts. Tasks have a nice interface: inherit this design and make it embedded. Mail probably not: it's huge,
opened in a separate window by the user. Drive also the external link: too sensitive to embed, too big as an
application. Agenda needs a second button: one for calendar, one for tasks." And: "look on the right panel of the
Drive application: calendar, keep, tasks and contacts. We're missing a facility for keep, for taking notes. Take it
all in and make a consistent design."

## What Google allows in a frame (measured 2026-12-13, the pages' own headers)

| page | in her page's frame |
|---|---|
| `calendar.google.com/calendar/embed` | yes (no frame restriction); shows a calendar only with `src` (without it: an empty week) |
| `tasks.google.com`, its `/embed` | no: SAMEORIGIN; the embed only for `calendar.google.com` (frame-ancestors) |
| `contacts.google.com`, `keep.google.com`, `mail.google.com`, `drive.google.com` | no: SAMEORIGIN |
| a document's `/preview` | yes, but documents stay outside (the maintainer: Drive is too sensitive to embed) |

So: Calendar is Google's own page in her card; Tasks, Notes and People are her own panels, shaped as Google's side
panel shapes them, over the provider's API; Mail and Drive are links that open Google's app in its own window.

## The pattern: Google's side panel, in the cards she has

Google's side panel (Drive, Gmail, Calendar): a rail of the apps' icons, one panel open beside it. Every panel the
same: a head (a small capital label, the title, its search, open in a new tab, close); one quick action first ("Take
a note…", "Add a task", "Create contact", "Create an event"); then one list (a calendar's by day, coloured blocks;
tasks with a circle to tick; contacts with their avatar and address; notes as cards).

The maintainer, 2026-12-13: *"They should be embedded in different cards which already exist. The communication card
can take addresses and opening the mail externally; agenda can host the calendar and tasks."* So no rail: each card
she has gets its facilities' buttons in its head, and a button opens its panel over her face (`expand`, as the
People card opens). Every panel is a `window.Nina.Base` card with the one head:

    LABEL                                   [search] [↗] [×]
    Title (a list picker where there are several: "My Tasks ▾")
    [+ the quick action]
    the list

| card (exists) | its buttons | opens | provider |
|---|---|---|---|
| Agenda | `button.calendar` | Google's embed of her calendar (`nina-calendar-card`): a week from today, her zone | google-services (`provides.agenda`) |
| Agenda | `button.tasks` | hers, Google Tasks' shape (`nina-tasks-card`): lists ▾, Add a task, tick to complete, due dates | google-services (`provides.agenda`) |
| Agenda | `button.keep` | hers, Keep's shape (`nina-keep-card`): Take a note…, the notes as cards; her memory (below) | hers, always |
| Communication | `button.people` | the People card (`nina-people-card`), given the one head; `↗` contacts.google.com | `provides.contacts` |
| Communication | `a.mail` | nothing of hers: mail.google.com in its own window | `provides.mail` |
| Desk (new, the desk field's) | documents; `a.drive` | her documents (find, open in their app); Drive in its own window; a Sheet or Slides the person published, embedded | google-services (desk operations) |

- `↗` and the links open Google's app in its own window, never in a frame (Google forbids it but for the calendar's
  embed and published documents; the maintainer: Mail is too big, Drive too sensitive).
- Her look, not Google's: her font, her colours and her scenes; Google's structure only.
- Every write from a panel is the person's own touch through her host's panel actions, judged as their request is
  (her rules, the provider's checks), never the page calling Google itself; every list is read by her host and
  masked where it holds addresses, as the People card is.
- The Desk card waits for its own design with the desk field (what desk does: nina-narratives ontology/fields/
  desk.yaml; nina-testing desk/suite.yaml): Sheets and Slides embed only when published, which makes them public.

## Calendar in the Agenda card

The Agenda card keeps her lines (her calendar's next two days, her open tasks: `plugin:google_calendar`,
`plugin:google_tasks`, on her screens since nina-live c81e065) and gets two buttons in its head: Calendar (the embed,
opened large) and Tasks (the Tasks panel).

The embed needs her calendar's id and her time zone. Her page never asks Google: the plugin tells them as a line for
her screens only, never her world or her voice (an address is never said): a new plugin action `screen {key, line}`
(nina-live procs: the screens' view only), the Google plugin's push sending `google_calendar_embed` = the embed's
address (`src` its calendar: the signed-in account's for `primary`; `ctz` her zone; `mode=WEEK`). The card opens it
in a frame. Google shows its events only where that screen's browser is signed in to that account (a phone's
WebView is not: it shows Google's "no permission"); the calendar is never made public for it.

## Keep: her notes are her memory

Google Keep has no API for a personal account (its API is for Workspace domains only). The maintainer, 2026-12-13:
*"the keep should integrate with the memory, because she can query for recall there … the keep is its proper name for
Nina to store notes. Then if the user is not happy, he can clean the keep notes."* So Keep is her memory's notes
(what she was asked to keep: memory.fact), shown Keep's way: Take a note… adds one as the person's own request ("keep
this: …", her memory's write, its permission as today); each note a card; a note removed is forgotten exactly (her
memory's FORGET). A check that recall follows Keep: a note kept is what her recall finds; a note removed from Keep is
never recalled again (a task's EARLIER, her voice's memory read).

Panel actions `notes_read {words}`, `note_add {text}`, `note_remove {id}`, answered as the event `notes` {items: [{id,
text, at}]}.

## Steps

1. The Agenda card's Calendar: nina-live `screen` action (a2ab4fa); google plugin `google_calendar_embed` (the URL in
   the view line's text); kiosk: the Agenda card's head buttons, `button.calendar` opening `iframe.embed`. (claudia)
2. The Tasks panel: nina-live panel actions `tasks_read {list}`, `task_add {list, title, due}`, `task_done {list, id}`
   over the provider's tools, answered as events (as `contacts_find`); kiosk `nina-tasks-card`. (claudia)
3. The Communication card's `button.people` and `a.mail`; the one head for People. (claudia, with the People card's
   owner)
4. Keep: the panel actions over her memory, `nina-keep-card`, the recall check. (claudia)
5. The Desk card: after its design with the desk field. (claudia)

Automatic tests (nina-testing, playwright, plagiator): per panel, the head (label, title, search, ↗, ×), its quick
action, its list from a fake host's events, a touch sending the panel action named here; CONTROL: no provider, no button.
Tested on Pascal at each step: the panel open, its list as Google's app shows it, a write from it seen in Google's app,
and (CONTROL) a facility no plugin provides shows no button.
