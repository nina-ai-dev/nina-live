// Package keys holds the curve25519 key pairs Nina keeps for a channel (docs/design/messaging-layer.md): its Noise
// static key, a pairing's ephemeral key, its Signal identity. Each is kept under a name in Nina's space of the
// plugin's store; a module asks for a public half, a DH or a signature by name and never sees a private key.
// Names beginning "signal." are the Signal store's own (wire/signal): a module may use them (its device signature at
// pairing is made with its Signal identity) but not make, replace or delete them.
package keys

import (
	"crypto/rand"
	"errors"
	"strings"
	"sync"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/kv"
)

// Reserved begins the names only Nina's own code makes.
const Reserved = "signal."

var (
	ErrNone = errors.New("no such key")
	ErrName = errors.New("a key's name is 1-64 of a-z, 0-9, '.', '-', '_'")
	ErrOwn  = errors.New("a signal.* key is the Signal store's own")
)

// Ring is one plugin's held keys (safe for its calls; its private keys cached once read).
type Ring struct {
	s     *kv.Space
	mu    sync.Mutex
	cache map[string]*[32]byte
	rec   [64 + 4]byte // a record's key: "key/" + name
	r     [64]byte     // a signature's randomness
}

// NewRing keeps keys in s (Nina's space of the plugin's store).
func NewRing(s *kv.Space) *Ring { return &Ring{s: s, cache: map[string]*[32]byte{}} }

// Valid: name is a key's name.
func Valid(name []byte) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for _, c := range name {
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (r *Ring) record(name []byte) []byte { return append(append(r.rec[:0], "key/"...), name...) }

// private is name's private key (read once, then cached); nil, ErrNone when there is none.
func (r *Ring) private(name []byte) (*[32]byte, error) {
	if k := r.cache[string(name)]; k != nil {
		return k, nil
	}
	if !Valid(name) {
		return nil, ErrName
	}
	var b [32]byte
	n, err := r.s.Get(r.record(name), b[:])
	if errors.Is(err, kv.ErrNone) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	if n != 32 {
		return nil, errors.New("keys: a damaged record")
	}
	k := new([32]byte)
	*k = b
	r.cache[string(name)] = k
	return k, nil
}

// put keeps priv under name.
func (r *Ring) put(name []byte, priv *[32]byte) error {
	if err := r.s.Set(r.record(name), priv[:]); err != nil {
		return err
	}
	k := new([32]byte)
	*k = *priv
	r.cache[string(name)] = k
	return nil
}

func own(name []byte) error {
	if !Valid(name) {
		return ErrName
	}
	if strings.HasPrefix(string(name), Reserved) {
		return ErrOwn
	}
	return nil
}

// New makes a new key pair under name (replacing one there), and writes its public key into pub. Reserved names: Nina's own
// code only (NewOwn).
func (r *Ring) New(name []byte, pub *[32]byte) error {
	if err := own(name); err != nil {
		return err
	}
	return r.NewOwn(name, pub)
}

// NewOwn is New for any valid name (Nina's own code: the Signal store's identity).
func (r *Ring) NewOwn(name []byte, pub *[32]byte) error {
	if !Valid(name) {
		return ErrName
	}
	var priv [32]byte
	rand.Read(priv[:])
	crypt.Clamp(&priv)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.put(name, &priv); err != nil {
		return err
	}
	crypt.Public(pub, &priv)
	return nil
}

// Import keeps priv under name (an older store's key: its noise key, its identity), as Nina's own code asks.
func (r *Ring) Import(name []byte, priv *[32]byte) error {
	if !Valid(name) {
		return ErrName
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.put(name, priv)
}

// Delete forgets name's key (none: nothing to do). Reserved names: refused.
func (r *Ring) Delete(name []byte) error {
	if err := own(name); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, string(name))
	return r.s.Del(r.record(name))
}

// DeleteOwn is Delete for any valid name (Nina's own code: the Signal store's identity, when the store is reset).
func (r *Ring) DeleteOwn(name []byte) error {
	if !Valid(name) {
		return ErrName
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, string(name))
	return r.s.Del(r.record(name))
}

// Public writes name's public key into pub.
func (r *Ring) Public(name []byte, pub *[32]byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, err := r.private(name)
	if err != nil {
		return err
	}
	crypt.Public(pub, k)
	return nil
}

// DH writes X25519(name's key, peer) into out (crypt.ErrZero for a low-order peer).
func (r *Ring) DH(name []byte, peer, out *[32]byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, err := r.private(name)
	if err != nil {
		return err
	}
	return crypt.X25519(out, k, peer)
}

// Sign writes name's XEdDSA signature of msg (libsignal's form, fresh randomness) into sig.
func (r *Ring) Sign(kit *crypt.Kit, name, msg []byte, sig *[64]byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, err := r.private(name)
	if err != nil {
		return err
	}
	rand.Read(r.r[:])
	kit.Sign(k, msg, &r.r, sig)
	return nil
}

// Private is name's private key, for Nina's own code (wire/signal); never given to a module.
func (r *Ring) Private(name []byte) (*[32]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, err := r.private(name)
	if err != nil {
		return nil, err
	}
	c := *k
	return &c, nil
}
