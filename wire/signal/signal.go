// Package signal keeps a channel's Signal sessions in Nina (docs/design/messaging-layer.md, step 6): its identity,
// its prekeys, the sessions and identities of the devices it talks with and the sender keys of its groups, all in
// Nina's space of the plugin's store, its identity's private key in the plugin's key ring as "signal.identity". The
// ratchets are go.mau.fi/libsignal's; records are its protobuf serialization, byte for byte what whatsmeow keeps, so
// an older store's records import as they are (Import).
//
// A module names a device by its Signal address, "name:device" (no device: 0), and a group by any string; it pads,
// wraps and addresses messages itself: nothing here belongs to one network.
//
// Records in the space:
//
//	signal/me                       registration id, next prekey id, signed prekey id (3 × uint32, big-endian)
//	signal/prekey/<id>              a one-time prekey's private key (32 bytes); removed once a session used it
//	signal/signed/<id>              the signed prekey's private key and signature (32 + 64 bytes)
//	signal/session/<addr>           a device's session record
//	signal/identity/<addr>          a device's identity key (32 bytes): trusted on first use, then only that one
//	signal/sender/<group>\x00<addr> a group sender's sender key record
package signal

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"sync"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/groups"
	grecord "go.mau.fi/libsignal/groups/state/record"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/serialize"
	"go.mau.fi/libsignal/session"
	"go.mau.fi/libsignal/signalerror"
	"go.mau.fi/libsignal/state/record"
	"go.mau.fi/libsignal/util/optional"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/keys"
	"github.com/nina-ai-dev/nina-live/wire/kv"
)

// IdentityKey is the name of the store's identity in the key ring.
const IdentityKey = keys.Reserved + "identity"

// MaxPrekeyID: prekey ids are 24 bits; past this they begin again at 1.
const MaxPrekeyID = 1<<24 - 1

// The ciphertext types of Encrypt and Decrypt (libsignal's).
const (
	TypeMsg   = protocol.WHISPER_TYPE // a message in an existing session
	TypePkmsg = protocol.PREKEY_TYPE  // a message that begins a session
)

var (
	// ErrUntrusted: the device's identity is not the one it had; Forget it to take the new one.
	ErrUntrusted = errors.New("signal: the device's identity changed")
	ErrNoSession = errors.New("signal: no session with the device")
	ErrAddr      = errors.New("signal: an address is name[:device], a group a non-empty string, neither with a NUL")
	ErrType      = errors.New("signal: a ciphertext's type is 2 (msg) or 3 (pkmsg)")
	ErrRecord    = errors.New("signal: a damaged record")
)

var ser = serialize.NewProtoBufSerializer()

// Prekey is a one-time prekey's public half.
type Prekey struct {
	ID  uint32
	Pub [32]byte
}

// Signed is the signed prekey's public half and its identity's signature (of 0x05 || Pub).
type Signed struct {
	ID  uint32
	Pub [32]byte
	Sig [64]byte
}

// Bundle is a device's keys as its server gives them, to begin a session with it.
type Bundle struct {
	RegID    uint32
	Identity [32]byte
	Signed   Signed
	Prekey   *Prekey // none: a session without a one-time prekey
}

// Store is one plugin's Signal store (safe for concurrent calls; they run one at a time).
type Store struct {
	mu   sync.Mutex
	s    *kv.Space
	r    *keys.Ring
	kit  *crypt.Kit
	ctx  context.Context
	pair *identity.KeyPair
	me   me
}

type me struct{ reg, next, signed uint32 }

// Open keeps the store in s (Nina's space of the plugin's store) with its identity in r (that space's ring). A store
// without an identity makes one at its first use.
func Open(s *kv.Space, r *keys.Ring) (*Store, error) {
	st := &Store{s: s, r: r, kit: crypt.NewKit(), ctx: context.Background()}
	b, err := s.Value([]byte("signal/me"))
	switch {
	case errors.Is(err, kv.ErrNone):
	case err != nil:
		return nil, err
	case len(b) != 12:
		return nil, ErrRecord
	default:
		st.me = me{binary.BigEndian.Uint32(b), binary.BigEndian.Uint32(b[4:]), binary.BigEndian.Uint32(b[8:])}
	}
	return st, nil
}

