package keys

import (
	"errors"
	"path/filepath"
	"testing"

	"go.mau.fi/libsignal/ecc"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/kv"
)

func ring(t *testing.T, path string) (*kv.DB, *Ring) {
	t.Helper()
	d, err := kv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Space("nina", kv.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return d, NewRing(s)
}

// Held keys: made under a name, their public halves agree with a DH from both sides, their signatures verify with
// libsignal, kept across a reopen, imported, deleted. CONTROLS: a signal.* name is not the module's to make or delete
// (but it may use it: its device signature at pairing); a bad name, a missing key.
func TestHeldKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wire.db")
	d, r := ring(t, path)
	var noise, pair, s1, s2 [32]byte
	if err := r.New([]byte("noise"), &noise); err != nil {
		t.Fatal(err)
	}
	r.New([]byte("pair"), &pair)
	r.DH([]byte("noise"), &pair, &s1)
	r.DH([]byte("pair"), &noise, &s2)
	if s1 != s2 || s1 == ([32]byte{}) {
		t.Errorf("DH from both sides: %x %x", s1, s2)
	}
	kit := crypt.NewKit()
	var sig [64]byte
	msg := []byte("\x06\x01details")
	r.Sign(kit, []byte("noise"), msg, &sig)
	if !ecc.VerifySignature(ecc.NewDjbECPublicKey(noise), msg, sig) {
		t.Error("its signature does not verify with libsignal")
	}
	var id [32]byte
	if err := r.New([]byte("signal.identity"), &id); !errors.Is(err, ErrOwn) {
		t.Errorf("CONTROL: a module makes signal.identity: %v", err)
	}
	if err := r.NewOwn([]byte("signal.identity"), &id); err != nil {
		t.Fatal(err)
	}
	if err := r.Sign(kit, []byte("signal.identity"), msg, &sig); err != nil || !kit.Verify(&id, msg, &sig) {
		t.Errorf("signed with signal.identity: %v", err)
	}
	if err := r.Delete([]byte("signal.identity")); !errors.Is(err, ErrOwn) {
		t.Errorf("CONTROL: a module deletes signal.identity: %v", err)
	}
	for _, bad := range []string{"", "Noise", "a/b", "../x"} {
		if err := r.New([]byte(bad), &id); !errors.Is(err, ErrName) {
			t.Errorf("CONTROL: name %q: %v", bad, err)
		}
	}
	old := [32]byte{1, 2, 3}
	crypt.Clamp(&old)
	r.Import([]byte("old"), &old)
	d.Close()

	d, r = ring(t, path)
	defer d.Close()
	var again, want [32]byte
	if err := r.Public([]byte("noise"), &again); err != nil || again != noise {
		t.Errorf("after a reopen: %x %v", again, err)
	}
	crypt.Public(&want, &old)
	if r.Public([]byte("old"), &again); again != want {
		t.Error("an imported key")
	}
	r.Delete([]byte("pair"))
	if err := r.Public([]byte("pair"), &again); !errors.Is(err, ErrNone) {
		t.Errorf("CONTROL: a deleted key: %v", err)
	}
}

// Warm (the key read once), its public half, a DH and a signature allocate nothing a call.
func TestHeldKeysAllocateNothing(t *testing.T) {
	d, r := ring(t, filepath.Join(t.TempDir(), "wire.db"))
	defer d.Close()
	var pub, out [32]byte
	var sig [64]byte
	name, msg := []byte("noise"), []byte("a message")
	r.New(name, &pub)
	kit := crypt.NewKit()
	for what, f := range map[string]func(){
		"public": func() { r.Public(name, &out) },
		"dh":     func() { r.DH(name, &pub, &out) },
		"sign":   func() { r.Sign(kit, name, msg, &sig) },
	} {
		f()
		if a := testing.AllocsPerRun(20, f); a != 0 {
			t.Errorf("%s: %v allocations a call", what, a)
		}
	}
}
