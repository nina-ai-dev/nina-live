# Plugin marketplaces (2026-11-28)

The user: *"make a nina plugins marketplace repo which lists the plugins, and enable side developers' plugin
installation from another marketplace, just like in Claude Code."*

- **A marketplace** is a git repository with `.nina-plugin/marketplace.json`: its name, its owner, and its
  plugins. Each plugin has a name (its `plugin.yaml` name, the registry's key), a kind, a version, and a
  source:
  - a `./path` inside the repository;
  - `github` (`repo`) or `git` (`url`), each with a `ref` and a `sha` that pins the certified commit;
  - `builtin` (`app`): it ships inside an app.
- **The official one** is [nina-ai-dev/nina-plugins](https://github.com/nina-ai-dev/nina-plugins). Every Nina
  knows it from the first use. It lists home-assistant, google-services and android (built into nina-pocket),
  and its CI checks the listing: each source's `plugin.yaml` at its pinned commit.
- **Another marketplace** (a side developer's) is added by the person: `nina-plugin marketplace add owner/repo`
  (or a git URL or a path). Adding one is the person's choice to trust its owner.
- **Installing:** `nina-plugin install name[@marketplace]`. The source is checked out at its pinned commit, and
  its `plugin.yaml` must carry the listed name. A name listed in two marketplaces needs the `@`. Then come
  `uninstall`, `update` (fetch the marketplaces again and reinstall at their listed commits) and `list -a`.
- **The state** (`market/`), as Claude Code keeps its own, under `~/.local/share/nina/plugins`:
  - `known_marketplaces.json`;
  - `installed_plugins.json`;
  - `marketplaces/<name>/`;
  - `cache/<marketplace>/<plugin>/`.
- **Loading:** at her start the app adds the installed plugins after the deployment's own (`nina.yaml
  plugins:`). If both name the same plugin, the deployment's entry wins. `plugin_store` moves the state;
  `none` turns it off.

**What an installed plugin brings today:** its manifest and its cards (`web/`, plugin-cards.md). Its domains join
her composition, and its bindings load, with the registry (plugins.md, the way there, step 3). A third party's
knowledge reaches her rules only certified in the composition, and its Go bindings are compiled in. So a
marketplace plugin cannot run code in her core today. Its cards run on her screens, which is why a marketplace
is added only by the person.

## The API her screens use (the tablet: no git, no command line)

The user: *"marketplace needs a Go API for the tablet app. Only ha integration can use cmd utils."*

- **`market.Store`** is the Go API: `AddMarketplace`, `UpdateMarketplace`, `RemoveMarketplace`, `Available`,
  `Install`, `Uninstall`, `Installed`.
  - It needs no git. A GitHub repository (owner/repo, or a `github` source) comes as its tarball from
    codeload.github.com, and its commit is the archive's own.
  - A local path is copied.
  - Only a `git` source (any other git URL) needs the git binary, so the official listing uses `github` sources.
- **Her panel** (app/market.go) gives her settings page the same operations as `plugin_…` actions through
  `/api/do`, and a `market` field in the settings event.
  - Actions: `plugin_market_add FROM`, `plugin_market_remove NAME`, `plugin_market_update [NAME]`,
    `plugin_install NAME[@MARKET]`, `plugin_uninstall NAME`, `plugin_restart`, `plugin_refresh`.
  - The view: `{marketplaces: [{name, from, official, commit}], available: [{id, name, marketplace, kind,
    category, version, description, builtin, installed}], installed: [{name, marketplace, version, commit}], restart, last}`.
    `restart` is true once something was installed or uninstalled; `last` is the last action's outcome, in words.
- **The tree** (the user, 2026-12-12: the plugins listed in bulk were hard to find). The maintainer: *"the category
  enumeration should stay with marketplace, but actual tag should be in plugin."*
  - The categories there are: the listing's `categories`, branches in order (`name`, `title`, `description`, `groups`).
    Several marketplaces make one tree, the official one's first (`market/category.go`). Nothing is enumerated in Nina
    or on her screens; the view has them as `categories`.
  - A plugin's tag: `category` in its `plugin.yaml`, `branch` or `branch/group`, read where she loaded it. Its entry's
    copy only places a plugin not fetched yet (or a version without a tag); the marketplace's check refuses a copy that
    differs.
  - A plugin with no tag, or of a branch no marketplace lists, is under Other, never refused. A listing without
    `categories` (an older one) gives the plain list.
- **`nina-plugin`** is the same store from the command line, for a Home Assistant machine.
