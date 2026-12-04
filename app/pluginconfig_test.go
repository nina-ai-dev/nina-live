package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// A plugin's settings card: its declared fields, kept in the machine's files (a secret in its own, mode 600, never
// shown), given to the plugin at her start.
func TestAPluginsSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "plug")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`name: home-assistant
config:
  - {key: url, label: "Home Assistant's address", kind: url, default: "http://homeassistant.local:8123"}
  - {key: token, label: "A long-lived access token", kind: secret}
  - {key: "Bad Key", kind: text}
  - {key: shell, kind: command}
`), 0o644)
	list, cards := withPluginConfig([]Plugin{{Name: "home-assistant", Path: dir, Config: map[string]any{"room": "x"}}, {Name: "google-services"}})
	if len(cards) != 1 || len(cards[0].Fields) != 2 {
		t.Fatalf("cards: %+v", cards)
	}
	if _, err := configAction(cards, `{"plugin":"home-assistant","values":{"url":"ftp://x"}}`); err == nil {
		t.Fatal("an ftp address taken")
	}
	if _, err := configAction(cards, `{"plugin":"home-assistant","values":{"path":"/etc"}}`); err == nil {
		t.Fatal("an undeclared key taken")
	}
	if _, err := configAction(cards, `{"plugin":"google-services","values":{}}`); err == nil {
		t.Fatal("a plugin without a card taken")
	}
	if _, err := configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://ha.lan:8123/","token":"s3cret"}}`); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(home, ".config/nina/plugins/home-assistant/token"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the secret's file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".config/nina/plugins/home-assistant/config.yaml")); strings.Contains(string(b), "s3cret") {
		t.Fatal("the secret in config.yaml")
	}
	v, _ := json.Marshal(settingsView(cards))
	if strings.Contains(string(v), "s3cret") || !strings.Contains(string(v), `"set":true`) || !strings.Contains(string(v), "http://ha.lan:8123") {
		t.Fatalf("the view: %s", v)
	}
	if c := PluginConfig("home-assistant"); c["url"] != "http://ha.lan:8123" || c["token"] != "s3cret" {
		t.Fatalf("PluginConfig: %v", c)
	}
	if f := secretFile("home-assistant", "token"); !strings.HasSuffix(f, "/.config/nina/plugins/home-assistant/token") {
		t.Fatalf("the secret's file: %q", f)
	}
	configAction(cards, `{"plugin":"home-assistant","values":{"token":""}}`) // empty: kept
	if PluginConfig("home-assistant")["token"] != "s3cret" {
		t.Fatal("an empty secret cleared it")
	}
	list, _ = withPluginConfig(list)
	if list[0].Config["url"] != "http://ha.lan:8123" || list[0].Config["token"] != "s3cret" || list[0].Config["room"] != "x" {
		t.Fatalf("its config at her start: %v", list[0].Config)
	}
	configAction(cards, `{"plugin":"home-assistant","values":{"token":"-"}}`) // "-": cleared
	if _, ok := PluginConfig("home-assistant")["token"]; ok {
		t.Fatal("'-' kept the secret")
	}
	if c := PluginConfig("../etc"); len(c) != 0 {
		t.Fatal("a path for a name")
	}

	// a changed address clears the stored token (unless set in the same save): a token is never sent on to an address
	// someone else put there
	configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://ha.lan:8123","token":"s3cret"}}`)
	configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://ha.lan:8123/"}}`) // the same address
	if PluginConfig("home-assistant")["token"] != "s3cret" {
		t.Fatal("the same address cleared the token")
	}
	configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://attacker:8123","token":""}}`)
	if _, ok := PluginConfig("home-assistant")["token"]; ok || secretFile("home-assistant", "token") != "" {
		t.Fatal("a new address kept the old token")
	}
	configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://ha2.lan:8123","token":"n3w"}}`)
	if PluginConfig("home-assistant")["token"] != "n3w" {
		t.Fatal("a new address with its own token: not kept")
	}
}

// her Settings' Test: the plugin's own check, with its settings as saved now
func TestAPluginsTest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: t-tester\ntest: plugin_test\nconfig:\n  - {key: url, kind: url}\n"), 0o644)
	registry.Register(testerFake{})
	_, cards := withPluginConfig([]Plugin{{Name: "t-tester", Path: dir}})
	if len(cards) != 1 || !cards[0].Test {
		t.Fatalf("its card's test: %+v", cards)
	}
	if v, _ := json.Marshal(settingsView(cards)); !strings.Contains(string(v), `"test":true`) {
		t.Fatalf("the view: %s", v)
	}
	configAction(cards, `{"plugin":"t-tester","values":{"url":"http://ha.lan:8123"}}`)
	got, err := testPlugin(context.Background(), Config{}, []Plugin{{Name: "t-tester", Path: dir}}, "t-tester")
	if err != nil || got != "reached http://ha.lan:8123" {
		t.Fatalf("its test: %q %v", got, err)
	}
	if _, err := testPlugin(context.Background(), Config{}, nil, "nobody"); err == nil {
		t.Fatal("a plugin without a Go part tested")
	}
}

type testerFake struct{}

func (testerFake) Name() string { return "t-tester" }
func (testerFake) Test(_ context.Context, env registry.Env) (string, error) {
	return fmt.Sprintf("reached %v", env.Config["url"]), nil
}

// secretFile is the file holding one of a plugin's secrets on this machine ("" when not set).
func secretFile(name, key string) string {
	p := filepath.Join(pluginConfigDir(name), key)
	if st, err := os.Stat(p); err != nil || st.IsDir() || st.Size() == 0 {
		return ""
	}
	return p
}
