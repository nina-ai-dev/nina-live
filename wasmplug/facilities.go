package wasmplug

// Nina's facilities for a module (ABI.md, module "nina"): what every plugin would otherwise carry as frameworks. An
// input is (pointer, length) in its memory; an output is (pointer, capacity) of its buffer, and the call returns the
// length written, or -n with n bytes of the reason in that buffer. Read and written in place: a view of its memory,
// no copy into Nina's heap where none is needed.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/skip2/go-qrcode"
	"github.com/tetratelabs/wazero/api"
)

const (
	i32 = api.ValueTypeI32
	i64 = api.ValueTypeI64
)

func (p *Plugin) facilities(ctx context.Context) error {
	b := p.rt.NewHostModuleBuilder("nina")
	def := func(name string, f api.GoModuleFunc, params, results []api.ValueType) {
		b.NewFunctionBuilder().WithGoModuleFunction(f, params, results).Export(name)
	}
	def("http", p.fHTTP, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i64})
	def("json", p.fJSON, []api.ValueType{i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("config_get", p.fConfigGet, []api.ValueType{i32, i32}, []api.ValueType{i32})
	def("config_set", p.fConfigSet, []api.ValueType{i32, i32}, []api.ValueType{i32})
	def("tell", p.fTell, []api.ValueType{i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("md5", p.fMD5, []api.ValueType{i32, i32, i32}, nil)
	def("sha256", p.fSHA256, []api.ValueType{i32, i32, i32}, nil)
	def("hmac_sha256", p.fHMAC, []api.ValueType{i32, i32, i32, i32, i32}, nil)
	def("aes_gcm_seal", p.fSeal, []api.ValueType{i32, i32, i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("aes_gcm_open", p.fOpen, []api.ValueType{i32, i32, i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("random", p.fRandom, []api.ValueType{i32, i32}, nil)
	def("qr", p.fQR, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("log", p.fLog, []api.ValueType{i32, i32}, nil)
	def("home", p.fHome, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	_, err := b.Instantiate(ctx)
	return err
}

// view is (pointer, length) of the module's memory, in place (nil: outside it).
func view(m api.Module, ptr, n uint64) []byte {
	b, _ := m.Memory().Read(uint32(ptr), uint32(n))
	return b
}

// give writes b into its buffer (ptr, capacity): the length, or a failure when it does not fit.
func give(m api.Module, ptr, capacity uint64, b []byte) int32 {
	if uint64(len(b)) > capacity {
		return refuse(m, ptr, capacity, "needs "+strconv.Itoa(len(b))+" bytes")
	}
	if !m.Memory().Write(uint32(ptr), b) {
		return refuse(m, ptr, capacity, "its buffer is outside its memory")
	}
	return int32(len(b))
}

// refuse writes a reason into its buffer (cut to fit): -its length (never 0).
func refuse(m api.Module, ptr, capacity uint64, why string) int32 {
	n := min(uint64(len(why)), capacity)
	m.Memory().WriteString(uint32(ptr), why[:n])
	return -int32(max(n, 1))
}

func i32res(stack []uint64, n int32) { stack[0] = api.EncodeI32(n) }

// http(req, out) → status<<32 | n: req is "METHOD URL\n" + "Header: value\n"… + "\n" + body; out its body.
func (p *Plugin) fHTTP(ctx context.Context, m api.Module, st []uint64) {
	req, outP, outCap := view(m, st[0], st[1]), st[2], st[3]
	fail := func(why string) { st[0] = uint64(int64(refuse(m, outP, outCap, why))) }
	head, body, _ := bytes.Cut(req, []byte("\n\n"))
	lines := bytes.Split(head, []byte("\n"))
	method, url, ok := bytes.Cut(lines[0], []byte(" "))
	if !ok {
		fail("http: the request's first line is METHOD URL")
		return
	}
	r, err := http.NewRequestWithContext(ctx, string(method), string(url), bytes.NewReader(bytes.Clone(body)))
	if err != nil {
		fail("http: " + err.Error())
		return
	}
	for _, l := range lines[1:] {
		if k, v, ok := bytes.Cut(l, []byte(":")); ok {
			r.Header.Set(string(bytes.TrimSpace(k)), string(bytes.TrimSpace(v)))
		}
	}
	resp, err := p.hc.Do(r)
	if err != nil {
		fail("http: " + err.Error())
		return
	}
	defer resp.Body.Close()
	out := view(m, outP, outCap)
	if out == nil && outCap > 0 {
		fail("http: its buffer is outside its memory")
		return
	}
	n, err := io.ReadFull(resp.Body, out)
	if err == nil { // filled: more would not fit
		if k, _ := resp.Body.Read(make([]byte, 1)); k > 0 {
			fail("http: the answer is larger than its buffer (" + strconv.Itoa(len(out)) + " bytes)")
			return
		}
	} else if err != io.ErrUnexpectedEOF && err != io.EOF {
		fail("http: " + err.Error())
		return
	}
	st[0] = uint64(resp.StatusCode)<<32 | uint64(n)
}

// json(doc, path, out) → n: the value at path (a string unquoted), or path# the count of members.
func (p *Plugin) fJSON(_ context.Context, m api.Module, st []uint64) {
	doc, path, outP, outCap := view(m, st[0], st[1]), view(m, st[2], st[3]), st[4], st[5]
	out := view(m, outP, outCap)
	n, err := Lookup(doc, path, out)
	if err != nil {
		i32res(st, refuse(m, outP, outCap, err.Error()))
		return
	}
	i32res(st, int32(n))
}

func (p *Plugin) configFile() string { return filepath.Join(p.c.Data, "config") }

func (p *Plugin) fConfigGet(_ context.Context, m api.Module, st []uint64) {
	if p.c.Data == "" {
		i32res(st, 0)
		return
	}
	b, err := os.ReadFile(p.configFile())
	switch {
	case errors.Is(err, os.ErrNotExist):
		i32res(st, 0)
	case err != nil:
		i32res(st, refuse(m, st[0], st[1], "config: "+err.Error()))
	default:
		i32res(st, give(m, st[0], st[1], b))
	}
}

func (p *Plugin) fConfigSet(_ context.Context, m api.Module, st []uint64) {
	b := view(m, st[0], st[1])
	if p.c.Data == "" {
		i32res(st, -1)
		return
	}
	err := os.MkdirAll(p.c.Data, 0o700)
	tmp := p.configFile() + ".new"
	if err == nil {
		err = os.WriteFile(tmp, b, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, p.configFile())
	}
	if err != nil {
		fmt.Fprintf(p.c.Log, "config_set: %v\n", err)
		i32res(st, -1)
		return
	}
	i32res(st, 0)
}

// tell(action, arg, out) → 0, or her refusal in out.
func (p *Plugin) fTell(_ context.Context, m api.Module, st []uint64) {
	action, arg := view(m, st[0], st[1]), view(m, st[2], st[3])
	if p.c.Tell == nil {
		i32res(st, refuse(m, st[4], st[5], "tell: nobody to tell"))
		return
	}
	if err := p.c.Tell(string(action), bytes.Clone(arg)); err != nil {
		i32res(st, refuse(m, st[4], st[5], err.Error()))
		return
	}
	i32res(st, 0)
}

func (p *Plugin) fMD5(_ context.Context, m api.Module, st []uint64) {
	s := md5.Sum(view(m, st[0], st[1]))
	m.Memory().Write(uint32(st[2]), s[:])
}

func (p *Plugin) fSHA256(_ context.Context, m api.Module, st []uint64) {
	s := sha256.Sum256(view(m, st[0], st[1]))
	m.Memory().Write(uint32(st[2]), s[:])
}

func (p *Plugin) fHMAC(_ context.Context, m api.Module, st []uint64) {
	h := hmac.New(sha256.New, view(m, st[0], st[1]))
	h.Write(view(m, st[2], st[3]))
	var s [32]byte
	m.Memory().Write(uint32(st[4]), h.Sum(s[:0]))
}

func gcm(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// aes_gcm_seal(key, nonce, plain, out) → n: the ciphertext and its tag.
func (p *Plugin) fSeal(_ context.Context, m api.Module, st []uint64) {
	p.aead(m, st, func(g cipher.AEAD, nonce, in []byte) ([]byte, error) { return g.Seal(nil, nonce, in, nil), nil })
}

// aes_gcm_open(key, nonce, sealed, out) → n: the plaintext (a failure when it does not authenticate).
func (p *Plugin) fOpen(_ context.Context, m api.Module, st []uint64) {
	p.aead(m, st, func(g cipher.AEAD, nonce, in []byte) ([]byte, error) { return g.Open(nil, nonce, in, nil) })
}

func (p *Plugin) aead(m api.Module, st []uint64, f func(cipher.AEAD, []byte, []byte) ([]byte, error)) {
	key, nonce, in, outP, outCap := view(m, st[0], st[1]), view(m, st[2], st[3]), view(m, st[4], st[5]), st[6], st[7]
	g, err := gcm(key)
	if err == nil && len(nonce) != g.NonceSize() {
		err = fmt.Errorf("a nonce of %d bytes", g.NonceSize())
	}
	var b []byte
	if err == nil {
		b, err = f(g, nonce, in)
	}
	if err != nil {
		i32res(st, refuse(m, outP, outCap, "aes-gcm: "+err.Error()))
		return
	}
	i32res(st, give(m, outP, outCap, b))
}

func (p *Plugin) fRandom(_ context.Context, m api.Module, st []uint64) {
	rand.Read(view(m, st[0], st[1]))
}

// qr(text, out) → n: a QR code of text, a PNG data URL.
func (p *Plugin) fQR(_ context.Context, m api.Module, st []uint64) {
	png, err := qrcode.Encode(string(view(m, st[0], st[1])), qrcode.Medium, 256)
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], "qr: "+err.Error()))
		return
	}
	i32res(st, give(m, st[2], st[3], []byte("data:image/png;base64,"+base64.StdEncoding.EncodeToString(png))))
}

// fHome: a question about her home (rooms, entry ID), its answer's JSON.
func (p *Plugin) fHome(_ context.Context, m api.Module, st []uint64) {
	if p.c.Home == nil {
		i32res(st, refuse(m, st[2], st[3], "home: nobody to ask"))
		return
	}
	b, err := p.c.Home(string(view(m, st[0], st[1])))
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], err.Error()))
		return
	}
	i32res(st, give(m, st[2], st[3], b))
}

func (p *Plugin) fLog(_ context.Context, m api.Module, st []uint64) {
	p.c.Log.Write(append(bytes.Clone(view(m, st[0], st[1])), '\n'))
}
