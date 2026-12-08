package signal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/groups"
	grecord "go.mau.fi/libsignal/groups/state/record"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/session"
	"go.mau.fi/libsignal/state/record"
	"go.mau.fi/libsignal/util/keyhelper"
	"go.mau.fi/libsignal/util/optional"

	"github.com/nina-ai-dev/nina-live/wire/keys"
	"github.com/nina-ai-dev/nina-live/wire/kv"
)

// party is a device on plain libsignal, its stores in memory (records serialized, as a store keeps them).
type party struct {
	pair     *identity.KeyPair
	reg      uint32
	prekeys  map[uint32]*record.PreKey
	signed   *record.SignedPreKey
	sessions map[string][]byte
	ids      map[string][32]byte
	senders  map[string][]byte
	ctx      context.Context
}

func newParty(t *testing.T) *party {
	t.Helper()
	pair, err := keyhelper.GenerateIdentityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	p := &party{pair: pair, reg: keyhelper.GenerateRegistrationID(), prekeys: map[uint32]*record.PreKey{},
		sessions: map[string][]byte{}, ids: map[string][32]byte{}, senders: map[string][]byte{}, ctx: context.Background()}
	if p.signed, err = keyhelper.GenerateSignedPreKey(pair, 7, ser.SignedPreKeyRecord); err != nil {
		t.Fatal(err)
	}
	pks, err := keyhelper.GeneratePreKeys(1, 3, ser.PreKeyRecord)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range pks {
		p.prekeys[k.ID().Value] = k
	}
	return p
}

func (p *party) GetIdentityKeyPair() *identity.KeyPair { return p.pair }
func (p *party) GetLocalRegistrationID() uint32        { return p.reg }
func (p *party) SaveIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) error {
	p.ids[a.String()] = k.PublicKey().PublicKey()
	return nil
}
func (p *party) IsTrustedIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) (bool, error) {
	had, ok := p.ids[a.String()]
	return !ok || had == k.PublicKey().PublicKey(), nil
}
func (p *party) LoadPreKey(_ context.Context, id uint32) (*record.PreKey, error) {
	return p.prekeys[id], nil
}
func (p *party) StorePreKey(_ context.Context, id uint32, r *record.PreKey) error {
	p.prekeys[id] = r
	return nil
}
func (p *party) ContainsPreKey(_ context.Context, id uint32) (bool, error) {
	return p.prekeys[id] != nil, nil
}
func (p *party) RemovePreKey(_ context.Context, id uint32) error { delete(p.prekeys, id); return nil }
func (p *party) LoadSession(_ context.Context, a *protocol.SignalAddress) (*record.Session, error) {
	if b, ok := p.sessions[a.String()]; ok {
		return record.NewSessionFromBytes(b, ser.Session, ser.State)
	}
	return record.NewSession(ser.Session, ser.State), nil
}
func (p *party) GetSubDeviceSessions(context.Context, string) ([]uint32, error) { return nil, nil }
func (p *party) StoreSession(_ context.Context, a *protocol.SignalAddress, r *record.Session) error {
	p.sessions[a.String()] = r.Serialize()
	return nil
}
func (p *party) ContainsSession(_ context.Context, a *protocol.SignalAddress) (bool, error) {
	_, ok := p.sessions[a.String()]
	return ok, nil
}
func (p *party) DeleteSession(_ context.Context, a *protocol.SignalAddress) error {
	delete(p.sessions, a.String())
	return nil
}
func (p *party) DeleteAllSessions(context.Context) error { clear(p.sessions); return nil }
func (p *party) LoadSignedPreKey(_ context.Context, id uint32) (*record.SignedPreKey, error) {
	if id == p.signed.ID() {
		return p.signed, nil
	}
	return nil, nil
}
func (p *party) LoadSignedPreKeys(context.Context) ([]*record.SignedPreKey, error) {
	return []*record.SignedPreKey{p.signed}, nil
}
func (p *party) StoreSignedPreKey(context.Context, uint32, *record.SignedPreKey) error { return nil }
func (p *party) ContainsSignedPreKey(_ context.Context, id uint32) (bool, error) {
	return id == p.signed.ID(), nil
}
func (p *party) RemoveSignedPreKey(context.Context, uint32) error { return nil }
func (p *party) StoreSenderKey(_ context.Context, n *protocol.SenderKeyName, r *grecord.SenderKey) error {
	p.senders[n.GroupID()+"\x00"+n.Sender().String()] = r.Serialize()
	return nil
}
func (p *party) LoadSenderKey(_ context.Context, n *protocol.SenderKeyName) (*grecord.SenderKey, error) {
	if b, ok := p.senders[n.GroupID()+"\x00"+n.Sender().String()]; ok {
		return grecord.NewSenderKeyFromBytes(b, ser.SenderKeyRecord, ser.SenderKeyState)
	}
	return grecord.NewSenderKey(ser.SenderKeyRecord, ser.SenderKeyState), nil
}

