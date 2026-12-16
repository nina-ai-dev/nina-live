package wasmplug

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// respond: a fake mDNS responder on the loopback; it answers a PTR question for _prana._tcp.local. with one unit (its
// SRV, TXT and A as additional records) and, in the same answer, a service of another type that must not reach the
// plugin.
func respond(t *testing.T) netip.AddrPort {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	n := func(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }
	hdr := func(name string, typ dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: n(name), Type: typ, Class: dnsmessage.ClassINET, TTL: 120}
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			k, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var q dnsmessage.Message
			if q.Unpack(buf[:k]) != nil || len(q.Questions) != 1 || q.Questions[0].Type != dnsmessage.TypePTR ||
				!strings.EqualFold(q.Questions[0].Name.String(), "_prana._tcp.local.") {
				continue
			}
			m := dnsmessage.Message{
				Header: dnsmessage.Header{Response: true, Authoritative: true},
				Answers: []dnsmessage.Resource{
					{Header: hdr("_prana._tcp.local.", dnsmessage.TypePTR), Body: &dnsmessage.PTRResource{PTR: n("E465B8868CE0._prana._tcp.local.")}},
					{Header: hdr("_ipp._tcp.local.", dnsmessage.TypePTR), Body: &dnsmessage.PTRResource{PTR: n("Printer._ipp._tcp.local.")}},
				},
				Additionals: []dnsmessage.Resource{
					{Header: hdr("E465B8868CE0._prana._tcp.local.", dnsmessage.TypeSRV), Body: &dnsmessage.SRVResource{Port: 12345, Target: n("E465B8868CE0.local.")}},
					{Header: hdr("E465B8868CE0._prana._tcp.local.", dnsmessage.TypeTXT), Body: &dnsmessage.TXTResource{TXT: []string{"label=lab              ", "maxSpeed=60"}}},
					{Header: hdr("e465b8868ce0.local.", dnsmessage.TypeA), Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 7}}},
					{Header: hdr("Printer._ipp._tcp.local.", dnsmessage.TypeSRV), Body: &dnsmessage.SRVResource{Port: 631, Target: n("printer.local.")}},
					{Header: hdr("e465b8868ce0.local.", dnsmessage.TypeAAAA), Body: &dnsmessage.AAAAResource{}},
				},
			}
			b, _ := m.Pack()
			c.WriteToUDP(b, from)
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).AddrPort()
}

func TestScanReadsAUnitFromItsLegacyUnicastAnswerAndNothingElse(t *testing.T) {
	old := mdnsGroup
	mdnsGroup = respond(t)
	defer func() { mdnsGroup = old }()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	got := map[string]Service{}
	if err := mdnsBrowse(ctx, "_prana._tcp", func(v Service) { got[v.Name] = v }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("found %v, want the one unit (never the printer)", got)
	}
	v := got["E465B8868CE0"]
	if v.Address != "192.0.2.7" || v.Port != 12345 || v.Host != "E465B8868CE0.local" || v.TXT["label"] != "lab" || v.TXT["maxSpeed"] != "60" {
		t.Fatalf("its service: %+v", v)
	}
}

func TestScanStartsALookAndAnswersWhatItFound(t *testing.T) {
	release := make(chan struct{})
	old := Browse
	Browse = func(ctx context.Context, typ string, found func(Service)) error {
		found(Service{Name: "B", Address: "192.0.2.2"})
		found(Service{Name: "A", Address: "192.0.2.1"})
		<-release
		return nil
	}
	defer func() { Browse = old }()
	s := &scanner{types: map[string]*scanState{}}
	if a := s.Scan("_prana._tcp", false); a.Scanning || len(a.Found) != 0 {
		t.Fatalf("scanned before any look: %+v", a)
	}
	s.Scan("_prana._tcp", true)
	deadline := time.Now().Add(2 * time.Second)
	var a ScanAnswer
	for a = s.Scan("_prana._tcp", false); len(a.Found) < 2 && time.Now().Before(deadline); a = s.Scan("_prana._tcp", false) {
		time.Sleep(10 * time.Millisecond)
	}
	if !a.Scanning || len(a.Found) != 2 || a.Found[0].Name != "A" {
		t.Fatalf("during its look: %+v", a)
	}
	if again := s.Scan("_prana._tcp", true); len(again.Found) != 2 { // a second press while it looks: the same look
		t.Fatalf("a second scan during the look started another: %+v", again)
	}
	close(release)
	for a = s.Scan("_prana._tcp", false); a.Scanning && time.Now().Before(deadline); a = s.Scan("_prana._tcp", false) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.Scanning || len(a.Found) != 2 {
		t.Fatalf("after its look: %+v", a)
	}
}

func TestScanTakesOnlyAServiceType(t *testing.T) {
	for _, q := range []string{"scan", "scan prana", "scan _prana._tcp.example.com", "scan ../x", "scanned _a_b._tcp"} {
		if _, err, ok := scanQuery(q); !ok || err == nil {
			t.Errorf("%q: taken", q)
		}
	}
	if _, _, ok := scanQuery("temperature"); ok {
		t.Error("temperature taken as a scan")
	}
	if b, err, ok := scanQuery("scanned _Prana._TCP.local"); !ok || err != nil || !strings.Contains(string(b), `"type":"_prana._tcp"`) {
		t.Errorf("a type in capitals with .local: %s %v", b, err)
	}
}