func (st *Store) putMe() error {
	var b [12]byte
	binary.BigEndian.PutUint32(b[:], st.me.reg)
	binary.BigEndian.PutUint32(b[4:], st.me.next)
	binary.BigEndian.PutUint32(b[8:], st.me.signed)
	return st.s.Set([]byte("signal/me"), b[:])
}

// identity is the store's key pair and registration id, made at the first use.
func (st *Store) identity() (*identity.KeyPair, error) {
	if st.pair != nil {
		return st.pair, nil
	}
	priv, err := st.r.Private([]byte(IdentityKey))
	if errors.Is(err, keys.ErrNone) {
		var pub [32]byte
		if err = st.r.NewOwn([]byte(IdentityKey), &pub); err == nil {
			priv, err = st.r.Private([]byte(IdentityKey))
		}
	}
	if err != nil {
		return nil, err
	}
	if st.me.reg == 0 {
		st.me.reg = regID()
		if err := st.putMe(); err != nil {
			return nil, err
		}
	}
	var pub [32]byte
	crypt.Public(&pub, priv)
	st.pair = identity.NewKeyPair(identity.NewKey(ecc.NewDjbECPublicKey(pub)), ecc.NewDjbECPrivateKey(*priv))
	return st.pair, nil
}

// regID is a new registration id (libsignal's range: 1-16380).
func regID() uint32 {
	var b [4]byte
	rand.Read(b[:])
	return binary.BigEndian.Uint32(b[:])%16380 + 1
}

// Identity is the store's identity key and registration id (made at the first call).
func (st *Store) Identity() (pub [32]byte, reg uint32, err error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	p, err := st.identity()
	if err != nil {
		return pub, 0, err
	}
	return p.PublicKey().PublicKey().PublicKey(), st.me.reg, nil
}

// Prekeys makes count new one-time prekeys (ids following the last, past MaxPrekeyID from 1) and gives them with the
// signed prekey (made, and signed by the identity, at the first call).
func (st *Store) Prekeys(count int) (Signed, []Prekey, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var sg Signed
	if _, err := st.identity(); err != nil {
		return sg, nil, err
	}
	if st.me.signed == 0 {
		if err := st.newSigned(1); err != nil {
			return sg, nil, err
		}
	}
	spk, err := st.signed(st.me.signed)
	if err != nil {
		return sg, nil, err
	}
	sg = Signed{ID: spk.ID(), Pub: spk.KeyPair().PublicKey().PublicKey(), Sig: spk.Signature()}
	pks := make([]Prekey, 0, max(count, 0))
	for range count {
		if st.me.next == 0 || st.me.next > MaxPrekeyID {
			st.me.next = 1
		}
		id := st.me.next
		var priv [32]byte
		rand.Read(priv[:])
		crypt.Clamp(&priv)
		if err := st.s.Set(rec("signal/prekey/", id), priv[:]); err != nil {
			return sg, nil, err
		}
		p := Prekey{ID: id}
		crypt.Public(&p.Pub, &priv)
		pks = append(pks, p)
		st.me.next = id + 1
	}
	return sg, pks, st.putMe()
}

// newSigned makes the signed prekey id, signed by the identity.
func (st *Store) newSigned(id uint32) error {
	var priv, pub [32]byte
	rand.Read(priv[:])
	crypt.Clamp(&priv)
	crypt.Public(&pub, &priv)
	var msg [33]byte
	msg[0] = ecc.DjbType
	copy(msg[1:], pub[:])
	var b [96]byte
	copy(b[:], priv[:])
	if err := st.r.Sign(st.kit, []byte(IdentityKey), msg[:], (*[64]byte)(b[32:])); err != nil {
		return err
	}
	return st.putSigned(id, b[:])
}

func (st *Store) putSigned(id uint32, b []byte) error {
	if err := st.s.Set(rec("signal/signed/", id), b); err != nil {
		return err
	}
	st.me.signed = id
	return st.putMe()
}

// signed is signed prekey id's record (nil, nil: none).
func (st *Store) signed(id uint32) (*record.SignedPreKey, error) {
	b, err := st.s.Value(rec("signal/signed/", id))
	if errors.Is(err, kv.ErrNone) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) != 96 {
		return nil, ErrRecord
	}
	return record.NewSignedPreKey(id, 0, pair((*[32]byte)(b)), [64]byte(b[32:]), ser.SignedPreKeyRecord), nil
}

