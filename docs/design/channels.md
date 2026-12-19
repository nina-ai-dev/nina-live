# Her channels: Telegram as a bot, and one layer for every messaging channel

Status: decided (the maintainer, 2026-12-08: "Telegram as a bot, go ahead. Analyze what it costs us and what we can
reuse. I mean, we don't put everything in plugin.") and built: Nina's side is `chat/` and its wiring
(`app/channels.go`), its facilities in `wasmplug/ABI.md`; Telegram's transport is the plugin
nina-ai-dev/nina-telegram-plugin (a WASM module of 157 KB).

Markers: **[fact]** read in code or measured; **[guess]** an estimate not checked.

## 0. In one paragraph

Her side of a channel was inside the WhatsApp plugin (comm.Goal, comm.Read, the answer policy, throttling, kept
messages, her screens' events, the busy word) and the messaging-layer plan moved all of it into the WhatsApp module
(steps 7–8). With a second channel that would be written twice. So it moves into Nina instead, once: **Nina**
(`chat/`) keeps the messages, decides which she answers, throttles, asks her task runner, sends the answer back
through the channel's plugin, gives her tasks `chat_read` and her screens their events, and keeps each channel's
settings. **A channel plugin** carries only its transport: it tells her a message arrived (`chat_in`) and sends what
she asks (`/chat/send`, `/chat/typing`). Telegram's is the first on it: a bot on the official Bot API, read by a
long poll (`getUpdates`), which Nina now runs for any module without freezing it (`http_start`).

## 1. Decisions

| question | decision |
|---|---|
| which Telegram | a bot (Bot API, BotFather's token), not a user account (MTProto): official, free, no phone number, no ban risk; its chats are not end-to-end encrypted (§4) |
| webhook or poll | long poll (`getUpdates`, 50 s): no public URL, no TLS certificate, works behind NAT and on Pocket; a webhook set elsewhere is deleted once |
| where her side lives | in Nina (`chat/`), one layer for every channel; the plugin is the transport |
| the store | hers: `chat.db` beside her log (wire/kv, one space), not the plugin's data folder: chat_read reads every channel from one place, and a plugin replaced or removed takes no history with it |
| the read tool | one tool, `chat_read` (`channel`, `chat`, `count`), for every channel. No `whatsapp_read` alias in Nina: the WhatsApp process plugin keeps serving its own until the module replaces it, and the module's plugin.yaml drops it (two names for one tool confuse her tasks) |
| whom she answers | direct messages; in a group a message that names her (her name as a word, the channel's mention, a command for her bot) or replies to hers (as WhatsApp's); never her own, never another bot's (no bot loops) |
| strangers | anyone may find a bot by its @name and write to it. Since 2026-12-09 (the maintainer: choosing a group and her answering switch are the choice, no approval chat by chat) she answers a direct message while her answering switch is on, whoever wrote it; throttling (per_hour) bounds what a stranger costs, and the switch off answers no one. A bot carries her task runner and her tools (calendar, home) |
| throttling | as WhatsApp's: one answer at a time per chat (a message come meanwhile waits, `chat_queued`, and those waiting are taken up as one turn when her answer is out), MinGap (10 s) apart, PerHour (30) in all per channel; past it the message is kept and her screens told (`chat_throttled`) |
| async HTTP | generic `http_start` / `http_cancel`, the answer through `nina_recv` (kinds 5, 6; 4 refused), not a Telegram-named host poll |
| channel plugins | a **module** with `channel: NAME` is on the layer; a process with any channel but `whatsapp` too (posting `chat_in`); the WhatsApp process plugin keeps its own side until its module lands |

## 2. The layer (nina-live)

### 2.1 The message model (`chat.Msg`, the JSON a channel tells)

```json
{"chat": "-1001234567890", "chat_name": "Office", "kind": "group", "id": "340", "sender": "5550002", "from": "Bob",
 "text": "@nina_home_bot is the meeting at 3?", "type": "text", "at": 1765195210,
 "reply_to": "339", "reply_to_her": true, "mentions_her": true, "bot": false}
```

`kind` is `direct` or `group`; `type` text, voice, image, video, document, sticker or other (a caption is the text);
ids are the channel's (1–128 printable bytes); `at` Unix seconds (none: now). The channel marks what only it can see
(`mentions_her`: its own mention form; `reply_to_her`: it knows its own account); Nina adds whether her name is in it.
Unknown fields are refused, so a typo is a failure, not a silent drop.

### 2.2 What Nina does with it (`chat.Hub`)

| part | what | from |
|---|---|---|
| keep | every message (and hers) in `chat.db`, a chat's last 200, none older than 30 days; a chat silent 30 days forgotten (trimmed at each message, swept hourly) | whatsapp.go `keep`, the plan's Q10 |
| policy | her answering switch (`silent` off): direct messages, and in the chosen groups (`show`) what names her or replies to hers; off, no one; `names` (default nina) | hub.go `addressed` |
| throttle | per chat one at a time and `min_gap`; `per_hour` per channel | whatsapp.go `ask` |
| answer | her quiet task (`chat.Goal`: the channel, who, where, what, the chat's last 12 messages), 100 s; failing: her busy word, and her strain told | comm.Goal, whatsapp.go `ask`, `Busy` |
| send | through the plugin's `/chat/send`, replying to the message in a group; kept as hers | whatsapp.go `Send` |
| read | `chat_read` for her tasks: one chat by name or id (latest of that name), or what is new in the last day across channels | comm.Read, binding readTool |
| her own message | `chat_send` for her tasks (2026-12-11): to one of her chosen groups by its title, or to a known person (their own chat with her number, or somebody of a group of hers); nobody else. A `tell` deed (group or person) judged by her rules and held by her registry: the person's own request ("send …") is the yes, else she asks and it goes on their yes (nina-narratives ontology/SECURITY.md) | chat/send.go `To`, `Post`; app/channels.go `chatSend` |
| a group she makes | `chat_group_create` for her tasks (2026-12-13): a new group (WhatsApp, nina-communication-plugin 0.5.0) named as the person said, with people of her book only (`chat/book.go`: members of her chosen groups), 1 to 20. A lasting `add` deed on `group`: her rules judge it and it is made only on the person's yes on her card, never on a request's words. Those the channel would not add (privacy) are named with the group's invite link; sending it is a `chat_send` of its own. The group joins her groups (`show`): she answers there. Nobody is added or removed later. |
| who answers her question | a known person's direct message (`direct`) is told to her registry as an answer; a group's never counts | hub.go `In`, `via` |
| screens | a shown chat's new messages (`chat_message`) and its last 30 (`chat`); the channel's state (`chat_state`: settings, `answering`, and its chats, shown or not); `chat_asked`, `chat_queued`, `chat_answered` (a send in the task was the turn's answer: hers is not sent again), `chat_throttled`, `chat_error` — each as its plugin's event (`{"ev":"plugin","plugin","event",…}`), which her panel always streams | whatsapp.go `screen`, `log` |
| settings | per channel, in `chat.db`: `show`, `silent`, `names`, `min_gap`, `per_hour`; changed by the channel's card and her home card (`chat_set`) | comm.Config, core.WhatsAppShow |

### 2.3 The facilities (wasmplug/ABI.md)

- **`chat_in(msg, out) → n`**: a message to her; out her word (`answering`, `kept`, `kept: her answering switch off`, `kept:
  throttled (…)`). Refused for a module that declares no `channel:`. Allocates on her side (the message is parsed
  and kept): a channel's messages are a few a minute, as Signal's calls (the contract's zero-allocation rule is for
  the calls on a hot path; this is not one).
- **`/chat/send`** (POST `{"chat","text","reply_to"}` → `{"id"}`) and **`/chat/typing`** (`{"chat"}`): her routes
  into a channel module's `nina_ui` (Config.Routes, as `/nina/answer`); a card's `plugin_call` still reaches only
  `/ui/`, so a card cannot send as her.
- **Her cards' actions**: `chat_state {"channel"}` and `chat_set {"channel", "answering", "names", "min_gap",
  "per_hour", "show": {chat: bool}}`.
- **A process** posts `chat_in {"token", "msg"}` to her panel and serves the same two routes.

### 2.4 Long polling without freezing (`http_start`)

`http` is synchronous and holds the module's lock: a `getUpdates` waiting 50 s would stop its ticks, its card and her
sends for 50 s. Short polling (every few seconds) would cost ~10× the requests and still delay answers.
`http_start(req, out) → id` sends the request from Nina's goroutine and returns at once; its end comes to
`nina_recv(id, kind, n)` under the module's lock: kind 5 `STATUS\n` + body, 6 a failure (its reason without the URL:
a bot's token is in Telegram's URLs), 4 refused (`needs N bytes`, larger than the module's in-buffer, or the answer
over 256 KB). `Nina-Timeout: S` (hers, not sent; 1–300, default 30) bounds it; `http_cancel(id)` abandons it (no
event follows); at most 4 under way; ids counted with its sockets', so an id is never both's. Generic: any module
waiting on any server (an MCP stream, a server-sent poll) uses it. Its delivery allocates nothing on her side once
warm (tested: `TestARequestsDeliveryAllocatesNothing`); the request itself is net/http's, as `http`'s is.

### 2.5 Wiring (`app/channels.go`)

`plugin.yaml` `module: {wasm, channel: telegram, channel_title: Telegram}`: at launch the plugin is attached to her
hub (opened then; no channel plugin, no `chat.db`), its module loaded with `chat_in` bound to it and `/chat/` among
its routes, and `chat_read` joins her tasks' catalog (every installed plugin's tools are hers since 2026-12-19: no premises admit or refuse one). The WhatsApp process plugin
(`process: channel: whatsapp`) is untouched (`remoteWhatsApp`).

## 3. The Telegram plugin (nina-ai-dev/nina-telegram-plugin)

A module on the contract, no goroutines: `nina_tick` starts a long poll when none is under way
(`getUpdates?timeout=50&limit=20&offset=…&allowed_updates=["message"]`, `Nina-Timeout: 65`); `nina_recv` reads its
answer: each update's message mapped (private → direct, group and supergroup → group, a channel's posts and service
messages skipped; `mentions_her` from `mention`/`bot_command` entities, counted in UTF-16 units, and `text_mention`
of its bot; `reply_to_her` when the replied message is its bot's; captions as text; voice, photos… as their type)
and told by `chat_in`; the offset kept in its settings so a message is never told twice. 401/404: stopped until a
new token; 409 webhook: `deleteWebhook` once; 429: its `retry_after`; failures: 2 s doubling to a minute; an answer
too large: one update at a time. `/chat/send` is `sendMessage` (`reply_parameters` in a group; a long answer split
at 4096 UTF-16 units), `/chat/typing` `sendChatAction`. Its card: a password field for the token (checked with
`getMe`, kept by Nina through `config_set`, mode 600, never answered back nor logged: every text it logs or shows has
the token cleaned out), the bot's @name and its t.me link, privacy mode's state, the chats Nina has seen (approve,
show on her screen) and her answer mode, Disconnect (the token forgotten).

## 4. What it costs

| | | |
|---|---|---|
| money: Telegram | **[fact]** the Bot API is free; no webhook, so no public URL, domain or certificate | 0 |
| money: her model | **[guess]** one quiet task per answered message: her charter, tools and the chat's last 12 messages, ~6–10k tokens in, ~200 out; ~0.2–0.5 cent with a flash model. Bounded by throttling: per_hour 30 → at most 720 answers a day per channel (~2–4 $/day worst case); a stranger's messages answered only while her switch is on, within per_hour | a few cents a day typically |
| network, idle | **[fact]** one getUpdates each 50 s: 1,728 requests a day; **[guess]** ~1 KB each over a kept TLS connection (HTTP/2 headers, `{"ok":true,"result":[]}`) | ~1.7 MB/day |
| network, busy | **[fact]** per answered message: the poll that brought it, sendChatAction, sendMessage (and a poll right after) | +3–4 requests a message |
| Nina's size, android/arm64 | **[fact]** a stand-in (wasmplug + wire/kv, CGO off, `-s -w`): 16,384,296 → 16,449,832 bytes with `chat/` and `http_start` | **+64 KB** (no new dependency: wire/kv, regexp, encoding/json are hers already) |
| the module | **[fact]** TinyGo 0.45 `-opt=z`: 161,253 bytes; Go 1.26: 2.5 MB. `go list -deps`: no fmt, reflect, os, encoding/json, net/http | 157 KB |
| its memory in her process | **[fact]** RSS with 150 MB live, the module loaded and 250 messages told in 5 s: TinyGo +6.6 MB, Go +20.6 MB | ~7 MB |
| the person's effort | BotFather `/newbot` (a name, a username ending in `bot`) → the token; paste it on the card; open the t.me link, Start, and approve the chat on the card. Groups: add the bot; with privacy mode on (BotFather's default) it receives only commands for it and replies to it (Telegram's docs), so for "Nina, …" in a group: `/setprivacy` → Disable (then re-add it) or make it a group admin; approve the group | ~5 minutes |
| privacy | **[fact]** bot chats are cloud chats: not end-to-end encrypted, Telegram's servers see and keep them; bots cannot use secret chats. Anyone can find the bot and write to it (kept, not answered unless approved). Her copy: `chat.db` mode 600, 200 a chat, 30 days | as Telegram |
| battery (Pocket) | **[guess, to measure]** one request held open, renewed each 50 s: the radio wakes ~72 times an hour for ~1 KB; Pocket's foreground service keeps it through Doze. Comparable to a messaging app's keepalive; a longer wait (Telegram accepts more than 50 s) halves it if measured worth it | small |

## 5. What is reused

From the messaging layer (nina-live): the module runtime and its one lock (`wasmplug`), `nina_recv` push (two kinds
added; kind 4 "refused, needs N bytes" shared), its "never cut, say the size" rule, the id counter of its sockets,
step 1's routes into `nina_ui` (`/chat/` beside `/nina/answer` and `/CHANNEL/`), `wire/kv` (her `chat.db`: the same
allocation-free SQLite space), `config_get/set` (the token, mode 600), `json`, `http`, `tell` (`plugin_event`), `log`.

From Nina's plugins: the supervisor and its tokens, `plugin_event`'s wrapping for cards, `procs.post` (her calls to a
plugin), her quiet task (`pluginHooks.Task`) and strain (`strainOf`), the task catalog.

From the communication plugin, moved into `chat/` and generalised (no WhatsApp names): `comm.Goal`, `comm.Line`,
`comm.Read` and its `whatsapp_read` tool (→ `chat_read`), and from `whatsapp.go` the addressed policy, the
throttling, `Busy`, keep/Recent/Latest/ByName, the screens' events and Show.

From the host and Tuya plugins: the module's edge (`cmd/…/main.go`: imports, exports, buffers made once), the fake
host and its JSON facility for native tests, the card frame (`window.Nina`, `plugin_call`), the release and CI
workflows (TinyGo 0.45 by digest, the deps check).

## 6. What the WhatsApp module no longer carries

Once on this layer (messaging-layer.md steps 7–8, changed): no message history in its `kv` (no 200/30-day trimming,
no ByName/Latest), no `comm.Goal`, `comm.Read` or `whatsapp_read`, no answer policy, no throttling, no busy word, no
pending answers by id (`plugin_task` / `/nina/answer`), no `wa_message` / `whatsapp` screen events, no Show list. It
keeps what only WhatsApp knows:

- connecting, Noise, Signal, linking (QR and code), groups' names, receipts and presence;
- a received message decrypted and told by `chat_in`: the chat's JID as `chat`, a group or not as `kind`,
  `mentions_her` from its context's mentioned JIDs (its own JID or LID), `reply_to_her` from the quoted participant;
- `Keep` (which chats reach Nina at all, for a person's primary number: the others are never told);
- `/chat/send`: Signal-encrypt and send, quoting the message in a group (`reply_to`), the `Nina: ` prefix in the
  self chat; `/chat/typing`: chat presence composing;
- its old modes map onto her settings: `self` and `none` → her answering switch off; `named` → on.

Its settings card (link, unlink, groups) keeps `/whatsapp/…` (remoteWhatsApp reaches a module's routes already). Her
settings' "groups on her screen" (core.WhatsAppShow) then become the hub's `show` for channel whatsapp: a small
change to `remoteWhatsApp` (SetShow/Shown through `chat_set`/the hub) made with the module, not before.

## 7. Open

- Pocket's battery with the poll held (measure on the Pixel; try a 90 s wait).
- Voice messages: Telegram gives a file (`getFile`); transcription is a later step (her answer says she cannot
  listen yet, as WhatsApp's).
- A Messenger or XMPP channel: the same `chat_in` / `/chat/send`, nothing new in Nina.
