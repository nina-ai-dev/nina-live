# Nina's plugin contract (WASM modules)

Status: agreed (the maintainer, 2026-12-05) and in use: Nina's side is wasmplug (tested: every facility, zero
allocations a call on both sides); Tuya 0.3.0 is the first plugin on it. On Pascal, Nina with Tuya on this contract
runs at ~300 MB (299 → 302 MB over five minutes after start). With the old Tuya (Go's net/http, TLS and JSON inside)
she ran at ~450 MB, and without Tuya at 263–282 MB. The module went from 11.7 MB to 2.4 MB.

## Why

A plugin's cost in her process is its code: its module compiled (machine code, ~4× the module), the decoded module
wazero keeps on her heap, and that heap's garbage-collector headroom (Go keeps about twice what is live). Tuya with
Go's net/http, TLS and JSON is a 12 MB module and costs her ~110 MB; Go's runtime alone (1.7 MB) costs ~24 MB.
So the frameworks live once, in Nina, and a plugin carries only what is its own: its logic, its strings, its state.

## Rules for a plugin

- **Small.** No frameworks in the module: no net/http, encoding/json, crypto, os/files, fmt; Nina's facilities
  below. Small standard packages (strings, strconv, slices, sort, time, errors, unicode/utf8) are fine; check with
  `go list -deps` that fmt, reflect and os stay out: encoding/hex and encoding/base64 bring fmt in (Tuya writes its
  own hex in ten lines).
- **It may allocate, and keeps no growing garbage**: its state is bounded (no caches that grow without end, no
  structures that keep each other alive). Certified per plugin: its module size and its cost in a Nina-sized
  process, after a run of its loop and its calls (the maintainer, 2026-12-05: "we can certify plugin").
- **The calls between them allocate nothing per call**, on either side: requests and answers go through buffers
  made once (the plugin's in- and out-buffers, Nina's call stack); a test counts allocations per call and wants zero.
- **No goroutines, no sleeping.** Nina calls it; it keeps its own schedule in its state and acts in nina_tick.

## Calls between them

Values pass as bytes in the plugin's memory: an input is (pointer, length); an output is (pointer, capacity) of a
plugin buffer, and the call returns its length n ≥ 0, or n < 0 on failure with -n bytes of the reason in the output
buffer. An output that does not fit is a failure ("needs N bytes"), never truncated silently.

### The plugin's exports (Nina calls them)

| export | when | in (its in-buffer) | out |
|---|---|---|---|
| `nina_in(n) → ptr` | before each call below | — | its in-buffer if n fits, else 0 |
| `nina_start() → n` | loaded | — | 0, or failure |
| `nina_tick(now_ms)` | every second | — | — |
| `nina_tool(nlen, alen) → ptr<<32 \| n` | her task calls one of its tools | name, then the arguments' JSON | the result text |
| `nina_ui(n) → ptr<<32 \| n` | its card calls `/ui/…` | `METHOD /path\n` + body | `STATUS\n` + body |
|  | Nina calls one of its routes: `/nina/answer` (her quiet task's answer to its `plugin_task`: `{"id", "text", "error"}`) and, for a channel plugin (`channel: whatsapp`), `/whatsapp/…` (her settings: `info`, `link`, `unlink`, `refresh`, `show`, `shown`) | the same, the path as it is | the same |

A negative n (the top bit set) is a failure; its reason is the out text. Only Nina's own calls reach its routes: a
card's `plugin_call` reaches its `/ui/…` alone, so a card cannot forge her answer or her settings' calls.

### Nina's facilities (module `nina`)

| import | what |
|---|---|
| `http(req, out) → status<<32 \| n` | an HTTP request (TLS, certificates, HTTP/2, timeouts: Nina's). req: `METHOD URL\n` + `Header: value\n`… + `\n` + body. out: the response body. |
| `json(doc, path, out) → n` | a value in a JSON document: path `a.b.3.c`; a string comes unquoted, anything else as its JSON; `path#` is the count of an array or object's members. Missing: failure. |
| `config_get(out) → n` | its settings as it last saved them (bytes it chose; none: 0). Nina keeps them in its data folder, mode 600. |
| `config_set(in) → n` | saves its settings, atomically. |
| `tell(action, arg, out) → n` | to her plugin actions: `observe` (`{"key", "line"}`: a line in her world), `plugin_event` (`{"kind", "data"}`: her screens), … (arg a JSON object). Nina adds who it is (its generation's token, which the module never sees); her refusal is in out. |
| `md5(in, out16)`, `sha256(in, out32)`, `hmac_sha256(key, in, out32)` | hashes. |
| `aes_gcm_seal(key, nonce, plain, out) → n`, `aes_gcm_open(key, nonce, sealed, out) → n` | AES-GCM (no additional data). |
| `random(out)` | random bytes. |
| `qr(text, out) → n` | a QR code of text, as a PNG data URL (for its card). |
| `log(text)` | a line in her log, under its name. |
| `mcp(req, out) → n` | a tool on another MCP server, through her MCP client (its JSON-RPC, a session per server opened once and again when the server forgets it, answers as JSON or one SSE event). req: `URL TOOL\n` + `Header: value\n`… (its `Authorization`) + `\n` + the arguments' JSON; the header `Mcp-Form: stateless` (hers, not sent) asks for the stateless form (protocol 2026-07-28, as Gmail's server speaks it: no session, her client and its form elicitation declared in `_meta`, the call named in its headers). out: the tool's structured result, else its text. The tool's error answer, or a server asking the person to confirm (its questions), is a failure with its words. Nina says she is `nina` to every server. |
| `data_get(name, out) → n`, `data_set(name, in) → n` | a file of its own in its data folder (a plain name: letters, digits, `.`, `-`, `_`; mode 600, written atomically); 0 from data_get when there is none yet. For files another tool writes there (Google's sign-in, `google-token.json`). |
| `http_relay(from, to, out) → status<<32 \| n` | from's answer (a 2xx) becomes to's body, streamed through Nina: a photo from one service into another, never in the module's memory. Both as `http`'s req (to's body empty); out: to's answer. |
| `clock(out) → n` | her local time and its zone's name: `2026-12-05T16:30:00+02:00 Europe/Bucharest` (a module's WASI clock is UTC and it has no zone data). |
| `home(query, out) → n` | a question about her home, its answer's JSON: `rooms` (`[{slot, name, words, temperature, humidity}]`: her home's rooms, with what her world knows of each now) or `entry ID` (her world's entry: kind, name, the place it is in, its variables). |
| `host(query, out) → n` | the machine she runs on, read only. `temperature`: `{"celsius": the warmest sensor, "zones": [{"name", "celsius"}]}` (the kernel's thermal zones and hardware monitors: a Pi's cpu-thermal, a PC's coretemp); refused where the machine shows none. |
| `near(query, out) → n` | a paired Nina Pocket near (docs/design/near-phone.md). `sightings` (or empty): `{"sightings": [{"code": hex, "rssi": dBm, "age": s}], "error": why the scan does not run}`, the advertisements of service `2d07c32c-f665-4345-aae8-1494b8abeaf2` heard in the last two minutes, nearest first. Only those: no address, name or other device. The machine scans (BlueZ) from the first call on; the plugin matches each code with its keys (`hmac_sha256`). |

Time is WASI's clock. The data folder is no longer mounted: its settings are config_get/config_set.

### MCP

Nina serves MCP for the plugin from `plugin.yaml` and calls `nina_tool`; the plugin has no MCP code:

```yaml
module:
  wasm: nina-tuya.wasm
  mcp: true
  tools:
    - {name: tuya_sensors, description: "…", input_schema: {type: object}}
```

## Sizes to check

Each plugin's module size and its cost in a Nina-sized process (the wasm-mem probe with 150 MB live), recorded in its
README. Target: near Go's floor (~24 MB in her process for a 1.7 MB module).

## Order

Tuya first, then a second plugin; the guest helpers the two share become the plugin library after that, not before.
