package wasmplug

// Asynchronous HTTP (http_start, http_cancel) and a channel's messages (chat_in): docs/design/channels.md.
//
// http's call is synchronous and holds the module's lock, so a request that waits (a long poll: Telegram's getUpdates
// answers when a message comes, or after its timeout) would freeze the module's ticks, tools and card. http_start
// sends the request from a goroutine of Nina's and returns at once; its answer comes to the module's nina_recv later,
// under the same lock as its other calls, as a socket's events do (kind 5 an answer, 6 a failure, 4 refused: larger
// than its in-buffer). Nothing of Telegram's here: any module waiting on any server uses it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/tetratelabs/wazero/api"
)

// Kinds of nina_recv's events for http_start's requests (a socket's are 1 to 4; 4, refused, is both's).
const (
	RecvRefused   = 4 // larger than its in-buffer: "needs N bytes"
	RecvAnswer    = 5 // "STATUS\n" + body
	RecvHTTPError = 6 // the request failed (the network, its timeout): why
)

// Bounds of http_start.
const (
	MaxRequests    = 4         // in flight at once
	MaxAnswer      = 256 << 10 // an answer's body
	DefaultWait    = 30 * time.Second
	MaxWait        = 300 * time.Second
	timeoutHeader  = "Nina-Timeout" // hers, not sent: how long the request may take, in seconds
	answerHeadSize = 4              // "200\n"
)

// asyncState is a module's requests in flight.
type asyncState struct {
	reqs map[uint32]*pending
	free []*pending // ended ones, their buffers kept for the next (made once, at most MaxRequests)
	hc   *http.Client
	wg   sync.WaitGroup // its goroutines (waited for at Close)
}

type pending struct {
	id     uint32
	cancel context.CancelFunc
	head   [answerHeadSize]byte
	body   []byte // its answer, read into a buffer kept across requests
	reason [128]byte
}

func (p *Plugin) defAsync(def func(string, api.GoModuleFunc, []api.ValueType, []api.ValueType)) {
	def("http_start", p.fHTTPStart, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
	def("http_cancel", p.fHTTPCancel, []api.ValueType{i32}, []api.ValueType{i32})
	def("chat_in", p.fChatIn, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32})
}

// http_start(req, out) → id: the request sent in the background (its answer to nina_recv); out: a refusal's reason.
func (p *Plugin) fHTTPStart(ctx context.Context, m api.Module, st []uint64) {
	what := "http_start"
	outP, outCap := st[2], st[3]
	if p.s.recv == nil {
		i32res(st, refuse(m, outP, outCap, what+": the module has no nina_recv export"))
		return
	}
	if len(p.a.reqs) >= MaxRequests {
		i32res(st, refuse(m, outP, outCap, what+": "+strconv.Itoa(MaxRequests)+" requests under way already"))
		return
	}
	rctx, cancel := context.WithCancel(context.Background())
	r, err := request(rctx, view(m, st[0], st[1]))
	if err != nil {
		cancel()
		i32res(st, refuse(m, outP, outCap, what+": "+err.Error()))
		return
	}
	wait := DefaultWait
	if v := r.Header.Get(timeoutHeader); v != "" {
		s, err := strconv.Atoi(v)
		if err != nil || s < 1 || time.Duration(s)*time.Second > MaxWait {
			cancel()
			i32res(st, refuse(m, outP, outCap, what+": "+timeoutHeader+": 1 to "+strconv.Itoa(int(MaxWait/time.Second))+" seconds"))
			return
		}
		wait = time.Duration(s) * time.Second
		r.Header.Del(timeoutHeader)
	}
	if p.a.reqs == nil {
		p.a.reqs = map[uint32]*pending{}
		p.a.hc = &http.Client{Transport: p.c.Out}
	}
	var pd *pending
	if n := len(p.a.free); n > 0 {
		pd, p.a.free = p.a.free[n-1], p.a.free[:n-1]
	} else {
		pd = &pending{}
	}
	p.s.next++ // one count with its sockets: an id is either's, never both's
	pd.id, pd.cancel = p.s.next, cancel
	p.a.reqs[pd.id] = pd
	p.a.wg.Add(1)
	go p.fetch(rctx, wait, r, pd)
	i32res(st, int32(pd.id))
}