func pair(priv *[32]byte) *ecc.ECKeyPair {
	var pub [32]byte
	crypt.Public(&pub, priv)
	return ecc.NewECKeyPair(ecc.NewDjbECPublicKey(pub), ecc.NewDjbECPrivateKey(*priv))
}

func rec(prefix string, id uint32) []byte { return strconv.AppendUint([]byte(prefix), uint64(id), 10) }

// address is addr ("name:device", or "name": device 0) as libsignal's.
func address(addr string) (*protocol.SignalAddress, error) {
	name, dev := addr, uint64(0)
	if i := strings.LastIndexByte(addr, ':'); i >= 0 {
		d, err := strconv.ParseUint(addr[i+1:], 10, 32)
		if err != nil {
			return nil, ErrAddr
		}
		name, dev = addr[:i], d
	}
	if name == "" || strings.IndexByte(name, 0) >= 0 {
		return nil, ErrAddr
	}
	return protocol.NewSignalAddress(name, uint32(dev)), nil
}

func senderName(group, sender string) (*protocol.SenderKeyName, error) {
	if group == "" || strings.IndexByte(group, 0) >= 0 {
		return nil, ErrAddr
	}
	a, err := address(sender)
	if err != nil {
		return nil, err
	}
	return protocol.NewSenderKeyName(group, a), nil
}

func untrusted(err error) error {
	if errors.Is(err, signalerror.ErrUntrustedIdentity) {
		return ErrUntrusted
	}
	return err
}

// Bundle begins a session with addr from its keys (its identity trusted if new, ErrUntrusted if not the one it had).
func (st *Store) Bundle(addr string, b Bundle) error {
	a, err := address(addr)
	if err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, err := st.identity(); err != nil {
		return err
	}
	pkID, pk := optional.NewEmptyUint32(), ecc.ECPublicKeyable(nil)
	if b.Prekey != nil {
		pkID, pk = optional.NewOptionalUint32(b.Prekey.ID), ecc.NewDjbECPublicKey(b.Prekey.Pub)
	}
	bundle := prekey.NewBundle(b.RegID, a.DeviceID(), pkID, b.Signed.ID, pk, ecc.NewDjbECPublicKey(b.Signed.Pub),
		b.Signed.Sig, identity.NewKey(ecc.NewDjbECPublicKey(b.Identity)))
	return untrusted(session.NewBuilderFromSignal(st, a, ser).ProcessBundle(st.ctx, bundle))
}

