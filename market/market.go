// Package market installs Nina's plugins from marketplaces, as Claude Code does (the user, 2026-11-28: "make a
// nina plugins marketplace repo which lists the plugins, and enable side developers' plugin installation from
// another marketplace"). A marketplace is a git repository whose .nina-plugin/marketplace.json lists plugins and
// where each one's source is. The official one, nina-ai-dev/nina-plugins, is known from the start; any other is
// added by the person. A plugin installs as name@marketplace: its source is checked out (at the listed commit
// when the listing pins one), its plugin.yaml must carry the listed name, and it is recorded as installed. The
// app loads the installed plugins beside the deployment's own (nina.yaml plugins:).
//
// What an installed plugin brings today: its manifest and its cards (web/: docs/design/plugin-cards.md). Its
// domains join her composition, and its bindings load, with the registry (docs/design/plugins.md, the way
// there): a plugin's knowledge reaches her rules only certified.
//
// The state, under Root (default ~/.local/share/nina/plugins), as Claude Code keeps its own:
//
//	known_marketplaces.json   the marketplaces added: name → where from, its checkout
//	installed_plugins.json    the plugins installed: name → marketplace, version, commit, checkout
//	marketplaces/<name>/      each marketplace's checkout
//	cache/<market>/<plugin>/  each installed plugin's checkout
package market

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrProcessPlugin: a plugin whose code is a process of its own (plugin.yaml process: exec:), no longer run: every
// plugin is a WASM module in her process, the same file on every machine (plugin-unification, the maintainer,
// 2026-12-09). Its module version comes from her marketplace.
var ErrProcessPlugin = errors.New("a plugin process (process: exec:), which Nina no longer runs: only its module version (module: wasm:) installs")

// Official is the marketplace every Nina knows: the plugins the nina-ai-dev organization certifies.
const Official = "nina-ai-dev/nina-plugins"

// ManifestPath is where a marketplace's listing is, in its repository.
const ManifestPath = ".nina-plugin/marketplace.json"

// Marketplace is a marketplace's listing (its marketplace.json).
type Marketplace struct {
	Name        string `json:"name"`
	Owner       Owner  `json:"owner"`
	Description string `json:"description,omitempty"`
	// Categories: the branches and groups of the tree her settings draw (category.go); each plugin's tag names one
	Categories []Category `json:"categories,omitempty"`
	Plugins    []Entry    `json:"plugins"`
}

type Owner struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Entry is one plugin in a listing.
type Entry struct {
	Name        string `json:"name"` // its plugin.yaml name: the registry's key
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Kind        string `json:"kind,omitempty"` // knowledge | endpoints | full
	// Category: a copy of its plugin.yaml's tag, branch[/group], for one not installed yet (category.go: "skills/home")
	Category string `json:"category,omitempty"`
	// Brings: the plugins of the same marketplace an install of it brings along when they are not there (nina-narratives
	// methodology/PREMISES-AND-ROLES.md: a device plugin gives her devices she sees and does nothing with until the
	// household's rules are installed, so a device plugin asks for household here, and installing one brings it)
	Brings      []string `json:"brings,omitempty"`
	Source      Source   `json:"source"`
	Certificate string   `json:"certificate,omitempty"` // where its owner's certificate is (a release asset)
	// PackageSHA256: the digest of the rules it brings (ontolink.Digest of its package's image and dir), as certified:
	// what a person trusts when installing it (nina-live packages.go: never the plugin's own word)
	PackageSHA256 string `json:"package_sha256,omitempty"`
	Homepage      string `json:"homepage,omitempty"`
	// Needs: what the deployment must have for it to work ("hass": a Home Assistant; "android": her app on a phone or
	// tablet; "machine": a computer of her own, a Pi or a PC, whose temperature the host plugin watches); her screens hide a plugin whose needs the deployment lacks
	Needs []string `json:"needs,omitempty"`
	// Targets: a copy of its plugin.yaml's targets, the devices it is deployed on (targets.go: host, android, ios)
	Targets []string `json:"targets,omitempty"`
	// Versions: its versions for the ontologies each is certified with, newest first (fit.go): a Nina that reads them
	// installs the first that fits her; its own Version and Source above stay what an older Nina installs
	Versions []Version `json:"versions,omitempty"`
	// ReplacedBy: retired, for a Nina that reads it: never installed again, and replaced by these where it is installed
	ReplacedBy []string `json:"replaced_by,omitempty"`
}