// bundle is the party's keys as a server gives them (with its first unused one-time prekey).
func (p *party) bundle() Bundle {
	b := Bundle{RegID: p.reg, Identity: p.pair.PublicKey().PublicKey().PublicKey(),
		Signed: Signed{ID: p.signed.ID(), Pub: p.signed.KeyPair().PublicKey().PublicKey(), Sig: p.signed.Signature()}}
	for id := uint32(1); id < 100; id++ {
		if k := p.prekeys[id]; k != nil {
			b.Prekey = &Prekey{ID: id, Pub: k.KeyPair().PublicKey().PublicKey()}
			break
		}
	}
	return b
}

func addr(t *testing.T, s string) *protocol.SignalAddress {
	a, err := address(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// begin starts the party's session with a store's device from its keys.
func (p *party) begin(t *testing.T, to string, pub [32]byte, reg uint32, sg Signed, pk Prekey) {
	t.Helper()
	a := addr(t, to)
	b := prekey.NewBundle(reg, a.DeviceID(), optional.NewOptionalUint32(pk.ID), sg.ID, ecc.NewDjbECPublicKey(pk.Pub),
		ecc.NewDjbECPublicKey(sg.Pub), sg.Sig, identity.NewKey(ecc.NewDjbECPublicKey(pub)))
	if err := session.NewBuilderFromSignal(p, a, ser).ProcessBundle(p.ctx, b); err != nil {
		t.Fatal(err)
	}
}

func (p *party) encrypt(t *testing.T, to string, plain string) (int, []byte) {
	t.Helper()
	a := addr(t, to)
	m, err := session.NewCipher(session.NewBuilderFromSignal(p, a, ser), a).Encrypt(p.ctx, []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	return int(m.Type()), m.Serialize()
}

func (p *party) decrypt(from string, typ int, b []byte) (string, error) {
	a, _ := address(from)
	c := session.NewCipher(session.NewBuilderFromSignal(p, a, ser), a)
	var out []byte
	var err error
	if typ == TypePkmsg {
		m, e := protocol.NewPreKeySignalMessageFromBytes(b, ser.PreKeySignalMessage, ser.SignalMessage)
		if e != nil {
			return "", e
		}
		out, err = c.DecryptMessage(p.ctx, m)
	} else {
		m, e := protocol.NewSignalMessageFromBytes(b, ser.SignalMessage)
		if e != nil {
			return "", e
		}
		out, err = c.Decrypt(p.ctx, m)
	}
	return string(out), err
}

func (p *party) groupKey(t *testing.T, group, me string) []byte {
	t.Helper()
	m, err := groups.NewGroupSessionBuilder(p, ser).Create(p.ctx, protocol.NewSenderKeyName(group, addr(t, me)))
	if err != nil {
		t.Fatal(err)
	}
	return m.Serialize()
}

func (p *party) groupProcess(t *testing.T, group, from string, skdm []byte) {
	t.Helper()
	m, err := protocol.NewSenderKeyDistributionMessageFromBytes(skdm, ser.SenderKeyDistributionMessage)
	if err == nil {
		err = groups.NewGroupSessionBuilder(p, ser).Process(p.ctx, protocol.NewSenderKeyName(group, addr(t, from)), m)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (p *party) groupEncrypt(t *testing.T, group, me, plain string) []byte {
	t.Helper()
	n := protocol.NewSenderKeyName(group, addr(t, me))
	m, err := groups.NewGroupCipher(groups.NewGroupSessionBuilder(p, ser), n, p).Encrypt(p.ctx, []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	return m.SignedSerialize()
}

func (p *party) groupDecrypt(t *testing.T, group, from string, b []byte) string {
	t.Helper()
	m, err := protocol.NewSenderKeyMessageFromBytes(b, ser.SenderKeyMessage)
	var out []byte
	if err == nil {
		n := protocol.NewSenderKeyName(group, addr(t, from))
		out, err = groups.NewGroupCipher(groups.NewGroupSessionBuilder(p, ser), n, p).Decrypt(p.ctx, m)
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// open opens (or reopens) a store in dir's wire.db, as the plugin's facilities do.
func open(t *testing.T, dir string) (*Store, *kv.DB) {
	t.Helper()
	d, err := kv.Open(filepath.Join(dir, "wire.db"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Space("nina", kv.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(s, keys.NewRing(s))
	if err != nil {
		t.Fatal(err)
	}
	return st, d
}

type sealed struct {
	typ  int
	b    []byte
	text string
}

// shuffled is msgs in a fixed shuffled order.
func shuffled(msgs []sealed, seed uint64) []sealed {
	r := rand.New(rand.NewPCG(seed, 1))
	out := append([]sealed(nil), msgs...)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// toParty: the store sends n messages to p at to, which opens them out of order; their types are want.
func toParty(t *testing.T, st *Store, p *party, to, from string, n int, want int) {
	t.Helper()
	var msgs []sealed
	for i := range n {
		text := fmt.Sprintf("%s to %s #%d", from, to, i)
		typ, b, err := st.Encrypt(to, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if typ != want {
			t.Fatalf("message %d to %s: type %d, want %d", i, to, typ, want)
		}
		msgs = append(msgs, sealed{typ, b, text})
	}
	for _, m := range shuffled(msgs, uint64(n)) {
		got, err := p.decrypt(from, m.typ, m.b)
		if err != nil || got != m.text {
			t.Fatalf("%s opened %q, %v; want %q", to, got, err, m.text)
		}
	}
}

// fromParty: p at from sends n messages to the store, which opens them out of order.
func fromParty(t *testing.T, st *Store, p *party, from, to string, n int, want int) {
	t.Helper()
	var msgs []sealed
	for i := range n {
		text := fmt.Sprintf("%s to %s #%d", from, to, i)
		typ, b := p.encrypt(t, to, text)
		if typ != want {
			t.Fatalf("message %d from %s: type %d, want %d", i, from, typ, want)
		}
		msgs = append(msgs, sealed{typ, b, text})
	}
	for _, m := range shuffled(msgs, uint64(n)+7) {
		got, err := st.Decrypt(from, m.typ, m.b)
		if err != nil || string(got) != m.text {
			t.Fatalf("the store opened %q, %v; want %q", got, err, m.text)
		}
	}
}

func TestSessionsWithPlainLibsignalBothWays(t *testing.T) {
	st, d := open(t, t.TempDir())
	defer d.Close()
	const me = "nina:0"

	// She begins: the party's bundle, a dozen pkmsgs opened out of order, a dozen answers, then plain msgs.
	bob := newParty(t)
	if err := st.Bundle("bob:1", bob.bundle()); err != nil {
		t.Fatal(err)
	}
	toParty(t, st, bob, "bob:1", me, 12, TypePkmsg)
	fromParty(t, st, bob, "bob:1", me, 12, TypeMsg)
	toParty(t, st, bob, "bob:1", me, 12, TypeMsg)

	// The party begins from her keys (her signed prekey's signature checked by libsignal).
	pub, reg, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	sg, pks, err := st.Prekeys(5)
	if err != nil {
		t.Fatal(err)
	}
	if len(pks) != 5 || pks[0].ID != 1 || pks[4].ID != 5 || sg.ID != 1 {
		t.Fatalf("prekeys %v, signed %d", pks, sg.ID)
	}
	carol := newParty(t)
	carol.begin(t, me, pub, reg, sg, pks[2])
	fromParty(t, st, carol, "carol:3", me, 12, TypePkmsg)
	toParty(t, st, carol, "carol:3", me, 12, TypeMsg)
	fromParty(t, st, carol, "carol:3", me, 12, TypeMsg)

	// The one-time prekey the session used is gone; the others stay.
	if _, err := st.s.Value(rec("signal/prekey/", 3)); !errors.Is(err, kv.ErrNone) {
		t.Fatalf("prekey 3 after its session: %v", err)
	}
	for _, id := range []uint32{1, 2, 4, 5} {
		if _, err := st.s.Value(rec("signal/prekey/", id)); err != nil {
			t.Fatalf("prekey %d: %v", id, err)
		}
	}
	// The next prekeys follow; the signed one stays.
	sg2, pks, err := st.Prekeys(2)
	if err != nil || pks[0].ID != 6 || pks[1].ID != 7 || sg2 != sg {
		t.Fatalf("next prekeys %v, %v, signed changed %v", pks, err, sg2 != sg)
	}
}

func TestGroupsWithPlainLibsignalBothWays(t *testing.T) {
	st, d := open(t, t.TempDir())
	defer d.Close()
	const group, me = "120363000000000000@g.us", "nina:0"
	bob := newParty(t)

	skdm, err := st.GroupKey(group, me)
	if err != nil {
		t.Fatal(err)
	}
	bob.groupProcess(t, group, me, skdm)
	var msgs []sealed
	for i := range 12 {
		text := fmt.Sprintf("hers #%d", i)
		b, err := st.GroupEncrypt(group, me, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, sealed{4, b, text})
	}
	for _, m := range shuffled(msgs, 3) {
		if got := bob.groupDecrypt(t, group, me, m.b); got != m.text {
			t.Fatalf("bob opened %q, want %q", got, m.text)
		}
	}
	if again, err := st.GroupKey(group, me); err != nil || len(again) == 0 {
		t.Fatalf("her key again: %v", err)
	}

	if err := st.GroupProcess(group, "bob:2", bob.groupKey(t, group, "bob:2")); err != nil {
		t.Fatal(err)
	}
	msgs = msgs[:0]
	for i := range 12 {
		text := fmt.Sprintf("bob's #%d", i)
		msgs = append(msgs, sealed{4, bob.groupEncrypt(t, group, "bob:2", text), text})
	}
	for _, m := range shuffled(msgs, 4) {
		got, err := st.GroupDecrypt(group, "bob:2", m.b)
		if err != nil || string(got) != m.text {
			t.Fatalf("she opened %q, %v; want %q", got, err, m.text)
		}
	}
	if _, err := st.GroupDecrypt("another@g.us", "bob:2", msgs[0].b); err == nil {
		t.Fatal("opened a group message without its sender key")
	}
}

func TestItsSessionsOutliveTheStore(t *testing.T) {
	dir := t.TempDir()
	const group, me = "g@g.us", "nina:0"
	st, d := open(t, dir)
	bob := newParty(t)
	if err := st.Bundle("bob:1", bob.bundle()); err != nil {
		t.Fatal(err)
	}
	toParty(t, st, bob, "bob:1", me, 3, TypePkmsg)
	pub, reg, _ := st.Identity()
	sg, _, _ := st.Prekeys(1)
	skdm, _ := st.GroupKey(group, me)
	bob.groupProcess(t, group, me, skdm)
	if err := st.GroupProcess(group, "bob:1", bob.groupKey(t, group, "bob:1")); err != nil {
		t.Fatal(err)
	}
	d.Close()

	st, d = open(t, dir)
	defer d.Close()
	pub2, reg2, err := st.Identity()
	sg2, pks, _ := st.Prekeys(1)
	if err != nil || pub2 != pub || reg2 != reg || sg2 != sg || pks[0].ID != 2 {
		t.Fatalf("after reopening: identity same %v, reg same %v, signed same %v, next prekey %d (%v)",
			pub2 == pub, reg2 == reg, sg2 == sg, pks[0].ID, err)
	}
	toParty(t, st, bob, "bob:1", me, 3, TypePkmsg)
	fromParty(t, st, bob, "bob:1", me, 5, TypeMsg)
	toParty(t, st, bob, "bob:1", me, 5, TypeMsg)
	b, err := st.GroupEncrypt(group, me, []byte("still hers"))
	if err != nil || bob.groupDecrypt(t, group, me, b) != "still hers" {
		t.Fatalf("her group key after reopening: %v", err)
	}
	got, err := st.GroupDecrypt(group, "bob:1", bob.groupEncrypt(t, group, "bob:1", "still bob's"))
	if err != nil || string(got) != "still bob's" {
		t.Fatalf("bob's group key after reopening: %q, %v", got, err)
	}
}

// export is the party's store as import lines.
func (p *party) export(noise *[32]byte) string {
	var w strings.Builder
	put := func(v map[string]any) {
		for k, x := range v {
			if b, ok := x.([]byte); ok {
				v[k] = base64.StdEncoding.EncodeToString(b)
			}
		}
		j, _ := json.Marshal(v)
		w.Write(j)
		w.WriteString("\n\n")
	}
	priv := p.pair.PrivateKey().Serialize()
	put(map[string]any{"kind": "identity-key", "priv": priv[:]})
	put(map[string]any{"kind": "registration-id", "id": p.reg})
	spriv, sig := p.signed.KeyPair().PrivateKey().Serialize(), p.signed.Signature()
	put(map[string]any{"kind": "signed-prekey", "id": p.signed.ID(), "priv": spriv[:], "sig": sig[:]})
	for id, k := range p.prekeys {
		kp := k.KeyPair().PrivateKey().Serialize()
		put(map[string]any{"kind": "prekey", "id": id, "priv": kp[:]})
	}
	for a, r := range p.sessions {
		put(map[string]any{"kind": "session", "addr": a, "record": r})
	}
	for a, pub := range p.ids {
		put(map[string]any{"kind": "identity", "addr": a, "pub": pub[:]})
	}
	for gs, r := range p.senders {
		g, s, _ := strings.Cut(gs, "\x00")
		put(map[string]any{"kind": "sender-key", "group": g, "sender": s, "record": r})
	}
	put(map[string]any{"kind": "key", "name": "noise", "priv": noise[:]})
	return w.String()
}

func TestItTakesOverAnOlderStore(t *testing.T) {
	const group = "g@g.us"
	dave, erin := newParty(t), newParty(t)
	// Dave and Erin talk, and share their groups' keys, on plain libsignal.
	erin.begin(t, "dave:0", dave.pair.PublicKey().PublicKey().PublicKey(), dave.reg,
		Signed{dave.signed.ID(), dave.signed.KeyPair().PublicKey().PublicKey(), dave.signed.Signature()},
		Prekey{1, dave.prekeys[1].KeyPair().PublicKey().PublicKey()})
	for i := range 3 {
		typ, b := erin.encrypt(t, "dave:0", fmt.Sprint("hi ", i))
		if got, err := dave.decrypt("erin:0", typ, b); err != nil || got != fmt.Sprint("hi ", i) {
			t.Fatal(got, err)
		}
	}
	typ, b := dave.encrypt(t, "erin:0", "hello")
	if got, err := erin.decrypt("dave:0", typ, b); err != nil || got != "hello" {
		t.Fatal(got, err)
	}
	dave.groupProcess(t, group, "erin:0", erin.groupKey(t, group, "erin:0"))
	erin.groupProcess(t, group, "dave:0", dave.groupKey(t, group, "dave:0"))
	erin.groupDecrypt(t, group, "dave:0", dave.groupEncrypt(t, group, "dave:0", "before"))

	// Dave's store moves into Nina's.
	st, d := open(t, t.TempDir())
	defer d.Close()
	noise := [32]byte{1, 2, 3}
	n, err := st.Import(strings.NewReader(dave.export(&noise)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"identity-key": 1, "registration-id": 1, "signed-prekey": 1, "prekey": 2, "session": 1,
		"identity": 1, "sender-key": 2, "key": 1}
	if fmt.Sprint(n) != fmt.Sprint(want) {
		t.Fatalf("imported %v, want %v", n, want)
	}
	pub, reg, err := st.Identity()
	if err != nil || pub != dave.pair.PublicKey().PublicKey().PublicKey() || reg != dave.reg {
		t.Fatalf("identity after import: %v", err)
	}
	var npub, want32 [32]byte
	if err := st.r.Public([]byte("noise"), &npub); err != nil {
		t.Fatal(err)
	}
	k := noise
	if err := keys.NewRing(st.s).Import([]byte("check"), &k); err != nil {
		t.Fatal(err)
	}
	st.r.Public([]byte("check"), &want32)
	if npub != want32 {
		t.Fatal("the noise key did not come across")
	}

	// She carries on as Dave, both ways, in the session and the group.
	fromParty(t, st, erin, "erin:0", "dave:0", 6, TypeMsg)
	toParty(t, st, erin, "erin:0", "dave:0", 6, TypeMsg)
	got, err := st.GroupDecrypt(group, "erin:0", erin.groupEncrypt(t, group, "erin:0", "after"))
	if err != nil || string(got) != "after" {
		t.Fatalf("erin's group message after import: %q, %v", got, err)
	}
	sealedG, err := st.GroupEncrypt(group, "dave:0", []byte("mine after"))
	if err != nil || erin.groupDecrypt(t, group, "dave:0", sealedG) != "mine after" {
		t.Fatalf("dave's group message after import: %v", err)
	}

	// A new device begins with one of Dave's unused prekeys and his signed one.
	frank := newParty(t)
	frank.begin(t, "dave:0", pub, reg,
		Signed{dave.signed.ID(), dave.signed.KeyPair().PublicKey().PublicKey(), dave.signed.Signature()},
		Prekey{2, dave.prekeys[2].KeyPair().PublicKey().PublicKey()})
	fromParty(t, st, frank, "frank:0", "dave:0", 4, TypePkmsg)
	toParty(t, st, frank, "frank:0", "dave:0", 4, TypeMsg)
	// New prekeys follow the imported ones.
	if _, pks, _ := st.Prekeys(1); pks[0].ID != 4 {
		t.Fatalf("the next prekey after import is %d, want 4", pks[0].ID)
	}
}

func TestImportNamesTheLineItCannotTake(t *testing.T) {
	st, d := open(t, t.TempDir())
	defer d.Close()
	for in, want := range map[string]string{
		"{\"kind\":\"registration-id\",\"id\":5}\n\n{\"kind\":\"cookie\"}\n":                "line 3 (cookie): an unknown kind",
		`{"kind":"identity","addr":"x:1","pub":"AAAA"}`:                                     "line 1 (identity): pub is 3 bytes, not 32",
		`{"kind":"key","name":"signal.identity","priv":"` + strings.Repeat("A", 43) + `="}`: "line 1 (key): " + keys.ErrOwn.Error(),
		`{"kind":"session","addr":"x:y","record":""}`:                                       "line 1 (session): " + ErrAddr.Error(),
		`not json`: "line 1 ()",
	} {
		_, err := st.Import(strings.NewReader(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("import %q: %v, want %q", in, err, want)
		}
	}
	if _, reg, _ := st.Identity(); reg != 5 {
		t.Errorf("the lines before the bad one: registration id %d, want 5", reg)
	}
}

func TestAChangedIdentityIsUntrustedUntilForgotten(t *testing.T) {
	st, d := open(t, t.TempDir())
	defer d.Close()
	const me = "nina:0"
	bob := newParty(t)
	if err := st.Bundle("bob:1", bob.bundle()); err != nil {
		t.Fatal(err)
	}
	toParty(t, st, bob, "bob:1", me, 2, TypePkmsg)

	// Bob reinstalls: a new identity at the same address.
	bob2 := newParty(t)
	if err := st.Bundle("bob:1", bob2.bundle()); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("a new identity's bundle: %v, want ErrUntrusted", err)
	}
	pub, reg, _ := st.Identity()
	sg, pks, _ := st.Prekeys(2)
	bob2.begin(t, me, pub, reg, sg, pks[0])
	typ, b := bob2.encrypt(t, me, "it's me")
	if _, err := st.Decrypt("bob:1", typ, b); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("a new identity's message: %v, want ErrUntrusted", err)
	}
	if err := st.Forget("bob:1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Encrypt("bob:1", []byte("x")); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after Forget: %v, want ErrNoSession", err)
	}
	got, err := st.Decrypt("bob:1", typ, b)
	if err != nil || string(got) != "it's me" {
		t.Fatalf("after Forget: %q, %v", got, err)
	}
	toParty(t, st, bob2, "bob:1", me, 3, TypeMsg)
}

func TestItRefusesWhatItCannotName(t *testing.T) {
	st, d := open(t, t.TempDir())
	defer d.Close()
	for _, a := range []string{"", ":1", "bob:x", "bob:-1", "bob:99999999999", "b\x00b:1"} {
		if _, _, err := st.Encrypt(a, nil); !errors.Is(err, ErrAddr) {
			t.Errorf("Encrypt(%q): %v, want ErrAddr", a, err)
		}
	}
	if _, err := st.GroupKey("", "nina:0"); !errors.Is(err, ErrAddr) {
		t.Errorf("an empty group: %v", err)
	}
	if _, err := st.Decrypt("bob:1", 4, nil); !errors.Is(err, ErrType) {
		t.Errorf("type 4: %v", err)
	}
	if _, _, err := st.Encrypt("bob", nil); !errors.Is(err, ErrNoSession) {
		t.Errorf("no session: %v", err)
	}
	if _, err := st.Decrypt("bob", TypeMsg, []byte{0x33, 1, 2}); err == nil {
		t.Error("opened garbage")
	}
	if a, _ := address("bob"); a.String() != "bob:0" {
		t.Errorf("no device: %s", a)
	}
}
