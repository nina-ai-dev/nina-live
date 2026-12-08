package wasmplug

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/keys"
	"github.com/nina-ai-dev/nina-live/wire/kv"
	"github.com/nina-ai-dev/nina-live/wire/signal"
)

// peer is another device: a Signal store in Go (wire/signal, whose sessions interoperate with plain libsignal both
// ways: its own tests).
func peer(t *testing.T) *signal.Store {
	d, err := kv.Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s, _ := d.Space("nina", kv.Limits{})
	st, err := signal.Open(s, keys.NewRing(s))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// bundleOf is a store's keys in the facility's JSON (as a server gives them: keys with their type byte).
func bundleOf(t *testing.T, st *signal.Store) string {
	pub, reg, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	sg, pks, err := st.Prekeys(1)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"reg":%d,"identity":"%s","signed":{"id":%d,"pub":"%s","sig":"%s"},"prekey":{"id":%d,"pub":"%s"}}`,
		reg, b64(append([]byte{5}, pub[:]...)), sg.ID, b64(sg.Pub[:]), b64(sg.Sig[:]), pks[0].ID, b64(pks[0].Pub[:]))
}

func sig(t *testing.T, p *Plugin, args map[string]string) string {
	t.Helper()
	b, _ := json.Marshal(args)
	return tool(t, p, "sig", string(b))
}

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("not hex: %q", s)
	}
	return b
}

// A module's Signal sessions through her facilities, against another device: it gives its identity and prekeys, a
// session begun by the other device opens, and one it begins from the other's bundle; groups both ways; a changed
// identity is untrusted until forgotten.
func TestSignalSessionsThroughHerFacilities(t *testing.T) {
	p := loadedWith(t, Config{})
	id := unhex(t, sig(t, p, map[string]string{"op": "identity"}))
	if len(id) != 36 {
		t.Fatalf("identity: %x", id)
	}
	var pre struct {
		Signed struct {
			ID       uint32
			Pub, Sig []byte
		}
		Prekeys []struct {
			ID  uint32
			Pub []byte
		}
	}
	if err := json.Unmarshal([]byte(sig(t, p, map[string]string{"op": "prekeys", "count": "3"})), &pre); err != nil || len(pre.Prekeys) != 3 {
		t.Fatalf("prekeys: %v", err)
	}
	if !crypt.NewKit().Verify((*[32]byte)(id[:32]), append([]byte{5}, pre.Signed.Pub...), (*[64]byte)(pre.Signed.Sig)) {
		t.Error("its signed prekey is not signed by its identity")
	}
	ninas := signal.Bundle{RegID: binary.BigEndian.Uint32(id[32:]), Identity: [32]byte(id[:32]),
		Signed: signal.Signed{ID: pre.Signed.ID, Pub: [32]byte(pre.Signed.Pub), Sig: [64]byte(pre.Signed.Sig)},
		Prekey: &signal.Prekey{ID: pre.Prekeys[0].ID, Pub: [32]byte(pre.Prekeys[0].Pub)}}

	// the other device begins
	bob := peer(t)
	if err := bob.Bundle("nina:0", ninas); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		typ, b, _ := bob.Encrypt("nina:0", []byte(fmt.Sprint("hello ", i)))
		if got := sig(t, p, map[string]string{"op": "decrypt", "addr": "bob:1", "type": fmt.Sprint(typ), "hex": hex.EncodeToString(b)}); got != fmt.Sprint("hello ", i) {
			t.Fatalf("opened %q", got)
		}
	}
	for i := range 3 {
		typ, h, _ := strings.Cut(sig(t, p, map[string]string{"op": "encrypt", "addr": "bob:1", "hex": hex.EncodeToString([]byte(fmt.Sprint("hi ", i)))}), " ")
		var tp int
		fmt.Sscan(typ, &tp)
		if got, err := bob.Decrypt("nina:0", tp, unhex(t, h)); err != nil || string(got) != fmt.Sprint("hi ", i) || tp != signal.TypeMsg {
			t.Fatalf("bob opened %q %v (type %d)", got, err, tp)
		}
	}

	// it begins, from the other's bundle
	carol := peer(t)
	if g := sig(t, p, map[string]string{"op": "bundle", "addr": "carol:0", "json": bundleOf(t, carol)}); g != "" {
		t.Fatalf("bundle: %s", g)
	}
	typ, h, _ := strings.Cut(sig(t, p, map[string]string{"op": "encrypt", "addr": "carol:0", "hex": hex.EncodeToString([]byte("first"))}), " ")
	if got, err := carol.Decrypt("nina:0", signal.TypePkmsg, unhex(t, h)); typ != "3" || err != nil || string(got) != "first" {
		t.Fatalf("carol opened %q %v (type %s)", got, err, typ)
	}

	// groups, both ways
	skdm := unhex(t, sig(t, p, map[string]string{"op": "gkey", "group": "g@g.us", "sender": "nina:0"}))
	if err := bob.GroupProcess("g@g.us", "nina:0", skdm); err != nil {
		t.Fatal(err)
	}
	sealed := unhex(t, sig(t, p, map[string]string{"op": "gencrypt", "group": "g@g.us", "sender": "nina:0", "hex": hex.EncodeToString([]byte("to all"))}))
	if got, err := bob.GroupDecrypt("g@g.us", "nina:0", sealed); err != nil || string(got) != "to all" {
		t.Fatalf("bob's group: %q %v", got, err)
	}
	theirs, _ := bob.GroupKey("g@g.us", "bob:1")
	if g := sig(t, p, map[string]string{"op": "gprocess", "group": "g@g.us", "sender": "bob:1", "hex": hex.EncodeToString(theirs)}); g != "" {
		t.Fatal(g)
	}
	sealed, _ = bob.GroupEncrypt("g@g.us", "bob:1", []byte("from bob"))
	if g := sig(t, p, map[string]string{"op": "gdecrypt", "group": "g@g.us", "sender": "bob:1", "hex": hex.EncodeToString(sealed)}); g != "from bob" {
		t.Fatalf("its group: %q", g)
	}

	// bob's device again, with a new identity: untrusted until forgotten
	bob2 := peer(t)
	ninas.Prekey = &signal.Prekey{ID: pre.Prekeys[1].ID, Pub: [32]byte(pre.Prekeys[1].Pub)}
	if err := bob2.Bundle("nina:0", ninas); err != nil {
		t.Fatal(err)
	}
	_, b, _ := bob2.Encrypt("nina:0", []byte("it's me"))
	args := map[string]string{"op": "decrypt", "addr": "bob:1", "type": "3", "hex": hex.EncodeToString(b)}
	if g := sig(t, p, args); !strings.HasPrefix(g, "error: untrusted: ") {
		t.Fatalf("a changed identity: %q", g)
	}
	if g := sig(t, p, map[string]string{"op": "forget", "addr": "bob:1"}); g != "" {
		t.Fatal(g)
	}
	if g := sig(t, p, args); g != "it's me" {
		t.Fatalf("after forgetting: %q", g)
	}
}

// An older store's records, from the import file in its data folder, become its own (its identity, its registration
// id, its noise key), and the file is removed: its private keys never passed through the module.
func TestItImportsAnOlderStore(t *testing.T) {
	data := t.TempDir()
	p := loadedWith(t, Config{Data: data})
	if g := sig(t, p, map[string]string{"op": "import"}); g != "0" {
		t.Fatalf("no file: %q", g)
	}
	var idk, nk [32]byte
	idk[0], nk[0] = 7, 9
	crypt.Clamp(&idk)
	crypt.Clamp(&nk)
	lines := fmt.Sprintf("{\"kind\":\"identity-key\",\"priv\":\"%s\"}\n{\"kind\":\"registration-id\",\"id\":77}\n{\"kind\":\"key\",\"name\":\"noise\",\"priv\":\"%s\"}\n",
		b64(idk[:]), b64(nk[:]))
	os.WriteFile(filepath.Join(data, ImportFile), []byte(lines), 0o600)
	if g := tool(t, p, "data", `{"name":"`+ImportFile+`"}`); !strings.Contains(g, "Nina's own file") {
		t.Errorf("the module read the import file: %q", g)
	}
	if g := sig(t, p, map[string]string{"op": "import"}); g != "3" {
		t.Fatalf("import: %q", g)
	}
	if _, err := os.Stat(filepath.Join(data, ImportFile)); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	id := unhex(t, sig(t, p, map[string]string{"op": "identity"}))
	var pub [32]byte
	crypt.Public(&pub, &idk)
	if [32]byte(id[:32]) != pub || binary.BigEndian.Uint32(id[32:]) != 77 {
		t.Errorf("identity after import: %x", id)
	}
	var npub, want [32]byte
	crypt.Public(&want, &nk)
	if err := p.w.ring.Public([]byte("noise"), &npub); err != nil || npub != want {
		t.Errorf("its noise key after import: %v", err)
	}
}

// signal_reset forgets its whole Signal store: a session it had no longer encrypts, and its next identity and
// registration id are new (a channel unlinked, then linked anew). Its other held keys stay.
func TestItsSignalStoreResets(t *testing.T) {
	p := loadedWith(t, Config{})
	bob := peer(t)
	id1 := sig(t, p, map[string]string{"op": "identity"})
	if g := sig(t, p, map[string]string{"op": "bundle", "addr": "bob:1", "json": bundleOf(t, bob)}); g != "" {
		t.Fatalf("bundle: %q", g)
	}
	if g := sig(t, p, map[string]string{"op": "encrypt", "addr": "bob:1", "hex": "6869"}); !strings.HasPrefix(g, "3 ") {
		t.Fatalf("CONTROL: encrypt before: %q", g)
	}
	tool(t, p, "keys", `{}`) // its own held key "noise"
	if g := sig(t, p, map[string]string{"op": "reset"}); g != "" {
		t.Fatalf("reset: %q", g)
	}
	if g := sig(t, p, map[string]string{"op": "encrypt", "addr": "bob:1", "hex": "6869"}); !strings.HasPrefix(g, "error: ") {
		t.Errorf("a session outlived the reset: %q", g)
	}
	if id2 := sig(t, p, map[string]string{"op": "identity"}); id2 == id1 || len(id2) != 72 {
		t.Errorf("its identity after a reset: %s (before %s)", id2, id1)
	}
	var pub [32]byte
	if err := p.w.ring.Public([]byte("noise"), &pub); err != nil {
		t.Errorf("its own held key went with it: %v", err)
	}
}
