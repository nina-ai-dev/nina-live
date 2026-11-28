# The plugin registry (step 3, 2026-11-28)

`plugin/` holds the registry of plugins' Go parts (their bindings). It is how a plugin's code reaches her
without nina-live importing it.

- **Registering.** A plugin's Go part is a package in the plugin's own repository (`binding/`). It registers
  itself in `init`: `plugin.Register(p)`, where `p.Name()` is its `plugin.yaml` name. The deployment's binary
  links the plugins it ships:
  - nina-ha-integration's `cmd/nina` (Home Assistant, Google, Communicator);
  - the tablet's `mobile/` (Google; its Android tools are the app's own).

  A name registered twice is a build mistake, and it panics.
- **Activating.** A registered part does nothing until the deployment lists the plugin: `nina.yaml plugins:
  [{name, path, config}]`, or a plugin installed from a marketplace (marketplace.md). `plugin.Activate` returns
  the listed plugins with a registered Go part, in the list's order. A listed plugin with no Go part in this
  binary brings its cards and domains only.
- **Faces** (each optional):
  - `Wire(ctx, env, *Wiring)` brings its backends: her agenda, the read tools' lists and calendars, the
    albums, its tools. A part the deployment already has stays the deployment's; an empty part is filled by the
    first plugin in the list's order. Tools are added.
  - `Integrations()` brings its steps in her guided setup, after her own.
  - `env` is its name, its checkout, its `config` map, the path expander and a logger.
- **Errors.** One plugin's error is reported, and the others still wire.
- **Leaf package.** `plugin/` imports only packages below the app (agenda, setup, tasks). A plugin imports
  `plugin/` and those; nina-live never imports a plugin. `app.Reader` and `app.Named` are the registry's types.

## The way there

1. **3a (this):** the registry, the faces and the app's use of them. No plugin registers yet, so nothing
   changes on any machine.
2. **3b:** the Google code moves into nina-google-plugin `binding/` behind `Wire` and `Integrations`:
   - `services/google`, `creds`, `youtube`, the photos, and the Google parts of `setup` and `app/services.go`;
   - `setup` then exports what a plugin's steps need, and loses its Google imports.

   cmd/nina and mobile/ link it.
   **3b-1 (done, bc7bc9a):** the setup engine's hooks. `Integration.Act`, `View` and `Close`, and `Step.Extra`,
   plus exported helpers. The engine's flow names no Google.

   **3b-2 (done, 33a1bf1; moved b16121d):** the plugin in nina-google-plugin `binding/` (with `google/`, `youtube/`,
   `cmd/nina-google-auth`, `cmd/nina-photos`), linked by cmd/nina; certified as v0.4.0-rc1 against v0.3.0. Its plan was:
   - **The setup and the backends move together**, because one `creds.Store` holds her token for both the
     sign-in and her agenda.
   - **`Wiring` grows:**
     - `Lists` (the read tools' lists and calendars, merged by part with the deployment's and the weather's in
       the app's composition);
     - `Agenda` (the app wraps it so an edit pokes the observer);
     - `Lines` (what the plugin observes, for her silent context);
     - `Photos` (the Picker, with `plugin.PickerSession`);
     - `Videos` (her screen tool's search and playlists, with `plugin.Video`).
   - **The plugin's state** holds its chosen services (read back from her log through `Env.Last`), the sign-in,
     and its paths and endpoints.
   - **Compatibility:** a deployment's `services.google` and `youtube` config sections list google-services and
     are its config, so Pascal, the Pi and the tablet need no config change.
   - **Moved into nina-google-plugin:** `services/google`, `youtube`, `setup/google.go` with the google_project,
     google and youtube integrations, `cmd/nina-google-auth` and `cmd/nina-photos`. `creds` stays in nina-live:
     it is the persona's OAuth token holder, and others may use it.
   - **The binaries** (`cmd/nina`, `mobile/`) link `nina-google-plugin/binding`.
   - **Checks:** the setup's Google tests move with it; a real-Nina check of the agenda and photos scenarios;
     claudia re-tests the setup page on Pascal and the phone.
3. **3c:** the same for Home Assistant: nina-ha-integration `hass/`, nina-live `hatools`/`mcp` into
   nina-ha-plugin `binding/`.
4. **Then** the domains: a plugin's precompiled image linked under the director, so no catalog build happens
   per deployment (metis-lang's link of roles).
