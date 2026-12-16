package wasmplug

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// The local network's services by their DNS-SD type (the maintainer, 2026-12-16: "a generic service in the Nina runtime
// which scans for something, in this case for Prana, and maybe somebody will reuse it"). A module has no multicast, so
// the machine looks: host("scan _prana._tcp") starts a look of scanFor and answers what it found so far, host("scanned
// _prana._tcp") answers the same without starting one (a card asks it while the look goes on). Only services of the
// type asked: their instance, host name, address, port and TXT; nothing else the network says reaches the plugin.
//
// The machine's look is Browse: on a desktop or a Pi, mDNS's legacy unicast query (RFC 6762 §6.7: asked from a port
// of its own, each responder answers that port directly, so nothing joins a multicast group or competes with Avahi
// for 5353); a phone's app sets its own (mobile: Android's NsdManager, its permission asked when a plugin first scans).

// scanFor: how long one look listens.
const scanFor = 8 * time.Second

// scanMax: a look's services at most, and the types remembered at once.
const (
	scanMax      = 64
	scanMaxTypes = 8
)

// Service: one service of the type asked, as the network announced it.
type Service struct {
	Name    string            `json:"name"`              // its instance ("E465B8868CE0")
	Host    string            `json:"host,omitempty"`    // its host name ("E465B8868CE0.local")
	Address string            `json:"address,omitempty"` // its IPv4 address
	Port    int               `json:"port,omitempty"`
	TXT     map[string]string `json:"txt,omitempty"` // its TXT record's key=value pairs (values trimmed)
}

// Browse looks for services of typ ("_prana._tcp") until ctx ends, each through found (again, completed, when more is
// learned of it); its error is why it could not look. nil: the machine's own (mdnsBrowse).
var Browse func(ctx context.Context, typ string, found func(Service)) error

// scanType: a DNS-SD service type, as a plugin may ask it.
var scanType = regexp.MustCompile(`^_[a-z0-9][a-z0-9-]{0,14}\._(tcp|udp)$`)

type scanState struct {
	running bool
	at      time.Time // the look's start
	found   map[string]Service
	err     string
}

type scanner struct {
	mu    sync.Mutex
	types map[string]*scanState
}

var scans = &scanner{types: map[string]*scanState{}}

// ScanAnswer: what host("scan …") and host("scanned …") answer.
type ScanAnswer struct {
	Type     string    `json:"type"`
	Scanning bool      `json:"scanning"`
	Found    []Service `json:"found"`
	Error    string    `json:"error,omitempty"`
}

// Scan: the services of typ found so far; start begins a look unless one goes on.
func (s *scanner) Scan(typ string, start bool) ScanAnswer {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.types[typ]
	if start && (st == nil || !st.running) {
		if st == nil {
			s.forget()
			st = &scanState{}
			s.types[typ] = st
		}
		*st = scanState{running: true, at: time.Now(), found: map[string]Service{}}
		go s.look(typ, st)
	}
	a := ScanAnswer{Type: typ, Found: []Service{}}
	if st == nil {
		return a
	}
	a.Scanning, a.Error = st.running, st.err
	for _, v := range st.found {
		a.Found = append(a.Found, v)
	}
	sort.Slice(a.Found, func(i, j int) bool { return a.Found[i].Name < a.Found[j].Name })
	return a
}

// forget: the oldest finished look's type, when scanMaxTypes are kept (under mu).
func (s *scanner) forget() {
	if len(s.types) < scanMaxTypes {
		return
	}
	old := ""
	for t, st := range s.types {
		if !st.running && (old == "" || st.at.Before(s.types[old].at)) {
			old = t
		}
	}
	delete(s.types, old)
}

func (s *scanner) look(typ string, st *scanState) {
	ctx, cancel := context.WithTimeout(context.Background(), scanFor)
	defer cancel()
	b := Browse
	if b == nil {
		b = mdnsBrowse
	}
	err := b(ctx, typ, func(v Service) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := st.found[v.Name]; ok || len(st.found) < scanMax {
			st.found[v.Name] = v
		}
	})
	s.mu.Lock()
	st.running = false
	if err != nil {
		st.err = err.Error()
		log.Printf("wasmplug: scan %s: %v", typ, err)
	}
	s.mu.Unlock()
}

// scanQuery answers host's "scan TYPE" and "scanned TYPE" (ok false: not one of them).
func scanQuery(q string) (b []byte, err error, ok bool) {
	verb, typ, _ := strings.Cut(q, " ")
	if verb != "scan" && verb != "scanned" {
		return nil, nil, false
	}
	typ = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(typ), ".local"))
	if !scanType.MatchString(typ) {
		return nil, errors.New("host: scan takes a service type, as _prana._tcp"), true
	}
	b, _ = json.Marshal(scans.Scan(typ, verb == "scan"))
	return b, nil, true
}

// mdnsGroup: where an mDNS question goes (a test's own responder instead).
var mdnsGroup = netip.MustParseAddrPort("224.0.0.251:5353")

