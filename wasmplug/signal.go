package wasmplug

// The messaging layer's Signal sessions for modules (docs/design/messaging-layer.md, step 6; wire/signal): its
// identity, prekeys, sessions and group sender keys kept by Nina in its store; a module names devices
// ("name:device") and groups, and gets ciphertexts and plain texts. These calls allocate on her side (libsignal's
// records are protobuf), unlike the rest of the layer; a module's messages are few a minute.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"

	"github.com/tetratelabs/wazero/api"

	"github.com/nina-ai-dev/nina-live/wire/signal"
)

// ImportFile is the file in a plugin's data folder signal_import reads (an older store's records; removed once
// imported). A module cannot read or write it (data_get, data_set: Nina's own).
const ImportFile = "wire-import.jsonl"

func (p *Plugin) defSignal(def func(string, api.GoModuleFunc, []api.ValueType, []api.ValueType)) {
	n := func(k int) []api.ValueType {
		t := make([]api.ValueType, k)
		for i := range t {
			t[i] = i32
		}
		return t
	}
	r32 := []api.ValueType{i32}
	def("signal_identity", p.fSigIdentity, n(2), r32)
	def("signal_prekeys", p.fSigPrekeys, n(3), r32)
	def("signal_bundle", p.fSigBundle, n(6), r32)
	def("signal_encrypt", p.fSigEncrypt, n(6), []api.ValueType{i64})
	def("signal_decrypt", p.fSigDecrypt, n(7), r32)
	def("signal_group_key", p.fSigGroupKey, n(6), r32)
	def("signal_group_process", p.fSigGroupProcess, n(8), r32)
	def("signal_group_encrypt", p.fSigGroupEncrypt, n(8), r32)
	def("signal_group_decrypt", p.fSigGroupDecrypt, n(8), r32)
	def("signal_forget", p.fSigForget, n(4), r32)
	def("signal_import", p.fSigImport, n(2), r32)
	def("signal_reset", p.fSigReset, n(2), r32)
}

// signal is its Signal store, opened at its first use.
func (p *Plugin) signal() (*signal.Store, error) {
	if p.w.sig != nil {
		return p.w.sig, nil
	}
	w, err := p.store()
	if err != nil {
		return nil, err
	}
	s, err := signal.Open(w.ninas, w.ring)
	if err != nil {
		return nil, err
	}
	p.w.sig = s
	return s, nil
}

// sigDone answers a call whose answer is b (or its failure). An untrusted identity's reason begins "untrusted".
func sigDone(m api.Module, st []uint64, ptr, capacity uint64, what string, b []byte, err error) {
	if errors.Is(err, signal.ErrUntrusted) {
		i32res(st, refuse(m, ptr, capacity, "untrusted: "+what+": "+err.Error()))
		return
	}
	if err != nil {
		i32res(st, refuse(m, ptr, capacity, what+": "+err.Error()))
		return
	}
	i32res(st, give(m, ptr, capacity, b))
}

// signal_identity(out) → 36: its identity's public key (32) and registration id (4, big-endian), made at the first
// call.
func (p *Plugin) fSigIdentity(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	if err != nil {
		sigDone(m, st, st[0], st[1], "signal_identity", nil, err)
		return
	}
	pub, reg, err := s.Identity()
	var b [36]byte
	copy(b[:], pub[:])
	binary.BigEndian.PutUint32(b[32:], reg)
	sigDone(m, st, st[0], st[1], "signal_identity", b[:], err)
}

type jsPrekey struct {
	ID  uint32 `json:"id"`
	Pub []byte `json:"pub"`
	Sig []byte `json:"sig,omitempty"`
}

