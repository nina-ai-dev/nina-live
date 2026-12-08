package wasmplug

// The messaging layer's facilities (docs/design/messaging-layer.md; wire/): the primitives, the keys Nina holds for
// a module, its store. Inputs are views of its memory and outputs are written into its buffers: the boundary
// allocates nothing, and neither does the work once warm: wire/crypt's Kit is made once per plugin, a held key is read
// once, and the store speaks to SQLite through a C buffer made once (wire/kv).

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/tetratelabs/wazero/api"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/keys"
	"github.com/nina-ai-dev/nina-live/wire/kv"
	"github.com/nina-ai-dev/nina-live/wire/signal"
)

// wireState is a plugin's part of the layer, opened at its first use. Its calls take turns (the plugin's mu).
type wireState struct {
	kit         *crypt.Kit
	db          *kv.DB
	mine, ninas *kv.Space // its own space (bounded), Nina's (its held keys, its Signal records)
	ring        *keys.Ring
	sig         *signal.Store // its Signal store (signal.go)
	k32         [32]byte
	s64         [64]byte
	scanOut     []byte                 // kv_scan's output while it runs
	scanN       int                    // its bytes written
	scanNeed    int                    // the first entry's size when none fits
	scanFn      func(k, v []byte) bool // made once: a closure per call would allocate
}

// WireFile is a plugin's store, in its data folder.
const WireFile = "wire.db"

func (p *Plugin) defWire(def func(string, api.GoModuleFunc, []api.ValueType, []api.ValueType)) {
	n := func(k int) []api.ValueType {
		t := make([]api.ValueType, k)
		for i := range t {
			t[i] = i32
		}
		return t
	}
	r32 := []api.ValueType{i32}
	def("hkdf_sha256", p.fHKDF, n(8), r32)
	def("pbkdf2_sha256", p.fPBKDF2, n(7), r32)
	def("aes_gcm_seal_ad", p.fSealAD, n(10), r32)
	def("aes_gcm_open_ad", p.fOpenAD, n(10), r32)
	def("aes_cbc_encrypt", p.fCBCEnc, n(8), r32)
	def("aes_cbc_decrypt", p.fCBCDec, n(8), r32)
	def("aes_ctr", p.fCTR, n(8), r32)
	def("inflate", p.fInflate, n(4), r32)
	def("key_new", p.fKeyNew, n(4), r32)
	def("key_public", p.fKeyPublic, n(4), r32)
	def("key_del", p.fKeyDel, n(2), r32)
	def("x25519", p.fX25519, n(6), r32)
	def("xeddsa_sign", p.fSign, n(6), r32)
	def("xeddsa_verify", p.fVerify, n(6), r32)
	def("kv_get", p.fKVGet, n(4), r32)
	def("kv_set", p.fKVSet, n(4), r32)
	def("kv_del", p.fKVDel, n(2), r32)
	def("kv_scan", p.fKVScan, n(7), r32)
}

