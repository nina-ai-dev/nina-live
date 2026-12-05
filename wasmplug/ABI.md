# Nina's plugin contract (WASM modules)

Status: proposed (the maintainer, 2026-12-05). Not yet implemented; today's modules use the HTTP-shaped contract in
`wasmplug.go` (nina_serve, nina.http with JSON messages, the data folder mounted at /data).

## Why

A plugin's cost in her process is its code: its module compiled (machine code, ~4× the module), the decoded module
wazero keeps on her heap, and that heap's garbage-collector headroom (Go keeps about twice what is live). Tuya with
Go's net/http, TLS and JSON is a 12 MB module and costs her ~110 MB; Go's runtime alone (1.7 MB) costs ~24 MB.
So the frameworks live once, in Nina, and a plugin carries only what is its own: its logic, its strings, its state.

## Rules for a plugin

- **No allocation after start.** Its buffers and state are fixed at start (package-level arrays); its own garbage
  collector is off (`debug.SetGCPercent(-1)` in nina_start), so a stray allocation shows as growing memory.
  Every entry point has a test that counts allocations per call and wants zero. TinyGo `-gc=none` (any heap
  allocation is a link error) where it builds.
- **No goroutines, no sleeping.** Nina calls it; it keeps its own schedule in its state and acts in nina_tick.
- **No frameworks.** No net/http, encoding/json, crypto, os/files, fmt in the module: Nina's facilities below.
  Pure helpers that write into a caller's buffer (strconv.Append*, encoding/hex and base64 Encode) are fine.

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

A negative n (the top bit set) is a failure; its reason is the out text.

### Nina's facilities (module `nina`)

| import | what |
|---|---|
| `http(req, out) → status<<32 \| n` | an HTTP request (TLS, certificates, HTTP/2, timeouts: Nina's). req: `METHOD URL\n` + `Header: value\n`… + `\n` + body. out: the response body. |
| `json(doc, path, out) → n` | a value in a JSON document: path `a.b.3.c`; a string comes unquoted, anything else as its JSON; `path#` is the count of an array or object's members. Missing: failure. |
| `config_get(out) → n` | its settings as it last saved them (bytes it chose; none: 0). Nina keeps them in its data folder, mode 600. |
| `config_set(in) → n` | saves its settings, atomically. |
| `tell(kind, data) → n` | to her: `observe` (data `key\nline`: a line in her world), `event` (data: JSON for her screens). She knows which plugin calls: no token. |
| `md5(in, out16)`, `sha256(in, out32)`, `hmac_sha256(key, in, out32)` | hashes. |
| `aes_gcm_seal(key, nonce, plain, out) → n`, `aes_gcm_open(key, nonce, sealed, out) → n` | AES-GCM (no additional data). |
| `random(out)` | random bytes. |
| `qr(text, out) → n` | a QR code of text, as a PNG data URL (for its card). |
| `log(text)` | a line in her log, under its name. |

Time is WASI's clock. The data folder is no longer mounted: its settings are config_get/config_set.

### MCP

Nina serves MCP for the plugin from `plugin.yaml` (`tools:` name, description, input schema) and calls
`nina_tool`; the plugin has no MCP code.

## Sizes to check

Each plugin's module size and its cost in a Nina-sized process (the wasm-mem probe with 150 MB live), recorded in its
README. Target: Go's floor (~24 MB in her process) with standard Go; a few MB with TinyGo.

## Order

Tuya first, then a second plugin; the guest helpers the two share become the plugin library after that, not before.