// Source is where a plugin is: "./path" inside the marketplace's repository, or {source: github, repo}, {source:
// git, url}, each with a ref and an optional pinned commit (sha), or {source: builtin, app[, repo, path, ref, sha]} (it
// ships inside an app, Android in nina-pocket; repo and path name its data part, installed from here to upgrade it
// without a new app).
type Source struct {
	Kind string `json:"source"`
	Path string `json:"path,omitempty"`
	Repo string `json:"repo,omitempty"`
	URL  string `json:"url,omitempty"`
	Ref  string `json:"ref,omitempty"`
	SHA  string `json:"sha,omitempty"`
	App  string `json:"app,omitempty"`
}

// UnmarshalJSON takes a source written as a bare "./path" too.
func (s *Source) UnmarshalJSON(b []byte) error {
	var p string
	if json.Unmarshal(b, &p) == nil {
		*s = Source{Kind: "path", Path: p}
		return nil
	}
	type raw Source
	return json.Unmarshal(b, (*raw)(s))
}

// Known is a marketplace added: where it comes from and its checkout.
type Known struct {
	From   string `json:"from"`          // owner/repo, a git URL or a local path, as added (without #branch)
	Ref    string `json:"ref,omitempty"` // the branch it was added at ("": its default); its key is then name#branch
	Dir    string `json:"dir"`
	Commit string `json:"commit,omitempty"`
	Added  string `json:"added"`
}

