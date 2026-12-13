package market

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo makes a git repository at dir with these files committed; its HEAD.
func repo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for p, c := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		run("init", "-q", "-b", "main")
	}
	run("add", "-A")
	run("commit", "-q", "-m", "c")
	return run("rev-parse", "HEAD")
}

// A side developer's marketplace, added by the person: a plugin from its own repository (pinned at a commit), one
// inside the marketplace's repository, one built into an app; installed by name, recorded, uninstalled.
func TestAPluginInstallsFromAnotherMarketplace(t *testing.T) {
	tmp := t.TempDir()
	plug := filepath.Join(tmp, "weather-plugin")
	pinned := repo(t, plug, map[string]string{"plugin.yaml": "name: weather\nversion: 0.2.0\nweb: web/cards.json\n",
		"web/cards.json": `{"plugin": "weather", "pages": []}`})
	repo(t, plug, map[string]string{"plugin.yaml": "name: weather\nversion: 0.3.0-dev\n"}) // after the pin: not installed
	mk := filepath.Join(tmp, "side-market")
	repo(t, mk, map[string]string{
		ManifestPath: `{"name": "side-dev", "owner": {"name": "A side developer"}, "plugins": [
		  {"name": "weather", "kind": "endpoints", "description": "the forecast", "source": {"source": "git", "url": "` + plug + `", "sha": "` + pinned + `"}},
		  {"name": "chess", "kind": "knowledge", "source": "./plugins/chess"},
		  {"name": "android", "source": {"source": "builtin", "app": "nina-pocket"}},
		  {"name": "liar", "source": "./plugins/liar"}]}`,
		"plugins/chess/plugin.yaml": "name: chess\nversion: 1.0.0\n",
		"plugins/liar/plugin.yaml":  "name: somebody-else\n"})
	s := &Store{Root: filepath.Join(tmp, "state")}
	m, err := s.AddMarketplace(mk)
	if err != nil || m.Name != "side-dev" || len(m.Plugins) != 4 {
		t.Fatalf("add: %+v %v", m, err)
	}
	ids, _, err := s.Available()
	if err != nil || strings.Join(ids, " ") != "android@side-dev chess@side-dev liar@side-dev weather@side-dev" {
		t.Fatalf("available: %v %v", ids, err)
	}
	w, err := s.Install("weather@side-dev")
	if err != nil || w.Commit != pinned || w.Version != "0.2.0" {
		t.Fatalf("weather at its pinned commit: %+v %v", w, err)
	}
	if _, err := os.Stat(filepath.Join(w.Path, "web", "cards.json")); err != nil {
		t.Fatal("its cards are in its checkout:", err)
	}
	c, err := s.Install("chess") // one marketplace lists it: the name alone will do
	if err != nil || c.Version != "1.0.0" || len(c.Commit) != 40 {
		t.Fatalf("chess from the marketplace's own repository: %+v %v", c, err)
	}
	if _, err := s.Install("android@side-dev"); err == nil || !strings.Contains(err.Error(), "built into nina-pocket") {
		t.Fatal("a built-in plugin is not installed:", err)
	}
	if _, err := s.Install("liar"); err == nil || !strings.Contains(err.Error(), "somebody-else") {
		t.Fatal("a plugin whose plugin.yaml names another is refused:", err)
	}
	in, _ := s.Installed()
	if len(in) != 2 || in["weather"].Marketplace != "side-dev" {
		t.Fatalf("installed: %+v", in)
	}
	if err := s.Uninstall("weather"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Fatal("its checkout is gone:", err)
	}
	if in, _ := s.Installed(); len(in) != 1 {
		t.Fatalf("installed after: %+v", in)
	}
}