// mdnsBrowse: mDNS's legacy unicast query for typ's PTR records, sent on every IPv4 interface that does multicast, at
// once, after one second and after three; every answer read until ctx ends.
func mdnsBrowse(ctx context.Context, typ string, found func(Service)) error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return errors.New("no network to look on: " + err.Error())
	}
	defer c.Close()
	name := typ + ".local."
	q, err := mdnsQuestion(name)
	if err != nil {
		return err
	}
	pc := ipv4.NewPacketConn(c)
	_ = pc.SetMulticastTTL(255)
	ifaces := mdnsInterfaces()
	send := func() int {
		sent := 0
		dst := net.UDPAddrFromAddrPort(mdnsGroup)
		if !mdnsGroup.Addr().IsMulticast() || len(ifaces) == 0 { // a test's responder, or the routing table's choice
			if _, err := c.WriteToUDP(q, dst); err == nil {
				sent++
			}
			return sent
		}
		for i := range ifaces {
			if pc.SetMulticastInterface(&ifaces[i]) == nil {
				if _, err := c.WriteToUDP(q, dst); err == nil {
					sent++
				}
			}
		}
		return sent
	}
	if send() == 0 {
		return errors.New("no network to look on: no interface took the question")
	}
	go func() {
		for _, after := range []time.Duration{time.Second, 2 * time.Second} {
			select {
			case <-ctx.Done():
				return
			case <-time.After(after):
				send()
			}
		}
	}()
	go func() { <-ctx.Done(); c.SetReadDeadline(time.Now()) }()
	known := mdnsKnown{ptr: map[string]string{}, srv: map[string]dnsmessage.SRVResource{}, txt: map[string][]string{},
		a: map[string]netip.Addr{}, from: map[string]netip.Addr{}}
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("the look stopped: " + err.Error())
		}
		for _, v := range known.take(buf[:n], name, from.Addr().Unmap()) {
			found(v)
		}
	}
}

func mdnsQuestion(name string) ([]byte, error) {
	n, err := dnsmessage.NewName(name)
	if err != nil {
		return nil, err
	}
	m := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: n, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
	return m.Pack()
}

func mdnsInterfaces() []net.Interface {
	all, _ := net.Interfaces()
	var out []net.Interface
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// mdnsKnown: what the answers said so far, every name in lower case (an answer may bring its SRV, TXT and A in the
// same packet, or not).
type mdnsKnown struct {
	ptr  map[string]string // instance → its name as announced
	srv  map[string]dnsmessage.SRVResource
	txt  map[string][]string
	a    map[string]netip.Addr // host name → address
	from map[string]netip.Addr // instance → who answered for it
}

// take reads one answer; the instances of typ it told more of, as Services.
func (k *mdnsKnown) take(b []byte, typ string, from netip.Addr) []Service {
	var p dnsmessage.Parser
	if _, err := p.Start(b); err != nil || p.SkipAllQuestions() != nil {
		return nil
	}
	touched := map[string]bool{}
	read := func(next func() (dnsmessage.ResourceHeader, error), skip func() error) bool {
		for {
			h, err := next()
			if errors.Is(err, dnsmessage.ErrSectionDone) {
				return true
			}
			if err != nil || !k.record(&p, h, skip, strings.ToLower(typ), from, touched) {
				return false
			}
		}
	}
	if read(p.AnswerHeader, p.SkipAnswer) && p.SkipAllAuthorities() == nil {
		read(p.AdditionalHeader, p.SkipAdditional)
	}
	var out []Service
	for inst := range touched {
		if _, ours := k.ptr[inst]; ours {
			out = append(out, k.service(inst))
		}
	}
	return out
}

// record reads one record (false: the packet is broken).
func (k *mdnsKnown) record(p *dnsmessage.Parser, h dnsmessage.ResourceHeader, skip func() error, typ string, from netip.Addr, touched map[string]bool) bool {
	name := strings.ToLower(h.Name.String())
	switch h.Type {
	case dnsmessage.TypePTR:
		r, err := p.PTRResource()
		if err != nil {
			return false
		}
		if inst := strings.ToLower(r.PTR.String()); name == typ && strings.HasSuffix(inst, "."+typ) {
			if _, known := k.ptr[inst]; known || len(k.ptr) < scanMax {
				k.ptr[inst] = r.PTR.String()
				k.from[inst] = from
				touched[inst] = true
			}
		}
	case dnsmessage.TypeSRV:
		r, err := p.SRVResource()
		if err != nil {
			return false
		}
		if strings.HasSuffix(name, "."+typ) {
			k.srv[name] = r
			touched[name] = true
		}
	case dnsmessage.TypeTXT:
		r, err := p.TXTResource()
		if err != nil {
			return false
		}
		if strings.HasSuffix(name, "."+typ) {
			k.txt[name] = r.TXT
			touched[name] = true
		}
	case dnsmessage.TypeA:
		r, err := p.AResource()
		if err != nil {
			return false
		}
		if len(k.a) < scanMax*4 || k.a[name].IsValid() {
			k.a[name] = netip.AddrFrom4(r.A)
		}
		for inst, s := range k.srv { // an address for a host an SRV named already
			if strings.ToLower(s.Target.String()) == name {
				touched[inst] = true
			}
		}
	default:
		if skip() != nil { // the section's own skip (SkipAnswer refuses an additional record)
			return false
		}
	}
	return true
}

func (k *mdnsKnown) service(inst string) Service {
	v := Service{Name: mdnsLabel(k.ptr[inst])}
	if s, ok := k.srv[inst]; ok {
		v.Host = strings.TrimSuffix(s.Target.String(), ".")
		v.Port = int(s.Port)
		if a, ok := k.a[strings.ToLower(s.Target.String())]; ok {
			v.Address = a.String()
		}
	}
	if v.Address == "" && k.from[inst].Is4() { // the one who answered for it: its own responder
		v.Address = k.from[inst].String()
	}
	for _, t := range k.txt[inst] {
		key, val, _ := strings.Cut(t, "=")
		if key = strings.TrimSpace(key); key != "" {
			if v.TXT == nil {
				v.TXT = map[string]string{}
			}
			v.TXT[key] = strings.TrimSpace(val)
		}
	}
	return v
}

// mdnsLabel: an instance's own label ("E465B8868CE0" of "E465B8868CE0._prana._tcp.local.").
func mdnsLabel(inst string) string {
	if i := strings.Index(inst, "._"); i > 0 {
		inst = inst[:i]
	}
	return strings.ReplaceAll(inst, `\ `, " ")
}
