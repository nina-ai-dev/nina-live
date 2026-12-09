# Her messaging layer: WhatsApp (and next Messenger) as small WASM modules

Status: decided (the maintainer, 2026-12-08), built in steps. Nina's side (steps 1–6 below) is in nina-live: the
generic layer in `wire/`, exposed to modules by `wasmplug` (its facilities in `wasmplug/ABI.md`). The WhatsApp module
itself (steps 7–10) is the communication plugin's. A Messenger plugin on the same layer comes next (step 11).
Since 2026-12-08 her side of every channel (whom she answers, throttling, kept messages, her answers, the read tool,
her screens) is Nina's too, in `chat/` (docs/design/channels.md): the WhatsApp module carries only WhatsApp's
transport, as the Telegram plugin does; §2.2 and steps 7–8 below say what changed.

Markers: **[fact]** read in code or measured; **[guess]** an estimate not checked.

## 0. In one paragraph

whatsmeow cannot run in a module as it is, and it should not: it does not compile for wasip1, with a patch it is a
26 MB module, and it is built on goroutines that wait on each other, which do not run between Nina's calls into a
module (measured, §3.3). So the plugin splits in two. **Nina** gets one generic communication layer, `wire/`: a
websocket with framing and a Noise channel; the binary-node (XMPP-style) codec, with an XML codec beside it and
protobuf from schemas the module supplies, as one communication layer; Signal-protocol sessions with their keys held
by Nina; a key-value store; the crypto primitives. **The module** keeps what is WhatsApp's: the URLs and Origin, the
login payload and the handshake messages' schema, pairing (QR and code), the IQ conversations and the message
semantics, rewritten as a tick- and event-driven state machine; her side (answers, throttling, the screens, the read
tool, kept messages) is Nina's channel layer (`chat/`, docs/design/channels.md). Measured, the parts moved to the host grow Nina on Android by about 2.8 MB (§3.4; the built layer's own
figure is in the PRs); the WhatsApp module is estimated at 0.4–0.8 MB with TinyGo **[guess]**.

## 1. Decisions (the maintainer, 2026-12-08)