// Two marketplaces listing one name: the person says which; a path leaving its marketplace is refused.
func TestOneNameInTwoMarketplacesIsAskedWhich(t *testing.T) {
	tmp := t.TempDir()
	s := &Store{Root: filepath.Join(tmp, "state")}
	for _, n := range []string{"one", "two"} {
		d := filepath.Join(tmp, n)
		repo(t, d, map[string]string{ManifestPath: `{"name": "` + n + `", "owner": {"name": "x"}, "plugins": [
		  {"name": "notes", "source": "./notes"}, {"name": "escape", "source": "../../etc"}]}`,
			"notes/plugin.yaml": "name: notes\n"})
		if _, err := s.AddMarketplace(d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Install("notes"); err == nil || !strings.Contains(err.Error(), "notes@one") {
		t.Fatal("which marketplace:", err)
	}
	if _, err := s.Install("notes@two"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install("escape@one"); err == nil || !strings.Contains(err.Error(), "leaves the marketplace") {
		t.Fatal("a path out of the marketplace:", err)
	}
}

func TestAListingIsChecked(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, ".nina-plugin"), 0o755)
	for _, bad := range []string{`{"name": "Bad Name", "plugins": []}`, `{"name": "m", "plugins": [{"name": "a", "source": "./a"}, {"name": "a", "source": "./b"}]}`} {
		os.WriteFile(filepath.Join(d, ManifestPath), []byte(bad), 0o644)
		if _, err := Read(d); err == nil {
			t.Errorf("%s: read", bad)
		}
	}
	if cloneURL("nina-ai-dev/nina-plugins") != "https://github.com/nina-ai-dev/nina-plugins.git" {
		t.Error("owner/repo is GitHub's")
	}
}

// A GitHub repository comes as its tarball (no git: the tablet app): its commit from the archive, its links kept
// (relative), an archive leaving its folder refused.
func TestAGitHubPluginComesAsItsTarball(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tgz := func(files map[string]string, links map[string]string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": sha}})
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "repo-" + sha[:7] + "/", Mode: 0o755})
		for n, c := range files {
			w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "repo-" + sha[:7] + "/" + n, Mode: 0o644, Size: int64(len(c))})
			w.Write([]byte(c))
		}
		for n, to := range links {
			w.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "repo-" + sha[:7] + "/" + n, Linkname: to})
		}
		w.Close()
		z.Close()
		return b.Bytes()
	}
	market := tgz(map[string]string{ManifestPath: `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
	  {"name": "google-services", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin", "ref": "main", "sha": "` + sha + `"}},
	  {"name": "bad", "source": {"source": "github", "repo": "x/bad"}}]}`}, nil)
	plugin := tgz(map[string]string{"plugin.yaml": "name: google-services\nversion: 0.1.0\n", "web/cards.json": "{}"},
		map[string]string{"domains/shared": "../../nina-narratives/devices/shared"})
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/nina-ai-dev/nina-plugins/tar.gz/HEAD":
			w.Write(market)
		case "/nina-ai-dev/nina-google-plugin/tar.gz/" + sha:
			w.Write(plugin)
		case "/x/bad/tar.gz/HEAD":
			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			tw := tar.NewWriter(z)
			tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "repo/../../escape", Mode: 0o644, Size: 1})
			tw.Write([]byte("x"))
			tw.Close()
			z.Close()
			w.Write(b.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &Store{Root: t.TempDir(), Codeload: srv.URL, Git: "/no/git/here"}
	if _, err := s.AddMarketplace(Official); err != nil {
		t.Fatal(err)
	}
	in, err := s.Install("google-services")
	if err != nil || in.Commit != sha || in.Version != "0.1.0" {
		t.Fatalf("%+v %v (asked %v)", in, err, asked)
	}
	if to, err := os.Readlink(filepath.Join(in.Path, "domains", "shared")); err != nil || to != "../../nina-narratives/devices/shared" {
		t.Fatalf("its link: %q %v", to, err)
	}
	if _, err := s.Install("bad"); err == nil || !strings.Contains(err.Error(), "leaves its folder") {
		t.Fatal("an archive leaving its folder:", err)
	}
	k, _ := s.Marketplaces()
	if k["nina-plugins"].From != Official {
		t.Fatalf("%+v", k)
	}
}

