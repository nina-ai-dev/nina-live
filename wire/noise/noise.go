// Package noise is the Noise XX handshake (Noise_XX_25519_AESGCM_SHA256; noiseprotocol.org rev. 34) and its
// transport ciphers, as the messaging layer's sockets use it (docs/design/messaging-layer.md): the crypto only. How
// a handshake's messages travel (WhatsApp wraps them in a protobuf of its own) is the caller's: it gives and takes
// the parts of each message (an ephemeral key, a sealed static key, a sealed payload).
//
// The pattern, for the initiator (→) and the responder (←):
//
//	→ e
//	← e, ee, s, es   (its payload sealed after es)
//	→ s, se          (our payload sealed after se)
//
// Its static key is held elsewhere (Nina's wire/keys): the handshake asks it for a DH, never for its private half.
// It is the pattern whatsmeow's socket/noisehandshake.go speaks (its tests run the two against each other).
package noise

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"hash"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
)

// Name is the one protocol this package speaks.
const Name = "Noise_XX_25519_AESGCM_SHA256"

// Static is a static key held elsewhere: its public half, and a DH with it.
type Static interface {
	Public(pub *[32]byte) error
	DH(peer, out *[32]byte) error
}

// Overhead is AES-GCM's tag: a sealed text is this much longer than its plain one.
const Overhead = 16

var (
	ErrState = errors.New("noise: not this step of the handshake")
	ErrOpen  = errors.New("noise: it does not authenticate")
	ErrShort = errors.New("noise: the output is too small")
)

// Handshake is one XX handshake's state.
type Handshake struct {
	initiator bool
	standard  bool // message 1's empty payload hashed (Noise rev. 34, 5.2 EncryptAndHash); WhatsApp leaves it out
	step      int  // 0 begun; 1 the responder's hello read or written; 2 finished
	h, ck     [32]byte
	k         cipher.AEAD
	n         uint64
	e, ep     [32]byte // our ephemeral key: private, public
	re, rs    [32]byte // theirs: ephemeral, static
	s         Static
	kit       *crypt.Kit
	sha       hash.Hash
	okm       [64]byte
	dh        [32]byte
}

// New begins a handshake: name (Name; a name of 32 bytes or fewer is padded, a longer one hashed, as Noise says),
// prologue (bytes both sides agree on: WhatsApp's intro), our static key; a fresh ephemeral key.
func New(name string, prologue []byte, initiator bool, s Static) (*Handshake, error) {
	return begin(name, prologue, initiator, s, false)
}

// NewStandard is New as the Noise specification has it (rev. 34): message 1's payload, empty, is hashed too (its
// EncryptAndHash with no key yet is MixHash). WhatsApp's servers leave that out, and New with them; another end that
// follows the specification (the chair's link, CH-IF-002 0.9) needs this.
func NewStandard(name string, prologue []byte, initiator bool, s Static) (*Handshake, error) {
	return begin(name, prologue, initiator, s, true)
}

func begin(name string, prologue []byte, initiator bool, s Static, standard bool) (*Handshake, error) {
	if name != Name && name != Name+"\x00\x00\x00\x00" {
		return nil, errors.New("noise: only " + Name)
	}
	hs := &Handshake{initiator: initiator, standard: standard, s: s, kit: crypt.NewKit(), sha: sha256.New()}
	if len(name) <= 32 {
		copy(hs.h[:], name)
	} else {
		hs.h = sha256.Sum256([]byte(name))
	}
	hs.ck = hs.h
	rand.Read(hs.e[:])
	crypt.Clamp(&hs.e)
	crypt.Public(&hs.ep, &hs.e)
	hs.mixHash(prologue)
	if initiator {
		hs.mixHash(hs.ep[:]) // → e (the responder mixes theirs, then its own: ReadEphemeral)
		if standard {
			hs.mixHash(nil) // message 1's empty payload
		}
	}
	return hs, nil
}

// Ephemeral is our ephemeral public key (the initiator's first message).
func (hs *Handshake) Ephemeral() [32]byte { return hs.ep }

