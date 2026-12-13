# Her Google panels: Calendar, Tasks, Notes, People; Mail and Drive outside (design, claudia, 2026-12-13)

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

## The pattern: Google's side panel, in her look

Google's side panel (Drive, Gmail, Calendar): a rail of the apps' icons, one panel open beside it. Every panel the
same: a head (a small capital label, the title, its search, open in a new tab, close); one quick action first ("Take
a note…", "Add a task", "Create contact", "Create an event"); then one list (a calendar's by day, coloured blocks;
tasks with a circle to tick; contacts with their avatar and address; notes as cards).

On her page: her top bar is the rail (the People button is the first; each facility's button shows only when a
plugin provides it, as People's does). A button opens its panel over her face, as the People card opens
(`expand`). Each panel is a `window.Nina.Base` card with the one head:

    LABEL                                   [search] [↗] [×]
    Title (a list picker where there are several: "My Tasks ▾")
    [+ the quick action]
    the list

- `↗` opens the provider's full app in its own window (contacts.google.com, tasks.google.com, keep.google.com,
  calendar.google.com), never in a frame.
- Her look, not Google's: her font, her colours and her scenes; Google's structure only (the maintainer: not Google's
  Sans).
- Every write from a panel is the person's own touch through her host's panel actions, judged as their request is
  (her rules, the provider's checks), never the page calling Google itself; every list is read by her host and
  masked where it holds addresses, as the People card is.

| facility | button | panel | provider today |
|---|---|---|---|
| Calendar | the Agenda card's calendar icon; the rail's calendar | Google's embed of her calendar, a week from today, her time zone | google-services (her calendar: the office account's) |
| Tasks | the Agenda card's tasks icon; the rail's tasks | hers, Google Tasks' shape: lists ▾, Add a task, tick to complete, due dates | google-services (`google_tasks`, `google_task_add`, `google_task_remove`) |
| Notes | the rail's notes | hers, Keep's shape: Take a note…, notes as cards, pinned first | none yet (below) |
| People | the rail's people (there now) | the People card, given the one head; `↗` contacts.google.com | google-services, communication |
| Mail | the rail's mail | none: opens mail.google.com in its own window | google-services |
| Drive | the rail's drive | none: opens drive.google.com in its own window | google-services |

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

## Notes: a facility she does not have

Google Keep has no API for a personal account (its API is for Workspace domains only), so Keep cannot be her
provider as Calendar and Tasks are. **Decided (the maintainer, 2026-12-13): hers, in her home (1).** The choices were:

1. **Hers, in her home** (recommended): notes kept by her host beside her memory, working with the network down
   (docs: home works offline), said and asked by voice ("note that…", "what did I note about…") and shown in the
   Notes panel; `↗` none.
2. **A Google Tasks list "Notes"**: on the person's phone at once, but a note is then a task.
3. **One Google Doc "Nina's notes"**: on the phone through Docs, but a document per person's notes, edited as text.

## Steps

1. The Agenda card's Calendar: nina-live `screen` action; google plugin `google_calendar_embed`; kiosk: the Agenda
   card's two head buttons, the Calendar one opening the embed. (claudia)
2. The Tasks panel: nina-live panel actions `tasks_read {list}`, `task_add {list, title, due}`, `task_done {list, id}`
   over the provider's tools, answered as events (as `contacts_find`); kiosk `nina-tasks-card`. (claudia)
3. The one head for People; the rail: Mail and Drive as links; buttons shown by `provides`. (claudia, with the People
   card's owner)
4. Notes, hers in her home: her host's notes store, the voice's note/ask, the Notes panel. (claudia)

Automatic tests (nina-testing, playwright, plagiator): per panel, the head (label, title, search, ↗, ×), its quick
action, its list from a fake host's events, a touch sending the panel action named here; CONTROL: no provider, no button.
Tested on Pascal at each step: the panel open, its list as Google's app shows it, a write from it seen in Google's app,
and (CONTROL) a facility no plugin provides shows no button.
