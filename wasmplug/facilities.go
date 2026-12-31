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
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	def("audio", p.fAudio, []api.ValueType{i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("md5", p.fMD5, []api.ValueType{i32, i32, i32}, nil)
	def("sha256", p.fSHA256, []api.ValueType{i32, i32, i32}, nil)
	def("hmac_sha256", p.fHMAC, []api.ValueType{i32, i32, i32, i32, i32}, nil)
	def("aes_gcm_seal", p.fSeal, []api.ValueType{i32, i32, i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("aes_gcm_open", p.fOpen, []api.ValueType{i32, i32, i32, i32, i32, i32, i32, i32}, []api.ValueType{i32})
	def("random", p.fRandom, []api.ValueType{i32, i32}, nil)
	def("qr", p.fQR, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("log", p.fLog, []api.ValueType{i32, i32}, nil)
	def("home", p.fHome, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("mcp", p.fMCP, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("data_get", p.fDataGet, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("data_set", p.fDataSet, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("http_relay", p.fRelay, []api.ValueType{i32, i32, i32, i32, i32, i32}, []api.ValueType{i64})
	def("clock", p.fClock, []api.ValueType{i32, i32}, []api.ValueType{i32})
	def("host", p.fHost, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("near", p.fNear, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("taste", p.fTaste, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("token", p.fToken, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	p.defWire(def)
	p.defSockets(def)
	p.defSignal(def)
	p.defAsync(def)
	_, err := b.Instantiate(ctx)
	return err
}

// view is (pointer, length) of the module's memory, in place (nil: outside it).
func view(m api.Module, ptr, n uint64) []byte {
	b, _ := m.Memory().Read(uint32(ptr), uint32(n))
	return b
}

// give writes b into its buffer (ptr, capacity): the length, or a failure when it does not fit. An i32 on the call's
// stack may carry garbage above its 32 bits (wazero leaves it): only the low 32 count.
func give(m api.Module, ptr, capacity uint64, b []byte) int32 {
	capacity = uint64(uint32(capacity))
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
	n := min(uint64(len(why)), uint64(uint32(capacity)))
	m.Memory().WriteString(uint32(ptr), why[:n])
	return -int32(max(n, 1))
}

func i32res(stack []uint64, n int32) { stack[0] = api.EncodeI32(n) }

// request is a module's HTTP request: "METHOD URL\n" + "Header: value\n"… + "\n" + body (the body copied: the
// module's memory is not hers to hold).
func request(ctx context.Context, req []byte) (*http.Request, error) {
	head, body, _ := bytes.Cut(req, []byte("\n\n"))
	lines := bytes.Split(head, []byte("\n"))
	method, url, ok := bytes.Cut(lines[0], []byte(" "))
	if !ok {
		return nil, errors.New("the request's first line is METHOD URL")
	}
	r, err := http.NewRequestWithContext(ctx, string(method), string(url), bytes.NewReader(bytes.Clone(body)))
	if err != nil {
		return nil, err
	}
	for _, l := range lines[1:] {
		if k, v, ok := bytes.Cut(l, []byte(":")); ok {
			r.Header.Set(string(bytes.TrimSpace(k)), string(bytes.TrimSpace(v)))
		}
	}
	return r, nil
}

// plain is a failure without its URL: a module's URL may carry its secret (Telegram's bot token in its path, Tuya's
// refresh token in its renewal's), and what a facility refuses with reaches her log and a card (plagiator,
// 2026-12-12: the synchronous http said err.Error(), the URL in it).
func plain(err error) string { return plainErr(err).Error() }

// plainErr is the same as an error: what it wraps (a deadline, a refused connection) is still found in it.
func plainErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}

// answerInto reads an answer's body into the module's buffer: status<<32 | n, or a failure.
func answerInto(m api.Module, resp *http.Response, outP, outCap uint64, what string) uint64 {
	out := view(m, outP, outCap)
	if out == nil && outCap > 0 {
		return uint64(int64(refuse(m, outP, outCap, what+": its buffer is outside its memory")))
	}
	n, err := io.ReadFull(resp.Body, out)
	if err == nil { // filled: more would not fit
		if k, _ := resp.Body.Read(make([]byte, 1)); k > 0 {
			return uint64(int64(refuse(m, outP, outCap, what+": the answer is larger than its buffer ("+strconv.Itoa(len(out))+" bytes)")))
		}
	} else if err != io.ErrUnexpectedEOF && err != io.EOF {
		return uint64(int64(refuse(m, outP, outCap, what+": "+err.Error())))
	}
	return uint64(resp.StatusCode)<<32 | uint64(n)
}

// http(req, out) → status<<32 | n: req is "METHOD URL\n" + "Header: value\n"… + "\n" + body; out its body.
func (p *Plugin) fHTTP(ctx context.Context, m api.Module, st []uint64) {
	outP, outCap := st[2], st[3]
	r, err := request(ctx, view(m, st[0], st[1]))
	if err == nil {
		err = p.bodyFile(r)
	}
	if err == nil {
		var cancel context.CancelFunc
		if r, cancel = shorter(r); cancel != nil {
			defer cancel()
		}
	}
	if err != nil {
		st[0] = uint64(int64(refuse(m, outP, outCap, "http: "+plain(err))))
		return
	}
	resp, err := p.hc.Do(r)
	if err != nil {
		st[0] = uint64(int64(refuse(m, outP, outCap, "http: "+plain(err))))
		return
	}
	defer resp.Body.Close()
	st[0] = answerInto(m, resp, outP, outCap, "http")
}

// http_relay(from, to, out) → status<<32 | n: from's answer (a 2xx) becomes to's body, streamed through Nina (a
// photo from one service into another, never in the module's memory); out is to's answer.
func (p *Plugin) fRelay(ctx context.Context, m api.Module, st []uint64) {
	outP, outCap := st[4], st[5]
	fail := func(why string) { st[0] = uint64(int64(refuse(m, outP, outCap, "http_relay: "+why))) }
	from, err := request(ctx, view(m, st[0], st[1]))
	if err != nil {
		fail("from: " + plain(err))
		return
	}
	to, err := request(ctx, view(m, st[2], st[3]))
	if err != nil {
		fail("to: " + plain(err))
		return
	}
	src, err := p.hc.Do(from)
	if err != nil {
		fail("from: " + plain(err))
		return
	}
	defer src.Body.Close()
	if src.StatusCode >= 300 {
		fail("from: " + src.Status)
		return
	}
	to.Body, to.ContentLength, to.GetBody = src.Body, src.ContentLength, nil
	if to.Header.Get("Content-Type") == "" && src.Header.Get("Content-Type") != "" {
		to.Header.Set("Content-Type", src.Header.Get("Content-Type"))
	}
	resp, err := p.hc.Do(to)
	if err != nil {
		fail("to: " + plain(err))
		return
	}
	defer resp.Body.Close()
	st[0] = answerInto(m, resp, outP, outCap, "http_relay")
}

// mcp(req, out) → n: a tool on another MCP server, through her MCP client (mcpclient.go): its result.
func (p *Plugin) fMCP(ctx context.Context, m api.Module, st []uint64) {
	q, err := parseMCP(view(m, st[0], st[1]))
	if err == nil {
		q.from = p.calling
		var b []byte
		if b, err = p.mcpc.call(ctx, p.hc, q); err == nil {
			i32res(st, give(m, st[2], st[3], b))
			return
		}
	}
	i32res(st, refuse(m, st[2], st[3], err.Error()))
}

// dataFile is a module's own file in its data folder: a plain name ("youtube.key"), nothing outside it; never a
// sign-in Nina holds for it there (google-token.json, when its manifest names the sign-in google: the token
// facility's) nor her store's files.
func (p *Plugin) dataFile(name string) (string, error) {
	if p.c.Data == "" {
		return "", errors.New("no data folder")
	}
	if name == "" || len(name) > 64 || name[0] == '.' {
		return "", errors.New("not a file name: " + strconv.Quote(name))
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '-' || c == '_') {
			return "", errors.New("not a file name: " + strconv.Quote(name))
		}
	}
	if strings.HasPrefix(name, "wire.") || strings.HasPrefix(name, "wire-") { // its store (wire.db, -wal, -shm) and its import
		return "", errors.New("Nina's own file: " + strconv.Quote(name))
	}
	for _, si := range p.c.SignIns { // a sign-in she holds for it (token.go): its access tokens only, never its file
		if name == si+"-token.json" || name == si+"-token.json.prev" {
			return "", errors.New("a sign-in Nina holds (its access tokens: the token facility): " + strconv.Quote(name))
		}
	}
	return filepath.Join(p.c.Data, name), nil
}

// data_get(name, out) → n: its file (0: none yet).
func (p *Plugin) fDataGet(_ context.Context, m api.Module, st []uint64) {
	f, err := p.dataFile(string(view(m, st[0], st[1])))
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], "data_get: "+err.Error()))
		return
	}
	b, err := os.ReadFile(f)
	switch {
	case errors.Is(err, os.ErrNotExist):
		i32res(st, 0)
	case err != nil:
		i32res(st, refuse(m, st[2], st[3], "data_get: "+err.Error()))
	default:
		i32res(st, give(m, st[2], st[3], b))
	}
}

// data_set(name, in) → 0: its file written whole (mode 600), or -1 (her log says why).
func (p *Plugin) fDataSet(_ context.Context, m api.Module, st []uint64) {
	f, err := p.dataFile(string(view(m, st[0], st[1])))
	if err == nil {
		err = p.write(f, view(m, st[2], st[3]))
	}
	if err != nil {
		fmt.Fprintf(p.c.Log, "data_set: %v\n", err)
		i32res(st, -1)
		return
	}
	i32res(st, 0)
}

// write puts b in f whole (a new file renamed over it), mode 600.
func (p *Plugin) write(f string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	tmp := f + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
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
	if p.c.Data == "" {
		i32res(st, -1)
		return
	}
	if err := p.write(p.configFile(), view(m, st[0], st[1])); err != nil {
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

// fClock: her local time now and its zone's name, "2026-12-05T16:30:00+02:00 Europe/Bucharest" (a module's WASI clock
// is UTC, and it has no zone data of its own); the name "" when none is known.
func (p *Plugin) fClock(_ context.Context, m api.Module, st []uint64) {
	now := time.Now()
	if p.c.Now != nil {
		now = p.c.Now()
	}
	i32res(st, give(m, st[0], st[1], []byte(now.Format(time.RFC3339)+" "+zoneName(now))))
}

// zoneName: the IANA name of a time's zone: its location's own, else TZ, else /etc/localtime's link.
func zoneName(t time.Time) string {
	if n := t.Location().String(); n == "UTC" || strings.Contains(n, "/") {
		return n
	}
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && !strings.HasPrefix(tz, "/") {
		return tz
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 {
			return l[i+len("zoneinfo/"):]
		}
	}
	return ""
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

// bodyFile: a request with the header Nina-Body-File: NAME (hers, never sent) has its body's {{file}} replaced by the
// base64 of its data file NAME (a camera's still into a model's JSON), or, with no {{file}} in it, the file itself
// as its body: a picture sent, never in the module's memory.
func (p *Plugin) bodyFile(r *http.Request) error {
	name := r.Header.Get("Nina-Body-File")
	if name == "" {
		return nil
	}
	r.Header.Del("Nina-Body-File")
	f, err := p.dataFile(name)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return errors.New("its file " + strconv.Quote(name) + ": " + plainFileErr(err))
	}
	body, _ := io.ReadAll(r.Body)
	if i := bytes.Index(body, []byte("{{file}}")); i >= 0 {
		enc := make([]byte, base64.StdEncoding.EncodedLen(len(b)))
		base64.StdEncoding.Encode(enc, b)
		body = append(append(append([]byte{}, body[:i]...), enc...), body[i+len("{{file}}"):]...)
	} else {
		body = b
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	return nil
}

// plainFileErr: a file's error without its path (her folders stay out of a module's answer).
func plainFileErr(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return "none"
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// shorter: a request with the header Nina-Timeout: SECONDS (hers, never sent) waits at most that long, within her own
// limit (a plugin trying one model after another, each its share of the call's time).
func shorter(r *http.Request) (*http.Request, context.CancelFunc) {
	v := r.Header.Get("Nina-Timeout")
	if v == "" {
		return r, nil
	}
	r.Header.Del("Nina-Timeout")
	secs, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || secs <= 0 {
		return r, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(secs)*time.Second)
	return r.WithContext(ctx), cancel
}
