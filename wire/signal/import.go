package signal

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	grecord "go.mau.fi/libsignal/groups/state/record"
	"go.mau.fi/libsignal/state/record"

	"github.com/nina-ai-dev/nina-live/wire/keys"
)

// An import line: one record of an older store (bytes base64, standard alphabet).
//
//	{"kind":"identity-key","priv":…}                  the store's identity (32 bytes)
//	{"kind":"registration-id","id":…}                 its registration id
//	{"kind":"signed-prekey","id":…,"priv":…,"sig":…}  its signed prekey (32 + 64 bytes; the last one is current)
//	{"kind":"prekey","id":…,"priv":…}                 an unused one-time prekey (32 bytes)
//	{"kind":"session","addr":…,"record":…}            a device's session record (libsignal's protobuf)
//	{"kind":"identity","addr":…,"pub":…}              a device's identity key (32 bytes)
//	{"kind":"sender-key","group":…,"sender":…,"record":…} a group sender's sender key record (libsignal's protobuf)
//	{"kind":"key","name":…,"priv":…}                  another held key (wire/keys; not a signal.* name)
//
// whatsmeow's tables give these as they are: whatsmeow_device (identity-key, registration-id, signed-prekey),
// whatsmeow_pre_keys, whatsmeow_sessions, whatsmeow_identity_keys, whatsmeow_sender_keys, and its noise key.
type line struct {
	Kind   string `json:"kind"`
	ID     uint32 `json:"id"`
	Priv   []byte `json:"priv"`
	Sig    []byte `json:"sig"`
	Pub    []byte `json:"pub"`
	Addr   string `json:"addr"`
	Group  string `json:"group"`
	Sender string `json:"sender"`
	Name   string `json:"name"`
	Record []byte `json:"record"`
}

// Import keeps an older store's records, given as JSON lines (above; blank lines skipped), and counts them by kind.
// The first line it cannot take ends it with an error naming that line; the lines before it are kept.
func (st *Store) Import(r io.Reader) (map[string]int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := map[string]int{}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 4<<20)
	for i := 1; sc.Scan(); i++ {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var l line
		err := json.Unmarshal(sc.Bytes(), &l)
		if err == nil {
			err = st.take(&l)
		}
		if err != nil {
			return n, fmt.Errorf("signal: import line %d (%s): %w", i, l.Kind, err)
		}
		n[l.Kind]++
	}
	return n, sc.Err()
}

func size(b []byte, n int, what string) error {
	if len(b) != n {
		return fmt.Errorf("%s is %d bytes, not %d", what, len(b), n)
	}
	return nil
}

// take keeps one import line.
func (st *Store) take(l *line) error {
	switch l.Kind {
	case "identity-key":
		if err := size(l.Priv, 32, "priv"); err != nil {
			return err
		}
		st.pair = nil
		return st.r.Import([]byte(IdentityKey), (*[32]byte)(l.Priv))
	case "registration-id":
		if l.ID == 0 {
			return errors.New("no id")
		}
		st.me.reg = l.ID
		return st.putMe()
	case "signed-prekey":
		if err := errors.Join(size(l.Priv, 32, "priv"), size(l.Sig, 64, "sig")); err != nil {
			return err
		}
		if l.ID == 0 || l.ID > MaxPrekeyID {
			return errors.New("an id is 1-16777215")
		}
		return st.putSigned(l.ID, append(l.Priv, l.Sig...))
	case "prekey":
		if err := size(l.Priv, 32, "priv"); err != nil {
			return err
		}
		if l.ID == 0 || l.ID > MaxPrekeyID {
			return errors.New("an id is 1-16777215")
		}
		if err := st.s.Set(rec("signal/prekey/", l.ID), l.Priv); err != nil {
			return err
		}
		if l.ID >= st.me.next {
			st.me.next = l.ID + 1
			return st.putMe()
		}
		return nil
	case "session":
		a, err := address(l.Addr)
		if err != nil {
			return err
		}
		if _, err := record.NewSessionFromBytes(l.Record, ser.Session, ser.State); err != nil {
			return err
		}
		return st.s.Set([]byte("signal/session/"+a.String()), l.Record)
	case "identity":
		a, err := address(l.Addr)
		if err != nil {
			return err
		}
		if err := size(l.Pub, 32, "pub"); err != nil {
			return err
		}
		return st.s.Set([]byte("signal/identity/"+a.String()), l.Pub)
	case "sender-key":
		sn, err := senderName(l.Group, l.Sender)
		if err != nil {
			return err
		}
		if _, err := grecord.NewSenderKeyFromBytes(l.Record, ser.SenderKeyRecord, ser.SenderKeyState); err != nil {
			return err
		}
		return st.s.Set(senderRec(sn), l.Record)
	case "key":
		if err := size(l.Priv, 32, "priv"); err != nil {
			return err
		}
		if strings.HasPrefix(l.Name, keys.Reserved) {
			return keys.ErrOwn
		}
		return st.r.Import([]byte(l.Name), (*[32]byte)(l.Priv))
	}
	return errors.New("an unknown kind")
}
