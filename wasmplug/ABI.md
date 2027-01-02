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
|  | Nina calls one of its routes: `/nina/answer` (her quiet task's answer to its `plugin_task`: `{"id", "text", "error"}`) and, for a channel plugin (`channel: NAME`), `/NAME/…` (WhatsApp's: her settings' `info`, `link`, `unlink`, `refresh`, `show`, `shown`) and her channel layer's `/chat/send` (`{"chat", "text", "reply_to"}` → `{"id"}`: her answer sent) and `/chat/typing` (`{"chat"}`) | the same, the path as it is | the same |
| `nina_recv(id, kind, n) → ptr<<32 \| n` | optional: an event on one of its sockets (`sock_open`), or the end of one of its requests (`http_start`), under the same lock as its other calls | the event's bytes: kind 1 open (with Noise: our ephemeral public key, 32 bytes), 2 a frame (a node's JSON with a codec, else its bytes), 3 closed by the other side or the network (why), 4 refused (why: "needs N bytes" when larger than its in-buffer or 256 KB; a socket stays open), 5 a request's answer (`STATUS\n` + its body), 6 a request failed (why: the network, its wait; never its URL), 7 an audio event (id 0; `audio`) | a socket's: bytes sent on it at once as a frame (usually none); a request's: ignored |

A negative n (the top bit set) is a failure; its reason is the out text. Only Nina's own calls reach its routes: a
card's `plugin_call` reaches its `/ui/…` alone, so a card cannot forge her answer or her settings' calls.

### Nina's facilities (module `nina`)

