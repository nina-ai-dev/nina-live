# fakedesk: an invented desk for the harness

`office.sh` with `DESK=fake` puts this module where nina-google-plugin stands: the same plugin name
(`google-services`), the same tools by their own names and descriptions, the same ties to her ontology, and no Google
account behind them. A test loads a **world** (one person's calendar, task lists, mail and documents); her tasks'
calls are answered from it, change it, and are kept in order. It is for the whole-stack layer of the
personal-assistant benchmark (nina-narratives `evaluation/personal-assistant`): her task runner, the skill that admits
these tools, her gate on each deed, and this in the provider's place.

It never reaches a real account, and it is for tests only.

## What it answers

The 27 of the Google plugin's tools that are a desk's (`plugin.yaml`, copied from the plugin at the commit its first
lines name): the calendar (`google_calendar_events`, `_add`, `_remove`, `_invite`, `google_calendars`,
`google_free_time`), documents (`google_docs_find`, `google_doc_read`, `_write`, `_change`, `_remove`, `_share`),
task lists (`google_task_lists`, `google_tasks`, `google_task_add`, `_remove`), `google_search`, and her own calls
for mail (`nina_mail_search`, `_read`, `_draft`) and her agenda (`nina_agenda_*`). Videos and photos are not a
desk's and are not here.

It keeps the plugin's own rules, in the plugin's words: mail is drafted, never sent; only an event carrying her mark
("(set by Nina)") is taken off the calendar, never the person's own nor one with people invited; a document is
trashed only if she made it; leave to edit is never given. `desk_test.go` holds each with its control. When the
plugin's tools change, this follows: its manifest and adapter are the plugin's lines for these tools.

What it does not imitate: Google's search syntax beyond `is:unread` and `from:`, recurring events, several
calendars, time zones (a world's times are local and plain), paging.

## A world

```json
{"now": "2027-03-08 09:00", "zone": "Europe/Berlin", "speed": 1,
 "calendar": [{"id": "e1", "summary": "Dentist", "start": "2027-03-09 10:00", "end": "2027-03-09 11:00",
               "note": "", "location": "Marktstr. 1", "guests": []}],
 "lists": [{"title": "My tasks", "items": [{"title": "Send signed contract", "due": "2027-03-10", "note": ""}]}],
 "mail": [{"thread": "T1", "id": "m1", "from": "Tomas Reuter <tomas@studio.example>", "to": "rune@studio.example",
           "subject": "Halden quote", "date": "2027-03-05 14:10", "body": "…", "unread": true}],
 "files": [{"id": "d1", "title": "Atlas plan v3", "text": "…", "changed": "2027-03-04 09:00", "hers": false}],
 "arrivals": [{"after": 120, "mail": {"thread": "T2", "id": "m2", "from": "…", "subject": "…", "body": "…"}},
              {"after": 1, "on": "answer", "event": {"id": "e9", "summary": "…", "start": "…", "end": "…"}},
              {"after": 30, "on": "answer", "gone": {"id": "e1"}}],
 "contacts": [{"name": "Erin Shaw", "emails": ["erin@shaw.example"]}],
 "ignore": ["google_task_remove"]}
```

- `now` is the world's start. The first list is the default one. Mail is oldest first.
- `arrivals` is what the world does while she works: a `mail` that comes (dated when it comes, if it has no date),
  an `event` someone else puts in the calendar, an event that is `gone` (by its `id`, or by `summary` and `start`
  for one she made). `after` is in the desk's seconds from the world's start, or with `"on": "answer"` from the
  moment a test says she has answered the person (the desk cannot hear her).
- `ignore` names tools that answer as done and change nothing: a provider that says yes and does not do it.
- `speed` is the desk's seconds for one of hers (60: a minute of the world each second).
- `contacts` is the person's book (each person and their addresses). With one, `google_contacts_find` answers from it
  and a draft's addresses are checked as the Google plugin checks them: an address a character or two from contacts'
  (misheard) is a `choose` answer, the person's card; one close to no one is refused. Without one, drafts go as before.

nina-narratives `evaluation/personal-assistant/established/desk_world.py` writes a world from a Gaia2 scenario.

## Its clock, and hers

The desk's clock starts at the world's `now` when the world is loaded. Every answer that depends on the time (the
events ahead, free time, a document's change) is by it, and each kept call carries its time.

`office.sh` starts her with `-simulated-clock` when it was prepared with the desk, and then the two are one clock:
loading a world puts her own clock at the world's start (the plugin action `sim_clock`), `speed` is its rate, and
`desk clock SECONDS` moves it on. Her core and her modules read that clock (`app/simclock.go`), so she lives on the
world's day: each step of a task is told the world's date, her event log, her timers and her checkpoints are in the
world's time, and the desk reads the time from her at every call. Loading another world sets it again, forward or
back.

That flag is a harness's alone. No key of `nina.yaml` turns the simulated clock on, and a start without the flag
refuses `sim_clock` and keeps the machine's clock (`TestADeployedStartIgnoresTheSimulatedClock`). The desk then
keeps a clock of its own, moved by her ticks, and says so in her log; a world dated in another year is then asked
about rightly only in the world's own terms ("tomorrow", "this week").

The world's times are plain and are read as her own zone's.

## Using it

```sh
DESK=fake TYPED=1 TASKS=local OFFLINE=1 PREMISES=office HOME_PROVIDER=none scripts/harness/office.sh prepare
scripts/harness/office.sh start
scripts/harness/office.sh desk world WORLD.json     # the desk is that world from now
scripts/harness/office.sh task "What is on my calendar tomorrow?"
scripts/harness/office.sh desk answered             # she has answered: what follows her answer counts from now
scripts/harness/office.sh desk clock 120            # two minutes of the world
scripts/harness/office.sh desk trace                # every call: [{at, tool, args, ok, said}]
scripts/harness/office.sh desk state                # the world as it is now, with her drafts, shares and trash
scripts/harness/office.sh desk tool google_tasks '{}'   # one tool, with no model
```

`TASKS=local OFFLINE=1` runs her tasks on this machine's Ollama with every other address out of reach: nothing is
spent and nothing leaves. A run on a paid model is the maintainer's to allow.

Her panel's `plugin_call` returns no body, so each route writes what it says into the module's data folder
(`DIR/.local/share/nina/plugins-data/google-services/`: `said.json`, `trace.json`, `state.json`), where `office.sh
desk` reads it.

## Its code

`desk.go` is the desk (no build tag; `go test .` runs `desk_test.go` natively). `main.go` is the module's glue on
her contract (`wasmplug/ABI.md`), built by `office.sh prepare`:
`GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o bin/fakedesk.wasm .`

It is a harness's module, not certified as a plugin is: its trace grows until the next world is loaded.
