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

// The key her Google setup made (youtube.key in her config) is the google-services plugin's youtube_key where its own
// is not set: the key itself, not the file's path (a module reads none of her files); its card says set, never the key.
func TestThePluginGetsTheKeyHerSetupMade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "google")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`name: google-services
config:
  - {key: youtube_key, label: "YouTube's API key", kind: secret}
  - {key: playlists, label: "Playlists", kind: text}
`), 0o644)
	const made, typed = "AIza-made-by-her-setup", "AIza-typed-on-the-card"
	file := filepath.Join(home, ".config/nina/youtube.key")
	listed := func(c Config, conf map[string]any) (map[string]any, string) {
		list, cards := pluginList(Config{Plugins: []Plugin{{Name: "google-services", Path: dir, Config: conf}}, YouTube: c.YouTube})
		if len(list) != 1 || len(cards) != 1 {
			t.Fatalf("listed: %v, cards: %v", list, cards)
		}
		v, _ := json.Marshal(settingsView(cards))
		if strings.Contains(string(v), made) || strings.Contains(string(v), typed) {
			t.Fatalf("a key in her settings' view: %s", v)
		}
		return list[0].Config, string(v)
	}

	// neither: none given, the card says not set
	if conf, view := listed(Config{}, nil); conf["youtube_key"] != nil || !strings.Contains(view, `"set":false`) {
		t.Fatalf("no key anywhere: its config %v, the view %s", conf, view)
	}

	// her setup's file alone: the key itself, and the card does not say "not set"
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(made+"\n"), 0o600)
	deployed := map[string]any{"playlists": "Jazz=PLj"}
	conf, view := listed(Config{}, deployed)
	if conf["youtube_key"] != made || conf["playlists"] != "Jazz=PLj" {
		t.Fatalf("the setup's key alone: its config's youtube_key is %q (the key made by her setup wanted; the file is %s)", conf["youtube_key"], file)
	}
	if !strings.Contains(view, `"set":true`) || !strings.Contains(view, `"from":"setup"`) {
		t.Fatalf("the setup's key in use, the view: %s", view)
	}
	if _, ok := deployed["youtube_key"]; ok {
		t.Fatal("the key written into the deployment's own config map")
	}

	// the file named in her config (nina.yaml's youtube: key:), as her setup writes it there
	other := filepath.Join(home, "keys", "yt.key")
	os.MkdirAll(filepath.Dir(other), 0o700)
	os.WriteFile(other, []byte("YOUTUBE_KEY="+made+"-there\n"), 0o600)
	var c Config
	c.YouTube.Key = other
	if conf, _ := listed(c, nil); conf["youtube_key"] != made+"-there" {
		t.Fatalf("her config's own file: %q", conf["youtube_key"])
	}

	// the deployment's own value for it stays
	if conf, _ := listed(Config{}, map[string]any{"youtube_key": "AIza-the-deployments"}); conf["youtube_key"] != "AIza-the-deployments" {
		t.Fatalf("the deployment's value: %q", conf["youtube_key"])
	}

	// a key typed on its card wins, and the card says set as its own
	_, cards := pluginList(Config{Plugins: []Plugin{{Name: "google-services", Path: dir}}})
	if _, err := configAction(cards, `{"plugin":"google-services","values":{"youtube_key":"`+typed+`"}}`); err != nil {
		t.Fatal(err)
	}
	if conf, view := listed(Config{}, nil); conf["youtube_key"] != typed || strings.Contains(view, `"from"`) || !strings.Contains(view, `"set":true`) {
		t.Fatalf("its own setting: %q, the view %s", conf["youtube_key"], view)
	}
	// forgotten on the card: her setup's again
	configAction(cards, `{"plugin":"google-services","values":{"youtube_key":"-"}}`)
	if conf, _ := listed(Config{}, nil); conf["youtube_key"] != made {
		t.Fatalf("its own forgotten: %q", conf["youtube_key"])
	}

	// only the plugin whose setting it is, and only a setting it declares as a secret
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: google-services\nconfig:\n  - {key: playlists, kind: text}\n"), 0o644)
	if conf, _ := listed(Config{}, nil); conf["youtube_key"] != nil {
		t.Fatalf("a plugin that declares no youtube_key was given one: %v", conf)
	}
	odir := filepath.Join(home, "other")
	os.MkdirAll(odir, 0o755)
	os.WriteFile(filepath.Join(odir, "plugin.yaml"), []byte("name: other\nconfig:\n  - {key: youtube_key, kind: secret}\n"), 0o644)
	if list, _ := pluginList(Config{Plugins: []Plugin{{Name: "other", Path: odir}}}); list[0].Config["youtube_key"] != nil {
		t.Fatalf("another plugin was given her YouTube key: %v", list[0].Config)
	}
}

func TestASwitchSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "plug")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`name: camera
config:
  - {key: camera, label: "Nina may use the camera", kind: switch, default: "off"}
`), 0o644)
	_, cards := withPluginConfig([]Plugin{{Name: "camera", Path: dir}})
	if len(cards) != 1 || len(cards[0].Fields) != 1 || cards[0].Fields[0].Kind != "switch" {
		t.Fatalf("cards: %+v", cards)
	}
	if _, err := configAction(cards, `{"plugin":"camera","values":{"camera":"maybe"}}`); err == nil {
		t.Fatal("a switch took maybe")
	}
	if _, err := configAction(cards, `{"plugin":"camera","values":{"camera":"on"}}`); err != nil {
		t.Fatal(err)
	}
	if c := PluginConfig("camera"); c["camera"] != "on" {
		t.Fatalf("PluginConfig: %v", c)
	}
}

func TestHerGeminiModelsForPlugins(t *testing.T) {
	d := t.TempDir()
	key := filepath.Join(d, "gemini.key")
	os.WriteFile(key, []byte("AIza-test\n"), 0o600)
	UseSignIn("gemini", geminiSignIn{files: []string{"", key}, models: []string{"gemini-4-hydrogen", "gemini-3.8-flash"}})
	defer UseSignIn("gemini", nil)
	if k, err := signInToken(t.Context(), "gemini", false); err != nil || k != "AIza-test" {
		t.Fatalf("the key: %q %v", k, err)
	}
	if m := signInModels("gemini"); m != "gemini-4-hydrogen,gemini-3.8-flash" {
		t.Fatalf("models: %q", m)
	}
	if m := signInModels("google"); m != "" {
		t.Fatalf("google's models: %q", m)
	}
}
