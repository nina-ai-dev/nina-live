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
3. **3c:** the same for Home Assistant: nina-ha-integration `hass/`, nina-live `hatools`/`mcp` into
   nina-ha-plugin `binding/`.
4. **Then** the domains: a plugin's precompiled image linked under the director, so no catalog build happens
   per deployment (metis-lang's link of roles).