// Installed is a plugin installed from a marketplace.
type Installed struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace"`
	Version     string `json:"version,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Ref         string `json:"ref,omitempty"` // the branch it came from ("": the default): part of its identity
	Path        string `json:"path"`          // its checkout: plugin.yaml there
	Installed   string `json:"installed"`
	// PackageSHA256: its listing's pin of the rules it brings, as it was when installed
	PackageSHA256 string `json:"package_sha256,omitempty"`
	// Previous: the version this one replaced, its files kept beside (Path + "@prev") for a rollback
	Previous *Installed `json:"previous,omitempty"`
}

// Identity is how it is named in her logs and settings: name@marketplace (branch, commit).
func (in Installed) Identity() string {
	c := in.Commit
	if len(c) > 7 {
		c = c[:7]
	}
	return fmt.Sprintf("%s@%s (%s, %s)", in.Name, in.Marketplace, firstOf(in.Ref, "default branch"), firstOf(c, "no commit"))
}

// splitRef: "owner/repo#branch" → its source and branch ("" none).
func splitRef(from string) (string, string) {
	if i := strings.LastIndex(from, "#"); i > 0 {
		return from[:i], from[i+1:]
	}
	return from, ""
}

// marketKey: a marketplace's key, its name, and name#branch when added at a branch (never the same as main's).
func marketKey(name, ref string) string {
	if ref == "" {
		return name
	}
	return name + "#" + ref
}

// Staged is a plugin's new version fetched beside the installed one (Path + ".new"), not yet in place: Swap puts it
// there (the old one kept as Path + "@prev") and records it; Back undoes a Swap; Discard drops what was fetched.
type Staged struct {
	In  Installed
	s   *Store
	new string
	old *Installed // what it replaces (nil: nothing)
}

// Swap puts the staged version in place, the old one's files kept for Back.
func (g *Staged) Swap() error {
	dir, prev := g.In.Path, g.In.Path+"@prev"
	_ = os.RemoveAll(prev)
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, prev); err != nil {
			return err
		}
	}
	if err := os.Rename(g.new, dir); err != nil {
		os.Rename(prev, dir)
		return err
	}
	all, err := g.s.Installed()
	if err != nil {
		return err
	}
	in := g.In
	if g.old != nil {
		o := *g.old
		o.Previous, o.Path = nil, prev
		in.Previous = &o
	}
	all[in.Name] = in
	if err := g.s.save("installed_plugins.json", all); err != nil {
		return err
	}
	return g.s.forget(in.Name) // installed again: no longer removed
}

// Back undoes Swap: the old version's files and record in place again (the new one's dropped).
func (g *Staged) Back() error {
	dir, prev := g.In.Path, g.In.Path+"@prev"
	if g.old == nil {
		return errors.New("nothing to go back to")
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(prev, dir); err != nil {
		return err
	}
	all, err := g.s.Installed()
	if err != nil {
		return err
	}
	all[g.In.Name] = *g.old
	return g.s.save("installed_plugins.json", all)
}

// Discard drops a staged version never swapped in.
func (g *Staged) Discard() { os.RemoveAll(g.new) }

// Store is the plugins' state under Root. It needs no git: a GitHub repository (owner/repo, a github source) comes
// as its tarball over HTTPS (the tablet app has no git, 2026-11-28); a local path is copied; only a git source
// (any other git URL) needs the git binary, where there is one (a Home Assistant machine).
type Store struct {
	Root     string
	Git      string       // the git binary (default "git"), for git sources only
	HTTP     *http.Client // default http.DefaultClient
	Codeload string       // GitHub's archives (default https://codeload.github.com)
	API      string       // GitHub's API (default https://api.github.com): a branch's commit, its archive then
	Releases string       // GitHub's release downloads (default https://github.com): a plugin's module
	Now      func() time.Time
	Has      []string // what the deployment has (nil: not checked): an install needing more is refused
	Target   string   // the device this Nina runs on (targets.go; "": not checked): a plugin for others is refused
	Ontology string   // her ontology's digest (fit.go OntologyDigest; "": not known): which of a plugin's versions fit her
}

// Default is the store at ~/.local/share/nina/plugins.
func Default() *Store {
	h, _ := os.UserHomeDir()
	return &Store{Root: filepath.Join(h, ".local", "share", "nina", "plugins")}
}

func (s *Store) git(dir string, args ...string) (string, error) {
	g := s.Git
	if g == "" {
		g = "git"
	}
	cmd := exec.Command(g, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func (s *Store) now() string {
	if s.Now != nil {
		return s.Now().UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Store) load(file string, v any) error {
	p := filepath.Join(s.Root, file)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		b, err = nil, nil // between save's two renames: the last one is the backup
	}
	if err != nil {
		return err
	}
	if len(b) > 0 && json.Unmarshal(b, v) == nil {
		return nil
	}
	// empty or broken: a save that never reached the disk (an AVD stopped at 00:04, 2026-12-18: installed_plugins.json
	// of 0 bytes, and her market refused every install after it). The previous save's copy, when there is one
	if k, kerr := os.ReadFile(p + ".bak"); kerr == nil && len(k) > 0 {
		if err := json.Unmarshal(k, v); err == nil {
			log.Printf("plugins: %s was %s: its last good copy used", file, map[bool]string{true: "empty", false: "unreadable"}[len(b) == 0])
			return nil
		}
	}
	if len(b) == 0 {
		return nil // nothing kept, nothing to read: as if none (installed plugins are found again by installing them)
	}
	return json.Unmarshal(b, v)
}

// save writes file whole or not at all, kept through a power cut: the new copy synced before it takes the name, the
// one before it kept as file.bak (load reads it when the file is empty or broken).
func (s *Store) save(file string, v any) error {
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	p := filepath.Join(s.Root, file)
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(p); err == nil && len(old) > 0 && json.Valid(old) {
		_ = os.Rename(p, p+".bak")
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	if d, err := os.Open(s.Root); err == nil { // the renames themselves on the disk
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Untouched: no marketplace was ever added to this store, nor removed from it (its known_marketplaces.json never
// written): a fresh install. A list the person emptied is not untouched.
func (s *Store) Untouched() bool {
	for _, f := range []string{"known_marketplaces.json", "known_marketplaces.json.bak"} {
		if _, err := os.Stat(filepath.Join(s.Root, f)); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// Marketplaces are the marketplaces added, by name.
func (s *Store) Marketplaces() (map[string]Known, error) {
	m := map[string]Known{}
	return m, s.load("known_marketplaces.json", &m)
}

// Installed are the plugins installed, by name.
func (s *Store) Installed() (map[string]Installed, error) {
	m := map[string]Installed{}
	return m, s.load("installed_plugins.json", &m)
}

// gitHub is owner/repo when from names a GitHub repository (owner/repo, or its https URL).
func gitHub(from string) (string, bool) {
	f := strings.TrimSuffix(strings.TrimPrefix(from, "https://github.com/"), ".git")
	if strings.Count(f, "/") == 1 && !strings.ContainsAny(f, ":~") && !strings.HasPrefix(f, ".") && !strings.HasPrefix(f, "/") {
		return f, true
	}
	return "", false
}

func local(from string) bool {
	return strings.HasPrefix(from, "/") || strings.HasPrefix(from, ".") || strings.HasPrefix(from, "~")
}

// cloneURL is where a git source is fetched from (owner/repo is GitHub's).
func cloneURL(from string) string {
	if r, ok := gitHub(from); ok {
		return "https://github.com/" + r + ".git"
	}
	return expand(from)
}

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}

// Read reads a marketplace's listing from its checkout.
func Read(dir string) (Marketplace, error) {
	var m Marketplace
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ManifestPath)))
	if err != nil {
		return m, fmt.Errorf("no %s: %w", ManifestPath, err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %w", ManifestPath, err)
	}
	if !validName(m.Name) {
		return m, fmt.Errorf("%s: the marketplace's name %q (letters, digits, -)", ManifestPath, m.Name)
	}
	seen := map[string]bool{}
	for _, e := range m.Plugins {
		if !validName(e.Name) || seen[e.Name] {
			return m, fmt.Errorf("%s: plugin name %q (letters, digits, -; once each)", ManifestPath, e.Name)
		}
		seen[e.Name] = true
	}
	return m, nil
}

func validName(n string) bool {
	if n == "" || len(n) > 64 {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// AddMarketplace adds the marketplace at from (owner/repo, a git URL or a local path): its listing fetched and
// read; its name is the listing's. Adding a marketplace is the person's choice of whom to trust.
func (s *Store) AddMarketplace(spec string) (Marketplace, error) {
	from, ref := splitRef(spec) // owner/repo#branch: that branch's listing, refreshed from it
	tmp, err := os.MkdirTemp(s.ensure("marketplaces"), ".add-")
	if err != nil {
		return Marketplace{}, err
	}
	defer os.RemoveAll(tmp)
	commit, err := s.fetch(from, ref, "", filepath.Join(tmp, "m"))
	if err != nil {
		return Marketplace{}, err
	}
	m, err := Read(filepath.Join(tmp, "m"))
	if err != nil {
		return m, err
	}
	known, err := s.Marketplaces()
	if err != nil {
		return m, err
	}
	key := marketKey(m.Name, ref)
	if k, ok := known[key]; ok && k.From != from {
		return m, fmt.Errorf("a marketplace %q is added already, from %s", key, k.From)
	}
	dir := filepath.Join(s.Root, "marketplaces", strings.ReplaceAll(key, "/", "%2F"))
	_ = os.RemoveAll(dir)
	if err := os.Rename(filepath.Join(tmp, "m"), dir); err != nil {
		return m, err
	}
	known[key] = Known{From: from, Ref: ref, Dir: dir, Commit: commit, Added: s.now()}
	return m, s.save("known_marketplaces.json", known)
}

func (s *Store) ensure(sub string) string {
	d := filepath.Join(s.Root, sub)
	_ = os.MkdirAll(d, 0o755)
	return d
}

// UpdateMarketplace fetches a marketplace's listing again.
func (s *Store) UpdateMarketplace(name string) (Marketplace, error) {
	known, err := s.Marketplaces()
	if err != nil {
		return Marketplace{}, err
	}
	k, ok := known[name]
	if !ok {
		return Marketplace{}, fmt.Errorf("no marketplace %q", name)
	}
	tmp, err := os.MkdirTemp(s.ensure("marketplaces"), ".update-")
	if err != nil {
		return Marketplace{}, err
	}
	defer os.RemoveAll(tmp)
	commit, err := s.fetch(k.From, k.Ref, "", filepath.Join(tmp, "m")) // its branch, when added at one
	if err != nil {
		return Marketplace{}, err
	}
	m, err := Read(filepath.Join(tmp, "m"))
	if err != nil {
		return m, err
	}
	if marketKey(m.Name, k.Ref) != name {
		return m, fmt.Errorf("%s now calls itself %q", k.From, m.Name)
	}
	_ = os.RemoveAll(k.Dir)
	if err := os.Rename(filepath.Join(tmp, "m"), k.Dir); err != nil {
		return m, err
	}
	k.Commit = commit
	known[name] = k
	return m, s.save("known_marketplaces.json", known)
}

// RemoveMarketplace forgets a marketplace; the plugins installed from it stay until uninstalled.
func (s *Store) RemoveMarketplace(name string) error {
	known, err := s.Marketplaces()
	if err != nil {
		return err
	}
	k, ok := known[name]
	if !ok {
		return fmt.Errorf("no marketplace %q", name)
	}
	delete(known, name)
	_ = os.RemoveAll(k.Dir)
	return s.save("known_marketplaces.json", known)
}

// Available is every plugin the added marketplaces list, as name@marketplace.
func (s *Store) Available() ([]string, map[string]Entry, error) {
	known, err := s.Marketplaces()
	if err != nil {
		return nil, nil, err
	}
	all := map[string]Entry{}
	var names []string
	installed, _ := s.Installed()
	for mn, k := range known {
		m, err := Read(k.Dir)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", mn, err)
		}
		for _, e := range m.Plugins {
			// as this Nina would install it (fit.go): the version for her ontology; none for her, or retired and not
			// installed here, is not offered
			fit, ok := e.For(s.Ontology)
			if _, here := installed[e.Name]; !ok || (e.Retired() && !here) {
				continue
			}
			e = fit
			id := e.Name + "@" + mn
			all[id] = e
			names = append(names, id)
		}
	}
	sort.Strings(names)
	return names, all, nil
}

// Listed is a plugin's entry in one marketplace, as its listing has it (not resolved for her: Entry.For).
func (s *Store) Listed(name, marketplace string) (Entry, bool) {
	known, err := s.Marketplaces()
	if err != nil || known[marketplace].Dir == "" {
		return Entry{}, false
	}
	m, err := Read(known[marketplace].Dir)
	if err != nil {
		return Entry{}, false
	}
	for _, e := range m.Plugins {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

// find resolves name or name@marketplace to one listing.
func (s *Store) find(spec string) (string, Entry, Known, error) {
	name, mk, _ := strings.Cut(spec, "@")
	known, err := s.Marketplaces()
	if err != nil {
		return "", Entry{}, Known{}, err
	}
	var hits []string
	var hit Entry
	var hitK Known
	for mn, k := range known {
		if mk != "" && mn != mk {
			continue
		}
		m, err := Read(k.Dir)
		if err != nil {
			continue
		}
		for _, e := range m.Plugins {
			if e.Name == name {
				hits, hit, hitK = append(hits, mn), e, k
			}
		}
	}
	switch {
	case len(hits) == 0 && mk != "" && known[mk].Dir == "":
		return "", Entry{}, Known{}, fmt.Errorf("no marketplace %q (nina-plugin marketplace add …)", mk)
	case len(hits) == 0:
		return "", Entry{}, Known{}, fmt.Errorf("no plugin %q in the marketplaces added", spec)
	case len(hits) > 1:
		sort.Strings(hits)
		return "", Entry{}, Known{}, fmt.Errorf("%q is in %s: say which (%s@%s)", name, strings.Join(hits, ", "), name, hits[0])
	}
	return hits[0], hit, hitK, nil
}

// Install installs a plugin (name or name@marketplace): its source checked out under cache/, at its pinned commit
// when the listing pins one, its plugin.yaml's name the listed one.
func (s *Store) Install(spec string) (Installed, error) {
	g, err := s.Stage(spec)
	if err != nil {
		return g.In, err
	}
	if err := g.Swap(); err != nil {
		g.Discard()
		return g.In, err
	}
	return g.In, nil
}

// Stage fetches a plugin's version beside what is installed (Path + ".new"), checked as Install checks it; the
// installed one is untouched until Swap.
func (s *Store) Stage(spec string) (*Staged, error) {
	g, err := s.stage(spec)
	if g == nil {
		g = &Staged{s: s}
	}
	return g, err
}

func (s *Store) stage(spec string) (*Staged, error) {
	mk, e, k, err := s.find(spec)
	if err != nil {
		return nil, err
	}
	if e.Retired() {
		return nil, fmt.Errorf("%s is retired: %s in its place", e.Name, strings.Join(e.ReplacedBy, " and "))
	}
	fit, ok := e.For(s.Ontology)
	if !ok {
		return nil, unfit(e, s.Ontology)
	}
	e = fit
	if s.Has != nil { // what this deployment has (the app's Backends.Has): a plugin needing more is refused here too
		have := map[string]bool{}
		for _, h := range s.Has {
			have[h] = true
		}
		for _, n := range e.Needs {
			if !have[n] {
				return nil, fmt.Errorf("%s needs %s, which this Nina has not (%s)", e.Name, n, strings.Join(s.Has, ", "))
			}
		}
	}
	if !ForTarget(e.Targets, s.Target) { // its listing's word, before anything is fetched
		return nil, notForTarget(e.Name, e.Targets, s.Target)
	}
	final := filepath.Join(s.ensure(filepath.Join("cache", strings.ReplaceAll(mk, "/", "%2F"))), e.Name) // a branch's key flat
	dir := final + ".new"                                                                                // fetched here; Swap puts it in place
	_ = os.RemoveAll(dir)
	src := e.Source
	var commit string
	switch src.Kind {
	case "builtin":
		// its code ships in the app; what installs from here is its data part, where the entry names one (a GitHub
		// repository and a folder in it: the Android plugin's intent table, tool text, cards), so the app's plugin is
		// upgraded without a new app (the user, 2026-11-29)
		if src.Repo == "" {
			return nil, fmt.Errorf("%s is built into %s: it comes with that app, not installed here", e.Name, src.App)
		}
		if _, ok := gitHub(src.Repo); !ok {
			return nil, fmt.Errorf("%s: github repo %q (owner/repo)", e.Name, src.Repo)
		}
		tmp := dir + ".src"
		_ = os.RemoveAll(tmp)
		_ = os.RemoveAll(dir)
		c, err := s.fetch(src.Repo, src.Ref, src.SHA, tmp)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		sub := filepath.Clean(filepath.Join(tmp, filepath.FromSlash(src.Path)))
		if rel, err := filepath.Rel(tmp, sub); err != nil || strings.HasPrefix(rel, "..") {
			os.RemoveAll(tmp)
			return nil, fmt.Errorf("%s: its path %q leaves its repository", e.Name, src.Path)
		}
		err = copyDir(sub, dir)
		os.RemoveAll(tmp)
		if err != nil {
			return nil, err
		}
		commit = c
	case "path":
		p := filepath.Clean(filepath.Join(k.Dir, filepath.FromSlash(src.Path)))
		if rel, err := filepath.Rel(k.Dir, p); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("%s: its path %q leaves the marketplace", e.Name, src.Path)
		}
		_ = os.RemoveAll(dir)
		if err := copyDir(p, dir); err != nil {
			return nil, err
		}
		commit = k.Commit // its files are the marketplace's
	case "github", "git":
		from := src.URL
		if src.Kind == "github" {
			from = src.Repo
			if _, ok := gitHub(from); !ok {
				return nil, fmt.Errorf("%s: github repo %q (owner/repo)", e.Name, from)
			}
		}
		if from == "" {
			return nil, fmt.Errorf("%s: its source names no repository", e.Name)
		}
		_ = os.RemoveAll(dir)
		c, err := s.fetch(from, src.Ref, src.SHA, dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		commit = c
	default:
		return nil, fmt.Errorf("%s: a source %q this Nina does not know", e.Name, src.Kind)
	}
	var man struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
		Process struct {
			Exec string `yaml:"exec"`
		} `yaml:"process"`
		Module struct {
			Wasm string `yaml:"wasm"`
		} `yaml:"module"`
		Targets []string `yaml:"targets"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err == nil {
		err = yaml.Unmarshal(b, &man)
	}
	if err != nil || man.Name != e.Name {
		os.RemoveAll(dir)
		if err == nil {
			err = fmt.Errorf("its plugin.yaml names %q", man.Name)
		}
		return nil, fmt.Errorf("%s@%s is not a plugin of that name: %v", e.Name, mk, err)
	}
	if !ForTarget(man.Targets, s.Target) { // its own word, the one that counts (a listing may be older)
		os.RemoveAll(dir)
		return nil, notForTarget(e.Name, man.Targets, s.Target)
	}
	if man.Process.Exec != "" && man.Module.Wasm == "" { // a plugin process: no longer run (plugin-unification, 2026-12-09)
		os.RemoveAll(dir)
		return nil, fmt.Errorf("%s@%s: %w", e.Name, firstOf(man.Version, e.Version), ErrProcessPlugin)
	}
	if man.Module.Wasm != "" && src.Kind == "github" { // its code as a WASM module: one file for every machine, from its release
		if err := s.module(src.Repo, firstOf(man.Version, e.Version), man.Module.Wasm, dir); err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
	}
	ref := src.Ref // its branch: its source's, or (a plugin inside the marketplace) the marketplace's
	if src.Kind == "path" {
		ref = k.Ref
	}
	in := Installed{Name: e.Name, Marketplace: mk, Version: firstOf(man.Version, e.Version), Commit: commit, Ref: ref, Path: final,
		Installed: s.now(), PackageSHA256: e.PackageSHA256}
	all, err := s.Installed()
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	g := &Staged{In: in, s: s, new: dir}
	if old, ok := all[e.Name]; ok {
		if old.Marketplace != mk {
			os.RemoveAll(dir)
			return &Staged{In: in, s: s}, fmt.Errorf("%s is installed already, from %s: uninstall it first", e.Name, old.Marketplace)
		}
		o := old
		g.old = &o
	}
	return g, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Uninstall removes an installed plugin and its checkout.