// store opens its store at its first use (its data folder's wire.db, mode 600).
func (p *Plugin) store() (*wireState, error) {
	w := &p.w
	if w.db != nil {
		return w, nil
	}
	if p.c.Data == "" {
		return nil, errors.New("no data folder")
	}
	db, err := kv.Open(filepath.Join(p.c.Data, WireFile))
	if err != nil {
		return nil, err
	}
	mine, err := db.Space("module", kv.ModuleLimits)
	if err == nil {
		w.ninas, err = db.Space("nina", kv.Limits{})
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	w.db, w.mine, w.ring = db, mine, keys.NewRing(w.ninas)
	w.scanFn = func(k, v []byte) bool {
		size := 8 + len(k) + len(v)
		if w.scanN+size > len(w.scanOut) {
			if w.scanN == 0 {
				w.scanNeed = size
			}
			return false
		}
		o := w.scanOut[w.scanN:]
		putLen(o, len(k))
		copy(o[4:], k)
		putLen(o[4+len(k):], len(v))
		copy(o[8+len(k):], v)
		w.scanN += size
		return true
	}
	return w, nil
}

func (p *Plugin) closeWire() {
	if p.w.db != nil {
		p.w.db.Close()
		p.w.db, p.w.sig = nil, nil
	}
}

// out is a call's output buffer: a view of its memory (ptr, capacity).
func out(m api.Module, ptr, capacity uint64) []byte {
	b, _ := m.Memory().Read(uint32(ptr), uint32(capacity))
	return b
}

// done answers a call that wrote n bytes into (ptr, cap), or failed: err's words (ShortError's "needs N bytes").
func done(m api.Module, st []uint64, ptr, capacity uint64, what string, n int, err error) {
	if err != nil {
		var short *kv.ShortError
		switch {
		case errors.Is(err, crypt.ErrShort):
			i32res(st, refuse(m, ptr, capacity, what+": "+crypt.Need(n)))
		case errors.As(err, &short):
			i32res(st, refuse(m, ptr, capacity, what+": "+short.Error()))
		default:
			i32res(st, refuse(m, ptr, capacity, what+": "+err.Error()))
		}
		return
	}
	i32res(st, int32(n))
}

// hkdf_sha256(salt, ikm, info, out) → n: out filled (its capacity is the length asked).
func (p *Plugin) fHKDF(_ context.Context, m api.Module, st []uint64) {
	o := out(m, st[6], st[7])
	err := p.kit().HKDF(view(m, st[0], st[1]), view(m, st[2], st[3]), view(m, st[4], st[5]), o)
	done(m, st, st[6], st[7], "hkdf_sha256", len(o), err)
}

// pbkdf2_sha256(pass, salt, iterations, out) → n: out filled.
func (p *Plugin) fPBKDF2(_ context.Context, m api.Module, st []uint64) {
	o := out(m, st[5], st[6])
	err := p.kit().PBKDF2(view(m, st[0], st[1]), view(m, st[2], st[3]), int(uint32(st[4])), o)
	done(m, st, st[5], st[6], "pbkdf2_sha256", len(o), err)
}

// aes_gcm_seal_ad(key, nonce, plain, ad, out) → n.
func (p *Plugin) fSealAD(_ context.Context, m api.Module, st []uint64) {
	n, err := p.kit().GCMSeal(view(m, st[0], st[1]), view(m, st[2], st[3]), view(m, st[4], st[5]), view(m, st[6], st[7]), out(m, st[8], st[9]))
	done(m, st, st[8], st[9], "aes_gcm_seal_ad", n, err)
}

// aes_gcm_open_ad(key, nonce, sealed, ad, out) → n (a failure when it does not authenticate).
func (p *Plugin) fOpenAD(_ context.Context, m api.Module, st []uint64) {
	n, err := p.kit().GCMOpen(view(m, st[0], st[1]), view(m, st[2], st[3]), view(m, st[4], st[5]), view(m, st[6], st[7]), out(m, st[8], st[9]))
	done(m, st, st[8], st[9], "aes_gcm_open_ad", n, err)
}

const (
	cbcEnc = iota
	cbcDec
	ctr
)

// aes4 is a call (key, iv, in, out) → n of one of AES's modes (by its number: a method value would allocate).
func (p *Plugin) aes4(m api.Module, st []uint64, mode int) {
	k, key, iv, in, o := p.kit(), view(m, st[0], st[1]), view(m, st[2], st[3]), view(m, st[4], st[5]), out(m, st[6], st[7])
	var n int
	var err error
	what := "aes_ctr"
	switch mode {
	case cbcEnc:
		what = "aes_cbc_encrypt"
		n, err = k.CBCEncrypt(key, iv, in, o)
	case cbcDec:
		what = "aes_cbc_decrypt"
		n, err = k.CBCDecrypt(key, iv, in, o)
	default:
		n, err = k.CTR(key, iv, in, o)
	}
	done(m, st, st[6], st[7], what, n, err)
}

// aes_cbc_encrypt(key, iv, plain, out) → n (PKCS#7).
func (p *Plugin) fCBCEnc(_ context.Context, m api.Module, st []uint64) { p.aes4(m, st, cbcEnc) }

// aes_cbc_decrypt(key, iv, sealed, out) → n.
func (p *Plugin) fCBCDec(_ context.Context, m api.Module, st []uint64) { p.aes4(m, st, cbcDec) }

// aes_ctr(key, iv, in, out) → n.
func (p *Plugin) fCTR(_ context.Context, m api.Module, st []uint64) { p.aes4(m, st, ctr) }

// inflate(in, out) → n: a zlib stream, decompressed.
func (p *Plugin) fInflate(_ context.Context, m api.Module, st []uint64) {
	n, err := p.kit().Inflate(view(m, st[0], st[1]), out(m, st[2], st[3]))
	done(m, st, st[2], st[3], "inflate", n, err)
}

// kit is the plugin's primitives' state (one call at a time: mu).
func (p *Plugin) kit() *crypt.Kit {
	if p.w.kit == nil {
		p.w.kit = crypt.NewKit()
	}
	return p.w.kit
}

// fixed32 is a 32-byte input, or nil.
func fixed32(m api.Module, ptr, n uint64) *[32]byte {
	if uint32(n) != 32 {
		return nil
	}
	b := view(m, ptr, n)
	if b == nil {
		return nil
	}
	return (*[32]byte)(b)
}

// key_new(name, out) → 32: a new key pair held under name (replacing), its public key.
func (p *Plugin) fKeyNew(_ context.Context, m api.Module, st []uint64) {
	p.keyPub(m, st, "key_new", func(r *keys.Ring, name []byte, pub *[32]byte) error { return r.New(name, pub) })
}

// key_public(name, out) → 32: a held key's public key.
func (p *Plugin) fKeyPublic(_ context.Context, m api.Module, st []uint64) {
	p.keyPub(m, st, "key_public", (*keys.Ring).Public)
}

func (p *Plugin) keyPub(m api.Module, st []uint64, what string, f func(*keys.Ring, []byte, *[32]byte) error) {
	w, err := p.store()
	if err == nil {
		err = f(w.ring, view(m, st[0], st[1]), &w.k32)
	}
	if err != nil {
		done(m, st, st[2], st[3], what, 0, err)
		return
	}
	i32res(st, give(m, st[2], st[3], w.k32[:]))
}

// key_del(name) → 0: the key forgotten (-1: refused or failed, her log says why).
func (p *Plugin) fKeyDel(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	if err == nil {
		err = w.ring.Delete(view(m, st[0], st[1]))
	}
	p.status(st, "key_del", err)
}

// x25519(name, peer, out) → 32: X25519 of a held key and a peer's public key.
func (p *Plugin) fX25519(_ context.Context, m api.Module, st []uint64) {
	peer := fixed32(m, st[2], st[3])
	if peer == nil {
		i32res(st, refuse(m, st[4], st[5], "x25519: a peer's key is 32 bytes"))
		return
	}
	w, err := p.store()
	if err == nil {
		err = w.ring.DH(view(m, st[0], st[1]), peer, &w.k32)
	}
	if err != nil {
		done(m, st, st[4], st[5], "x25519", 0, err)
		return
	}
	i32res(st, give(m, st[4], st[5], w.k32[:]))
}

// xeddsa_sign(name, msg, out) → 64: a held key's signature (libsignal's form).
func (p *Plugin) fSign(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	if err == nil {
		err = w.ring.Sign(p.kit(), view(m, st[0], st[1]), view(m, st[2], st[3]), &w.s64)
	}
	if err != nil {
		done(m, st, st[4], st[5], "xeddsa_sign", 0, err)
		return
	}
	i32res(st, give(m, st[4], st[5], w.s64[:]))
}

// xeddsa_verify(pub, msg, sig) → 1 when sig is pub's signature of msg, else 0.
func (p *Plugin) fVerify(_ context.Context, m api.Module, st []uint64) {
	pub := fixed32(m, st[0], st[1])
	var sig *[64]byte
	if uint32(st[5]) == 64 {
		if b := view(m, st[4], st[5]); b != nil {
			sig = (*[64]byte)(b)
		}
	}
	if pub == nil || sig == nil {
		i32res(st, 0)
		return
	}
	if p.kit().Verify(pub, view(m, st[2], st[3]), sig) {
		i32res(st, 1)
		return
	}
	i32res(st, 0)
}

// status answers a call without an output: 0; -1 failed (her log says why); -2 refused, past its store's limits.
func (p *Plugin) status(st []uint64, what string, err error) {
	switch {
	case err == nil:
		i32res(st, 0)
	case errors.Is(err, kv.ErrLimit):
		fmt.Fprintf(p.c.Log, "%s: %v\n", what, err)
		i32res(st, -2)
	default:
		fmt.Fprintf(p.c.Log, "%s: %v\n", what, err)
		i32res(st, -1)
	}
}

// kv_get(key, out) → n: its value (a failure "none" when there is none).
func (p *Plugin) fKVGet(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	n := 0
	if err == nil {
		n, err = w.mine.Get(view(m, st[0], st[1]), out(m, st[2], st[3]))
	}
	if errors.Is(err, kv.ErrNone) {
		i32res(st, refuse(m, st[2], st[3], "none"))
		return
	}
	done(m, st, st[2], st[3], "kv_get", n, err)
}

// kv_set(key, value) → 0; -1 failed, -2 past its limits (her log says which).
func (p *Plugin) fKVSet(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	if err == nil {
		err = w.mine.Set(view(m, st[0], st[1]), view(m, st[2], st[3]))
	}
	p.status(st, "kv_set", err)
}

// kv_del(key) → 0 (none: 0 too); -1 failed.
func (p *Plugin) fKVDel(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	if err == nil {
		err = w.mine.Del(view(m, st[0], st[1]))
	}
	p.status(st, "kv_del", err)
}

// kv_scan(prefix, from, flags, out) → n: the entries under prefix after from, as klen(4, big-endian) key vlen(4)
// value, as many as fit. flags: bit 0 descending; bits 8-23 at most that many entries (0: as many as fit). None fits
// (the first entry larger than out): a failure "needs N bytes".
func (p *Plugin) fKVScan(_ context.Context, m api.Module, st []uint64) {
	w, err := p.store()
	if err != nil {
		done(m, st, st[5], st[6], "kv_scan", 0, err)
		return
	}
	flags := uint32(st[4])
	w.scanOut, w.scanN, w.scanNeed = out(m, st[5], st[6]), 0, 0
	err = w.mine.Scan(view(m, st[0], st[1]), view(m, st[2], st[3]), flags&1 != 0, int(flags>>8&0xffff), w.scanFn)
	n, need := w.scanN, w.scanNeed
	w.scanOut = nil
	if err == nil && need > 0 {
		i32res(st, refuse(m, st[5], st[6], "kv_scan: needs "+strconv.Itoa(need)+" bytes"))
		return
	}
	done(m, st, st[5], st[6], "kv_scan", n, err)
}

func putLen(b []byte, n int) { b[0], b[1], b[2], b[3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n) }
