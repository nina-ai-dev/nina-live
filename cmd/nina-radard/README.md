# nina-radard

An HLK-LD2410C mmWave radar on a Raspberry Pi's UART: who is in front of Nina's screen. It lifts the screen's lock when
someone comes (the kiosk's `idle-wake.sh`), and posts presence to Nina's panel (`-nina`, her `presence` action) or to
Home Assistant (`-hass`). Mounted behind a screen, its own clutter is taken out by signal strength (`-still-min`,
`-near-cm`): see `someone.go` and its test, made from pero's recordings.

nina-core ships it (`packaging/tree.sh`: `/opt/nina/bin/nina-radard`, run by `nina-radard.service` where
`~/.config/nina/radar.env` sets it up). It was fsttm-live's `cmd/radar` until 2026-12-15 (fsttm-live-generic); that
repository's `radar-v0.1.0` release and its `radar-install.sh` stay for the machines they installed.

```sh
CGO_ENABLED=0 go build -o bin/nina-radard ./cmd/nina-radard
```