| question | decision |
|---|---|
| Q1 licence of Signal on the host | nina-live is GPL-3.0 (#34). Signal sessions live in nina-live itself (`wire/signal`, go.mau.fi/libsignal used directly); no separate nina-signal repo. MPL-2.0 files ported from whatsmeow keep their header. |
| Q9 where the layer lives | its own package, `wire/`, usable from Go (a future XMPP channel, Messenger, Nina's own code); `wasmplug`'s facilities expose it to modules. MCP stays host-side as today. |
| generic vs WhatsApp | websocket + encryption (Noise, Signal, primitives) are the generic transport; protobuf belongs with the binary-node layer as one communication layer. Nothing WhatsApp-specific (URLs, Origin, login, schemas, handshake message layout) in the host: parameters from the module. |
| Q2 push or poll | push: a new optional export `nina_recv`. |
| Q3 buffers | 256 KB in, 64 KB out; a larger frame is refused and reported, never cut. |
| Q4 node form | JSON across the boundary. |
| Q7 history and app state | acknowledged and ignored (in the module). |
| Q10 kept messages | 200 a chat, 30 days: since 2026-12-08 kept by Nina's channel layer in her own `chat.db` (docs/design/channels.md), not in the module's `kv`. |
| pairing | the settings card supports code-based linking (WhatsApp's link-with-phone-number code, whatsmeow's `PairPhone`): the person cannot scan a QR with the phone being linked. QR stays. Its crypto is the host's (§2.2). |
| Q8 migration | an already-linked device keeps working: the module imports the old store (step 9); here, the kv and Signal stores can import its records (`signal_import`). |
| devices | Android arm64 (Pixel) and linux amd64/arm64; everything host-side builds with CGO off (`GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build ./wire/...`). Fire 7 / arm32 out of scope. |
| Messenger | built next as a second plugin on this layer, the same transport family. |

Rules of the contract that hold throughout (ABI.md): a call between Nina and a module allocates nothing on either
side (buffers made once; tested per call); modules stay small; framework code lives in Nina's Go.

## 2. The split

### 2.1 Inventory: the plugin and whatsmeow today (sources read: nina-communication-plugin b3d635e, whatsmeow v0.0.0-20261125185702-10b99a98616e, libsignal v0.2.3)

| role | whatsmeow | lines | where it goes |
|---|---|---|---|
| websocket + frames | `socket/framesocket.go` over coder/websocket | 553 (socket/) | host: `wire/sock` (gorilla/websocket, already in Nina) |
| Noise XX (`Noise_XX_25519_AESGCM_SHA256`, intro `WA 6 3`, 3-byte frames) | `socket/noisehandshake.go`, `noisesocket.go`; `handshake.go` 191 | | host: `wire/noise`; the server certificate check and the handshake messages' protobuf stay in the module |
| binary node codec (token dictionaries, JID forms, packed nibbles/hex, zlib flag) | `binary/` + `binary/token` | 1,242 | host: `wire/node` |
| Signal (X3DH, double ratchet, sender keys) | go.mau.fi/libsignal (GPL-3.0) | 8,718 | host: `wire/signal` |
| protobuf messages | `proto/` (60 generated packages) | 113,302 | host: the runtime (`wire/proto`, its own transcoder); the module ships pruned schemas as data |
| store | `store/`, `store/sqlstore` | 2,834 | host: `wire/kv` (one SQLite file per plugin) |
| pairing | `pair.go` 324, `qrchan.go` 240, `pair-code.go` 248 | | module (QR and code); the crypto is the host's |
| client core, receive, send, groups | `client.go`, `request.go`, `message.go`, `send.go`, `user.go`, `group.go`, … | ~8,000 | module, rewritten as a state machine (the parts used) |
| app-state sync, media, newsletters, calls, passkeys, Messenger's armadillo | | | not now (a Messenger module brings its own) |

The plugin today: its own process (`cmd/nina-communication`), MCP `whatsapp_read`, her settings at
`/whatsapp/{info,link,unlink,refresh,show,shown}`, her answers at `/nina/answer`, posts to her as `plugin_event`,
`plugin_changed`, `plugin_task`. On her side a plugin with `channel: whatsapp` becomes `remoteWhatsApp`
(`app/supervisor.go`), which posts to its `/whatsapp/…`; her task's answer goes to its `/nina/answer`.

### 2.2 What stays in the module (WhatsApp's own)

- **Login.** The websocket URL and Origin; the intro bytes (`WA 6 3`, routing info); the ClientPayload (platform,
  OS, WA web version, passive/pull); the handshake messages (`HandshakeMessage{ClientHello, ServerHello,
  ClientFinish}`, WhatsApp's protobuf): the module encodes and decodes them, the host does the Noise steps between.
  The server's certificate chain (WhatsApp's root key) is checked by the module with `xeddsa_verify`.
- **Pairing by QR.** `pair-device` refs → the QR text (`ref,noisePub,identityPub,advSecret`), drawn by `qr`.
  `pair-success`: the ADV HMAC (`hmac_sha256`), the account signature (`xeddsa_verify`), our device signature
  (`xeddsa_sign` with the Signal identity key, which the module never sees).
- **Pairing by code** (whatsmeow `pair-code.go`, the decision above). The module asks for the phone number on the
  settings card, then:
  `random(5)` → the 8-character code in WhatsApp's base32 alphabet (the module's), shown as `XXXX-XXXX`;
  `key_new("pair")` an ephemeral X25519 pair; `pbkdf2_sha256(code, salt, 131072)` → 32 bytes; `aes_ctr` wraps the
  ephemeral public key; the `companion_hello` IQ. On the server's `link_code_companion_reg` notification:
  `pbkdf2_sha256` + `aes_ctr` unwrap the phone's ephemeral key; `x25519("pair", it)` the ephemeral secret;
  `hkdf_sha256(secret, salt, "link_code_pairing_key_bundle_encryption_key")` and `aes_gcm_seal` wrap the key bundle;
  `x25519("signal.identity", the phone's identity)`; `hkdf_sha256(… , "adv_secret")` the ADV secret; the
  `companion_finish` IQ; `key_del("pair")`. Every primitive here is a host facility; no private key enters the module
  (the DH outputs do: they are this exchange's own secrets).
- **The conversation with WhatsApp's server.** IQ ids and pending continuations; keepalive pings from `nina_tick`;
  reconnect with backoff; prekey upload (`signal_prekeys`); usync device lists, prekey bundles (`signal_bundle`),
  LID↔PN mapping; groups (`w:g2`); presence, receipts, acks, retry receipts. History sync and app state acknowledged
  and ignored.
- **Message semantics.** waE2E padding; which `enc` child goes to which Signal call (`pkmsg`, `msg`, `skmsg`); sender
  key distribution; text and kind; quoting, mentions, whether a message is addressed to her; the `Nina: ` prefix in
  the self chat; group fan-out and the participant hash.
- **Telling her and sending for her** (changed 2026-12-08, docs/design/channels.md §6): each message it keeps
  is told by `chat_in` (its JID as the chat, `mentions_her` from the mentioned JIDs, `reply_to_her` from the quoted
  participant); `/chat/send` encrypts and sends her answer (quoting in a group, the `Nina: ` prefix in the self chat),
  `/chat/typing` is chat presence; `Keep` stays its own (the chats never told to her). Her side — `comm.Goal`,
  `comm.Read` and `whatsapp_read` (→ `chat_read`), the answer policy, throttling, the busy word, pending answers by id,
  the screens' events and Show, the message history (200 a chat, 30 days) — is Nina's `chat/`, no longer the
  module's.
- **Its protobuf schemas** as a pruned FileDescriptorSet (data, not code): waE2E, waWa6, waAdv, waCert, waCompanionReg.

### 2.3 Nina's communication layer (`wire/`, exposed by `wasmplug`)

Generic throughout: no WhatsApp names, URLs, field numbers or message layouts in her code. In Go:

| package | what |
|---|---|
| `wire/crypt` | X25519 (RFC 7748), XEdDSA sign/verify as libsignal makes them, HKDF-SHA256, PBKDF2-SHA256, AES-GCM with additional data, AES-CBC (PKCS#7), AES-CTR, zlib inflate; allocation-free with a `Kit` made once |
| `wire/kv` | one SQLite file per plugin (modernc, pure Go, already in Nina; spoken to through its library, not database/sql, so a call allocates nothing), spaces (the module's, Nina's own), ordered scans, hard limits |
| `wire/keys` | named curve25519 key pairs held in Nina's space of a store (a module sees public halves only) |
| `wire/noise` | the Noise XX handshake (25519, AES-GCM, SHA-256) and its transport ciphers, initiator and responder |
| `wire/node` | the node form (tag, attributes, content), the binary-XMPP codec (token dictionary, JID forms, packed strings, zlib flag), an XML codec, the JSON form, and allocation-free transcoders between the binary codec and JSON |
| `wire/sock` | a websocket (its own small RFC 6455 client, so a frame read allocates nothing) with `len24` framing, intro bytes, a Noise channel and a node codec, frames pushed to its owner |
| `wire/proto` | protobuf from a FileDescriptorSet the module gives: its own descriptor reader and an allocation-free transcoder between the wire form and protojson's JSON |
| `wire/signal` | Signal sessions, prekeys and sender keys (go.mau.fi/libsignal) on a store's Nina space; import of an older store's records |

For modules (module `nina`, the contract's style; the full tables are in `wasmplug/ABI.md`):

- **A new optional export** `nina_recv(sock, kind, n) → ptr<<32 | n`: an event on one of its sockets, under the
  same lock as its other calls. Kinds: 1 open (with Noise: our ephemeral public key), 2 a frame (a node as JSON, or
  raw bytes), 3 closed (the reason), 4 a frame refused (larger than the module's 256 KB in-buffer: "needs N bytes";
  the socket stays open). Its answer: bytes sent at once as a frame (usually none).
- **Transport:** `sock_open(spec, out) → id`, `sock_send(id, payload) → n` (queued, never blocking; 64 KB at most),
  `sock_close(id)`. The spec: `URL\n` + `Header: value\n`… + `\n` + options (`Frame: len24`, `Intro: <hex>`,
  `Noise: XX_25519_AESGCM_SHA256`, `Noise-Key: <held key>`, `Prologue: <hex>`, `Codec: wa-binary | xml | raw`,
  `Text: yes`: a raw socket's messages as text frames).
- **Noise steps** (the handshake's messages are the module's to encode): `noise_hello(id, hello, out)` takes the
  responder's ephemeral key and its sealed static key and payload, and gives back its static key and the payload
  (a certificate the module checks); `noise_finish(id, payload, out)` seals our static key and the payload; the next
  frame the module sends is the handshake's last, sent as it is, and every frame after it is encrypted both ways.
  (The design's earlier `sock_hello` and kind 3 "server hello" became these two calls: the handshake messages are
  WhatsApp's protobuf, so the module builds them.)
- **Node codec:** `node_decode(codec, in, out)`, `node_encode(codec, json, out)`; the node's JSON form
  `{"tag", "attrs": {…}, "content": [nodes] | {"b64": …} | "text"}`. The same codec runs inside a socket with a
  `Codec:`, so a module normally sees nodes, never frames.
- **Protobuf:** `proto_schema(fdset, out)` (out: a failure's reason), `proto_decode(type, bytes, out)`,
  `proto_encode(type, json, out)`; Nina's own transcoder from the module's descriptors (not protobuf's dynamic
  messages, which allocated each call and cost ~1.3 MB on android/arm64), allocating nothing a call.
- **Signal:** `signal_identity`, `signal_prekeys`, `signal_bundle`, `signal_encrypt`, `signal_decrypt`,
  `signal_group_key`, `signal_group_process`, `signal_group_encrypt`, `signal_group_decrypt`, `signal_forget`,
  `signal_import` (an older store's records, from a file in its data folder, so its private keys never pass
  through the module), `signal_reset` (the whole store forgotten when the channel is unlinked: linked anew, it is a
  new device with a new identity).
- **Keys and primitives:** `key_new`, `key_public`, `key_del`, `x25519`, `xeddsa_sign`, `xeddsa_verify`,
  `hkdf_sha256`, `pbkdf2_sha256`, `aes_gcm_seal_ad`, `aes_gcm_open_ad`, `aes_cbc_encrypt`, `aes_cbc_decrypt`,
  `aes_ctr`, `inflate` (beside today's `sha256`, `hmac_sha256`, `aes_gcm_*`, `random`).
- **Storage:** `kv_get`, `kv_set`, `kv_del`, `kv_scan`. One store per plugin in its data folder (mode 600), on
  SQLite; its hard limits: a key ≤ 512 bytes, a value ≤ 64 KB, 100,000 entries and 64 MB in all; a write past them
  is refused with its reason. Nina's own records (held keys, Signal) live in the same file in a space the module
  cannot read or write.
- **Its HTTP face** (step 1): her calls to `/nina/answer` (any module) and `/CHANNEL/…` (a channel plugin's:
  `/whatsapp/info`, …) reach `nina_ui` with the path as it is. A card's `plugin_call` stays limited to `/ui/`, so a
  card cannot forge her answer.

Reused unchanged: `qr`, `tell`, `config_get/set`, `clock`, `random`, `log`, `http` (the WA web version check), `json`.

### 2.4 Licences

nina-live is GPL-3.0 since #34 (2026-12-08). libsignal (GPL-3.0) is linked directly. whatsmeow's files that are
ported (the binary codec, the token table, the Noise steps) are MPL-2.0, a per-file licence compatible with GPL-3.0:
they keep their headers and NOTICE names them. whatsmeow itself is used only as a test-only peer (MPL, in tests).

### 2.5 Reuse by a Messenger plugin

whatsmeow speaks Messenger's and Instagram's end-to-end-encrypted chats on the same stack **[fact]**: a
`MessengerConfig` swaps the websocket URL and Origin (`client.go:599-602`), logout becomes `fbid:devices`, and
messages take the "v3" form (`sendfb.go`, `armadillomessage.go`), still Signal-encrypted, inside the protobufs
waMsgTransport, waMsgApplication and waConsumerApplication. So a Messenger module reuses `sock_*` (its URL and
Origin), Noise, `node_*` (the binary codec's FB JID form included), `signal_*`, `proto_*` (its own schemas), `kv_*`,
the keys and primitives, `qr` and `tell`. **[not verified]** Messenger's unencrypted chats and its login run outside
this stack (MQTT over a websocket, GraphQL over HTTP): if wanted, a `Frame: mqtt` option on `sock_open` and the
`http` facility it has today.

## 3. Measurements (go1.26.0, TinyGo 0.45.0; the design's experiments, 2026-12-08)

### 3.1 Today's process plugin

| build | size |
|---|---|
| `cmd/nina-communication` linux/amd64 (CGO off) | 18.5 MB |
| the same, android/arm64 | 19.7 MB (builds; Android will not exec a downloaded binary) |
| the same, wasip1/wasm | does not build (modernc.org/libc has no wasip1) |

### 3.2 Module sizes, part by part

| guest | what it pulls | Go wasm | TinyGo wasm |
|---|---|---|---|
| the edge only (the floor) | | 1.83 MB | 26.6 KB |
| protowire only | | 2.60 MB | 141 KB |
| protobuf runtime + waE2E | | 9.87 MB | 3.53 MB |
| libsignal | 1:1 sessions, prekey bundles, sender keys | 7.80 MB | 2.63 MB |
| whatsmeow/binary | the codec; its `types` drag in 11 WhatsApp protobuf packages | 11.3 MB | 3.97 MB |
| whatsmeow/socket | Noise, frames, coder/websocket over net/http | 10.9 MB | 1.33 MB |
| whatsmeow whole (patched for wasip1) | | 26.3 MB | not tried |

For comparison, Tuya on the contract is 216 KB (TinyGo) and costs ~21 MB of Nina's memory; at 11.7 MB it cost
~110 MB. The WhatsApp module (~4–6k lines of state machine) is estimated at 0.4–0.8 MB with TinyGo and ~22–28 MB in
her process **[guess]**; budget 1 MB.

### 3.3 Goroutines in a module (wazero v1.12.0, as Nina loads modules)

A guest's goroutine runs only while one of its exports is blocked; a sleeping loop's counter stays 0 between Nina's
calls; an export waiting on a channel nothing fills never returns (with Nina's per-plugin lock, the plugin freezes).
So whatsmeow's style (an IQ waiting on a channel for an answer only another host call could bring) cannot work in a
module: the basis of ABI.md's "no goroutines, no sleeping" for this plugin.

### 3.4 What the host layer adds to Nina (android/arm64, CGO off, `-s -w`)

| program | size |
|---|---|
| what Nina has already (net/http with TLS, protobuf with protojson/dynamicpb/protodesc, x/crypto, crypto/ecdh, modernc SQLite) | 12.52 MB |
| + libsignal + whatsmeow's binary codec + its Noise socket (as whatsmeow packages) | 15.34 MB (+2.8 MB) |
| + whatsmeow's whole client | 18.87 MB (+6.4 MB) |

The built layer should be smaller than +2.8 MB: its codec needs no whatsmeow `types` (11 protobuf packages), and it
uses gorilla/websocket, already linked, instead of coder/websocket **[guess; measured per PR]**.

### 3.5 Protobuf schemas a module ships (serialized FileDescriptorProtos with imports)

waE2E 139,521 B; waWa6 7,599; waCompanionReg 3,293; waAdv 1,006; waCert 638; waHistorySync 212,686 (not needed);
Messenger's waMsgTransport / waMsgApplication / waConsumerApplication 3,789 / 4,373 / 8,504. A pruned waE2E should be
a fraction **[guess]**.

## 4. Android (Nina Pocket, a Pixel, arm64)

- Nina's Go core is bound with gomobile for android/arm64. Every host facility above is pure Go (std crypto,
  filippo.io/edwards25519, modernc SQLite, gorilla/websocket, protobuf, libsignal): `GOOS=android GOARCH=arm64
  CGO_ENABLED=0 go build ./wire/...` is checked in each PR.
- The store fetches a `.wasm`, the same file for every machine (`module: wasm:`), not a binary Android cannot exec.
- Its store is the `kv` file in Pocket's plugin data folder (`plugins-data/communication`).
- Staying connected **[guess, to test]**: the websocket lives as long as Pocket's foreground service; after Doze the
  module reconnects from `nina_tick` with backoff; a linked device gets no FCM push (Q5, to measure on the Pixel).
- The WA web version in the login payload must be current: the module fetches it through `http`.

## 5. Steps

| # | repo | change | tests |
|---|---|---|---|
| 1 | nina-live | `/nina/answer` and a channel's `/CHANNEL/…` reach a module's `nina_ui` (Config.Routes); this document | a channel module answers `/whatsapp/info` and her task's answer; a card's `plugin_call` to them still refused |
| 2 | nina-live | `wire/crypt`, `wire/keys`: the primitives and held keys (pairing by QR and by code included) | known-answer vectors (RFC 7748, RFC 5869, RFC 7914, NIST SP 800-38A and GCM, libsignal's XEdDSA with fixed randomness); zero allocations a call |
| 3 | nina-live | `wire/kv`: `kv_*` per plugin, limits | atomicity, scan order, limits, mode 600; zero-allocation boundary |
| 4 | nina-live | `wire/noise`, `wire/node`, `wire/sock`: `sock_*`, `noise_*`, `node_*`, the `nina_recv` export | Noise against whatsmeow's own socket and handshake as a test-only peer; codec round trips against whatsmeow's codec on captured vectors; a frame too big is reported, not cut; zero allocations per delivered frame |
| 5 | nina-live | `wire/proto`: `proto_*` | waE2E samples round-trip against the generated types (test-only) |
| 6 | nina-live | `wire/signal`: `signal_*`, records in Nina's space, import | sessions and group messages with plain libsignal both ways; an imported store continues a session |
| 7 | communication plugin | the module: connect, link (QR and code), unlink, receive and tell her (`chat_in`, `channel: whatsapp` in plugin.yaml), groups' names, the settings routes; no history, no `whatsapp_read` (Nina's `chat_read`) | `go list -deps` has no fmt, reflect, os; ≤ 1 MB TinyGo; a fake host; a fake server replaying captured sessions |
| 8 | communication plugin + nina-live | `/chat/send` and `/chat/typing` (her answers' sending, quoting, the self-chat prefix); her answers, throttling and the busy word are Nina's `chat/` already; `remoteWhatsApp`'s Show through her hub for a module | the module's send against the fake server; her old modes mapped (self, named, none); one manual run on a spare number |
| 9 | communication plugin | migration: the process binary exports its whatsmeow store; the module imports it (`signal_import`, `kv_set`) | an export/import round trip |
| 10 | plugin + marketplace | `plugin.yaml` → `module:`, release with the wasm | certification: size and cost in her process; Pocket links, receives, answers |
| 11 | a new Messenger plugin | Messenger's E2EE chats on the same layer | proves the split |

## 6. Open

- Q5 Pocket's lifetime: battery of a kept websocket, reconnecting on wake (measure on the Pixel).
- Q6 a stop-gap before the module is ready: not planned.
- Messenger's unencrypted side (MQTT framing): only if wanted, after step 11 shows what it needs.