// signal_prekeys(count, out) → n: count new one-time prekeys (at most 1000) and the signed prekey, as JSON:
// {"signed": {"id", "pub", "sig"}, "prekeys": [{"id", "pub"}…]}, keys in base64 (32 bytes; sig 64).
func (p *Plugin) fSigPrekeys(_ context.Context, m api.Module, st []uint64) {
	count := int(uint32(st[0]))
	if count > 1000 {
		i32res(st, refuse(m, st[1], st[2], "signal_prekeys: at most 1000 at once"))
		return
	}
	s, err := p.signal()
	if err != nil {
		sigDone(m, st, st[1], st[2], "signal_prekeys", nil, err)
		return
	}
	sg, pks, err := s.Prekeys(count)
	if err != nil {
		sigDone(m, st, st[1], st[2], "signal_prekeys", nil, err)
		return
	}
	v := struct {
		Signed  jsPrekey   `json:"signed"`
		Prekeys []jsPrekey `json:"prekeys"`
	}{Signed: jsPrekey{sg.ID, sg.Pub[:], sg.Sig[:]}, Prekeys: make([]jsPrekey, len(pks))}
	for i, k := range pks {
		v.Prekeys[i] = jsPrekey{ID: k.ID, Pub: append([]byte{}, k.Pub[:]...)}
	}
	b, err := json.Marshal(v)
	sigDone(m, st, st[1], st[2], "signal_prekeys", b, err)
}

func key32(b []byte, what string) ([32]byte, error) {
	if len(b) == 33 && b[0] == 5 { // with its type byte, as servers give them
		b = b[1:]
	}
	if len(b) != 32 {
		return [32]byte{}, errors.New(what + " is 32 bytes")
	}
	return [32]byte(b), nil
}

// signal_bundle(addr, bundle, out) → 0: a session begun with a device from its keys as its server gives them:
// {"reg", "identity", "signed": {"id", "pub", "sig"}, "prekey": {"id", "pub"} (optional)}, keys in base64 (32 bytes,
// or 33 with their type byte 5).
func (p *Plugin) fSigBundle(_ context.Context, m api.Module, st []uint64) {
	what := "signal_bundle"
	var v struct {
		Reg      uint32    `json:"reg"`
		Identity []byte    `json:"identity"`
		Signed   jsPrekey  `json:"signed"`
		Prekey   *jsPrekey `json:"prekey"`
	}
	if err := json.Unmarshal(view(m, st[2], st[3]), &v); err != nil {
		sigDone(m, st, st[4], st[5], what, nil, err)
		return
	}
	b := signal.Bundle{RegID: v.Reg, Signed: signal.Signed{ID: v.Signed.ID}}
	var err error
	if b.Identity, err = key32(v.Identity, "identity"); err == nil {
		b.Signed.Pub, err = key32(v.Signed.Pub, "signed.pub")
	}
	if err == nil && len(v.Signed.Sig) != 64 {
		err = errors.New("signed.sig is 64 bytes")
	}
	copy(b.Signed.Sig[:], v.Signed.Sig)
	if err == nil && v.Prekey != nil {
		b.Prekey = &signal.Prekey{ID: v.Prekey.ID}
		b.Prekey.Pub, err = key32(v.Prekey.Pub, "prekey.pub")
	}
	s, serr := p.signal()
	if err == nil {
		err = serr
	}
	if err == nil {
		err = s.Bundle(string(view(m, st[0], st[1])), b)
	}
	sigDone(m, st, st[4], st[5], what, nil, err)
}

// signal_encrypt(addr, plain, out) → type<<32 | n: plain sealed for a device (type 2: in its session; 3: the
// session's first, with our keys); a failure is negative: -n bytes of its reason in out.
func (p *Plugin) fSigEncrypt(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	var typ int
	var b []byte
	if err == nil {
		typ, b, err = s.Encrypt(string(view(m, st[0], st[1])), view(m, st[2], st[3]))
	}
	sigDone(m, st, st[4], st[5], "signal_encrypt", b, err)
	if n := int32(st[0]); n >= 0 {
		st[0] = uint64(typ)<<32 | uint64(uint32(n))
	} else {
		st[0] = uint64(int64(n))
	}
}

// signal_decrypt(addr, type, sealed, out) → n: a device's message opened (type 2 or 3). Its identity changed: a
// failure beginning "untrusted" (signal_forget it, then again: the new identity is taken).
func (p *Plugin) fSigDecrypt(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	var b []byte
	if err == nil {
		b, err = s.Decrypt(string(view(m, st[0], st[1])), int(uint32(st[2])), view(m, st[3], st[4]))
	}
	sigDone(m, st, st[5], st[6], "signal_decrypt", b, err)
}

