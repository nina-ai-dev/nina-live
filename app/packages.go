package app

// An installed plugin's own rules (docs/design/module-hosts.md): a plugin whose plugin.yaml module: declares a
// package (package: {name, dir, image}, paths in its install) has it loaded beside her domains when it is on, and
// taken away when it is turned off (core/packages.go). Its SHA-256 is never the plugin's own word: its marketplace
// listing pins it (package_sha256, kept in its install record), or her deployment's own plugin entry does; without
// a pin it is not loaded.

import (
	"context"
	"fmt"
	stdlog "log"
	"path/filepath"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/core"
)

// PackageDecl is a module's own rules, as its plugin.yaml declares them.
type PackageDecl struct {
	Name  string `yaml:"name"`  // its domain: the name in its image and its bridge
	Dir   string `yaml:"dir"`   // its bridge.yaml and intent.yaml, in its install
	Image string `yaml:"image"` // its image (image.json, tools.json, members/<name>/), in its install
}

// packageOf: the plugin's package, its files inside its install and its pin.
func packageOf(pl Plugin, proc Process) (ontolink.Package, error) {
	d := proc.Package
	if d == nil {
		return ontolink.Package{}, fmt.Errorf("it declares no package")
	}
	if d.Name == "" || d.Dir == "" || d.Image == "" {
		return ontolink.Package{}, fmt.Errorf("module.package needs its name, dir and image")
	}
	root := expand(pl.Path)
	in := func(p string) (string, error) {
		full := filepath.Join(root, p)
		if rel, err := filepath.Rel(root, full); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(p) {
			return "", fmt.Errorf("its package's %q is outside its install", p)
		}
		return full, nil
	}
	dir, err := in(d.Dir)
	if err != nil {
		return ontolink.Package{}, err
	}
	image, err := in(d.Image)
	if err != nil {
		return ontolink.Package{}, err
	}
	if pl.PackageSHA256 == "" {
		return ontolink.Package{}, fmt.Errorf("no package_sha256 pinned for it (its marketplace listing, or her plugin entry): its rules are not loaded")
	}
	return ontolink.Package{Name: d.Name, Dir: dir, Image: image, SHA256: pl.PackageSHA256}, nil
}

// loadPackages: every listed plugin that is on and brings its own rules; one that is off has its card only (her
// voice's tools are made once: turned on while she runs, it is there already).
func (a *App) loadPackages(listed []Plugin) {
	for _, pl := range listed {
		if a.live != nil && a.live.isOff(pl.Name) {
			a.packageCard(pl)
			continue
		}
		a.loadPackage(pl)
	}
}

func (a *App) packageCard(pl Plugin) {
	if a.K == nil || pl.Path == "" {
		return
	}
	proc, _, ok, _ := pluginProcess(expand(pl.Path))
	if !ok || proc.Package == nil {
		return
	}
	pkg, err := packageOf(pl, proc)
	if err == nil {
		err = a.K.PackageCard(core.PluginPackage{Plugin: pl.Name, Pkg: pkg})
	}
	if err != nil {
		stdlog.Printf("plugin %s (off): no card: %v", pl.Name, err)
	}
}

// loadPackage: the plugin's own rules beside hers, if it declares them; why not, in her log.
func (a *App) loadPackage(pl Plugin) {
	if a.K == nil || pl.Path == "" {
		return
	}
	proc, _, ok, _ := pluginProcess(expand(pl.Path))
	if !ok || proc.Package == nil {
		return
	}
	pkg, err := packageOf(pl, proc)
	if err == nil {
		err = a.K.LoadPackage(core.PluginPackage{Plugin: pl.Name, Pkg: pkg, Read: a.moduleRead(pl.Name)})
	}
	if err != nil {
		stdlog.Printf("plugin %s: its own rules are not loaded: %v", pl.Name, err)
		return
	}
	stdlog.Printf("plugin %s: its own rules loaded (%s, sha256 %s)", pl.Name, pkg.Name, pkg.SHA256)
}

// unloadPackage: a plugin turned off or uninstalled: its own rules taken away (nothing of them left going).
func (a *App) unloadPackage(name string) {
	if a.K == nil {
		return
	}
	if err := a.K.UnloadPackage(name); err != nil {
		stdlog.Printf("plugin %s: its own rules taken away: %v", name, err)
	}
}

func (a *App) listedPlugin(name string) Plugin {
	if a.live == nil {
		return Plugin{}
	}
	for _, p := range a.live.listedNow() {
		if p.Name == name {
			return p
		}
	}
	return Plugin{}
}

// moduleRead: a tool of the plugin's module, called over its MCP (the readings its rules declare).
func (a *App) moduleRead(name string) func(ctx context.Context, tool string, args map[string]any) (string, error) {
	ps := &procSkill{name: name, procs: func() *procs { return a.procs }}
	return func(ctx context.Context, tool string, args map[string]any) (string, error) {
		var s string
		err := ps.call(ctx, tool, args, &s)
		return s, err
	}
}