// Peer is their static key (known after the hello).
func (hs *Handshake) Peer() [32]byte { return hs.rs }

func (hs *Handshake) mixHash(b []byte) {
	hs.sha.Reset()
	hs.sha.Write(hs.h[:])
	hs.sha.Write(b)
	hs.sha.Sum(hs.h[:0])
}

// mixKey: ck, k = HKDF(ck, ikm); the nonce back to 0.
func (hs *Handshake) mixKey(ikm []byte) error {
	hs.kit.HKDF(hs.ck[:], ikm, nil, hs.okm[:])
	copy(hs.ck[:], hs.okm[:32])
	k, err := aead(hs.okm[32:])
	hs.k, hs.n = k, 0
	return err
}

func (hs *Handshake) dhMix(priv *[32]byte, peer *[32]byte) error {
	if err := crypt.X25519(&hs.dh, priv, peer); err != nil {
		return err
	}
	return hs.mixKey(hs.dh[:])
}

func (hs *Handshake) staticMix(peer *[32]byte) error {
	if err := hs.s.DH(peer, &hs.dh); err != nil {
		return err
	}
	return hs.mixKey(hs.dh[:])
}

func nonce(n uint64) [12]byte {
	var b [12]byte
	for i := 0; i < 8; i++ {
		b[11-i] = byte(n >> (8 * i))
	}
	return b
}

// encryptAndHash seals plain into out (with h as its data), mixing the sealed text in.
func (hs *Handshake) encryptAndHash(plain, out []byte) (int, error) {
	if len(out) < len(plain)+Overhead {
		return 0, ErrShort
	}
	nc := nonce(hs.n)
	c := hs.k.Seal(out[:0], nc[:], plain, hs.h[:])
	hs.n++
	hs.mixHash(c)
	return len(c), nil
}

func (hs *Handshake) decryptAndHash(sealed, out []byte) (int, error) {
	if len(sealed) < Overhead {
		return 0, ErrOpen
	}
	if len(out) < len(sealed)-Overhead {
		return 0, ErrShort
	}
	nc := nonce(hs.n)
	p, err := hs.k.Open(out[:0], nc[:], sealed, hs.h[:])
	if err != nil {
		return 0, ErrOpen
	}
	hs.n++
	hs.mixHash(sealed)
	return len(p), nil
}

// ReadHello (the initiator) takes the responder's hello: its ephemeral key, its static key sealed (48 bytes), its
// payload sealed. Their static key is then Peer; the payload's plain text is written into out: its length.
func (hs *Handshake) ReadHello(re *[32]byte, sealedStatic, sealedPayload, out []byte) (int, error) {
	if !hs.initiator || hs.step != 0 {
		return 0, ErrState
	}
	if len(sealedStatic) != 32+Overhead {
		return 0, errors.New("noise: a sealed static key is 48 bytes")
	}
	hs.re = *re
	hs.mixHash(re[:])
	if err := hs.dhMix(&hs.e, re); err != nil { // ee
		return 0, err
	}
	if _, err := hs.decryptAndHash(sealedStatic, hs.rs[:]); err != nil {
		return 0, err
	}
	if err := hs.dhMix(&hs.e, &hs.rs); err != nil { // es
		return 0, err
	}
	n, err := hs.decryptAndHash(sealedPayload, out)
	if err == nil {
		hs.step = 1
	}
	return n, err
}

// WriteFinish (the initiator) seals our static key (into static, 48 bytes) and our payload (into out: its length).
func (hs *Handshake) WriteFinish(payload []byte, static *[48]byte, out []byte) (int, error) {
	if !hs.initiator || hs.step != 1 {
		return 0, ErrState
	}
	var pub [32]byte
	if err := hs.s.Public(&pub); err != nil {
		return 0, err
	}
	if _, err := hs.encryptAndHash(pub[:], static[:]); err != nil {
		return 0, err
	}
	if err := hs.staticMix(&hs.re); err != nil { // se
		return 0, err
	}
	n, err := hs.encryptAndHash(payload, out)
	if err == nil {
		hs.step = 2
	}
	return n, err
}