// uninstalling remembers the plugin as removed (a linked Go part stays off); installing it again forgets that
func TestUninstallIsRemembered(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	repo(t, mk, map[string]string{ManifestPath: `{"name": "m", "owner": {"name": "x"}, "plugins": [{"name": "chess", "source": "./plugins/chess"}]}`,
		"plugins/chess/plugin.yaml": "name: chess\nversion: 1.0.0\n"})
	s := &Store{Root: filepath.Join(tmp, "state")}
	if _, err := s.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install("chess"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Removed(); r["chess"] {
		t.Fatal("installed: removed")
	}
	if err := s.Uninstall("chess"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Removed(); !r["chess"] {
		t.Fatal("uninstalled: not remembered")
	}
	if _, err := s.Install("chess"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Removed(); r["chess"] {
		t.Fatal("installed again: still removed")
	}
}

// a plugin built into an app installs its data part from the repository and folder its entry names (the app's code
// stays the app's); an install needing what this Nina has not is refused
func TestABuiltinPluginsDataPart(t *testing.T) {
	const sha = "89abcdef0123456789abcdef0123456789abcdef"
	tgz := func(files map[string]string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": sha}})
		for n, c := range files {
			w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "app-" + sha[:7] + "/" + n, Mode: 0o644, Size: int64(len(c))})
			w.Write([]byte(c))
		}
		w.Close()
		z.Close()
		return b.Bytes()
	}
	market := tgz(map[string]string{ManifestPath: `{"name": "nina-plugins", "owner": {"name": "x"}, "plugins": [
	  {"name": "nina-android", "needs": ["android", "android-actions/1"], "source": {"source": "builtin", "app": "nina-pocket", "repo": "o/nina-pocket", "path": "plugin", "sha": "` + sha + `"}},
	  {"name": "computer", "needs": ["machine"], "source": "./computer"},
	  {"name": "old-android", "source": {"source": "builtin", "app": "nina-pocket"}},
	  {"name": "far", "source": {"source": "builtin", "app": "nina-pocket", "repo": "o/nina-pocket", "path": "../../etc", "sha": "` + sha + `"}}]}`})
	app := tgz(map[string]string{"plugin/plugin.yaml": "name: nina-android\nversion: 0.2.0\n", "plugin/intents.json": `{"intents": {}}`,
		"nina/persona.go": "package nina", "build.sh": "#!/bin/sh"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/o/m/tar.gz/HEAD":
			w.Write(market)
		case "/o/nina-pocket/tar.gz/" + sha:
			w.Write(app)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &Store{Root: t.TempDir(), Codeload: srv.URL, Has: []string{"hass"}}
	if _, err := s.AddMarketplace("o/m"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install("nina-android"); err == nil || !strings.Contains(err.Error(), "needs android") {
		t.Fatalf("on a Nina without android: %v", err)
	}
	s.Has = []string{"android", "android-actions/1"}
	// a computer's own plugin, not for a phone (the user, 2026-12-12: the host plugin dropped from Android)
	if _, err := s.Install("computer"); err == nil || !strings.Contains(err.Error(), "needs machine") {
		t.Fatalf("a computer's plugin on a phone: %v", err)
	}
	in, err := s.Install("nina-android")
	if err != nil || in.Version != "0.2.0" || in.Commit != sha {
		t.Fatalf("its data part: %+v %v", in, err)
	}
	if _, err := os.Stat(filepath.Join(in.Path, "intents.json")); err != nil {
		t.Fatal("intents.json not installed")
	}
	if _, err := os.Stat(filepath.Join(in.Path, "persona.go")); err == nil {
		t.Fatal("the app's code came with it")
	}
	if es, _ := os.ReadDir(filepath.Dir(in.Path)); len(es) != 1 {
		t.Fatalf("left behind: %v", es)
	}
	if _, err := s.Install("old-android"); err == nil {
		t.Fatal("a builtin with no data part installed")
	}
	if _, err := s.Install("far"); err == nil {
		t.Fatal("a data path leaving its repository installed")
	}
}

// A plugin is a WASM module: its module comes from its release, one file for every machine. CONTROL: a plugin that is
// a process of its own (process: exec:) is refused (Nina no longer runs one), and nothing of it stays.
func TestAPluginModuleComesFromItsReleaseAndAProcessIsRefused(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tgz := func(files map[string]string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": sha}})
		for n, c := range files {
			w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "repo/" + n, Mode: 0o644, Size: int64(len(c))})
			w.Write([]byte(c))
		}
		w.Close()
		z.Close()
		return b.Bytes()
	}
	for _, yml := range []string{"process:\n  exec: nina-google\n  mcp: true\n", "module:\n  wasm: nina-google.wasm\n  mcp: true\n"} {
		market := tgz(map[string]string{ManifestPath: `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
		  {"name": "google-services", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin", "sha": "` + sha + `"}}]}`})
		plugin := tgz(map[string]string{"plugin.yaml": "name: google-services\nversion: 0.2.0\n" + yml})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/nina-ai-dev/nina-plugins/tar.gz/HEAD":
				w.Write(market)
			case "/nina-ai-dev/nina-google-plugin/tar.gz/" + sha:
				w.Write(plugin)
			case "/nina-ai-dev/nina-google-plugin/releases/download/v0.2.0/nina-google.wasm":
				w.Write([]byte("\x00asm"))
			default:
				http.NotFound(w, r)
			}
		}))
		s := &Store{Root: t.TempDir(), Codeload: srv.URL, Releases: srv.URL, Git: "/no/git/here"}
		if _, err := s.AddMarketplace(Official); err != nil {
			t.Fatal(err)
		}
		in, err := s.Install("google-services")
		srv.Close()
		if strings.HasPrefix(yml, "process") {
			all, _ := s.Installed()
			if !errors.Is(err, ErrProcessPlugin) || len(all) != 0 {
				t.Errorf("CONTROL: a process plugin: %v, installed %v", err, all)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(in.Path, "bin", "nina-google.wasm")); err != nil || string(b) != "\x00asm" {
			t.Errorf("its module: %q %v", b, err)
		}
	}
}

