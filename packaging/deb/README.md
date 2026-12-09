# nina-core: Nina as a Debian package

One package, `nina-core`, for a Linux desktop (Ubuntu 22.04 and later) and a Raspberry Pi (Raspberry Pi OS, Debian 12
and later). Her window on a GNOME desktop is a separate package, `nina-ui`, from
[nina-xdg-integration](https://github.com/nina-ai-dev/nina-xdg-integration).

| | |
|---|---|
| `/opt/nina` | her binary, libraries, rules, screens: `docker/context.sh`'s tree, the same as the image's |
| `/opt/nina/bin/nina-start` | her start in an account: settings written at her first start there, never again |
| `/usr/lib/systemd/user/nina.service` | a user service, on for every account (`deb-systemd-helper --user`) |
| `~/.config/nina/` | the account's: `nina.yaml`, `dialogue.yaml`, `keys/`, `panel.token`, `panel.url` |
| `~/.local/share/nina/` | the account's: her memory (`nina.db`), her plugins |

- **Her panel** is the account's own. It listens on 127.0.0.1, on port 8770 for the first account (uid 1000) and the
  ports after it for later accounts. Every request carries the account's token (`panel.token`): `nina-ui` and a kiosk
  open it once with `?token=`, and an API client sends `Authorization: Bearer`.
- **Her first start** writes her settings and token, and installs her search plugin from her marketplace.
- **Upgrades and removal** never touch an account's files. A removal turns her service off; a purge forgets it.

```sh
packaging/deb/build.sh CONTEXT/rootfs/opt/nina amd64 VERSION OUT    # after docker/context.sh CONTEXT
packaging/deb/test.sh ubuntu:24.04 OUT/nina-core_A.deb OUT/nina-core_B.deb   # install, first start, upgrade, remove
```

Tested 2026-12-09 on clean containers of Ubuntu 22.04, 24.04 and 26.04 and Debian 12, with a package built on Ubuntu
22.04: her binary links the build machine's glibc, so the release builds on 22.04 (glibc 2.35) to run on all of them.
