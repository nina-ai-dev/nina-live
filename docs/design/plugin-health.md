# Plugin health: every plugin's state in her world, told to the model, the person and her rules

Status: design (nina-controller, 2026-12-11). Done: step 1 (metis-worlds 51eba8a; c2c051d, a room's thermometer
too), step 2's first part (the supervisor's states as `module`, `tell("plugin_health")` as `link`, her log, the
person told once each way: core/pluginhealth.go), and step 4's refusal (metis-worlds 7828c64; below). Not yet:
`nina_health`, discovery's unreached provider, the HTTP fallback, the market card's words, steps 3, 5 (claudia's
live cases: done for the lines, the news and the module), 6. No map-wide provider: an entry with no source is
nobody's; Home Assistant is out of the providers' reasoning during development (the user, 2026-12-11: the
ventilation is Prana's, no double layering). The user (2026-12-11): "plugin self-check and a
health port directed to the model: the person, the director, everybody knows the state of the plugin. If Tuya is not
logged in, or a source is not present, this should be relayed. Sensor state should be reflected in the semantic world,
and plugin state and bridge also." It goes with design/ontology/sensing-and-query.md (claudia): a plugin brings the
sensor, its bridge into the world and its rules, and the world pushes what changed.

## What there is today

| layer | where | who knows |
|---|---|---|
| the module (process) | `app/supervisor.go`: `PluginStatus.State` starting, ready, restarting, failed, stopping, stopped, with its last error | her market's card only |
| its link (signed in? its service reachable?) | inside the plugin; a failure shows as a failed tool call or a refusal | nobody: a lapsed Tuya sign-in is a light that "does not answer" |
| its bridge (its readings into the world) | `home_event` from the plugin; the world's single `feedUp` flag (`FeedDown`: Home Assistant's, from when it was the one feed) | the world, for every device at once |
| a source (a device, a sensor) | per device: `reach` (odds) and `absent` in the world; "does not answer: its last reading may be old" | the model, as a line |
| her own services (models) | `Strain` in the world: a categorical per source on her own entry, the `strain(S, K)` port, phrases, decay | the model, her rules, her screens |

So: the source layer exists, and her own services are a worked example. The plugin, its link and its bridge are not
in the world at all, and the world has one feed where there are now several providers.

## The design: a plugin is an entry in her world

Each plugin is an entry of its own (kind `plugin`, ID `plugin_<name>`). It has two variables, both categorical and
both outright (no decay: a lapsed sign-in stays lapsed until evidence says otherwise):

| variable | values | evidence from | what each says |
|---|---|---|---|
| `module` | running, starting, failed, stopped | the host (its supervisor) | its code runs, is (re)starting, failed to start or crashed (why: the error), was stopped |
| `link` | well, unset, unsigned, unreachable, refused, unknown | the plugin's own self-check (pushed), the host's fallback inference | its account and service work; it was never set up (unset: no account or key given yet: no fault and no news, its devices away, its Settings card says what to add); it needs a sign-in again (unsigned: Tuya's login lapsed or was refused); its service cannot be reached (cloud down, no network); its service refuses it (quota, permissions); unknown while its module is not running |

Each device entry carries its provider (`provider` attribute, from the map's `source`, which `mergeHome` already
writes). Then:

- **The bridge is per provider.** The world's single `feedUp` becomes one per provider. While a provider's module is
  not running or its link is not well, its devices are feed-down: their beliefs decay (`Half`), and their lines say
  why ("study light: off, likely, but its plugin Tuya is not signed in"). Other providers' devices are untouched.
- **A silent bridge is the world's to see.** A plugin may declare how often its readings come (`reads_every:` in
  plugin.yaml). If none comes for a few periods, the world, on its own clock, takes that as evidence of
  `link=unreachable` ("no reading for 12 min"). It is weak evidence (unsure), never louder than the plugin's own word.
- **A source not present** stays per device, as today (`reach`, `absent`). The plugin may also name it in its health
  report ("the bedroom unit was not found on the network"), and that becomes the device's `absent` with its words.

**Port:** `plugin(P, K)`, the probability that plugin P is in state K, for K in {starting, failed, stopped, unset, unsigned,
unreachable, refused}. A well plugin has no atom. It goes through the quantized board like every port: a change past
a level is pushed (the sensing port), never polled.