// A new version is fetched beside the installed one and put in place only when whole: the old one's files kept for
// a rollback (Back), its record as Previous. CONTROLS: a version that fails its checks leaves the installed one as it
// was; uninstalling drops the kept old version too.
func TestANewVersionIsStagedAndCanGoBack(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	write := func(version, name string) {
		repo(t, mk, map[string]string{ManifestPath: `{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`,
			"plugins/echo/plugin.yaml": "name: " + name + "\nversion: " + version + "\n"})
	}
	write("1.0.0", "echo")
	s := &Store{Root: filepath.Join(tmp, "state")}
	if _, err := s.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	v1, err := s.Install("echo")
	if err != nil || v1.Version != "1.0.0" || v1.Previous != nil {
		t.Fatalf("v1 %+v %v", v1, err)
	}
	read := func() string { b, _ := os.ReadFile(filepath.Join(v1.Path, "plugin.yaml")); return string(b) }

	write("2.0.0", "echo")
	if _, err := s.UpdateMarketplace("m"); err != nil {
		t.Fatal(err)
	}
	g, err := s.Stage("echo")
	if err != nil || g.In.Version != "2.0.0" {
		t.Fatalf("staged %+v %v", g.In, err)
	}
	if !strings.Contains(read(), "1.0.0") {
		t.Fatal("staging changed the installed files")
	}
	if err := g.Swap(); err != nil {
		t.Fatal(err)
	}
	in, _ := s.Installed()
	if !strings.Contains(read(), "2.0.0") || in["echo"].Version != "2.0.0" || in["echo"].Previous == nil || in["echo"].Previous.Version != "1.0.0" {
		t.Fatalf("swapped: %s %+v", read(), in["echo"])
	}
	if b, err := os.ReadFile(filepath.Join(v1.Path+"@prev", "plugin.yaml")); err != nil || !strings.Contains(string(b), "1.0.0") {
		t.Fatalf("the old one kept: %s %v", b, err)
	}
	if err := g.Back(); err != nil {
		t.Fatal(err)
	}
	in, _ = s.Installed()
	if !strings.Contains(read(), "1.0.0") || in["echo"].Version != "1.0.0" {
		t.Fatalf("back: %s %+v", read(), in["echo"])
	}

	write("3.0.0", "not-echo") // CONTROL: a broken version
	s.UpdateMarketplace("m")
	if _, err := s.Install("echo"); err == nil {
		t.Fatal("CONTROL: a plugin.yaml naming another installed")
	}
	if in, _ := s.Installed(); !strings.Contains(read(), "1.0.0") || in["echo"].Version != "1.0.0" {
		t.Fatalf("CONTROL: the installed one touched: %s %+v", read(), in["echo"])
	}
	write("2.0.0", "echo")
	s.UpdateMarketplace("m")
	if _, err := s.Install("echo"); err != nil {
		t.Fatal(err)
	}
	if err := s.Uninstall("echo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(v1.Path + "@prev"); !os.IsNotExist(err) {
		t.Fatal("CONTROL: the kept old version stays after an uninstall")
	}
}

