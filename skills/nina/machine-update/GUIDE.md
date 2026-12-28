# Updating a Nina machine

_When:_ Update a running Nina machine — a Raspberry Pi kiosk or a desktop with the nina-ui package (nina-core before 2026-12-22), or Pascal (the development desktop, built from main) — and recover when an update leaves Nina down (crash loop, image mismatch, old screens in the kiosk). Use after merging changes to nina-live, nina-kiosk or fsttm-live, when asked to deploy or roll out, or when a machine misbehaves after an update.

Develop on a desktop, merge to main, push. Nina has no Docker image and no update script of a deployment any more
(both gone 2026-12-10, the user): a machine runs the **nina-ui** package (her core and her window; nina-core until nina-split step 7), and a Pi's screen is **nina-kiosk**.

## A machine with nina-ui (a Pi, a desktop)

Her package is built on GitHub, never on a Pi (little memory, no active cooling): nina-live's release workflow
builds `nina-ui_VERSION_amd64.deb` and `_arm64.deb` on runners of each architecture and tests them. A tag `v*`
attaches both to its release; a run by hand (Actions, release, Run workflow, a version) leaves them as the run's
artifacts (`nina-ui-amd64`, `nina-ui-arm64`). A machine still on the nina-core package takes nina-ui the same way:
nina-ui replaces it (Conflicts, Replaces), the account's files stay and her services are on again (tested by
`packaging/deb/test.sh`).

```sh
gh release download vX.Y.Z -R nina-ai-dev/nina-live -p 'nina-ui_*_arm64.deb' -D /tmp/nina   # or: gh run download RUN -n nina-ui-arm64
scp /tmp/nina/nina-ui_*_arm64.deb nina@HOST.local:/tmp/
ssh nina@HOST.local 'sudo apt install -y /tmp/nina-ui_*_arm64.deb && rm /tmp/nina-ui_*.deb'
```

Its postinst starts her again in every account where she runs, with the new version. The account's own files
(`~/.config/nina`: settings, keys, her panel's token; `~/.local/share/nina`: her memory, plugins) are never touched.
Her screens are in the package (`/opt/nina/ui`, nina-kiosk at the release's `PIN_UI`). A plugin is updated from her
panel's Plugins page (`plugin_upgrade`), not by the package.

The kiosk itself (launcher, screensaver, splash: nina-kiosk's `setup.sh`), when nina-kiosk's `files/` changed:
`git clone` or `git pull` nina-kiosk on the Pi, then `./setup.sh` again (it puts every file again).

## Pascal (development, from main)

Its checkouts are side by side in `~/repo/nina-ai-dev/pascal` (nina-live, nina-core, nina-kiosk, fsttm-live, nina-narratives,
`perotheia-packages/metis-lang`, the plugins); its configs in `nina-ai-dev/pascal/config` (no repository); her binary in
`nina-ai-dev/pascal/bin`; her service is the user unit `nina` (`~/.config/systemd/user/nina.service`, was `acasa-nina`).

**nina-core** holds Nina herself since the split (nina-live `ddc794c`, 2026-12-22): her persona plugin
(`personas/nina`: character, name, voice) and her voice's protocol (`prompts/voice.md`). `config/nina.yaml` reads both
from the nina-core checkout (`persona: ~/repo/nina-ai-dev/pascal/nina-core/personas/nina`,
`voice: ~/repo/nina-ai-dev/pascal/nina-core/prompts/voice.md`), and that checkout stands at the revision nina-live's go.mod
pins (its binary is built with that module), so it moves with every update. A path that is not there is no failure at
her start: she runs without her persona and her voice's protocol, her panel never sends her personas, and her screen
waits its full 8 s (`FIRST_FACE_MS`) before a face (2026-12-24).

```sh
cd ~/repo/nina-ai-dev/pascal && git -C nina-live pull --ff-only && git -C nina-kiosk pull --ff-only
R=$(cd nina-live && go list -m -f '{{.Version}}' github.com/nina-ai-dev/nina-core | sed -E 's/.*-([0-9a-f]{12})$/\1/')
git -C nina-core fetch -q && git -C nina-core checkout -q --detach "$R"   # the revision nina-live pins
nina-live/scripts/persona-build.sh                  # metisc if moved, the image check, the radar
M=$PWD/perotheia-packages/metis-lang
(cd nina-live && CGO_CFLAGS="-I$M/runtime/c" CGO_LDFLAGS="-L$M/runtime/build -Wl,-rpath,$M/runtime/build" \
  go build -o ../bin/nina.new ./cmd/nina) && cp bin/nina bin/nina.prev && mv bin/nina.new bin/nina
systemctl --user restart nina
```

Her screens are served live from `nina-ai-dev/pascal/nina-kiosk/ha-ui/www/nina` (`pascal.yaml`'s `static`): a pull is
enough, then a reload of the page.

## Check after

- `systemctl --user is-active nina` → `active`, still active ~15 s later.
- Pascal: no `persona: open …: no such file or directory` in her log, and her panel's state has her personas
  (`/api/state`: `facts.personas.list`); if not, `config/nina.yaml`'s `persona:` and `voice:` point where nina-core is. Her log on a Pi:
  `sudo journalctl _SYSTEMD_USER_UNIT=nina.service` (a Pi's user journal may have no files).
- Her panel, in a script on the machine (the token never on a command line):
  `curl -s -H @<(printf 'Authorization: Bearer %s\n' "$(cat ~/.config/nina/panel.token)") "$(cat ~/.config/nina/panel.url)/api/state"`
- The kiosk: a screenshot (grim, see nina/persona-testing).
- One silent wake-cycle phrase.

## Recovery

| symptom | cause | fix |
|---|---|---|
| `activating (auto-restart)`, NRestarts climbing | Nina exits at start | `timeout 8 /opt/nina/bin/nina -config ~/.config/nina/nina.yaml` (Pascal: `~/repo/nina-ai-dev/pascal/bin/nina -config ~/repo/nina-ai-dev/pascal/config/nina.yaml`) shows the first error line |
| `error while loading shared libraries: libsherpa-onnx-c-api.so` | the Go module cache was emptied (her binary's runpath points into it) | in her nina-live: `go mod download github.com/k2-fsa/sherpa-onnx-go-linux` (the version in its go.sum), then restart; a rebuild fetches it too |
| a package broke her | the new version | `sudo apt install ./nina-ui_PREVIOUS_arm64.deb` (from its release; up to v0.7.1, `nina-core_…`) puts the one before back; the account's files are the same |
| "no image.json, and 2 images in build/" | a stale composition image beside the new one | the build removes superseded images now; by hand: keep only `home.image.v-$(cat image.golden)` in `catalog/domains/build/` |
| "the composition's image (v-X) is not image.golden's" | a rules change without its hash | a nina-live change to commit (nina/persona-build), not a machine fix |
| `go.mod requires go >= …` | `GOTOOLCHAIN=local` forced with an older Go | leave GOTOOLCHAIN unset (auto) |
| the kiosk shows the screens from before | cog's cache: her panel answers with the files' times, and the new ones were older | `sudo find /opt/nina/ui -type f -exec touch {} +`, then the page again (`cogctl open URL`) |
