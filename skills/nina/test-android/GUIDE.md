# Testing Nina Pocket on the Android emulator

_When:_ a change to the app (nina-pocket), to her screens as the app shows them, or to nina-live's phone side
(`mobile/`) needs checking in the real app; a case in nina-testing `QUEUE.md` says Android. The suite and its queue:
`test-suite/GUIDE.md`. Real phones are the person's: tests and debugging use the emulator only.

## The emulator

Android Studio's AVD `Pixel_7_Nina` (Pixel 7, Android 16 / API 36, x86_64 with Google Play), serial `emulator-5554`.
Always `adb -s emulator-…` (or `ANDROID_SERIAL`): phones on USB are never addressed, not even listed by a tool that
reads every device (Playwright's `_android` mode does: not used). The person sets the app up on it (Google's
sign-in, a plugin's token); tests skip what is not set up.

## The app for it

An x86_64 emulator runs the arm64 app through its ARM translation (Berberis). Only the emulator build gets through:

```sh
cd nina-pocket
EMULATOR=1 DEBUGGABLE=1 REPO_ROOT=<a folder with nina-live, nina-narratives, nina-kiosk, fsttm-live, perotheia-packages/metis-lang, nina-household-plugin, nina-google-plugin, nina-ha-plugin> ./build.sh arm64
adb -s emulator-5554 install -r out/nina-pocket-arm64-emulator.apk   # -d too when the installed one has a higher versionCode (commits on HEAD): its data kept
adb -s emulator-5554 shell monkey -p live.nina.pocket -c android.intent.category.LAUNCHER 1   # then ~35 s to start
```

`EMULATOR=1`: Go built not to read processor features from the host (the translation hands it x86 HWCAP bits that
read as ARM instructions it does not have), onnxruntime left out (no wake word: its start crashes the translation's
signal handling). An x86_64 build is not an option: modernc's libc makes syscalls Android's seccomp kills (SIGSYS).
`DEBUGGABLE=1`: its WebView open to DevTools and `run-as` (its files). `REPO_ROOT` decides which nina-live and nina-kiosk
go in: check out the versions under test there first (`git -C $REPO_ROOT/nina-live log -1`). A build for a real
phone is another thing (VERSION_CODE, signing: the nina-pocket test builds' rules).

## Running the tests

```sh
cd nina-testing && npm run test:android       # ANDROID_SERIAL=emulator-NNNN to pick one
```

`tests/android/app.mjs` finds the app's pid, forwards its WebView's DevTools socket
(`adb forward tcp:PORT localabstract:webview_devtools_remote_<pid>`), reloads her page, waits until it is connected
(the mic button enabled; before that the status says "Nina is not running here") and drives it over the DevTools
protocol. Tests are serial (one app, one screen) and leave the app as they found it. A test: in
`tests/android/app.spec.mjs`, `test("…", async ({ app: { page } }) => …)`; `page.evaluate(fn, …args)` runs in her
page in the app, where her panel is `/api/…` (same origin).

## Looking and debugging by hand

- **Her panel from the host**: `adb -s emulator-5554 forward tcp:8779 tcp:8770`, then `curl 127.0.0.1:8779/api/state`,
  `POST /api/do {action,arg}`, `GET /api/events` (SSE). Remove forwards after (`adb forward --remove tcp:8779`).
- **Her page**: the DevTools forward above, then `Runtime.evaluate` / `Page.captureScreenshot` (the fixture's client;
  Playwright's `connectOverCDP` fails on a WebView). Her settings open in the gear's iframe (`side.html?page=settings`).
- **Her files**: `adb -s emulator-5554 shell run-as live.nina.pocket cat files/…` (e.g. `files/.config/nina/place`).
- **Did she restart?** `adb shell pidof live.nina.pocket` before and after.
- **A crash**: `adb logcat -d`, tombstones (`adb shell ls /data/tombstones`); an "undefined instruction" in
  libgojni under the translation means a non-`EMULATOR=1` build or a new CPU feature read.

## Rules

- Never type a secret into the emulator or the app: the person enters keys and tokens; tests skip until they do.
- Never the physical phones (their serials are not emulator-…), never a PIN or an unlock.
- No sound after 22:00: the emulator plays through this machine's speakers when her voice is on.