**Phrase:** "the Tuya plugin: not signed in (its words: the token was refused); fix: sign in again on her Settings,
Tuya". The words and the fix are the plugin's own (`Source.Ref`), kept as given.

## Who is told, and how

| who | how | when |
|---|---|---|
| the model | the world's lines in HOME now (and `home_read`): the plugin's line, and each of its devices' lines with the reason | every request while it stands; changed lines only (the port) |
| her rules (the director) | `plugin(P, K)` atoms through the sensing port | the beat after it changes |
| the person | news, said once on a change to not-well and once on the way back ("Tuya works again"): one keyed note per plugin (claudia's `keepNote`: coalesced, kept while her voice is down, said in the digest); her screens: the market card shows the world's words, the fix and since when, and a banner while it stands | on the change |
| everybody else (log, explain, a peer) | the world's own events (`plugin` stream) and `explain` of the plugin's entry | always |

**Her rules, with the atom:**
- A deed on a device whose provider is not well is refused at once, with the reason. It is not tried, failed, and
  turned into a surprise. Done: a down plugin's device is not ok (State, and the `reachable` port), so her rules'
  own refusals (`on_missing` and the like, over `light_missing`, `unit_missing`) refuse it; their sentence says "it
  does not answer", and the host adds the world's words by the device's key (`Home.Unwell`, from the bindings of the
  rule that refused): "(study light, its plugin tuya: not signed in: it needs a sign-in (… sign in again on her
  Settings, Tuya).)". A rule cannot name the plugin itself: plugins are installed at run time, past the grounding.
- A device that does not answer while its provider is unwell is explained by the provider, not taken as news of the
  device.
- `wakes:` marks the change to not-well as salient (sensing-and-query step 5).

## The plugin's side (the ABI)

- **Push: `tell("plugin_health", {...})`**
  - The JSON: `{"link": "well|unset|unsigned|unreachable|refused", "why": "…", "fix": "…"}` (`sources: [{"entity", "state":
    "present|absent", "why"}]`, a source's own absence, is step 3's).
  - The plugin sends it when its own state changes: a token refresh failed, a 401 from its cloud, its hub not found,
    and back.
  - Nina adds who it is, as for every `tell`.
- **On demand: the optional export `nina_health() → n`.** It returns the same JSON, from a self-check the plugin runs
  when asked (her Settings' Test, her start). A plugin without it is judged by its pushes and the host's fallback.
- **The host's fallback, for a plugin that says nothing:**
  - its HTTP calls answered 401/403 several times in a row are a hint of `unsigned`/`refused`;
  - its HTTP calls failing on the network are a hint of `unreachable`;
  - both are weak and unsure, as a strain's first error is.
  - Its MCP home tools failing at discovery is `unreachable` (`reached=false` today).

## Steps (each with tests)

1. **World** (metis-worlds semantic-world/home):
   - plugin entries, `module` and `link`, events `plugin {ID, Var, Value, Ref}`;
   - the devices' `provider`, a feed per provider;
   - the `plugin(P, K)` port and its phrases.
   - Tests: Tuya unsigned makes its devices feed-down and leaves the others' alone; back to well; a stopped module
     makes its link unknown; CONTROL: a world with no plugin events is unchanged (same hash).
2. **Host** (nina-live):
   - the supervisor's states → `module`;
   - discovery's unreached provider → `link=unreachable`;
   - `tell("health")`, `nina_health` at start and on her Settings' Test;
   - the HTTP fallback;
   - the market card shows the world's words;
   - news on a change, one keyed note per plugin.
   - Tests: a fake plugin's push reaches the world's line, the HOME line and her news; a crash shows as failed, then
     running.
3. **Plugins** (nina-plugins): Tuya (a lapsed sign-in → unsigned, its fix), Prana (a unit not found → absent),
   Home Assistant (refused, unreachable), household.
4. **Rules** (nina-narratives ontology and link):
   - the `plugin(P, K)` atom;
   - the refusal of a deed on an unwell provider's device;
   - the explanation of a silent device;
   - `wakes:`.
5. **Live** (claudia's suite): Tuya signed out on a harness, and her line, news and refusal; a module killed, and
   failed, then running.
6. **Silence:** `reads_every:` and the world's own watch of a provider's readings.
