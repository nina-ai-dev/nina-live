
# Installing a Nina machine

_When:_ Install a new Nina machine from scratch — a Raspberry Pi 4 kiosk (card, first boot, nina-kiosk's setup.sh, the nina-ui package, keys, sound) or a desktop (the nina-ui package: her core and her window). Use when setting up Nina for a new person, place or role, reflashing a Pi, or when an install step fails. Credentials have their own skills (nina/credentials).

Two pieces since 2026-12-10 (the user: no Docker image, no install script of a deployment): **nina-ui**, Nina
herself and her window (a Debian package from nina-live's releases, `packaging/deb/README.md`; it was nina-core, and
the window a package of its own, until nina-split step 7, 2026-12-22), and on a Pi **nina-kiosk**, her
screen (`setup.sh`: autologin, labwc, cog, the screensaver, the splash). The earlier scripts (acasa's
`install/sd-firstboot.sh`, `install/machine.sh`, `live/pipewire/echo-cancel.sh`, `live/ha-mcp/run.sh`) are kept at
nina-kiosk's tag `ha-integration-last` (`git show ha-integration-last:install/sd-firstboot.sh`).
Throughout: **the person signs in, types passwords and Wi-Fi secrets, approves logins and
downloads**; the agent runs commands and fills non-secret fields.

## 1. The card (desktop with a card reader)

- Raspberry Pi OS **Lite** 64-bit (trixie), not Desktop (the kiosk is a bare labwc session). Download
  image + `.sha256` (ask the person first), `sha256sum -c`.
- Flash only after checking the target is the card (size, nothing mounted):
  `xzcat IMG.img.xz | sudo dd of=/dev/mmcblkN bs=4M conv=fsync status=progress`.
- First boot: hostname, user `nina` with this desktop's SSH key, SSH on (Raspberry Pi Imager's settings, or the
  old `sd-firstboot.sh BOOTFS HOST` from the tag above). The person writes Wi-Fi (or uses a cable).
- Check: `ssh nina@HOST.local`, `cloud-init status` → done. (HDMI0, beside power, shows boot text.)

## 2. The machine (on the Pi as `nina`)

Her package comes from GitHub (nina/machine-update: a release, or a run by hand of nina-live's release workflow);
never build on a Pi.

```sh
sudo apt-get install -y -qq git && git clone -q https://github.com/nina-ai-dev/nina-kiosk && cd nina-kiosk
cp config.env.example config.env    # optional: the screen's output and rotation, the screensaver's times
./setup.sh
sudo apt install ./nina-ui_VERSION_arm64.deb      # copied here from the desktop
sudo reboot
```

`setup.sh` is idempotent (re-run after a failure). Her first start in the account writes her settings
(`~/.config/nina/nina.yaml`, `dialogue.yaml`), her panel's token and address, and installs her search plugin.
Check: `systemctl --user is-active nina` stays `active` after 15 s; the screen shows her panel.

A desktop: `sudo apt install ./nina-ui_VERSION_amd64.deb` (her core and her window on GNOME). On a machine with the
nina-core package (and the old window-only nina-ui), the same command replaces them; the account's files stay.

## 3. Tailscale (optional, remote access)

Install from Tailscale's repo, `sudo tailscale up --hostname=HOST` (the person approves the link),
`sudo tailscale set --ssh`.

## 4. Her home and her accounts

- Her home: a home plugin from her panel's Plugins page (`home-assistant`, `tuya`, `host` for the machine's own
  sensors). Home Assistant itself runs on its own machine; its token: `nina/cred-ha-token`.
- Google: her sign-in once, in a browser at her panel's address (`nina/cred-google`); the kiosk goes on with the
  keys it left.

## 5–6. Keys and sound

- Keys: `nina/cred-gemini-key` (required), `nina/cred-openrouter` (optional), `nina/cred-youtube-key`.
- Sound: ReSpeaker array (its own echo canceller) or a separate mic/speaker through PipeWire's echo canceller
  (`echo-cancel.sh MIC SINK` from the tag above; then `audio.device: pulse:nina_ec_source`,
  `audio.out: pulse:nina_ec_sink`, `ref: -1`). Calibrate with `fsttm-live/scripts/calib/`; nina/sound-tuning.

## 7. Role

Skill `nina/role` for the role (her settings, her rules' workspace). Check her screen wakes when someone says
"Nina" (or test with wake-cycle: nina/persona-testing).

## Pitfalls seen

- Lite has no `git`; over SSH PATH lacks `/usr/sbin`.
- `journalctl --user` may have no files on a Pi: `sudo journalctl _SYSTEMD_USER_UNIT=nina.service`.
- Screenshot the kiosk over SSH with grim (see nina/persona-testing).