// Encrypt seals plain for addr: TypePkmsg until addr has answered, then TypeMsg.
func (st *Store) Encrypt(addr string, plain []byte) (typ int, sealed []byte, err error) {
	a, err := address(addr)
	if err != nil {
		return 0, nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, err := st.identity(); err != nil {
		return 0, nil, err
	}
	if ok, err := st.ContainsSession(st.ctx, a); err != nil || !ok {
		return 0, nil, errors.Join(ErrNoSession, err)
	}
	m, err := session.NewCipher(session.NewBuilderFromSignal(st, a, ser), a).Encrypt(st.ctx, plain)
	if err != nil {
		return 0, nil, untrusted(err)
	}
	return int(m.Type()), m.Serialize(), nil
}

// Decrypt opens addr's message of type typ (a TypePkmsg begins a session, using up its one-time prekey).
func (st *Store) Decrypt(addr string, typ int, sealed []byte) ([]byte, error) {
	a, err := address(addr)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, err := st.identity(); err != nil {
		return nil, err
	}
	c := session.NewCipher(session.NewBuilderFromSignal(st, a, ser), a)
	switch typ {
	case TypePkmsg:
		m, err := protocol.NewPreKeySignalMessageFromBytes(sealed, ser.PreKeySignalMessage, ser.SignalMessage)
		if err != nil {
			return nil, err
		}
		p, err := c.DecryptMessage(st.ctx, m)
		return p, untrusted(err)
	case TypeMsg:
		m, err := protocol.NewSignalMessageFromBytes(sealed, ser.SignalMessage)
		if err != nil {
			return nil, err
		}
		p, err := c.Decrypt(st.ctx, m)
		return p, untrusted(err)
	}
	return nil, ErrType
}

// GroupKey is sender's (our own device's) sender key distribution message for group (its key made at the first
// call), to be sent to each member in a session.
func (st *Store) GroupKey(group, sender string) ([]byte, error) {
	n, err := senderName(group, sender)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	m, err := groups.NewGroupSessionBuilder(st, ser).Create(st.ctx, n)
	if err != nil {
		return nil, err
	}
	return m.Serialize(), nil
}

// GroupProcess keeps sender's sender key for group from its distribution message.
func (st *Store) GroupProcess(group, sender string, skdm []byte) error {
	n, err := senderName(group, sender)
	if err != nil {
		return err
	}
	m, err := protocol.NewSenderKeyDistributionMessageFromBytes(skdm, ser.SenderKeyDistributionMessage)
	if err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return groups.NewGroupSessionBuilder(st, ser).Process(st.ctx, n, m)
}

// GroupEncrypt seals plain for group as sender (our own device; GroupKey first).
func (st *Store) GroupEncrypt(group, sender string, plain []byte) ([]byte, error) {
	n, err := senderName(group, sender)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	m, err := groups.NewGroupCipher(groups.NewGroupSessionBuilder(st, ser), n, st).Encrypt(st.ctx, plain)
	if err != nil {
		return nil, err
	}
	return m.SignedSerialize(), nil
}

// GroupDecrypt opens sender's message to group.
func (st *Store) GroupDecrypt(group, sender string, sealed []byte) ([]byte, error) {
	n, err := senderName(group, sender)
	if err != nil {
		return nil, err
	}
	m, err := protocol.NewSenderKeyMessageFromBytes(sealed, ser.SenderKeyMessage)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return groups.NewGroupCipher(groups.NewGroupSessionBuilder(st, ser), n, st).Decrypt(st.ctx, m)
}

// Forget drops addr's session and identity (a new identity is then trusted; its next session begins anew).
func (st *Store) Forget(addr string) error {
	a, err := address(addr)
	if err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.s.Del([]byte("signal/session/" + a.String())); err != nil {
		return err
	}
	return st.s.Del([]byte("signal/identity/" + a.String()))
}

// Reset forgets the whole store: its identity (its held key), registration id, prekeys, and every device's session,
// identity and sender key. The next call makes a new identity, as a new device's (a channel unlinked, then linked
// anew: its peers' sessions were with the device that is gone).
func (st *Store) Reset() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	ks, err := st.keys("signal/")
	if err != nil {
		return err
	}
	for _, k := range ks {
		if err := st.s.Del([]byte(k)); err != nil {
			return err
		}
	}
	st.pair, st.me = nil, me{}
	return st.r.DeleteOwn([]byte(IdentityKey))
}

// value is key's record (nil, nil: none).
func (st *Store) value(key string) ([]byte, error) {
	b, err := st.s.Value([]byte(key))
	if errors.Is(err, kv.ErrNone) {
		return nil, nil
	}
	return b, err
}

// keys are the store's records under prefix (gathered first: a scan's callback must not call the store).
func (st *Store) keys(prefix string) ([]string, error) {
	var ks []string
	err := st.s.Scan([]byte(prefix), nil, false, 0, func(k, _ []byte) bool { ks = append(ks, string(k)); return true })
	return ks, err
}

// libsignal's store interfaces; its calls come only from the methods above, under st.mu.

func (st *Store) GetIdentityKeyPair() *identity.KeyPair { return st.pair }
func (st *Store) GetLocalRegistrationID() uint32        { return st.me.reg }

func (st *Store) SaveIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) error {
	pub := k.PublicKey().PublicKey()
	return st.s.Set([]byte("signal/identity/"+a.String()), pub[:])
}

func (st *Store) IsTrustedIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) (bool, error) {
	b, err := st.value("signal/identity/" + a.String())
	if b == nil || err != nil {
		return err == nil, err
	}
	pub := k.PublicKey().PublicKey()
	return string(b) == string(pub[:]), nil
}

func (st *Store) LoadPreKey(_ context.Context, id uint32) (*record.PreKey, error) {
	b, err := st.value(string(rec("signal/prekey/", id)))
	if b == nil || err != nil {
		return nil, err
	}
	if len(b) != 32 {
		return nil, ErrRecord
	}
	return record.NewPreKey(id, pair((*[32]byte)(b)), ser.PreKeyRecord), nil
}