// signal_group_key(group, sender, out) → n: our sender key distribution message for a group (its key made at the
// first call), sender being our own address.
func (p *Plugin) fSigGroupKey(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	var b []byte
	if err == nil {
		b, err = s.GroupKey(string(view(m, st[0], st[1])), string(view(m, st[2], st[3])))
	}
	sigDone(m, st, st[4], st[5], "signal_group_key", b, err)
}

// signal_group_process(group, sender, skdm, out) → 0: a sender's distribution message kept.
func (p *Plugin) fSigGroupProcess(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	if err == nil {
		err = s.GroupProcess(string(view(m, st[0], st[1])), string(view(m, st[2], st[3])), view(m, st[4], st[5]))
	}
	sigDone(m, st, st[6], st[7], "signal_group_process", nil, err)
}

// signal_group_encrypt(group, sender, plain, out) → n: plain sealed with our sender key (signed).
func (p *Plugin) fSigGroupEncrypt(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	var b []byte
	if err == nil {
		b, err = s.GroupEncrypt(string(view(m, st[0], st[1])), string(view(m, st[2], st[3])), view(m, st[4], st[5]))
	}
	sigDone(m, st, st[6], st[7], "signal_group_encrypt", b, err)
}

// signal_group_decrypt(group, sender, sealed, out) → n: a sender's group message opened.
func (p *Plugin) fSigGroupDecrypt(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	var b []byte
	if err == nil {
		b, err = s.GroupDecrypt(string(view(m, st[0], st[1])), string(view(m, st[2], st[3])), view(m, st[4], st[5]))
	}
	sigDone(m, st, st[6], st[7], "signal_group_decrypt", b, err)
}

// signal_forget(addr, out) → 0: a device's session and identity forgotten.
func (p *Plugin) fSigForget(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	if err == nil {
		err = s.Forget(string(view(m, st[0], st[1])))
	}
	sigDone(m, st, st[2], st[3], "signal_forget", nil, err)
}

// signal_import(out) → n: an older store's records (ImportFile in its data folder: JSON lines, wire/signal's
// format) kept, how many; the file removed once all are. Its private keys never pass through the module. None: 0.
func (p *Plugin) fSigImport(_ context.Context, m api.Module, st []uint64) {
	what := "signal_import"
	if p.c.Data == "" {
		sigDone(m, st, st[0], st[1], what, nil, errors.New("no data folder"))
		return
	}
	f, err := os.Open(p.c.Data + string(os.PathSeparator) + ImportFile)
	if errors.Is(err, os.ErrNotExist) {
		i32res(st, 0)
		return
	}
	if err != nil {
		sigDone(m, st, st[0], st[1], what, nil, err)
		return
	}
	defer f.Close()
	s, err := p.signal()
	if err != nil {
		sigDone(m, st, st[0], st[1], what, nil, err)
		return
	}
	counts, err := s.Import(f)
	if err != nil {
		sigDone(m, st, st[0], st[1], what, nil, err)
		return
	}
	n := 0
	for _, c := range counts {
		n += c
	}
	f.Close()
	if err := os.Remove(p.c.Data + string(os.PathSeparator) + ImportFile); err != nil {
		sigDone(m, st, st[0], st[1], what, nil, err)
		return
	}
	i32res(st, int32(n))
}

// signal_reset(out) → 0: its whole Signal store forgotten (identity, registration id, prekeys, sessions, identities,
// sender keys); a new identity is made at the next call (a channel unlinked and linked anew).
func (p *Plugin) fSigReset(_ context.Context, m api.Module, st []uint64) {
	s, err := p.signal()
	if err == nil {
		err = s.Reset()
	}
	if err != nil {
		sigDone(m, st, st[0], st[1], "signal_reset", nil, err)
		return
	}
	i32res(st, 0)
}
