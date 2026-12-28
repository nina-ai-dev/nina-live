# Releasing Nina: nina-ui and the plugins that move with her

_When:_ Cut a release of nina-ui (nina-live: her core and her window, with her rules and screens) and of the plugins that must go with it:
freeze the mains, check the gate, pin, tag, list them in the marketplace, update the machines and check each. Written
during the 0.7.0 batch (2026-12-16). A release plan (what moved, the version each gets) comes first, from the person
who certified the batch; this guide is how it goes out.

## What goes out, and why together

- **nina-ui** (nina-live; nina-core until 2026-12-22) is one package per architecture (`nina-ui_VERSION_amd64.deb`,
  `_arm64.deb`). It carries her window (nina-xdg-integration at `PIN_WINDOW`) and
  her rules and images (nina-narratives at `PIN_NARRATIVES`), her screens (nina-kiosk at `PIN_UI`), her personality
  plugin (nina-personality-plugin at `PIN_PERSONALITY`, in /opt/nina/plugins/personality, listed `shipped: true`: a
  later install from her marketplace runs in its place) and the compiler that built them (metis-lang at
  `PIN_METIS_LANG`), all pinned in `.github/workflows/release.yml`. metis-runtime and
  metis-worlds are Go modules pinned by nina-live's `go.mod`: no release of their own.
- **Each plugin** is its own repository, tagged `vX.Y.Z`, with `version:` in its `plugin.yaml`. Plugins with a
  `release.yml` build their binaries or `.wasm` on the tag; household and personality have none (their images ship
  built).
- **The marketplace** (nina-plugins, `.nina-plugin/marketplace.json`) lists each plugin at a version and a full
  40-hex commit; that commit, not the tag, is what a machine installs.
- When nina-core's plugin contract changes (0.7.0: a plugin is read by its port, a bridge.yaml refused), the old
  plugins cannot load on the new core nor the new on the old: release them together, a minor version each (0.x:
  breaking), each entry's notes saying "needs Nina X.Y.0".
- Nina Pocket (nina-pocket, the Android app) has its own release; it is not in a core batch unless the plan says so.

## 1. Freeze

Record each repository's main: the release is those commits. Nobody pushes to them until the marketplace is
published (tell the other agents; in practice: everyone else has stopped).

```sh
for r in nina-live nina-kiosk nina-narratives nina-ha-plugin nina-google-plugin nina-kitchen-plugin nina-personality-plugin \
         nina-household-plugin nina-communication-plugin nina-tuya-plugin nina-prana-plugin nina-host-plugin \
         nina-search-plugin nina-travel-plugin nina-feeds-plugin nina-plugins; do
  echo "$r $(gh api repos/nina-ai-dev/$r/commits/main -q .sha | cut -c1-7)"; done
```

## 2. The gate: CI green on those mains

Nothing is tagged on red. Check each workflow on the frozen commit (`gh run list -R nina-ai-dev/REPO -b main`):
nina-live `ci`; nina-narratives `catalog`; nina-ha-plugin `certify`, `python`, `rigs`, `module`; nina-google-plugin
`certify`, `go`; nina-personality-plugin `certify`; nina-household-plugin `certify`, `image`, `python`; nina-kitchen-plugin `go`, `package`; each small plugin's `go`. A red
goes to whoever certifies the batch (nina-controller) before any tag, with its failing lines
(`gh run view -R … ID --log-failed`). A stale golden is regenerated with the CI's own pins (its workflow's
`PIN_METISPY`, `PIN_METIS_LANG`), never with whatever is installed locally.

