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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Official is the marketplace every Nina knows: the plugins the nina-ai-dev organization certifies.
const Official = "nina-ai-dev/nina-plugins"

// ManifestPath is where a marketplace's listing is, in its repository.
const ManifestPath = ".nina-plugin/marketplace.json"

// Marketplace is a marketplace's listing (its marketplace.json).
type Marketplace struct {
	Name        string  `json:"name"`
	Owner       Owner   `json:"owner"`
	Description string  `json:"description,omitempty"`
	Plugins     []Entry `json:"plugins"`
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
	Source      Source `json:"source"`
	Certificate string `json:"certificate,omitempty"` // where its owner's certificate is (a release asset)
	Homepage    string `json:"homepage,omitempty"`
}

// Source is where a plugin is: "./path" inside the marketplace's repository, or {source: github, repo}, {source:
// git, url}, each with a ref and an optional pinned commit (sha), or {source: builtin, app} (it ships inside an
// app: Android in nina-pocket).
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
	From  string `json:"from"` // owner/repo, a git URL or a local path, as added
	Dir   string `json:"dir"`
	Added string `json:"added"`
}

// Installed is a plugin installed from a marketplace.
type Installed struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace"`
	Version     string `json:"version,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Path        string `json:"path"` // its checkout: plugin.yaml there
	Installed   string `json:"installed"`
}

// Store is the plugins' state under Root.
type Store struct {
	Root string
	Git  string // the git binary (default "git")
	Now  func() time.Time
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
	b, err := os.ReadFile(filepath.Join(s.Root, file))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (s *Store) save(file string, v any) error {
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := filepath.Join(s.Root, file+".tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.Root, file))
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

// cloneURL is where a marketplace or plugin is fetched from: owner/repo is GitHub's; a URL or a local path as given.
func cloneURL(from string) string {
	if strings.Contains(from, "://") || strings.HasPrefix(from, "git@") || strings.HasPrefix(from, "/") ||
		strings.HasPrefix(from, ".") || strings.HasPrefix(from, "~") {
		return expand(from)
	}
	if strings.Count(from, "/") == 1 {
		return "https://github.com/" + from + ".git"
	}
	return from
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

// AddMarketplace adds the marketplace at from (owner/repo, a git URL or a local path): its checkout, its listing
// read; its name is the listing's. Adding a marketplace is the person's choice of whom to trust.
func (s *Store) AddMarketplace(from string) (Marketplace, error) {
	tmp, err := os.MkdirTemp(s.ensure("marketplaces"), ".add-")
	if err != nil {
		return Marketplace{}, err
	}
	defer os.RemoveAll(tmp)
	if _, err := s.git("", "clone", "-q", "--depth", "1", cloneURL(from), filepath.Join(tmp, "m")); err != nil {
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
	if k, ok := known[m.Name]; ok && k.From != from {
		return m, fmt.Errorf("a marketplace %q is added already, from %s", m.Name, k.From)
	}
	dir := filepath.Join(s.Root, "marketplaces", m.Name)
	_ = os.RemoveAll(dir)
	if err := os.Rename(filepath.Join(tmp, "m"), dir); err != nil {
		return m, err
	}
	known[m.Name] = Known{From: from, Dir: dir, Added: s.now()}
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
	if _, err := s.git(k.Dir, "pull", "-q", "--ff-only"); err != nil {
		return Marketplace{}, err
	}
	return Read(k.Dir)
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
	for mn, k := range known {
		m, err := Read(k.Dir)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", mn, err)
		}
		for _, e := range m.Plugins {
			id := e.Name + "@" + mn
			all[id] = e
			names = append(names, id)
		}
	}
	sort.Strings(names)
	return names, all, nil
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
	mk, e, k, err := s.find(spec)
	if err != nil {
		return Installed{}, err
	}
	dir := filepath.Join(s.ensure(filepath.Join("cache", mk)), e.Name)
	src := e.Source
	switch src.Kind {
	case "builtin":
		return Installed{}, fmt.Errorf("%s is built into %s: it comes with that app, not installed here", e.Name, src.App)
	case "path":
		p := filepath.Clean(filepath.Join(k.Dir, filepath.FromSlash(src.Path)))
		if rel, err := filepath.Rel(k.Dir, p); err != nil || strings.HasPrefix(rel, "..") {
			return Installed{}, fmt.Errorf("%s: its path %q leaves the marketplace", e.Name, src.Path)
		}
		_ = os.RemoveAll(dir)
		if _, err := s.git("", "clone", "-q", k.Dir, dir+".m"); err != nil {
			return Installed{}, err
		}
		if err := os.Rename(filepath.Join(dir+".m", filepath.FromSlash(src.Path)), dir); err != nil {
			os.RemoveAll(dir + ".m")
			return Installed{}, err
		}
		os.RemoveAll(dir + ".m")
	case "github", "git":
		from := src.URL
		if src.Kind == "github" {
			from = src.Repo
		}
		if from == "" {
			return Installed{}, fmt.Errorf("%s: its source names no repository", e.Name)
		}
		_ = os.RemoveAll(dir)
		args := []string{"clone", "-q"}
		if src.Ref != "" {
			args = append(args, "--branch", src.Ref)
		}
		if _, err := s.git("", append(args, cloneURL(from), dir)...); err != nil {
			return Installed{}, err
		}
		if src.SHA != "" {
			if _, err := s.git(dir, "checkout", "-q", src.SHA); err != nil {
				return Installed{}, fmt.Errorf("%s: its pinned commit: %w", e.Name, err)
			}
		}
	default:
		return Installed{}, fmt.Errorf("%s: a source %q this Nina does not know", e.Name, src.Kind)
	}
	var man struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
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
		return Installed{}, fmt.Errorf("%s@%s is not a plugin of that name: %v", e.Name, mk, err)
	}
	commit, _ := s.git(dir, "rev-parse", "HEAD")
	if src.Kind == "path" { // its files are the marketplace's: the marketplace's commit
		commit, _ = s.git(k.Dir, "rev-parse", "HEAD")
	}
	in := Installed{Name: e.Name, Marketplace: mk, Version: firstOf(man.Version, e.Version), Commit: commit, Path: dir,
		Installed: s.now()}
	all, err := s.Installed()
	if err != nil {
		return in, err
	}
	if old, ok := all[e.Name]; ok && old.Marketplace != mk {
		return in, fmt.Errorf("%s is installed already, from %s: uninstall it first", e.Name, old.Marketplace)
	}
	all[e.Name] = in
	return in, s.save("installed_plugins.json", all)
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
	return s.save("installed_plugins.json", all)
}