func (s *Store) Uninstall(name string) error {
	all, err := s.Installed()
	if err != nil {
		return err
	}
	in, ok := all[name]
	if !ok {
		return fmt.Errorf("%s is not installed", name)
	}
	delete(all, name)
	_ = os.RemoveAll(in.Path)
	_ = os.RemoveAll(in.Path + "@prev") // the version it replaced, kept for a rollback
	_ = s.SetDisabled(name, false)      // off no more: gone
	if err := s.save("installed_plugins.json", all); err != nil {
		return err
	}
	return s.remember(name)
}

// Removed is the plugins the person uninstalled (removed_plugins.json): one whose Go part is linked into the binary
// stays off until it is installed again (the app's withLinked), though the binary carries it.
func (s *Store) Removed() (map[string]bool, error) {
	var names []string
	if err := s.load("removed_plugins.json", &names); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}

func (s *Store) remember(name string) error {
	r, err := s.Removed()
	if err != nil {
		return err
	}
	r[name] = true
	return s.saveRemoved(r)
}

func (s *Store) forget(name string) error {
	r, err := s.Removed()
	if err != nil || !r[name] {
		return err
	}
	delete(r, name)
	return s.saveRemoved(r)
}

func (s *Store) saveRemoved(r map[string]bool) error {
	names := []string{}
	for n := range r {
		names = append(names, n)
	}
	sort.Strings(names)
	return s.save("removed_plugins.json", names)
}

