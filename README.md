# nina-live

Nina is a voice assistant that runs on a device you own: a Raspberry Pi or a Linux desktop, or an Android phone or
tablet. This repository is her runtime, one Go service. It holds conversation, background tasks, her rules and a
persistent model of the world together, with one SQLite event log as their memory. A language model understands what
a person says. What she may actually do is decided by rules written in [Metis](https://github.com/metis-lang-dev),
which can be read, tested and certified.

[Her site](https://nina-ai-dev.github.io) · [Architecture](https://nina-ai-dev.github.io/architecture.html) ·
[Releases](https://github.com/nina-ai-dev/nina-live/releases) · [Her rules and stories](https://github.com/nina-ai-dev/nina-narratives#readme) ·
[Plugins](https://github.com/nina-ai-dev/nina-plugins)

## Install

- **Raspberry Pi 4 or desktop (Debian, Ubuntu, Raspberry Pi OS):** the `nina-ui` package from the
  [latest release](https://github.com/nina-ai-dev/nina-live/releases/latest) (arm64, amd64): her core and her window.
  It installs Nina in `/opt/nina` and as a user service, and her window (`nina-ui`), and replaces the former
  `nina-core` package. At her first start in an account she writes her settings, her panel's token
  and address. Her setup then asks for a Gemini key, or signs in with Google and makes one. See
  [packaging/deb](packaging/deb/README.md).
- **A screen on the wall:** [nina-kiosk](https://github.com/nina-ai-dev/nina-kiosk) turns a Pi into her panel in
  kiosk mode, beside `nina-ui`.
- **A phone or tablet:** [Nina Pocket](https://github.com/nina-ai-dev/nina-pocket), the same runtime embedded in an
  Android app.

Her memory, settings and sign-ins stay on the device. Gemini hears and answers under the person's own key.

## One Nina, many skills

Nina is one person wherever she runs. She has no role and no "premises": a home does not make her a housekeeper and
an office does not make her a clerk. What she can do comes from the skills installed, and the person speaking is the
one who says yes. Recognising who speaks, and roles that depend on it, wait until her voice can tell people apart.
([design](https://github.com/nina-ai-dev/nina-narratives/blob/main/methodology/PREMISES-AND-ROLES.md))

Her rules are a compiled Metis image. Three images ship, each containing the one before:

| Image | Members | Comes with |
|---|---|---|
| her own | timers, music, habits, temperament, escalate | the package (`catalog/`, built from nina-narratives `workspaces/persona`) |
| her personality | her own, plus her cognition: situations, commitments, attention, social, curiosity, self-model, persona | the `personality` plugin, **shipped with her** in `/opt/nina/plugins/personality`; a later version from her marketplace runs in its place |
| the household's | her personality, plus how she behaves with a home: devices, air, comfort, scenes, agenda, routines, glow, what she was told | the `household` plugin |

The widest installed image runs; nothing in her config chooses it. When an install, an uninstall, Off or On changes
which image is widest, she restarts herself a few seconds later and takes it ([binding](app/binding.go),
[store](app/market.go)). Device plugins (Home Assistant, Tuya, Prana, the host's sensors) are mechanical: they find
rooms and devices and operate them. A device plugin's marketplace entry brings household along. Without household she
sees the devices and does nothing with them.

Her character, voice and temperament are her own and live in this repository ([personas/nina](personas/nina),
[prompts](prompts/), [catalog/persona.yaml](catalog/persona.yaml)). Her charter names every card a skill may give her.
At start she leaves out the cards she was not given, so she never describes a device she cannot reach
([charter](app/charter.go)). Greeting whoever comes in, and a remark to someone who stays, is her own setting (off
until turned on). Her mood decides how far she goes ([greeting](core/greet.go)).

## From a person's words to a device

1. **Conversation.** [fsttm-live](https://github.com/nina-ai-dev/fsttm-live) runs the speaking floor, her wake word,
   barge-in and the Gemini Live session. Live interprets words in context and either proposes a card's intent or
   delegates a task. In two-card mode a director tool routes attention, and the attended card's schema goes into
   silent context. [Wiring](app/app.go) · [Cards](app/cards.go)
2. **Dialogue gate.** Before a covered voice call is forwarded, the host can check its evidence. It relates the quote
   to a turn, checks what else the person asked for, and keeps the same words from being used for a second deed. It
   is enforced by default (it withholds what the words do not commit); shadow records its verdicts and blocks nothing. Choice cards carry an open question
   from the rules, so an answer refers to the offer the person actually received. [Gate](app/gate.go) ·
   [Checks](dialoguegate/) · [Choice cards](app/choice.go)
3. **Metis decision.** A card becomes a request to a member of her composition, run by
   [metis-runtime](https://github.com/metis-lang-dev/metis-runtime). With the ontology gate on, the director judges
   the deed and its class first. Members run their own rules, and their hosts carry out the effects: done, or refused
   with a reason the voice says. Each origin (voice, panel, task, a routine's step) is recorded. A routine asks as
   itself; every other request asks as the person. [Core](core/core.go) · [Director gate](core/gate.go)
4. **Provider and world.** A device plugin's module operates its service and posts its readings back. The
   [semantic world](world/) turns readings into beliefs with a level (sure, likely, unsure) and replays them from
   the [event log](log/) at every start. A command sent is not a fact: she says "asked" until the device reports
   back. [Home adapter](app/remotehome.go)

**Background tasks.** A delegated goal runs as a [pi](https://github.com/sky-valley/pi) agent with its own model,
fallbacks and tools: her cards through the core, her installed plugins' tools, recall and search. The world's current
lines are put in front of each request. A rule's new conclusion about something the task touches is passed in as
steering. [Task runner](tasks/tasks.go)

**Surprises.** When the world does something no rule expected, the event is kept. The
[Metis loop](https://github.com/metis-lang-dev/metis-loop) later turns it into a candidate rule, its checks, and a
person who approves it into the catalog.

## Plugins

Every marketplace plugin is a WebAssembly module loaded into her process, the same `.wasm` on a Pi, a desktop and a
phone, on [her plugin contract](wasmplug/ABI.md). Frameworks live once, in Nina (HTTP, TLS, JSON, crypto, sockets);
a plugin carries only its own logic. A plugin may also bring rules (a Metis package or a whole image), cards for her
screens (`web/cards.json`), settings and setup steps. Plugins are installed by the person from a marketplace, a git
repository whose `.nina-plugin/marketplace.json` pins each plugin at a commit and the digest of the rules it brings
([store](market/), [design](docs/design/marketplace.md)). The official one is
[nina-plugins](https://github.com/nina-ai-dev/nina-plugins). Nothing is on until it is installed, and Off is always
there.

## Screens

Her panel is a small HTTP server on the device: her state, her settings, and a stream of her events (SSE). Every
screen is a client of it: her own page in a browser or a kiosk, and the Android app's view. Her screens' pages and
cards live in [nina-kiosk](https://github.com/nina-ai-dev/nina-kiosk) (`ha-ui/www/nina`). Each plugin adds its cards
and pages ([plugin cards](docs/design/plugin-cards.md), [view](view/)). Her keys are written to files on the device
and are never sent back to a screen.

## Where things are

| | |
|---|---|
| `cmd/nina`, `cmd/nina-plugin` | her service; the store's command line |
| `app/` | wiring: her start, the image she runs, plugins, store, panel actions, charter, personas |
| [nina-core](https://github.com/nina-ai-dev/nina-core) (pinned in `go.mod`) | the common part of Nina, Apache-2.0, shared with nina-car: the core (composition, gates, greeting, settings, sensing, timers' and routines' hosts), the event log and the semantic world, background tasks, the dialogue checks, her character, temperament and voice protocol (`personas/`, `persona/`, `prompts/`). `scripts/onesource` keeps nina-live free of copies |
| `homedomain/` | her world's home: [nina-home](https://github.com/nina-ai-dev/nina-home)'s home model (pinned in `go.mod`) as the domain nina-core's world runs, with its places and fixtures |
| `wasmplug/`, `market/` | plugin modules on her contract; marketplaces and installs |
| `stage/` | what her screens show next |
| `catalog/` | her own image's catalog |
| `setup/`, `signin/` | her guided setup: keys, Google sign-in |
| `mobile/` | the runtime as the Android app embeds it |
| `packaging/` | her `/opt/nina` tree and the `nina-ui` package (her core and her window) |
| `scripts/harness/` | a throwaway Nina on a host for tests (fake home, fake desk, local model) |
| `skills/nina/` | the maintainers' and agents' guides: build, test, release, plugins, machines |

## Build and test

```sh
./build.sh                 # bin/nina, with the native Metis runtime (METIS_LANG_DIR: a metis-lang checkout)
./build.sh test ./...      # the Go tests in the same native environment
packaging/tree.sh OPT      # her /opt/nina tree, as a release builds it
```

CI runs the Go tests and the checks that her images are the certified ones on every push. The release workflow
builds `nina-ui` for arm64 and amd64. Her browser and release tests live in
[nina-testing](https://github.com/nina-ai-dev/nina-testing); her catalog's certification lives in
[nina-narratives](https://github.com/nina-ai-dev/nina-narratives).

**Not done yet, honestly:** a new image is taken by a restart of her process, not inside the running one. A task can
call plugin tools directly; those calls are logged as uncovered and get no Metis decision. A shared
proposal-to-receipt journal across providers (who asked, what was decided, what the service accepted) is design, not
code (the rules a plugin's writes keep: [plugin-writing skill, 4a](skills/nina/plugin-writing/GUIDE.md#4a-the-adapter-the-tools-of-its-module)).

License: [GNU GPL v3](LICENSE).