| import | what |
|---|---|
| `http(req, out) → status<<32 \| n` | an HTTP request (TLS, certificates, HTTP/2, timeouts: Nina's). req: `METHOD URL\n` + `Header: value\n`… + `\n` + body. out: the response body. The header `Nina-Body-File: NAME` (hers, not sent) takes its data file NAME into the body: the base64 of it in place of the body's `{{file}}`, else the file as the body (a camera's still to a model, never in the module's memory). The header `Nina-Timeout: SECONDS` (hers, not sent) waits at most that long, within her own limit. |
| `json(doc, path, out) → n` | a value in a JSON document: path `a.b.3.c`; a string comes unquoted, anything else as its JSON; `path#` is the count of an array or object's members. Missing: failure. |
| `config_get(out) → n` | its settings as it last saved them (bytes it chose; none: 0). Nina keeps them in its data folder, mode 600. |
| `config_set(in) → n` | saves its settings, atomically. |
| `tell(action, arg, out) → n` | to her plugin actions: `observe` (`{"key", "line"}`: a line in her world), `plugin_event` (`{"kind", "data"}`: her screens), `plugin_health` (`{"link": "well"\|"unset"\|"unsigned"\|"unreachable"\|"refused", "why", "fix"}`: its own self-check, told when it changes: her world, her rules' `plugin(P, K)`, the person; docs/design/plugin-health.md), … (arg a JSON object). Nina adds who it is (its generation's token, which the module never sees); her refusal is in out. |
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
| `host(query, out) → n` | the machine she runs on, read only. `temperature`: `{"celsius": the warmest sensor, "zones": [{"name", "celsius"}]}` (the kernel's thermal zones and hardware monitors: a Pi's cpu-thermal, a PC's coretemp); refused where the machine shows none. `keep running WHY`: the app she runs in kept running until `keep running off` (or the plugin's close): on a phone, her foreground service "Nina is setting up" and a wake lock (at most 15 minutes), so that Android does not freeze her while the person is in another app (a link typed in WhatsApp on the same phone); answers `held`, `released`, or `not needed here` (a desktop). `stay running WHY` (e.g. `WhatsApp`): kept running with no time limit, for as long as its channel is linked, until `stay running off` or its close: on a phone a foreground service "Nina is online" (remoteMessaging) while any plugin holds it; answers `online`, `released`, or `not needed here`. `scan TYPE` (a DNS-SD service type, e.g. `_prana._tcp`): starts a look of 8 s on the local network unless one goes on, and answers `{"type", "scanning", "found": [{"name", "host", "address", "port", "txt": {k: v}}], "error"}`, what it found so far; `scanned TYPE` the same without starting one (a card asks it while the look goes on). Only services of that type reach the plugin. A desktop or a Pi asks mDNS itself (legacy unicast: nothing joins a group or competes with Avahi); a phone's app looks (Android's NsdManager, Wi-Fi's multicast lock held only while it looks, the network's permission asked when a plugin first scans, never at the app's start). A Nina before it refuses the query in words (`host: it answers …`), so a plugin keeps its add-by-address. `camera`: the device's motion watch, `{"here", "present", "seen_at", "changed_at"}` (unix ms; `here` false where the machine has none for plugins); `camera shot FILE`: a still (JPEG) taken now into its data file FILE, `{"file", "bytes", "width", "height"}`; `camera keep FILE NEW`: its file renamed (a still kept); `camera drop FILE`: removed; `camera show FILE`: shown on her screens (copied as `/plugin-shown/NAME.jpg`, her household's screens only, never in her events or log), `camera show` alone: taken away (wasmplug/camera.go; Nina Pocket's front camera). |
| `near(query, out) → n` | a paired Nina Pocket near (docs/design/near-phone.md). `sightings` (or empty): `{"sightings": [{"code": hex, "rssi": dBm, "age": s}], "error": why the scan does not run}`, the advertisements of service `2d07c32c-f665-4345-aae8-1494b8abeaf2` heard in the last two minutes, nearest first. Only those: no address, name or other device. The machine scans (BlueZ) from the first call on; the plugin matches each code with its keys (`hmac_sha256`). |
| `taste(req, out) → n` | her taste (the semantic world's taste model, Nina's): `register {"id", "kind", "name", "ref", "tags"}` an item, `prefer {"id", "part", "mood", "delta"}` what the person kept (+) or skipped (−), `select {"kind", "tags", "part", "mood", "exclude"}` what to offer now: `{"id", "p", "match", "explored"}`, none: the failure "none". Her world's taste once her world is open (what a rule host linked into her process had), else one of the plugin's own in memory. For a rule package's host in a plugin (Home Assistant's glow). |
| `audio(op, arg, out) → n` | the car's audio focus (s-5a657c06; the plugin host's client of the audio service, `pluginhost/ivxaudio`): `focus` asks to play on the service its plugin.yaml names (out `{"state": "granted"\|"waiting"\|"delayed"\|"denied"}`), `release`, `intent playing\|paused\|stopped\|source_changed`, `state` (`{"held", "state"}`). The service's decisions come to `nina_recv(0, 7, n)`: `{"event": "granted"\|"delayed"\|"denied"\|"ducked"\|"paused"\|"resumed"\|"lost"\|"revoked", "on" (ducked), "resume" (resumed), "why" (lost, revoked)}`. On `paused` a live stream stops, on `resumed` with `resume` true it starts again; on `lost` and `revoked` it stops. Who the module is comes from its process, never its word; refused where the host has no audio service ("no audio service here"). |
| `token(name, out) → n` | an access token of a sign-in Nina holds (`google`; `google renew`: a new one, the service refused the last; `google project`: the project its calls count on, Google's `x-goog-user-project`, her setup's tasks project, 0 bytes when none is known), for a plugin whose plugin.yaml names it (`module: signin: [google]`). `gemini`: her Gemini API key (her voice's, else her tasks' on Google), for a plugin that names `signin: [gemini]`; `NAME models`: its models in order, comma-separated (Gemini's: her tasks' model, then their fallbacks), 0 bytes when none is known. Its refresh token, its OAuth client's secret and a phone's own sign-in (Google Play services) stay in Nina; that plugin's `data_get` refuses the sign-in's file (`google-token.json`). Refused: why in her words ("not signed in to Google"), never a secret. |

