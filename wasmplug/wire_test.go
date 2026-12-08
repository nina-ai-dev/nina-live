package wasmplug

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loaded(t *testing.T, data string) *Plugin {
	t.Helper()
	p, err := Load(context.Background(), guestOnce(t), Config{Name: "guest", Data: data, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

var guestWasm []byte

func guestOnce(t *testing.T) []byte {
	if guestWasm == nil {
		guestWasm = guest(t)
	}
	return guestWasm
}

// The primitives through her facilities give the known answers (RFC 5869 case 1, RFC 7914, McGrew and Viega's GCM
// case 4 with its additional data). CONTROL: an output too small is a failure saying the size, never a cut.
func TestThePrimitivesThroughHerFacilities(t *testing.T) {
	p := loaded(t, t.TempDir())
	got := tool(t, p, "kats", `{"salt":"000102030405060708090a0b0c","ikm":"`+strings.Repeat("0b", 22)+`","info":"f0f1f2f3f4f5f6f7f8f9",`+
		`"gk":"feffe9928665731c6d6a8f9467308308","gn":"cafebabefacedbaddecaf888","ga":"feedfacedeadbeeffeedfacedeadbeefabaddad2",`+
		`"gp":"d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a721c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39"}`)
	want := "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865 " +
		"55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783 " +
		"42831ec2217774244b7221b784d0d49ce3aa212f2c02a4e035c17e2329aca12e21d514b25466931c7d8f6a5aac84aa051ba30b396a0aac973d58e0915bc94fbc3221a5db94fae95ae7121a47 " +
		"aes_gcm_s" // + "e": the reason ("aes_gcm_seal_ad: needs 76 bytes") cut to its 10-byte buffer
	if got != want+"e" {
		t.Errorf("known answers:\n%s\nwant\n%s", got, want)
	}
}

// Linking by phone-number code, the companion's side done by a module with her facilities only (whatsmeow's
// pair-code.go), against the phone's side done here with Go's own crypto: the phone unwraps the companion's
// ephemeral key with the code, the companion unwraps the phone's, the key bundle opens on the phone with the
// companion's identity in it, and both derive the same ADV secret. The ephemeral key is forgotten at the end.
// CONTROLS: a wrong code gives another ADV secret; the module cannot make or delete signal.identity.
func TestLinkingByCodeWithHerFacilities(t *testing.T) {
	data := t.TempDir()
	p := loaded(t, data)
	w, err := p.store()
	if err != nil {
		t.Fatal(err)
	}
	var idPub [32]byte
	if err := w.ring.NewOwn([]byte("signal.identity"), &idPub); err != nil { // the Signal store makes it (step 6)
		t.Fatal(err)
	}
	if got := tool(t, p, "keys", "{}"); !strings.Contains(got, " key_new: a signal.* key is the Signal store's own key_new: a key's name") || !strings.HasSuffix(got, " -1") {
		t.Errorf("CONTROLS on key names: %q", got)
	}
	x := ecdh.X25519()
	for _, c := range []struct {
		phoneCode string
		same      bool
	}{{"2ABC3DEF", true}, {"2ABC3DEG", false}} {
		const code = "2ABC3DEF"
		hello := tool(t, p, "pair_hello", `{"code":"`+code+`"}`)
		wrapped, err := hex.DecodeString(hello)
		if err != nil || len(wrapped) != 80 {
			t.Fatalf("its hello: %q", hello)
		}
		// the phone: unwraps the companion's ephemeral key with the code it was shown
		k, _ := pbkdf2.Key(sha256.New, c.phoneCode, wrapped[:32], 2<<16, 32)
		compEph := make([]byte, 32)
		cipher.NewCTR(must(aes.NewCipher(k)), wrapped[32:48]).XORKeyStream(compEph, wrapped[48:80])
		phoneEph, _ := x.GenerateKey(rand.Reader)
		phoneID, _ := x.GenerateKey(rand.Reader)
		salt, iv := make([]byte, 32), make([]byte, 16)
		rand.Read(salt)
		rand.Read(iv)
		k2, _ := pbkdf2.Key(sha256.New, c.phoneCode, salt, 2<<16, 32)
		enc := make([]byte, 32)
		cipher.NewCTR(must(aes.NewCipher(k2)), iv).XORKeyStream(enc, phoneEph.PublicKey().Bytes())
		fin := tool(t, p, "pair_finish", `{"code":"`+code+`","wrapped":"`+hex.EncodeToString(append(append(salt, iv...), enc...))+
			`","identity":"`+hex.EncodeToString(phoneID.PublicKey().Bytes())+`"}`)
		bundleHex, advHex, ok := strings.Cut(fin, " ")
		if !ok || strings.HasPrefix(fin, "error") {
			t.Fatalf("its finish: %q", fin)
		}
		bundle, _ := hex.DecodeString(bundleHex)
		// the phone: opens the bundle, derives the ADV secret
		pe, _ := x.NewPublicKey(compEph)
		ephShared, err := phoneEph.ECDH(pe)
		if err != nil {
			if c.same {
				t.Fatal(err)
			}
			continue
		}
		kbKey, _ := hkdf.Key(sha256.New, ephShared, bundle[:32], "link_code_pairing_key_bundle_encryption_key", 32)
		g, _ := cipher.NewGCM(must(aes.NewCipher(kbKey)))
		plain, err := g.Open(nil, bundle[32:44], bundle[44:], nil)
		if c.same != (err == nil) {
			t.Fatalf("the bundle opens: %v (the same code: %v)", err, c.same)
		}
		if !c.same {
			continue
		}
		if !bytes.Equal(plain[:32], idPub[:]) || !bytes.Equal(plain[32:64], phoneID.PublicKey().Bytes()) {
			t.Error("the bundle's identities")
		}
		ip, _ := x.NewPublicKey(idPub[:])
		idShared, _ := phoneID.ECDH(ip)
		adv, _ := hkdf.Key(sha256.New, append(append(ephShared, idShared...), plain[64:96]...), nil, "adv_secret", 32)
		if hex.EncodeToString(adv) != advHex {
			t.Errorf("the ADV secrets differ: %x %s", adv, advHex)
		}
	}
	var pub [32]byte
	if err := w.ring.Public([]byte("pair"), &pub); err == nil {
		t.Error("the ephemeral key was kept")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Its store through her facilities: set, get, delete, ordered scans with paging and a count, its limits (a value past
// 64 KB: -2), a scan whose first entry does not fit (its size). Nina's own space (its held keys) is not in its scans.
// Kept in its data folder (mode 600) across a reload. CONTROL: a missing key is "none".
func TestItsStoreThroughHerFacilities(t *testing.T) {
	data := t.TempDir()
	p := loaded(t, data)
	kv := func(args string) string { return tool(t, p, "kv", args) }
	tool(t, p, "keys", "{}") // a held key in Nina's space
	for _, k := range []string{"chat/a/2", "chat/a/1", "chat/a/3", "chat/b/1", "name/x"} {
		if got := kv(`{"op":"set","key":"` + k + `","value":"v` + k[len(k)-1:] + `"}`); got != "0" {
			t.Fatalf("set %s: %s", k, got)
		}
	}
	for _, c := range []struct{ args, want string }{
		{`{"op":"get","key":"chat/a/2"}`, "v2"},
		{`{"op":"get","key":"chat/zzz"}`, "error: none"},
		{`{"op":"scan","prefix":"chat/a/"}`, "chat/a/1=v1 chat/a/2=v2 chat/a/3=v3 "},
		{`{"op":"scan","prefix":"chat/a/","flags":"1"}`, "chat/a/3=v3 chat/a/2=v2 chat/a/1=v1 "},
		{`{"op":"scan","prefix":"chat/a/","from":"chat/a/1","flags":"256"}`, "chat/a/2=v2 "},
		{`{"op":"scan","prefix":"chat/a/","cap":"40"}`, "chat/a/1=v1 chat/a/2=v2 "}, // 18 bytes an entry
		{`{"op":"scan","prefix":"chat/a/","cap":"17"}`, "error: kv_scan: needs 18"}, // its reason cut to 17
		{`{"op":"scan"}`, "chat/a/1=v1 chat/a/2=v2 chat/a/3=v3 chat/b/1=v1 name/x=vx "},
		{`{"op":"del","key":"chat/a/2"}`, "0"},
		{`{"op":"scan","prefix":"chat/a/"}`, "chat/a/1=v1 chat/a/3=v3 "},
		{`{"op":"set","key":"big","size":"65537"}`, "-2"},
		{`{"op":"set","key":"big","size":"65536"}`, "0"},
	} {
		if got := kv(c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.args, got, c.want)
		}
	}
	p.Close(context.Background())
	if st, err := os.Stat(filepath.Join(data, WireFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("its store's file: %v %v", st, err)
	}
	p = loaded(t, data)
	if got := tool(t, p, "kv", `{"op":"get","key":"chat/b/1"}`); got != "v1" {
		t.Errorf("after a reload: %q", got)
	}
}

// A call of each primitive and held key, through the boundary, allocates nothing on either side once warm (the
// plugin contract's count, as TestACallBetweenThemAllocatesNothing).
func TestTheLayersCallsAllocateNothing(t *testing.T) {
	p := loaded(t, t.TempDir())
	ctx := context.Background()
	tool(t, p, "keys", "{}")
	name, args := []byte("prims"), []byte("{}")
	if got := tool(t, p, "prims", "{}"); got != "" {
		t.Fatalf("prims: %q", got)
	}
	before := tool(t, p, "mallocs", "{}")
	hers := testing.AllocsPerRun(50, func() {
		if b, err := p.Tool(ctx, name, args); err != nil || len(b) != 0 {
			t.Fatalf("prims: %q %v", b, err)
		}
	})
	after := tool(t, p, "mallocs", "{}")
	if hers != 0 {
		t.Errorf("her side: %v allocations a call (11 facilities)", hers)
	}
	if before != after {
		t.Errorf("its side: mallocs %s before, %s after", before, after)
	}
}

// Its store's calls through the boundary allocate nothing on either side once warm: get, set, delete, a scan.
func TestItsStoresCallsAllocateNothing(t *testing.T) {
	p := loaded(t, t.TempDir())
	ctx := context.Background()
	tool(t, p, "kv", `{"op":"set","key":"chat/a/1","value":"v"}`)
	name := []byte("kv")
	for _, a := range []string{`{"op":"get","key":"chat/a/1"}`, `{"op":"set","key":"chat/a/1","value":"w"}`,
		`{"op":"del","key":"chat/zz"}`, `{"op":"scan","prefix":"chat/"}`} {
		args := []byte(a)
		p.Tool(ctx, name, args)
		if n := testing.AllocsPerRun(50, func() { p.Tool(ctx, name, args) }); n != 0 {
			t.Errorf("%s: her side, %v allocations a call", a, n)
		}
	}
}

// Its store's file holds Nina's own records (its held keys' private halves): data_get and data_set cannot reach it.
func TestItsStoreFileIsNotItsData(t *testing.T) {
	data := t.TempDir()
	p := loaded(t, data)
	tool(t, p, "keys", `{}`) // the store exists
	for _, name := range []string{"wire.db", "wire.db-wal", "wire-import.jsonl"} {
		if g := tool(t, p, "data", `{"name":"`+name+`"}`); !strings.Contains(g, "Nina's own file") {
			t.Errorf("%s: %q", name, g)
		}
		if g := tool(t, p, "data", `{"name":"`+name+`","text":"x"}`); !strings.HasPrefix(g, "error:") {
			t.Errorf("%s written: %q", name, g)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "wire.db")); err != nil {
		t.Errorf("CONTROL: no store: %v", err)
	}
}