// ReadEphemeral (the responder) takes the initiator's ephemeral key.
func (hs *Handshake) ReadEphemeral(re *[32]byte) error {
	if hs.initiator || hs.step != 0 {
		return ErrState
	}
	hs.re = *re
	hs.mixHash(re[:])
	if hs.standard {
		hs.mixHash(nil) // message 1's empty payload
	}
	hs.mixHash(hs.ep[:]) // our e
	return nil
}

// WriteHello (the responder) gives its hello: its ephemeral key is Ephemeral; its static key sealed into static, its
// payload sealed into out (its length).
func (hs *Handshake) WriteHello(payload []byte, static *[48]byte, out []byte) (int, error) {
	if hs.initiator || hs.step != 0 {
		return 0, ErrState
	}
	if err := hs.dhMix(&hs.e, &hs.re); err != nil { // ee
		return 0, err
	}
	var pub [32]byte
	if err := hs.s.Public(&pub); err != nil {
		return 0, err
	}
	if _, err := hs.encryptAndHash(pub[:], static[:]); err != nil {
		return 0, err
	}
	if err := hs.staticMix(&hs.re); err != nil { // es
		return 0, err
	}
	n, err := hs.encryptAndHash(payload, out)
	if err == nil {
		hs.step = 1
	}
	return n, err
}

// ReadFinish (the responder) takes the initiator's sealed static key and payload: their static key is then Peer, the
// payload's plain text written into out (its length).
func (hs *Handshake) ReadFinish(sealedStatic, sealedPayload, out []byte) (int, error) {
	if hs.initiator || hs.step != 1 {
		return 0, ErrState
	}
	if len(sealedStatic) != 32+Overhead {
		return 0, errors.New("noise: a sealed static key is 48 bytes")
	}
	if _, err := hs.decryptAndHash(sealedStatic, hs.rs[:]); err != nil {
		return 0, err
	}
	if err := hs.dhMix(&hs.e, &hs.rs); err != nil { // se
		return 0, err
	}
	n, err := hs.decryptAndHash(sealedPayload, out)
	if err == nil {
		hs.step = 2
	}
	return n, err
}

// Split ends the handshake: the ciphers to send and to receive with.
func (hs *Handshake) Split() (send, recv *Cipher, err error) {
	if hs.step != 2 {
		return nil, nil, ErrState
	}
	hs.kit.HKDF(hs.ck[:], nil, nil, hs.okm[:])
	a, err := aead(hs.okm[:32])
	if err != nil {
		return nil, nil, err
	}
	b, err := aead(hs.okm[32:])
	if err != nil {
		return nil, nil, err
	}
	hs.okm = [64]byte{}
	hs.e = [32]byte{}
	if hs.initiator {
		return &Cipher{a: a}, &Cipher{a: b}, nil
	}
	return &Cipher{a: b}, &Cipher{a: a}, nil
}

func aead(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Cipher is one direction of the transport: AES-GCM, its nonce counting each message (big-endian in the nonce's last
// bytes, as Noise and whatsmeow count). Allocates nothing.
type Cipher struct {
	a  cipher.AEAD
	n  uint64
	nc [12]byte
}

func (c *Cipher) next() []byte {
	c.nc = nonce(c.n)
	c.n++
	return c.nc[:]
}

// Seal appends plain sealed to dst (dst's capacity: len(plain)+Overhead more for no allocation). In place when dst
// is plain[:0].
func (c *Cipher) Seal(dst, plain []byte) []byte { return c.a.Seal(dst, c.next(), plain, nil) }

// Open appends sealed's plain text to dst (in place when dst is sealed[:0]).
func (c *Cipher) Open(dst, sealed []byte) ([]byte, error) {
	b, err := c.a.Open(dst, c.next(), sealed, nil)
	if err != nil {
		return nil, ErrOpen
	}
	return b, nil
}

// Skip counts a message not opened (one refused unread): the next one opens with its own nonce.
func (c *Cipher) Skip() { c.n++ }