Goldens a package's CI checks (nina-household-plugin certify: `goldens/day.out.jsonl` of air, comfort, scenes) go stale
when shared rules move (2026-12-16: "left home; came home; dawn" became "home edge" in each script's line 1). Check
**every** package the step covers before pushing a fix, not only the one that failed, or CI fails on the next:

```sh
cd nina-narratives/devices      # PYTHONPATH: metispy at CI's PIN_METISPY, and nina-narratives/sitl (nina_world)
for p in air comfort scenes glow; do [ -d $p/goldens ] && python -m metis.catalog --root . golden --check $p; done
python -m metis.catalog --root . golden comfort   # rewrites it; then commit it in the plugin, as "mechanical"
```

A new constant of one of her types needs its row in `ontology/behavior/meaning/align.yaml` (an IRI and a SKOS
match, or `nina_only` with a reason), or `check.py` says INCONSISTENT and every catalog certify is red (2026-12-16:
`halt.moot`). `python3 ontology/check.py alignment` checks just that.

A push to a frozen repository during the gate cancels the frozen commit's run: narratives' catalog workflow has
`concurrency: catalog-${{ github.ref }}, cancel-in-progress: true` (2026-12-16: 07fa29f's run, cancelled by
2125197). Re-running the frozen one would cancel the newer one in turn. Either ask that nothing lands during the gate,
or take the newer run as the gate when `git diff FROZEN..NEWER` touches nothing that ships (the controller decides),
and keep the pin at the frozen commit.

## 3. Pins and images that must name the release

- **nina-ui**: in `release.yml` set `PIN_NARRATIVES`, `PIN_UI`, `PIN_PERSONALITY` and `PIN_WINDOW` to the frozen
  nina-narratives, nina-kiosk and nina-personality-plugin mains (full 40-hex), one commit on main (tree.sh refuses a
  personality image whose ontology is not her core image's: rebuild it first, below); `PIN_METIS_LANG` moves only with the compiler. A main build takes main;
  a tag build takes the pins (the release's `VERSIONS` file lists them: check it).
- **nina-live `go.mod`**: the metis-runtime and metis-worlds versions are what was certified; nothing to bump at
  release time unless the plan says so.
- **The shipped images** (a machine has no compiler): the household's (nina-household-plugin
  `image/domains/build/household.image.v-<hash>`; named office until 2026-12-19) and her personality's (nina-personality-plugin
  `domains/build/personality.image.v-<hash>`, whose units are copies of nina-narratives `workspaces/personality`:
  copy them again first). If nina-narratives moved after a shipped image (its ontology is a link to hers), rebuild
  it before its plugin's tag; the household's, run from its `image/` folder:

```sh
export METISC=…/metis-lang/src/metisc          # the CI pin (PIN_METIS_LANG); first rebuild the shipped image from
cd nina-household-plugin/image/domains         # its main and compare it byte for byte, paths neutralized
rm -rf build/household.image.v-* && METIS_HOME="$PWD" "$METISC" build .     # prints: image household v-NEW
cd .. && python3 scripts/build_paths.py neutral domains                     # no machine's paths in image.lock
sed -i 's#^!image/domains/build/household.image.v-OLD/#!image/domains/build/household.image.v-NEW/#' ../.gitignore   # the repository's, one folder up
echo "NEW nina-core X.Y.Z with nina-narratives SHA (why)" >> domains/image.golden
git add -A domains/build ../.gitignore domains/image.golden && python3 scripts/build_paths.py check   # exit 0
```

  The image.golden file is one line per nina-core it is certified with; the last line is what ships.

## 4. Versions and tags

One commit on each main: `version:` in `plugin.yaml`, and `const Version` in `plugin/plugin.go` where a plugin has
one (kitchen, travel, feeds). Find every place with `git grep -F OLD -- ':!*.sum'`. Then tag `vX.Y.Z` on that
commit and push the tag; a plugin with a `release.yml` builds its assets on the tag: wait for them before the
marketplace. Order (the dependencies first): household, home-assistant, google, kitchen, personality, then
communication, tuya, prana, host, search, travel, feeds; nina-ui first of all (nina-live's tag builds the packages).

```sh
sed -i 's/^version: OLD$/version: NEW/' plugin.yaml && git commit -am "NEW: …" && git push origin HEAD:main
git tag -a vNEW -m "NEW: needs Nina X.Y.0" && git push origin vNEW
gh run list -R nina-ai-dev/REPO -w release -L 1        # its assets: gh release view vNEW -R nina-ai-dev/REPO
```

**Trap: a plugin released outside the batch.** On 2026-12-16 kitchen v0.3.4 was tagged at 10:15 by another
session (a cloud session, to fix nina-testing's plugins workflow), its port already in, while the plan gave
kitchen 0.4.0. Do not delete such a release: tag the batch's version on top (a version bump only) and list that one.
Before tagging, list each repository's newest tag (`git tag --sort=-v:refname | head -1`) against the plan.

## 5. The marketplace

nina-plugins, `.nina-plugin/marketplace.json`, one commit for the batch. For each plugin released:

- `version`: the new one; `source.sha`: the **full 40-hex** commit of its tag (`git rev-list -n1 vX.Y.Z`), never a
  branch; `source.ref` stays `main`.
- `package_sha256`: only where the plugin's `plugin.yaml` brings a package of rules (`module:`/`package:`; today the
  kitchen). It is the digest of that commit's package as Nina computes it (nina-live `ontolink.Digest`);
  `scripts/check.py --fetch` says the right one when the listed one is wrong. Without it Nina refuses its rules.
- A core the plugins need: an entry has no field for it (`needs` is the deployment's: hass, android, machine), so say
  it in its `description` ("needs Nina 0.7.0").

```sh
python3 scripts/check.py . --fetch --ontology ../nina-narratives/ontology     # every entry fetched at its sha: green
git commit -am "the 0.7.0 batch: …" && git push origin HEAD:main               # its CI (check.yml) runs the same
```

## 6. Update the machines, then check each

Machines run the package, never a build; plugins come from the marketplace (machine-update/GUIDE.md).

| machine | how | reach |
|---|---|---|
| a desktop or a Pi (nuc: amd64, nina-home: arm64) | `gh release download vX.Y.Z -R nina-ai-dev/nina-live -p 'nina-ui_*_ARCH.deb'`, scp, `sudo apt install -y ./…deb`; then `nina-plugin update` as the account she runs in | `ssh nuc`, `ssh nina-home.local` (the tailnet refuses ssh to nina-home) |
| the Fire tablet, the Pixel 7 emulator | Nina Pocket is its own release: a core batch changes them only when the plan says (their plugins come with the app) | `adb -s SERIAL` only, never an unnamed device. The Fire 7 may be on a second adb server: `ANDROID_ADB_SERVER_PORT=5038 adb -s SERIAL` (its serial: `adb devices` on that server); the emulator is `emulator-5554`. Never kill an adb server: another session may own it |

Pascal (the development desktop) is not a package machine: nina/machine-update's Pascal section. Bring every
checkout it builds from to the release first, the plugins' too (`nina-ai-dev/pascal/nina-*-plugin`: the catalog links their
packages; a stale one fails the image with an arity mismatch), metis-lang at the release's `PIN_METIS_LANG`; then
`bin/nina` (keep the one before), `nina-plugin update`, restart.

The check, on each machine, in this order (silent: no sound at night, no message to anyone, clean up):

1. The service stays up: `systemctl --user is-active nina` → `active`, again ~15 s later; `dpkg-query -W nina-ui`
   names the new version. **Restart her a second time after the plugins' update:** her start replays the events the
   first start wrote (2026-12-16: the first start was fine, the second panicked; 0.7.1).
2. Her image: her log at start says whose rules she runs (`her rules: household's image and day (the widest
   installed)`, or personality's, or her own) and no "uncertified". The image is that plugin's shipped build at its
   `image.golden` (household: `image/domains`; personality: `/opt/nina/plugins/personality/domains`, or its
   marketplace upgrade); with neither, `/opt/nina/catalog/domains/build/persona.image.v-*` is
   `/opt/nina/catalog/domains/image.golden`'s.
3. Each plugin starts: her log's `plugin NAME: ready` for every plugin `nina-plugin list` shows, and for a plugin with
   a process its health: the world stream's `plugin` events, `link` `well` (`unset`: its service is not configured,
   e.g. kitchen with no Mealie). A Pi's user journal is empty: `sudo journalctl _SYSTEMD_USER_UNIT=nina.service`.
4. One silent wake-cycle phrase (persona-testing/GUIDE.md), e.g. `NAME.` / `What day is it today?` /
   `Go to sleep. | asleep`: 3/3 and no tool that changes anything. Address the machine's **active persona** (the
   `personas` event's `active`: the nuc's is Solenne; "Nina, …" is `not_hers` there) and use a voice that says the
   name (`-voice af_heart`; am_puck's "Solenne" is heard "So, Lynn"). A panel with a token refuses fsttm-live's
   wake-cycle (it sends none, 2026-12-16): run it from Pascal (its TTS socket) through `ssh -N -L PORT:127.0.0.1:8770
   HOST`, with the token read into a 0600 file and deleted after; stop the tunnel by its own pid.
5. Remove what the check created (a test event, a timer, a file, a tunnel); leave the person's settings as they were.

**Trap: a machine that does not start after the release.** Stop the service (a crash loop restarts it every few
seconds), copy her `nina.db` with its `-wal`/`-shm` while she is stopped (0600, scratch, never committed), and find
the cause on the copy; never move or delete her rows. Prove a fix by booting the new binary on the copy (`HOME` a
scratch dir with her data and no plugins, panel on another port, `audio.device: none`, a sink that is not there, no
narration, her player nowhere, under `env -i`), only then on the machine. 2026-12-16: Pascal panicked at every start
("semworld: no variable bedroom.temperature"): two plugins described one room in an order the world did not expect;
fixed in metis-worlds 5e2a8af, released as nina-core 0.7.1 (the plugins and the marketplace unchanged).

## 7. Report

To whoever certified the batch: the tags (repository and sha), the marketplace commit, what each machine showed,
and any red with its lines. Then lift the freeze.
