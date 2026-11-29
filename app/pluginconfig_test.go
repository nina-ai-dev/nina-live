package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if f := PluginSecretFile("home-assistant", "token"); !strings.HasSuffix(f, "/.config/nina/plugins/home-assistant/token") {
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
	if _, ok := PluginConfig("home-assistant")["token"]; ok || PluginSecretFile("home-assistant", "token") != "" {
		t.Fatal("a new address kept the old token")
	}
	configAction(cards, `{"plugin":"home-assistant","values":{"url":"http://ha2.lan:8123","token":"n3w"}}`)
	if PluginConfig("home-assistant")["token"] != "n3w" {
		t.Fatal("a new address with its own token: not kept")
	}
}
