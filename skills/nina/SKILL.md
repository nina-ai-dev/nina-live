---
name: nina
description: Work on Nina, the voice companion (nina-live persona, her Metis rule domains, plugins, Nina Pocket, the Home Assistant integration) and the machines she runs on. Routes to one sub-skill per task — build and test her (her test suite and its queue of cases, the Android emulator), write a benchmark for one of her domains, change her rules, write her reasoning rules (multi-step members, choice points, recursion in her loop), wire her into a deployment, make a persona (dossier, talking head, wake word), install or update a Pi or desktop, a new machine's configs and plugins, credentials (Gemini, Google, YouTube, Home Assistant, OpenRouter, WhatsApp), and tuning what she hears (noise floor, echo, barge-in, wake word). Use for any of these; read only the sub-skill the task needs.
---

# Nina

One skill, many guides: read this page, pick the sub-skill for the task, and read only its `GUIDE.md` (and the
files it names beside it). Sub-skills are not loaded until you open them.

## Sub-skills

| task | read |
|---|---|
| **Her code** | |
| build, test and pin her (Go binary, composition image, image.golden, fsttm-live pin) | `persona-build/GUIDE.md` |
| add or change a rule domain (.llp, intent.yaml, domain.yaml, its Go host) | `persona-domains/GUIDE.md` |
| her reasoning rules: rules that run on over several steps (a member that keeps its state, the tie, budget in place), a person's answer as a choice point, her models inside the run; no Cartesian rules | `reasoning-rules/GUIDE.md` |
| a new plugin for a new field, ontology first: generic rules over her classes, a provider module, its adapter, its port (no bridges), into her tasks' agent | `plugin-writing/GUIDE.md` |
| how she plugs into a deployment (her two configs, HA client, MCP, panel HTTP/SSE) | `persona-integration/GUIDE.md` |
| test her silently (wake-cycle, event log, screens, clean-up) | `persona-testing/GUIDE.md` |
| **Testing** (claudia's: peers send cases to the queue) | |
| a case to test, the suite (nina-testing, Go tests), its queue (QUEUE.md), running it on a host | `test-suite/GUIDE.md` |
| several agents landing on main together: unit tests only, push in parallel, the integration CI (every main together, certification in it), routing a red to its author | `integration/GUIDE.md` |
| a suite of cases into SITL scenarios against her catalog (map, generator, monitors, baseline, coverage report) | `sitl-catalog/GUIDE.md` |
| a benchmark for one of her domains (matched-pair cases, the proctor desk and its scoring, the catalog reading, the SITL projection, the report) | `benchmark/GUIDE.md` |
| Nina Pocket on the Android emulator: the emulator build, the real-app tests, debugging her there | `test-android/GUIDE.md` |
| **Her personas** | |
| a new persona from an open character: sources and terms, dossier, talking head, wake word, plugin bundle | `persona-heads/GUIDE.md` (scripts/, references/sources.md) |
| **Her machines** | |
| install a Pi 4 or a desktop from scratch | `machine-install/GUIDE.md` |
| update a running machine, recover a failed update | `machine-update/GUIDE.md` |
| a release: freeze, gate, pins, versions, tags, the marketplace, the machines' update and checks | `release/GUIDE.md` |
| Nina for someone new, or a machine with another job: her configs, the plugins (skills) to install, accounts (no roles since 2026-12-19) | `role/GUIDE.md` |
| her screens (her panel's pages: nina-kiosk `ha-ui/www/nina`); Home Assistant's dashboards, retired | `ha-dashboards/GUIDE.md` |
| tune what she hears (floor, echo, person, barge-in, wake threshold; phone or PC) | `sound-tuning/GUIDE.md` (scripts/) |
| **Credentials** (read `credentials/GUIDE.md` first: the rules for every secret) | |
| Gemini API key | `cred-gemini-key/GUIDE.md` |
| Google agenda without Home Assistant | `cred-google/GUIDE.md` |
| Google OAuth for Home Assistant's Google integrations | `cred-ha-google/GUIDE.md` |
| Home Assistant long-lived token | `cred-ha-token/GUIDE.md` |
| OpenRouter backup model | `cred-openrouter/GUIDE.md` |
| WhatsApp linked device | `cred-whatsapp-link/GUIDE.md` |
| YouTube Data API key | `cred-youtube-key/GUIDE.md` |

## Rules for every sub-skill

- Secrets live in files (chmod 600), never in chat, configs, commits, URLs or logs; the person signs in, accepts and
  pays; you never type a password, code or client secret.
- No sound after 22:00; restore volumes and settings you change; cancel test timers; never message real people.
- These repositories are public: no household data, account emails or device identifiers in commits.
- A guide may be older than the code: check the file or command it names before relying on it, and fix the guide
  in nina-live `skills/nina/` when it is wrong.

Related skills, kept by their own repositories: Metis (metis-language, metis-workspace, metis-loop: perotheia
metis-agent), Claudia's films (`claudia`).