### The messaging layer's facilities (module `nina`; docs/design/messaging-layer.md)

Generic: what a channel's pairing, Noise channel and Signal sessions are built of (Nina's `wire/`), with nothing of
WhatsApp's in Nina: labels, iteration counts and layouts are the module's parameters. Each allocates nothing a call on
her side once warm (tested through the boundary): her primitives' state is made once per plugin, a held key is read
once, and the store passes bytes to SQLite through a buffer made once.

| import | what |
|---|---|
| `hkdf_sha256(salt, ikm, info, out) → n` | HKDF-SHA256 (RFC 5869): out filled, its capacity the length asked (at most 8160). |
| `pbkdf2_sha256(pass, salt, iterations, out) → n` | PBKDF2-HMAC-SHA256: out filled. On Nina's CPU, not the module's (linking by code: 2<<16 iterations). |
| `aes_gcm_seal_ad(key, nonce, plain, ad, out) → n`, `aes_gcm_open_ad(key, nonce, sealed, ad, out) → n` | AES-GCM with additional data (a 12-byte nonce, a 16-byte tag after the text); open fails when it does not authenticate. |
| `aes_cbc_encrypt(key, iv, plain, out) → n`, `aes_cbc_decrypt(key, iv, sealed, out) → n` | AES-CBC with PKCS#7 padding. |
| `aes_ctr(key, iv, in, out) → n` | AES-CTR (the 16-byte counter block big-endian, as Go's): the same both ways. |
| `inflate(in, out) → n` | a zlib stream (RFC 1950), decompressed; one larger than out is a failure ("needs …"), never cut. |
| `key_new(name, out) → 32` | a new curve25519 key pair held by Nina under name (`a-z 0-9 . - _`, at most 64), replacing one there: its public key. Its private key never enters the module. |
| `key_public(name, out) → 32` | a held key's public key. |
| `key_del(name) → 0` | the key forgotten (-1: refused, her log says why). |
| `x25519(name, peer, out) → 32` | X25519 (RFC 7748) of a held key and a peer's public key (a low-order peer: a failure). |
| `xeddsa_sign(name, msg, out) → 64` | a held key's signature of msg, as libsignal makes them (Curve25519 keys signing as Ed25519). |
| `xeddsa_verify(pub, msg, sig) → 1 \| 0` | sig is pub's signature of msg. |
| `kv_get(key, out) → n` | its value under key; none: the failure "none". |
| `kv_set(key, value) → 0` | kept under key (replacing), atomically; -1 failed, -2 refused: past its store's limits (her log says which). |
| `kv_del(key) → 0` | removed (none: 0 too). |
| `kv_scan(prefix, from, flags, out) → n` | the entries whose keys start with prefix, in key order, after the key from (exclusive; empty: from the start), as `klen(4, big-endian) key vlen(4) value`, as many as fit. flags: bit 0 descending; bits 8-23 at most that many (0: as many as fit). When not even the first fits: "needs N bytes". |

| `sock_open(spec, out) → id` | a socket, connecting in the background: its events come to `nina_recv` (the module must export it), the first open or closed. spec: `URL\n` (ws:// or wss://) + `Header: value\n`… + `\n` + options a line each: `Frame: len24` (a 3-byte length before each frame; else a websocket message each), `Intro: <hex>` (said once before the first frame), `Noise: XX_25519_AESGCM_SHA256` with `Noise-Key: <held key>` (its static key), `Noise-Variant: whatsapp | standard` (whatsapp, the default: message 1's empty payload not hashed, as WhatsApp's servers; standard: as the Noise specification, rev. 34), `Noise-Variant: whatsapp | standard` (whatsapp, the default: message 1's empty payload not hashed, as WhatsApp's servers; standard: as the Noise specification, rev. 34) and `Prologue: <hex>`, `Codec: wa-binary \| xml \| raw` (its frames as nodes' JSON, once its channel is open), `Text: yes` (a raw socket's messages as text frames, each UTF-8: Home Assistant's websocket API closes on a binary one). **Or a service its plugin.yaml names** (`system.services`): spec `service://NAME\n\nFrame: line\n` (no headers; `Pull: yes` as for any socket), a plain stream whose frames are lines: each line up to `\n` is one frame (without it, at most 64 KB), and a `sock_send` is one line (its `\n` added; a payload with a newline of its own is refused). Or `Frame: len24` instead of line: its frames bytes with a 3-byte length before each, as a websocket's with `Frame: len24`, `Max-Frame: N` (64 to 1 MiB: a frame on the wire longer than N closes the socket before it is read, and a send longer is refused; a link where nothing may hold up the next frame), and then `Noise: XX_25519_AESGCM_SHA256` with `Noise-Key`, `Noise-Variant` and `Prologue` may seal it: the same handshake (`noise_hello`, `noise_finish`) and every frame after it sealed, on the plain stream (a cable, a local service) with no websocket framing. Noise on a line's stream is refused (sealed frames are bytes). Where NAME is (`tcp://host:port`, `unix:///path`) is the deployment's (wasmplug `Config.Services`: her setting on a host, the image's table in the car): a module names a service, never an address (on Nina, each service its plugin.yaml names is placed at `app://NAME`: a stream the app she runs in opens, Nina Pocket's USB accessory whose model is NAME; wasmplug appstream.go; a device's `~/.config/nina/services.yaml`, name → `tcp://…` or `unix://…`, places one elsewhere, a developer's adb reverse), so `tcp://` and `unix://` from a module are refused, local or not; a name not placed here is refused in words; a service not there closes with `not reached`, never its address (mpd's line protocol: the radio, s-5a657c06). At most 4 open, websockets and services together. |
| `sock_recv(id, wait_ms, out) → kind<<32 \| n` | the next event of a socket opened with the option `Pull: yes` (Nina's, among its options): its events are not pushed to `nina_recv` but taken here, in the module's own call, waiting at most wait_ms (≤ 60 s): kind 1 open, 2 a frame, 3 closed (why: the socket is gone), 4 refused (why). Negative: a failure, `timeout`, or `needs N bytes` (the event larger than out: dropped). For an exchange inside one call (a tool that asks a server over a websocket and answers with what it said: Home Assistant's registries); a pulled socket needs no `nina_recv`. Its events are copied into a queue of its own (it allocates: an exchange is rare, a stream is pushed). |
| `sock_send(id, payload) → n` | a frame queued (never blocking; at most 64 KB): a node's JSON with a codec (its channel open), else bytes; -1 closed (or no such socket), -2 refused (too large, not a node, its queue full: her log says why). |
| `sock_close(id) → 0` | closed (its queued frames first); no event follows. |
| `noise_hello(id, hello, out) → n` | the handshake's second message, read: hello is the responder's ephemeral key (32), its static key sealed (48) and its payload sealed; out: its static key (32) and its payload (a certificate the module checks: `xeddsa_verify`). |
| `noise_finish(id, payload, out) → n` | our static key sealed (48) and payload sealed, for the handshake's last message. The next frame the module sends is that message, as it is; every frame after it is encrypted, both ways. |
| `node_decode(codec, in, out) → n`, `node_encode(codec, json, out) → n` | a node between its JSON form (`{"tag", "attrs": {…}, "content": [nodes] \| {"b64": …} \| "text"}`, a JID as text, `@server` for one without a user) and `wa-binary` (a frame, its flags byte first; a compressed one is inflated) or `xml`. A socket with a `Codec:` does this itself. |
| `proto_schema(fdset, out) → n` | a FileDescriptorSet's files (`protoc --descriptor_set_out --include_imports`) added to its schemas: how many (a file there already is kept). Its schemas are its own. |
| `proto_decode(type, bytes, out) → n`, `proto_encode(type, json, out) → n` | a message of a type of its schemas (its full name) between its wire form and protojson's JSON (lowerCamelCase names, 64-bit integers as strings, bytes as base64, enums by name; unknown fields refused; the well-known types as plain messages; files of syntax `editions` refused). Nina's own transcoder from the schema's descriptors: allocates nothing a call. |

| `signal_identity(out) → 36` | its Signal identity's public key (32) and registration id (4, big-endian), made at the first call (its private key: the held key `signal.identity`, which `xeddsa_sign` may use). |
| `signal_prekeys(count, out) → n` | count new one-time prekeys (at most 1000; ids counting on, past 2^24-1 from 1) and its signed prekey, as JSON: `{"signed": {"id", "pub", "sig"}, "prekeys": [{"id", "pub"}…]}`, base64. |
| `signal_bundle(addr, bundle, out) → 0` | a session begun with a device (`name:device`) from its keys as its server gives them: `{"reg", "identity", "signed": {"id", "pub", "sig"}, "prekey": {"id", "pub"}}` (base64; keys of 32 bytes, or 33 with their type byte 5; prekey optional). |
| `signal_encrypt(addr, plain, out) → type<<32 \| n` | plain sealed for a device: type 2 in its session, 3 its first (with our keys). Negative: a failure, -n bytes of its reason in out. |
| `signal_decrypt(addr, type, sealed, out) → n` | a device's message opened. Its identity changed: a failure beginning `untrusted:` (then `signal_forget` and again: the new identity is taken, as whatsmeow does). |
| `signal_group_key(group, sender, out) → n` | our sender key distribution message for a group (sender: our own address; made at the first call). |
| `signal_group_process(group, sender, skdm, out) → 0` | a sender's distribution message kept. |
| `signal_group_encrypt(group, sender, plain, out) → n`, `signal_group_decrypt(group, sender, sealed, out) → n` | a group message sealed with our sender key (signed), or a sender's opened. |
| `signal_forget(addr, out) → 0` | a device's session and identity forgotten. |
| `signal_import(out) → n` | an older store's records taken over from `wire-import.jsonl` in its data folder (JSON lines: wire/signal/import.go; whatsmeow's tables give them as they are), how many; the file removed once all are taken (none: 0). Its private keys never pass through the module, which cannot read or write that file. |
| `signal_reset(out) → 0` | its whole Signal store forgotten: identity (`signal.identity`), registration id, prekeys, every device's session, identity and sender key; a new identity at the next call (a channel unlinked and linked anew, whose peers' sessions were with the device that is gone). Its other held keys and its `kv` stay. |

The Signal calls allocate on her side (libsignal's records are protobuf); a module's messages are few a minute.
Records are libsignal's, byte for byte what whatsmeow keeps (tests: wire/signal against plain libsignal both ways,
an imported store carrying on).

A socket's frames, read, opened and decoded into JSON and pushed through `nina_recv`, allocate nothing on her side
once warm (tested through the boundary); so do `sock_send`, the codec's calls and protobuf's. Linking by phone-number code over
a socket: open it, complete the handshake, then WAIT for the server's first node (a login's pair-device) before
asking for the code (the maintainer's lesson, 2026-12-08: asked earlier, the link fails); the login's socket closes
after ~160 s, so the code must be asked for and shown within it (wasmplug/socket_test.go drives exactly this).

Held keys: names beginning `signal.` are the Signal store's own: a module may use them (`x25519`, `xeddsa_sign`,
`key_public`: its device signature at pairing is its Signal identity's) but not make or delete them.

Its store: one SQLite file per plugin in its data folder (`wire.db`, mode 600), ordered bytes to bytes. Its limits: a
key ≤ 512 bytes, a value ≤ 64 KB, 100,000 entries and 64 MB in all (its messages are bounded by the module: 200 a
chat, 30 days). Nina's own records (its held keys, its Signal sessions) are in the same file in a space the module
can neither read nor write; nor can it reach the file itself (`data_get` and `data_set` refuse `wire.*` and `wire-*`).

Linking by phone-number code (WhatsApp's 8-character code) is done by a module with these: `key_new` an ephemeral
key, `random` the code, `pbkdf2_sha256` and `aes_ctr` to wrap and unwrap the two ephemeral keys, `x25519` with the
ephemeral key and with `signal.identity`, `hkdf_sha256` and `aes_gcm_seal_ad` for the key bundle, `hkdf_sha256` the
ADV secret, `key_del` the ephemeral key (tested against the phone's side in Go: wasmplug/wire_test.go).

An input's length and an output's capacity are i32s: Nina reads only their low 32 bits (wazero may leave garbage
above them).

Time is WASI's clock. The data folder is no longer mounted: its settings are config_get/config_set.

### Asynchronous HTTP and channels (docs/design/channels.md)

| import | what |
|---|---|
| `http_start(req, out) → id` | `http`'s request sent in the background, returning at once: a request that waits (a long poll: Telegram's getUpdates holds it up to 50 s) never holds the module's lock. Its end comes to `nina_recv(id, kind, n)`: kind 5 `STATUS\n` + body, 6 a failure (its reason without the URL, which may carry a secret), 4 refused ("needs N bytes": larger than its in-buffer; or its body past 256 KB). The header `Nina-Timeout: S` (hers, not sent; 1 to 300 s, default 30) bounds it. At most 4 under way; its ids are counted with its sockets'. The module must export `nina_recv`. |
| `http_cancel(id) → 0` | the request abandoned: no event follows (none such: 0 too). |
| `chat_in(msg, out) → n` | a message its channel received, to her channel layer (`chat/`; only for a plugin whose plugin.yaml says `channel:`): its JSON `{"chat", "chat_name", "kind": "direct" \| "group", "id", "sender", "from", "text", "type", "at", "reply_to", "reply_to_her", "mentions_her", "bot"}` (ids 1–128 printable bytes, `at` Unix seconds, unknown fields refused). She keeps it, shows it and answers it as her settings for the channel say; out her word: `answering`, `kept`, or `kept: ` and why not (`not approved`, `throttled (…)`). Her answer comes back to its `/chat/send`. |

A request's end delivered to `nina_recv` allocates nothing on her side once warm (its head and reason in arrays of
its own, its body in a buffer kept across requests; tested); the request itself allocates as `http`'s does.
`chat_in` allocates on her side (each message is parsed and kept: a channel's messages are a few a minute).

### MCP

Nina serves MCP for the plugin from `plugin.yaml` and calls `nina_tool`; the plugin has no MCP code:

```yaml
module:
  wasm: nina-tuya.wasm
  mcp: true
  tools:
    - {name: tuya_sensors, description: "…", input_schema: {type: object}}
```

Each tool is her tasks'. Two marks make one her voice's own too, called in her turn with its answer awaited there:

- `read: true`: it only reads (app/pluginreads.go); no rule is asked.
- `voice: true`: a deed she makes herself ("please take my picture"), with no task: her rules judge it first by its
  `ontology.yaml` tie, as a task's call, and her gate takes it as the person's request. Keep it quick: she is silent
  while it runs.

A third says how often one wish may call it, for her voice and her tasks alike; no rule is asked about it:

- `once: true`: one wish, one call (a photo). A further call for the same wish is not made: it is given the first one's
  answer. A first that was refused or failed leaves the wish open. With none said it may be called again (a search).

## Sizes to check

Each plugin's module size and its cost in a Nina-sized process (the wasm-mem probe with 150 MB live), recorded in its
README. Target: near Go's floor (~24 MB in her process for a 1.7 MB module).

## Order

Tuya first, then a second plugin; the guest helpers the two share become the plugin library after that, not before.