func (st *Store) StorePreKey(_ context.Context, id uint32, p *record.PreKey) error {
	priv := p.KeyPair().PrivateKey().Serialize()
	return st.s.Set(rec("signal/prekey/", id), priv[:])
}

func (st *Store) ContainsPreKey(ctx context.Context, id uint32) (bool, error) {
	p, err := st.LoadPreKey(ctx, id)
	return p != nil, err
}

func (st *Store) RemovePreKey(_ context.Context, id uint32) error {
	return st.s.Del(rec("signal/prekey/", id))
}

func (st *Store) LoadSession(_ context.Context, a *protocol.SignalAddress) (*record.Session, error) {
	b, err := st.value("signal/session/" + a.String())
	if err != nil {
		return nil, err
	}
	if b == nil {
		return record.NewSession(ser.Session, ser.State), nil
	}
	return record.NewSessionFromBytes(b, ser.Session, ser.State)
}

func (st *Store) GetSubDeviceSessions(_ context.Context, name string) ([]uint32, error) {
	ks, err := st.keys("signal/session/" + name + ":")
	var ds []uint32
	for _, k := range ks {
		if d, e := strconv.ParseUint(k[strings.LastIndexByte(k, ':')+1:], 10, 32); e == nil {
			ds = append(ds, uint32(d))
		}
	}
	return ds, err
}

func (st *Store) StoreSession(_ context.Context, a *protocol.SignalAddress, r *record.Session) error {
	return st.s.Set([]byte("signal/session/"+a.String()), r.Serialize())
}

func (st *Store) ContainsSession(_ context.Context, a *protocol.SignalAddress) (bool, error) {
	b, err := st.value("signal/session/" + a.String())
	return b != nil, err
}

func (st *Store) DeleteSession(_ context.Context, a *protocol.SignalAddress) error {
	return st.s.Del([]byte("signal/session/" + a.String()))
}

func (st *Store) DeleteAllSessions(context.Context) error {
	ks, err := st.keys("signal/session/")
	for _, k := range ks {
		err = errors.Join(err, st.s.Del([]byte(k)))
	}
	return err
}

func (st *Store) LoadSignedPreKey(_ context.Context, id uint32) (*record.SignedPreKey, error) {
	return st.signed(id)
}

func (st *Store) LoadSignedPreKeys(context.Context) ([]*record.SignedPreKey, error) {
	ks, err := st.keys("signal/signed/")
	var ps []*record.SignedPreKey
	for _, k := range ks {
		id, e := strconv.ParseUint(k[len("signal/signed/"):], 10, 32)
		if e != nil {
			continue
		}
		p, e := st.signed(uint32(id))
		if p != nil {
			ps = append(ps, p)
		}
		err = errors.Join(err, e)
	}
	return ps, err
}

func (st *Store) StoreSignedPreKey(_ context.Context, id uint32, p *record.SignedPreKey) error {
	var b [96]byte
	priv, sig := p.KeyPair().PrivateKey().Serialize(), p.Signature()
	copy(b[:], priv[:])
	copy(b[32:], sig[:])
	return st.putSigned(id, b[:])
}

func (st *Store) ContainsSignedPreKey(_ context.Context, id uint32) (bool, error) {
	p, err := st.signed(id)
	return p != nil, err
}

func (st *Store) RemoveSignedPreKey(_ context.Context, id uint32) error {
	return st.s.Del(rec("signal/signed/", id))
}

func senderRec(n *protocol.SenderKeyName) []byte {
	return []byte("signal/sender/" + n.GroupID() + "\x00" + n.Sender().String())
}

func (st *Store) StoreSenderKey(_ context.Context, n *protocol.SenderKeyName, r *grecord.SenderKey) error {
	return st.s.Set(senderRec(n), r.Serialize())
}

func (st *Store) LoadSenderKey(_ context.Context, n *protocol.SenderKeyName) (*grecord.SenderKey, error) {
	b, err := st.s.Value(senderRec(n))
	if errors.Is(err, kv.ErrNone) {
		return grecord.NewSenderKey(ser.SenderKeyRecord, ser.SenderKeyState), nil
	}
	if err != nil {
		return nil, err
	}
	return grecord.NewSenderKeyFromBytes(b, ser.SenderKeyRecord, ser.SenderKeyState)
}