// A marketplace added at a branch (owner/repo#branch) is its own: keyed name#branch, refreshed from that branch; a
// plugin from it records the branch and commit in its identity. CONTROLS: the same plugin from main's listing is not
// taken for it; the default branch's listing stays main's.
func TestAMarketplaceAtABranch(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	listing := func(version string) map[string]string {
		return map[string]string{ManifestPath: `{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`,
			"plugins/echo/plugin.yaml": "name: echo\nversion: " + version + "\n"}
	}
	repo(t, mk, listing("1.0.0"))
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = mk
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("checkout", "-q", "-b", "test/x")
	repo(t, mk, listing("2.0.0"))
	git("checkout", "-q", "main")
	s := &Store{Root: filepath.Join(tmp, "state")}
	if _, err := s.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMarketplace(mk + "#test/x"); err != nil {
		t.Fatal(err)
	}
	known, _ := s.Marketplaces()
	if len(known) != 2 || known["m#test/x"].Ref != "test/x" || known["m"].Ref != "" {
		t.Fatalf("known %+v", known)
	}
	in, err := s.Install("echo@m#test/x")
	if err != nil || in.Version != "2.0.0" || in.Ref != "test/x" || in.Marketplace != "m#test/x" || !strings.HasPrefix(in.Identity(), "echo@m#test/x (test/x, ") {
		t.Fatalf("from the branch: %+v %v", in, err)
	}
	if _, err := s.Install("echo@m"); err == nil || !strings.Contains(err.Error(), "installed already, from m#test/x") {
		t.Errorf("CONTROL: main's echo taken for the branch's: %v", err)
	}
	git("checkout", "-q", "test/x")
	repo(t, mk, listing("2.1.0"))
	git("checkout", "-q", "main")
	if _, err := s.UpdateMarketplace("m#test/x"); err != nil {
		t.Fatal(err)
	}
	if in, err := s.Install("echo@m#test/x"); err != nil || in.Version != "2.1.0" {
		t.Fatalf("its branch followed: %+v %v", in, err)
	}
	if _, err := s.UpdateMarketplace("m"); err != nil {
		t.Fatal(err)
	}
	if m, _ := Read(known["m"].Dir); len(m.Plugins) != 1 {
		t.Fatal("main's listing")
	}
	if b, _ := os.ReadFile(filepath.Join(known["m"].Dir, "plugins/echo/plugin.yaml")); !strings.Contains(string(b), "1.0.0") {
		t.Errorf("CONTROL: main's listing is the branch's: %s", b)
	}
	if err := s.RemoveMarketplace("m#test/x"); err != nil {
		t.Fatal(err)
	}
}