// fetch puts the repository from (owner/repo or its GitHub URL: the tarball; a local path: copied; another git
// URL: cloned, git needed) at dst, at sha, else ref, else its default branch; its commit ("" when not known).
func (s *Store) fetch(from, ref, sha, dst string) (string, error) {
	if r, ok := gitHub(from); ok {
		at := firstOf(sha, firstOf(ref, "HEAD"))
		if sha == "" && ref != "" { // a branch: its commit now (a branch's archive is cached stale for minutes; a commit's never changes)
			if c, err := s.headOf(r, ref); err == nil {
				at = c
			}
		}
		return s.tarball(firstOf(s.Codeload, "https://codeload.github.com")+"/"+r+"/tar.gz/"+at, dst)
	}
	if local(from) && ref == "" && sha == "" { // a local path at a ref or pinned: a clone, below
		src := expand(from)
		if err := copyDir(src, dst); err != nil {
			return "", err
		}
		c, _ := s.git(src, "rev-parse", "HEAD") // where git is there, and it is a repository
		return c, nil
	}
	g := firstOf(s.Git, "git")
	if _, err := exec.LookPath(g); err != nil {
		return "", fmt.Errorf("%s: a git source needs git on this machine (list it as github, or install git)", from)
	}
	args := []string{"clone", "-q"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	if _, err := s.git("", append(args, cloneURL(from), dst)...); err != nil {
		return "", err
	}
	if sha != "" {
		if _, err := s.git(dst, "checkout", "-q", sha); err != nil {
			return "", fmt.Errorf("its pinned commit: %w", err)
		}
	}
	return s.git(dst, "rev-parse", "HEAD")
}

// module fetches a plugin's WASM module (module: wasm:) from its release: the same file for every machine, at bin/.
func (s *Store) module(repo, version, wasm, dir string) error {
	if strings.ContainsAny(wasm, `/\`) || wasm == ".." || wasm == "." || !strings.HasSuffix(wasm, ".wasm") {
		return fmt.Errorf("module wasm %q: a file name ending .wasm", wasm)
	}
	return s.asset(repo, version, wasm, filepath.Join(dir, "bin", wasm), 0o644, "its module "+wasm, "no module in that release")
}

// asset fetches one file of a GitHub release to path (kept when it is there already: a plugin's own copy).
func (s *Store) asset(repo, version, name, path string, mode os.FileMode, what, missing string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	r, ok := gitHub(repo)
	if !ok || version == "" {
		return fmt.Errorf("%s: no release to take it from (repo %q, version %q)", what, repo, version)
	}
	url := firstOf(s.Releases, "https://github.com") + "/" + r + "/releases/download/v" + strings.TrimPrefix(version, "v") + "/" + name
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s: %s (%s)", what, url, resp.Status, missing)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 256<<20)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// tarball fetches a GitHub archive and puts its files at dst (its top folder dropped); its commit is the archive's
// pax comment (git archive writes the commit there).
// headOf: the commit a GitHub repository's branch is at now (its API's commits/REF as a sha).
func (s *Store) headOf(repo, ref string) (string, error) {
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	req, _ := http.NewRequest("GET", firstOf(s.API, "https://api.github.com")+"/repos/"+repo+"/commits/"+url.PathEscape(ref), nil)
	req.Header.Set("Accept", "application/vnd.github.sha")
	req.Header.Set("Cache-Control", "no-cache") // its answer is cached a minute otherwise
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	sha := strings.TrimSpace(string(b))
	if resp.StatusCode != http.StatusOK || len(sha) != 40 || strings.Trim(sha, "0123456789abcdef") != "" {
		return "", fmt.Errorf("%s at %s: %s", repo, ref, resp.Status)
	}
	return sha, nil
}

func (s *Store) tarball(url, dst string) (string, error) {
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	z, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	return untar(z, dst)
}

// untar writes a tar's files under dst, its first path element dropped. A path leaving dst is refused, and
// links are made last (a file is never written through one); a link must be relative.
func untar(r io.Reader, dst string) (string, error) {
	tr := tar.NewReader(r)
	commit := ""
	type link struct{ at, to string }
	var links []link
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			commit = h.PAXRecords["comment"]
			continue
		}
		name := filepath.FromSlash(h.Name)
		if i := strings.IndexRune(name, filepath.Separator); i >= 0 {
			name = name[i+1:]
		} else {
			continue // the top folder itself
		}
		if name == "" {
			continue
		}
		at := filepath.Join(dst, name)
		if rel, err := filepath.Rel(dst, at); err != nil || strings.HasPrefix(rel, "..") {
			return "", fmt.Errorf("the archive's %q leaves its folder", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(at, 0o755); err != nil {
				return "", err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
				return "", err
			}
			f, err := os.OpenFile(at, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o644)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return "", err
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(h.Linkname) {
				return "", fmt.Errorf("the archive's link %q points at an absolute path", h.Name)
			}
			links = append(links, link{at, h.Linkname})
		}
	}
	for _, l := range links {
		if err := os.MkdirAll(filepath.Dir(l.at), 0o755); err != nil {
			return "", err
		}
		_ = os.Remove(l.at)
		if err := os.Symlink(l.to, l.at); err != nil {
			return "", err
		}
	}
	return commit, nil
}

// copyDir copies a directory (its links as links), never its .git.
func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
			return filepath.SkipDir
		}
		at := filepath.Join(dst, rel)
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			to, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(to, at)
		case fi.IsDir():
			return os.MkdirAll(at, 0o755)
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(at, b, fi.Mode().Perm())
		}
	})
}

// Rollback is a plugin's previous version (kept as Path@prev by an upgrade) exchanged with the one installed: Swap
// puts the previous one in place (the one it replaces kept as @prev, so a rollback can be rolled back), Back exchanges
// them again.
type Rollback struct {
	s    *Store
	name string
}

// RollbackOf: the rollback of a plugin with a previous version kept.
func (s *Store) RollbackOf(name string) (*Rollback, error) {
	all, err := s.Installed()
	if err != nil {
		return nil, err
	}
	in, ok := all[name]
	if !ok {
		return nil, fmt.Errorf("%s is not installed", name)
	}
	if in.Previous == nil {
		return nil, fmt.Errorf("%s has no previous version kept", name)
	}
	if _, err := os.Stat(in.Path + "@prev"); err != nil {
		return nil, fmt.Errorf("%s: its previous version's files are gone", name)
	}
	return &Rollback{s: s, name: name}, nil
}

// Path is where the plugin's files are (the same before and after).
func (r *Rollback) Path() string {
	all, _ := r.s.Installed()
	return all[r.name].Path
}

func (r *Rollback) Swap() error { return r.exchange() }
func (r *Rollback) Back() error { return r.exchange() }

// exchange: the installed and the previous version change places, files and records.
func (r *Rollback) exchange() error {
	all, err := r.s.Installed()
	if err != nil {
		return err
	}
	in, ok := all[r.name]
	if !ok || in.Previous == nil {
		return fmt.Errorf("%s: nothing to exchange", r.name)
	}
	dir, prev, tmp := in.Path, in.Path+"@prev", in.Path+".swap"
	_ = os.RemoveAll(tmp)
	if err := os.Rename(dir, tmp); err != nil {
		return err
	}
	if err := os.Rename(prev, dir); err != nil {
		os.Rename(tmp, dir)
		return err
	}
	if err := os.Rename(tmp, prev); err != nil {
		return err
	}
	old := *in.Previous
	cur := in
	cur.Previous, cur.Path = nil, prev
	old.Path, old.Previous = dir, &cur
	all[r.name] = old
	return r.s.save("installed_plugins.json", all)
}

// Disabled is the plugins the person turned off (disabled_plugins.json): not started, not shown, until on again.
func (s *Store) Disabled() (map[string]bool, error) {
	d := map[string]bool{}
	err := s.load("disabled_plugins.json", &d)
	return d, err
}

// SetDisabled turns a plugin off (true) or on again (false), kept across her restarts.
func (s *Store) SetDisabled(name string, off bool) error {
	d, err := s.Disabled()
	if err != nil {
		return err
	}
	if off {
		d[name] = true
	} else {
		delete(d, name)
	}
	return s.save("disabled_plugins.json", d)
}
