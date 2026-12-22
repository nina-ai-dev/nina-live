# nina-ui: Nina as a Debian package

One package, `nina-ui`, for a Raspberry Pi 4 (arm64: Raspberry Pi OS, Debian 12 and later) and a Linux desktop (Ubuntu
22.04 and later): her core and her window, her panel in a web view (nina-split step 7, 2026-12-22; the user: "drop
nina-core deb … deliver pri4 target as nina-ui deb - core and webview pannel").
- **Her window** comes from [nina-xdg-integration](https://github.com/nina-ai-dev/nina-xdg-integration). Its
  `packaging/install-window.sh` lays it out (from a checkout beside nina-live, or `NINA_WINDOW`; the release pins it).
- **It replaces nina-core.** It takes the place of the `nina-core` package (`Conflicts`, `Replaces`, `Provides`).
  Installing it removes nina-core; the accounts' files stay byte for byte, and her services are on again.
- **It upgrades the old window.** It is a later version of the window-only `nina-ui` (up to 0.1.5).

| | |
|---|---|
| `/opt/nina` | her binary, libraries, rules, screens: `packaging/tree.sh`'s tree |
| `/usr/bin/nina-ui` | her window (GTK 3, WebKitGTK 4.1, a tray icon): from the app grid, the session's autostart (tray only), or `nina-ui --kiosk` on a wall panel |
| `/opt/nina/bin/nina-start` | her start in an account: settings written at her first start there, never again |
| `/usr/lib/systemd/user/nina.service` | a user service, on for every account (`deb-systemd-helper --user`) |
| `/usr/lib/systemd/user/nina-radard.service` | her presence radar (`nina-radard`: an LD2410C on a Pi's UART), on for every account but running only where `/dev/serial0` is and the account has `~/.config/nina/radar.env` (its tuning, `RADAR_ARGS`); it posts presence to her panel with the token and lifts nina-kiosk's dark screen (`screen-nudge`) |
| `~/.config/nina/` | the account's: `nina.yaml`, `dialogue.yaml`, `keys/`, `panel.token`, `panel.url` |
| `~/.local/share/nina/` | the account's: her memory (`nina.db`), her plugins |

- **Her panel** is the account's own. It listens on 127.0.0.1, on port 8770 for the first account (uid 1000) and the
  ports after it for later accounts; or on the account's own port: a number in `~/.config/nina/panel.port`, read at
  each start (e.g. beside a Nina run from a checkout on 8770). Every request carries the account's token (`panel.token`): `nina-ui` and a kiosk
  open it once with `?token=`, and an API client sends `Authorization: Bearer`.
- **Her first start** writes her settings and token, and installs her search plugin and Google's from her marketplace.
- **Her keys** come from her setup mode's guide: a Google sign-in with Nina's own sign-in client, then she makes her
  Gemini keys in the person's own Google projects (no project to open, no key to copy). The release puts that client
  (`/opt/nina/etc/nina-signin-desktop.json`, from the CI secret `NINA_SIGNIN_DESKTOP_JSON`, never committed) in the
  package and each start gives the account its copy (`~/.config/nina/`, 600). A package built without it asks for the
  person's own client.
- **Her radio** plays on MPD, which the package recommends (`apt` installs it with her unless recommends are off). Her
  first start in an account writes that account's own MPD settings (`~/.config/mpd/mpd.conf`: the account's sound, port
  6601 for uid 1000 and the ports after it, as her panel's) and names it in her settings; each start starts it (the user
  unit `mpd.service`). Debian's MPD for the whole machine (6600) plays outside any account's sound: hers does not use
  it. An account with MPD settings already keeps them. Without MPD her settings name no player, and she says there is
  none when asked for music.
- **Upgrades and removal** never touch an account's files. A removal turns her service off; a purge forgets it.

```sh
packaging/tree.sh OPT                                         # her /opt/nina tree, on the machine of its architecture
packaging/deb/build.sh OPT arm64 VERSION OUT                  # nina-ui_VERSION_arm64.deb (NINA_WINDOW: nina-xdg-integration)
packaging/deb/test.sh ubuntu:24.04 OUT/nina-ui_A.deb OUT/nina-ui_B.deb \
  nina-core_0.7.1_ARCH.deb nina-ui_0.1.5_all.deb               # install, first start, upgrade, remove; the way from the old packages ("-" for the old window: nina-core alone)
```

Tested 2026-12-09 on clean containers of Ubuntu 22.04, 24.04 and 26.04 and Debian 12 (her radio's MPD on 22.04, 24.04
and Debian 12), with a package built on Ubuntu
22.04: her binary links the build machine's glibc, so the release builds on 22.04 (glibc 2.35) to run on all of them.

**The release** (`.github/workflows/release.yml`) builds and tests both packages, `amd64` and `arm64`, each on a
GitHub runner of its own architecture with Ubuntu 22.04 (`ubuntu-22.04`, `ubuntu-22.04-arm`), and attaches them to the
tag's release; run by hand (Actions, release, Run workflow), it makes the same two packages as the run's artifacts
and no release. Its test also installs nina-ui over the last nina-core (v0.7.1) and window-only nina-ui (v0.1.5) releases.
Nina has no Docker image (the user, 2026-12-10): nina-ui, and nina-kiosk's script for a kiosk.
