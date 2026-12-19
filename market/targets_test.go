package market

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// a plugin's targets (its plugin.yaml's, its listing's copy) match the device this Nina runs on: one for another device
// is refused, by its listing before anything is fetched and by its own plugin.yaml when its listing does not say; one
// for both installs on either; a Nina that says no target takes every one (the user, 2026-12-19)
func TestAPluginsTargetsMatchTheDevice(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": sha}})
	for n, c := range map[string]string{
		ManifestPath: `{"name": "m", "owner": {"name": "x"}, "plugins": [
		  {"name": "computer", "targets": ["host"], "source": "./computer"},
		  {"name": "quiet", "source": "./quiet"},
		  {"name": "both", "targets": ["host", "android"], "source": "./both"}]}`,
		"computer/plugin.yaml": "name: computer\nversion: 0.1.0\ntargets: [host]\n",
		"quiet/plugin.yaml":    "name: quiet\nversion: 0.1.0\ntargets: [host]\n", // its listing older than its tag
		"both/plugin.yaml":     "name: both\nversion: 0.1.0\ntargets: [host, android]\n",
	} {
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "m-" + sha[:7] + "/" + n, Mode: 0o644, Size: int64(len(c))})
		w.Write([]byte(c))
	}
	w.Close()
	z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.Write(b.Bytes()) }))
	defer srv.Close()
	s := &Store{Root: t.TempDir(), Codeload: srv.URL, Target: "android"}
	if _, err := s.AddMarketplace("o/m"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install("computer"); err == nil || !strings.Contains(err.Error(), "computer is for a computer (a Pi or a PC), and this Nina runs on an Android phone or tablet") {
		t.Fatalf("a computer's plugin on a phone, by its listing: %v", err)
	}
	if _, err := s.Install("quiet"); err == nil || !strings.Contains(err.Error(), "is for a computer") {
		t.Fatalf("a computer's plugin on a phone, by its plugin.yaml: %v", err)
	}
	if _, err := s.Install("both"); err != nil {
		t.Fatalf("a plugin for both, on a phone: %v", err)
	}
	if got := TargetsOf(Entry{Targets: []string{"android"}}, ""); len(got) != 1 || got[0] != "android" {
		t.Fatalf("its listing's targets when not fetched: %v", got)
	}
	h := &Store{Root: t.TempDir(), Codeload: srv.URL, Target: "host"}
	h.AddMarketplace("o/m")
	if _, err := h.Install("computer"); err != nil {
		t.Fatalf("a computer's plugin on a computer: %v", err)
	}
	any := &Store{Root: t.TempDir(), Codeload: srv.URL}
	any.AddMarketplace("o/m")
	if _, err := any.Install("quiet"); err != nil {
		t.Fatalf("a Nina with no target: %v", err)
	}
	// CONTROL: a target nobody named is still checked (no plugin for an iPad here but the one with none)
	if ForTarget([]string{"host", "android"}, "ios") || !ForTarget(nil, "ios") {
		t.Fatal("ForTarget")
	}
}