// A GitHub marketplace at a branch is fetched at the commit the branch is at now (GitHub's API), never as the
// branch's archive, which GitHub's archive service serves stale for minutes after a push. CONTROL: the API not
// answering, the branch's archive still serves.
func TestABranchIsFetchedAtItsCommit(t *testing.T) {
	const sha = "89abcdef0123456789abcdef0123456789abcdef"
	tgz := func(commit, name string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": commit}})
		c := `{"name": "` + name + `", "owner": {"name": "o"}, "plugins": []}`
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "repo-x/" + ManifestPath, Mode: 0o644, Size: int64(len(c))})
		w.Write([]byte(c))
		w.Close()
		z.Close()
		return b.Bytes()
	}
	api := true
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		switch r.URL.EscapedPath() {
		case "/repos/o/m/commits/test%2Fx":
			if !api {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Write([]byte(sha))
		case "/o/m/tar.gz/" + sha:
			w.Write(tgz(sha, "m"))
		case "/o/m/tar.gz/test/x":
			w.Write(tgz("0000000000000000000000000000000000000000", "m"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &Store{Root: t.TempDir(), Codeload: srv.URL, API: srv.URL, Git: "/no/git/here"}
	if _, err := s.AddMarketplace("o/m#test/x"); err != nil {
		t.Fatal(err)
	}
	if k, _ := s.Marketplaces(); k["m#test/x"].Commit != sha {
		t.Fatalf("at %s (asked %v)", k["m#test/x"].Commit, asked)
	}
	api = false
	if _, err := s.UpdateMarketplace("m#test/x"); err != nil {
		t.Fatalf("CONTROL: without the API: %v (asked %v)", err, asked)
	}
}

// A rollback exchanges the installed version with the one it replaced (files and records), and can itself be rolled
// back; being off is kept across her restarts and forgotten by an uninstall. CONTROLS: no previous version, no
// rollback; a plugin not installed, no rollback.
func TestARollbackAndBeingOff(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	write := func(version string) {
		repo(t, mk, map[string]string{ManifestPath: `{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`,
			"plugins/echo/plugin.yaml": "name: echo\nversion: " + version + "\n"})
	}
	write("1.0.0")
	s := &Store{Root: filepath.Join(tmp, "state")}
	s.AddMarketplace(mk)
	in, _ := s.Install("echo")
	if _, err := s.RollbackOf("echo"); err == nil {
		t.Error("CONTROL: a rollback with no previous version")
	}
	if _, err := s.RollbackOf("nobody"); err == nil {
		t.Error("CONTROL: a rollback of a plugin not installed")
	}
	write("2.0.0")
	s.UpdateMarketplace("m")
	s.Install("echo")
	version := func() string {
		b, _ := os.ReadFile(filepath.Join(in.Path, "plugin.yaml"))
		all, _ := s.Installed()
		prev := ""
		if all["echo"].Previous != nil {
			prev = all["echo"].Previous.Version
		}
		return strings.TrimSpace(strings.TrimPrefix(strings.Split(string(b), "\n")[1], "version: ")) + " " + all["echo"].Version + " prev " + prev
	}
	r, err := s.RollbackOf("echo")
	if err != nil || r.Path() != in.Path {
		t.Fatal(err)
	}
	if err := r.Swap(); err != nil || version() != "1.0.0 1.0.0 prev 2.0.0" {
		t.Fatalf("rolled back: %s %v", version(), err)
	}
	if err := r.Back(); err != nil || version() != "2.0.0 2.0.0 prev 1.0.0" {
		t.Fatalf("back again: %s %v", version(), err)
	}
	if err := s.SetDisabled("echo", true); err != nil {
		t.Fatal(err)
	}
	if d, _ := (&Store{Root: s.Root}).Disabled(); !d["echo"] {
		t.Fatal("off not kept")
	}
	s.Uninstall("echo")
	if d, _ := s.Disabled(); d["echo"] {
		t.Error("CONTROL: off kept after an uninstall")
	}
}

// A plugin bringing its own rules: its listing's pin of them (package_sha256, what a person trusts when installing)
// is kept with its install; CONTROL: a plugin whose listing pins nothing has no pin.
func TestTheListingsPackagePinIsKeptAtInstall(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "market")
	pin := strings.Repeat("ab", 32)
	repo(t, mk, map[string]string{
		ManifestPath: `{"name": "m", "owner": {"name": "o"}, "plugins": [
		  {"name": "kitchen", "source": "./plugins/kitchen", "package_sha256": "` + pin + `"},
		  {"name": "chess", "source": "./plugins/chess"}]}`,
		"plugins/kitchen/plugin.yaml": "name: kitchen\nversion: 0.1.0\n",
		"plugins/chess/plugin.yaml":   "name: chess\nversion: 1.0.0\n"})
	s := &Store{Root: filepath.Join(tmp, "state")}
	if _, err := s.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"kitchen", "chess"} {
		if _, err := s.Install(n); err != nil {
			t.Fatal(err)
		}
	}
	in, _ := s.Installed()
	if in["kitchen"].PackageSHA256 != pin || in["chess"].PackageSHA256 != "" {
		t.Errorf("pins kept: kitchen %q, chess %q", in["kitchen"].PackageSHA256, in["chess"].PackageSHA256)
	}
}

// A plugin that requires others (the user, 2026-12-13: "if some plugin requirement is not installed, just show message
// to user, and user can install dependency … and then repeat"; "one of sets should be present": home-assistant, tuya or
// prana): its install is refused, naming what to install first, until each requirement is installed (a set: any one of
// it); then it installs. The last of a requirement is not uninstalled under it; another of a set may be.
// CONTROLS: nothing is fetched for it on its own (no requirement installed for it); a refused one leaves no files.
func TestAPluginsRequirementsAreToldAndItsInstallRepeated(t *testing.T) {
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	repo(t, mk, map[string]string{ManifestPath: `{"name": "m", "owner": {"name": "x"}, "plugins": [
		{"name": "desk", "source": "./plugins/desk"}, {"name": "mailer", "source": "./plugins/mailer"},
		{"name": "lamps", "source": "./plugins/lamps"}, {"name": "bulbs", "source": "./plugins/bulbs"}]}`,
		"plugins/desk/plugin.yaml":   "name: desk\nversion: 1.0.0\nrequires: [mailer, [lamps, bulbs]]\n",
		"plugins/mailer/plugin.yaml": "name: mailer\nversion: 2.0.0\n",
		"plugins/lamps/plugin.yaml":  "name: lamps\n",
		"plugins/bulbs/plugin.yaml":  "name: bulbs\n"})
	s := &Store{Root: filepath.Join(tmp, "state")}
	if _, err := s.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	_, err := s.Install("desk")
	var re *RequiresError
	if !errors.As(err, &re) || err.Error() != "desk requires mailer; and one of lamps, bulbs: install that first, then install desk again" {
		t.Fatalf("desk with nothing it requires: %v", err)
	}
	all, _ := s.Installed()
	if len(all) != 0 {
		t.Errorf("CONTROL: installed for desk on its own: %+v", all)
	}
	if m, _ := filepath.Glob(filepath.Join(s.Root, "cache", "*", "desk*")); len(m) != 0 {
		t.Errorf("CONTROL: a refused desk's files left: %v", m)
	}
	if _, err := s.Install("mailer"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install("desk"); err == nil || err.Error() != "desk requires one of lamps, bulbs: install that first, then install desk again" {
		t.Errorf("desk with mailer only: %v", err)
	}
	for _, n := range []string{"bulbs", "lamps", "desk"} {
		if _, err := s.Install(n); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if all, _ = s.Installed(); len(all["desk"].Requires) != 2 || all["desk"].Requires[1].String() != "one of lamps, bulbs" {
		t.Errorf("desk's requirements kept: %+v", all["desk"].Requires)
	}
	if err := s.Uninstall("mailer"); err == nil || err.Error() != "mailer is required by desk: uninstall desk first" {
		t.Errorf("mailer uninstalled under desk: %v", err)
	}
	if err := s.Uninstall("lamps"); err != nil {
		t.Errorf("lamps, bulbs still there: %v", err)
	}
	if err := s.Uninstall("bulbs"); err == nil {
		t.Error("the last of desk's set uninstalled under it")
	}
	if err := s.Uninstall("desk"); err != nil {
		t.Fatal(err)
	}
	if err := s.Uninstall("mailer"); err != nil {
		t.Errorf("mailer, desk gone: %v", err)
	}
}