// fetch is a request's goroutine: sent, its answer read (outside the module's lock), then delivered.
func (p *Plugin) fetch(ctx context.Context, wait time.Duration, r *http.Request, pd *pending) {
	defer p.a.wg.Done()
	t := time.AfterFunc(wait, pd.cancel)
	defer t.Stop()
	resp, err := p.a.hc.Do(r)
	if err != nil {
		p.deliverHTTP(pd, 0, false, errReason(err, ctx, wait))
		return
	}
	defer resp.Body.Close()
	pd.body = pd.body[:0]
	big := false
	for {
		if len(pd.body) == cap(pd.body) {
			if cap(pd.body) > MaxAnswer {
				big = true
				break
			}
			nb := make([]byte, len(pd.body), max(16<<10, 2*cap(pd.body)))
			copy(nb, pd.body)
			pd.body = nb
		}
		n, err := resp.Body.Read(pd.body[len(pd.body):cap(pd.body)])
		pd.body = pd.body[:len(pd.body)+n]
		if err == io.EOF {
			break
		}
		if err != nil {
			p.deliverHTTP(pd, 0, false, errReason(err, ctx, wait))
			return
		}
	}
	big = big || len(pd.body) > MaxAnswer
	p.deliverHTTP(pd, resp.StatusCode, big, "")
}

// errReason is a failure without its URL (a module's URL may carry its secret: Telegram's bot token).
func errReason(err error, ctx context.Context, wait time.Duration) string {
	if ctx.Err() != nil {
		return "no answer in " + wait.String()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Op + ": " + ue.Err.Error()
	}
	return err.Error()
}

// deliverHTTP pushes a request's end to nina_recv(id, kind, n), unless it was cancelled or the module closed.
// Allocates nothing once warm: its head and reason are the request's own arrays, its body a buffer kept.
func (p *Plugin) deliverHTTP(pd *pending, status int, big bool, why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.a.reqs[pd.id] != pd {
		return // cancelled (http_cancel, or its module closed)
	}
	delete(p.a.reqs, pd.id)
	pd.cancel()
	defer func() { p.a.free = append(p.a.free, pd) }()
	if p.mod == nil {
		return
	}
	ctx := context.Background()
	kind, n := RecvAnswer, 0
	var err error
	switch {
	case why != "":
		kind, n = RecvHTTPError, copy(pd.reason[:], why)
		err = p.put(ctx, pd.reason[:n])
	case big:
		kind, n = RecvRefused, copy(pd.reason[:], "its answer is larger than 256 KB")
		err = p.put(ctx, pd.reason[:n])
	default:
		head := strconv.AppendInt(pd.head[:0], int64(status%1000), 10)
		head = append(head, '\n')
		n = len(head) + len(pd.body)
		if err = p.put(ctx, head, pd.body); err != nil { // its in-buffer is smaller: refused, with its size
			r := append(append(pd.reason[:0], "needs "...), strconv.Itoa(n)...)
			r = append(r, " bytes"...)
			kind, n, err = RecvRefused, len(r), p.put(ctx, r)
		}
	}
	if err != nil {
		fmt.Fprintf(p.c.Log, "request %d: its end not delivered: %v\n", pd.id, err)
		return
	}
	p.stack[0], p.stack[1], p.stack[2] = uint64(pd.id), uint64(kind), uint64(n)
	if _, err := p.answer(ctx, p.s.recv); err != nil {
		fmt.Fprintf(p.c.Log, "its nina_recv: %v\n", err)
	}
}

// http_cancel(id) → 0: the request abandoned; no event follows (no such request: 0 too).
func (p *Plugin) fHTTPCancel(_ context.Context, m api.Module, st []uint64) {
	if pd := p.a.reqs[uint32(st[0])]; pd != nil {
		delete(p.a.reqs, pd.id)
		pd.cancel()
	}
	i32res(st, 0)
}

// closeAsync cancels its requests; their goroutines end soon after (Close waits for them once its lock is let go).
func (p *Plugin) closeAsync() {
	for _, pd := range p.a.reqs {
		pd.cancel()
	}
	p.a.reqs = nil
}

// chat_in(msg, out) → n: a message the channel's plugin received (docs/design/channels.md: its JSON, chat.Msg's
// fields), to her: kept, shown, answered when it is hers to answer. out: what she did ("answering", "kept", "kept:
// why not"). Allocates per message (it is kept): a channel's messages are few a minute.
func (p *Plugin) fChatIn(_ context.Context, m api.Module, st []uint64) {
	if p.c.Chat == nil {
		i32res(st, refuse(m, st[2], st[3], "chat_in: not a channel plugin (plugin.yaml module: channel:)"))
		return
	}
	b := view(m, st[0], st[1])
	if b == nil {
		i32res(st, refuse(m, st[2], st[3], "chat_in: its message is outside its memory"))
		return
	}
	did, err := p.c.Chat(string(b))
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], err.Error()))
		return
	}
	i32res(st, give(m, st[2], st[3], []byte(did)))
}
