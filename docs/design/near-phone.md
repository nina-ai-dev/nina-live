# The owner's phone near (Nina Pocket as Groot)

> **Retired as consent, 2026-12-19** (nina-narratives `methodology/PREMISES-AND-ROLES.md`): there is no owner or
> administrator; the person speaking answers a held deed's question. nina-live e108031 removed the `owner_near`
> consent path (`ConfirmOwnerNear`); the rule `by_owner_near` stays in the images, unreached, until a planned
> recertification removes it. Below is the design as it was decided on 2026-12-07.

The maintainer, 2026-12-07: a Nina Pocket paired with a place's Nina is that place's owner ("I am Groot"). While
its phone is near her, a lasting deed asked by anyone there is done without asking: the owner in the room is the
approval. Paired once, not any phone with the app: the app is public, so only a phone that was given the place's key
counts. Status: design, for both sides to build against (the phone: nina-pocket; the place: nina-live, a plugin,
her rules). Nothing here is built yet.

## Pairing (once, per place and phone)

1. In the place, the owner is recognised as today ("I'm Groot", "I am administrator"): the yes to pair is an
   owner's yes like any other.
2. Her screen (the settings card, owner only) shows a QR code with
   `nina-pair:1:<place>:<key>`: `place` her place's id (a short name, `[a-z0-9-]{1,32}`), `key` 16 random bytes,
   base64url without padding. A new key each pairing; she keeps it with a name the owner gives ("Ana's phone").
3. Nina Pocket reads the QR (its camera, or the text pasted) and keeps `place → key` in its private files.
   Unpairing: the owner removes the phone on her card; the phone forgets the place in its settings.

The key never leaves the two: it is not advertised, logged or put in a world event.

## The phone's signal

A Bluetooth LE advertisement, legacy (31 bytes), non-connectable, sent while the app's service runs:

| field | bytes | value |
|---|---|---|
| flags | 3 | `02 01 06` (Android adds it) |
| service data, 128-bit UUID | 2 + 16 + 8 | UUID `2d07c32c-f665-4345-aae8-1494b8abeaf2`, data = the code |

The code: the first 8 bytes of `HMAC-SHA256(key, "nina-near:1:" + place + ":" + window)`, `window` the Unix
time in seconds divided by 300 (decimal). One advertisement per paired place (Android rotates sets when there are
several; most phones will have one). The phone's own Bluetooth address rotates as Android does; the code rotates
every 5 minutes, so nobody without the key can follow the phone or copy the code beyond its window.

Android: a foreground service (type `connectedDevice`), permission `BLUETOOTH_ADVERTISE` (Android 12+), and
`POST_NOTIFICATIONS` (13+) for the service's notification, which is also where her words go while her screen is
closed. A phone that cannot advertise (`isMultipleAdvertisementSupported` false) says so on its settings, once.
Advertising mode low power, TX power medium: the place decides "near" from the RSSI.

## The place

- **Scan.** The machine's Bluetooth is scanned (BlueZ, passive, LE) by the host, not by a plugin: a WASM module
  has no Bluetooth. A new facility `near()` gives a plugin only advertisements carrying the UUID above: its code
  and RSSI, never an address or another device. Measured on the office Pi (2026-12-07): about 12% CPU while
  scanning, no effect on her audio, 1 ms more Wi-Fi latency.
- **Match.** The plugin (nina-host-plugin, or its own) holds the paired keys (its settings, never shown again
  after pairing), checks each code against every key for windows w-1, w, w+1, and tells her world
  `{"kind": "near", "ref": "<the phone's name>", "value": "<rssi>"}` each period while it is seen, nothing when not.
- **World.** `near`: the owner's phone near, a probability that falls when it is not seen (a minute without a
  sighting makes it unlikely). Her port `owner_near`.
- **Rules.** The office's consent (every lasting deed doubted) admits a lasting deed without asking while
  `owner_near` holds; the deed is logged with why ("the owner's phone was near"). Her rules decide, not Go.
  Near is not "who is speaking": she has no voice recognition; the owner being near is the approval, as decided.

## Open

- RSSI threshold for "near" per room (the office Pi saw its own PC at -29, the far side of the room near -80).
- The Fire 7 (Android 7.1) may not advertise; the Pixel should.
- Several places paired on one phone: one advertisement each, or one code per place in turn.
