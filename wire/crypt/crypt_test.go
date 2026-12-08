package crypt

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"

	"go.mau.fi/libsignal/ecc"
)

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func arr32(t testing.TB, s string) *[32]byte { return (*[32]byte)(unhex(t, s)) }

// X25519 gives RFC 7748's vectors (§5.2, its iterations, §6.1's exchange) and agrees with crypto/ecdh on random keys.
// CONTROL: a low-order point is refused (a zero secret), as x/crypto refuses it.
func TestX25519KnownAnswers(t *testing.T) {
	var out [32]byte
	for _, v := range []struct{ k, u, want string }{
		{"a546e36bf0527c9d3b16154b82465edd62144c0ac1fc5a18506a2244ba449ac4", "e6db6867583030db3594c1a424b15f7c726624ec26b3353b10a903a6d0ab1c4c", "c3da55379de9c6908e94ea4df28d084f32eccf03491c71f754b4075577a28552"},
		{"4b66e9d4d1b4673c5ad22691957d6af5c11b6421e0ea01d42ca4169e7918ba0d", "e5210f12786811d3f4b7959d0538ae2c31dbe7106fc03c3efc4cd549c715a493", "95cbde9476e8907d7aade45cb4b873f88b595a68799fa152e6f8f7647aac7957"},
	} {
		if err := X25519(&out, arr32(t, v.k), arr32(t, v.u)); err != nil || hex.EncodeToString(out[:]) != v.want {
			t.Errorf("X25519(%s…): %x %v", v.k[:8], out, err)
		}
	}
	// §5.2's iterations: k = u = 9, then k ← X25519(k, u), u ← old k
	k, u := basepoint, basepoint
	for i := 1; i <= 1000; i++ {
		var r [32]byte
		X25519(&r, &k, &u)
		u, k = k, r
		if i == 1 && hex.EncodeToString(k[:]) != "422c8e7a6227d7bca1350b3e2bb7279f7897b87bb6854b783c60e80311ae3079" {
			t.Errorf("1 iteration: %x", k)
		}
	}
	if hex.EncodeToString(k[:]) != "684cf59ba83309552800ef566f2f4d3c1c3887c49360e3875f2eb94d99532c51" {
		t.Errorf("1000 iterations: %x", k)
	}
	// §6.1: Alice and Bob
	var ap, bp, s1, s2 [32]byte
	a, b := arr32(t, "77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a"), arr32(t, "5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb")
	Public(&ap, a)
	Public(&bp, b)
	X25519(&s1, a, &bp)
	X25519(&s2, b, &ap)
	if hex.EncodeToString(ap[:]) != "8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a" ||
		hex.EncodeToString(bp[:]) != "de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f" ||
		hex.EncodeToString(s1[:]) != "4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742" || s1 != s2 {
		t.Errorf("§6.1: %x %x %x %x", ap, bp, s1, s2)
	}
	for i := 0; i < 50; i++ {
		var priv, peer [32]byte
		rand.Read(priv[:])
		rand.Read(peer[:])
		ep, _ := ecdh.X25519().NewPrivateKey(priv[:])
		var pp [32]byte
		Public(&pp, &peer)
		epub, _ := ecdh.X25519().NewPublicKey(pp[:])
		want, _ := ep.ECDH(epub)
		if err := X25519(&out, &priv, &pp); err != nil || !bytes.Equal(out[:], want) {
			t.Fatalf("against crypto/ecdh: %x %x", out, want)
		}
		if !bytes.Equal(ep.PublicKey().Bytes(), func() []byte { var q [32]byte; Public(&q, &priv); return q[:] }()) {
			t.Fatal("public key against crypto/ecdh")
		}
	}
	var zero [32]byte
	if err := X25519(&out, a, &zero); err != ErrZero {
		t.Errorf("CONTROL: a low-order point: %v", err)
	}
}

// HKDF gives RFC 5869's SHA-256 vectors (cases 1 and 3) and agrees with crypto/hkdf; HMAC agrees with crypto/hmac,
// a key longer than a block included.
func TestHKDFAndHMACKnownAnswers(t *testing.T) {
	k := NewKit()
	out := make([]byte, 42)
	k.HKDF(unhex(t, "000102030405060708090a0b0c"), bytes.Repeat([]byte{0x0b}, 22), unhex(t, "f0f1f2f3f4f5f6f7f8f9"), out)
	if hex.EncodeToString(out) != "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865" {
		t.Errorf("case 1: %x", out)
	}
	k.HKDF(nil, bytes.Repeat([]byte{0x0b}, 22), nil, out)
	if hex.EncodeToString(out) != "8da4e775a563c18f715f802a063c5a31b8a11f5c5ee1879ec3454e5f3c738d2d9d201395faa4b61a96c8" {
		t.Errorf("case 3: %x", out)
	}
	for _, n := range []int{1, 32, 33, 64, 80, 255 * 32} {
		salt, ikm, info := make([]byte, 32), make([]byte, 40), []byte("link_code_pairing_key_bundle_encryption_key")
		rand.Read(salt)
		rand.Read(ikm)
		got := make([]byte, n)
		k.HKDF(salt, ikm, info, got)
		want, _ := hkdf.Key(sha256.New, ikm, salt, string(info), n)
		if !bytes.Equal(got, want) {
			t.Errorf("against crypto/hkdf, %d bytes", n)
		}
	}
	if err := k.HKDF(nil, nil, nil, make([]byte, 255*32+1)); err == nil {
		t.Error("CONTROL: more than 255 blocks")
	}
	for _, kl := range []int{0, 16, 64, 65, 200} {
		key, msg := make([]byte, kl), make([]byte, 100)
		rand.Read(key)
		rand.Read(msg)
		var got [32]byte
		k.HMAC(key, msg, &got)
		h := hmac.New(sha256.New, key)
		h.Write(msg)
		if !bytes.Equal(got[:], h.Sum(nil)) {
			t.Errorf("HMAC with a %d-byte key", kl)
		}
	}
}

// PBKDF2-HMAC-SHA256 gives RFC 7914's vector (§11) and agrees with crypto/pbkdf2 at the pairing code's parameters
// (an 8-character code, a 32-byte salt, 2<<16 iterations, 32 bytes: whatsmeow's pair-code.go).
func TestPBKDF2KnownAnswers(t *testing.T) {
	k := NewKit()
	out := make([]byte, 64)
	k.PBKDF2([]byte("passwd"), []byte("salt"), 1, out)
	if hex.EncodeToString(out) != "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783" {
		t.Errorf("RFC 7914: %x", out)
	}
	salt := make([]byte, 32)
	rand.Read(salt)
	got := make([]byte, 32)
	k.PBKDF2([]byte("2ABC3DEF"), salt, 2<<16, got)
	want, _ := pbkdf2.Key(sha256.New, "2ABC3DEF", salt, 2<<16, 32)
	if !bytes.Equal(got, want) {
		t.Errorf("the pairing code's key: %x, want %x", got, want)
	}
	if err := k.PBKDF2([]byte("x"), salt, 0, got); err == nil {
		t.Error("CONTROL: no iterations")
	}
}

// AES: GCM with additional data (McGrew and Viega's test case 4), CBC (NIST SP 800-38A F.2.1, then PKCS#7), CTR
// (F.5.1, and a counter carrying across bytes, against cipher.NewCTR). CONTROLS: a tampered GCM text or its data,
// a bad padding, a short output (its size, never cut).
func TestAESKnownAnswers(t *testing.T) {
	k := NewKit()
	key := unhex(t, "feffe9928665731c6d6a8f9467308308")
	plain := unhex(t, "d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a721c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39")
	ad, iv := unhex(t, "feedfacedeadbeeffeedfacedeadbeefabaddad2"), unhex(t, "cafebabefacedbaddecaf888")
	out := make([]byte, 200)
	n, err := k.GCMSeal(key, iv, plain, ad, out)
	if err != nil || hex.EncodeToString(out[:n]) != "42831ec2217774244b7221b784d0d49ce3aa212f2c02a4e035c17e2329aca12e21d514b25466931c7d8f6a5aac84aa051ba30b396a0aac973d58e091"+"5bc94fbc3221a5db94fae95ae7121a47" {
		t.Errorf("GCM seal: %x %v", out[:n], err)
	}
	sealed := bytes.Clone(out[:n])
	if m, err := k.GCMOpen(key, iv, sealed, ad, out); err != nil || !bytes.Equal(out[:m], plain) {
		t.Errorf("GCM open: %v", err)
	}
	if _, err := k.GCMOpen(key, iv, sealed, ad[1:], out); err != ErrOpen {
		t.Errorf("CONTROL: other data: %v", err)
	}
	sealed[3] ^= 1
	if _, err := k.GCMOpen(key, iv, sealed, ad, out); err != ErrOpen {
		t.Errorf("CONTROL: a tampered text: %v", err)
	}
	if n, err := k.GCMSeal(key, iv, plain, ad, out[:10]); err != ErrShort || n != len(plain)+16 {
		t.Errorf("CONTROL: short: %d %v", n, err)
	}

	key = unhex(t, "2b7e151628aed2a6abf7158809cf4f3c")
	nist := unhex(t, "6bc1bee22e409f96e93d7e117393172aae2d8a571e03ac9c9eb76fac45af8e5130c81c46a35ce411e5fbc1191a0a52eff69f2445df4f9b17ad2b417be66c3710")
	n, err = k.CBCEncrypt(key, unhex(t, "000102030405060708090a0b0c0d0e0f"), nist, out)
	if err != nil || n != 80 || hex.EncodeToString(out[:64]) != "7649abac8119b246cee98e9b12e9197d5086cb9b507219ee95db113a917678b273bed6b8e3c1743b7116e69e222295163ff1caa1681fac09120eca307586e1a7" {
		t.Errorf("CBC: %d %x %v", n, out[:64], err)
	}
	for _, l := range []int{0, 1, 15, 16, 17, 100} {
		p := make([]byte, l)
		rand.Read(p)
		iv := make([]byte, 16)
		rand.Read(iv)
		n, _ := k.CBCEncrypt(key, iv, p, out)
		padded := append(bytes.Clone(p), bytes.Repeat([]byte{byte(n - l)}, n-l)...)
		want := make([]byte, n)
		cipher.NewCBCEncrypter(must(aes.NewCipher(key)), iv).CryptBlocks(want, padded)
		if !bytes.Equal(out[:n], want) {
			t.Errorf("CBC against Go's, %d bytes", l)
		}
		back := make([]byte, n)
		if m, err := k.CBCDecrypt(key, iv, out[:n], back); err != nil || !bytes.Equal(back[:m], p) {
			t.Errorf("CBC back, %d bytes: %v", l, err)
		}
	}
	bad := make([]byte, 16)
	k.block.Encrypt(bad, bytes.Repeat([]byte{0x11}, 16))
	if _, err := k.CBCDecrypt(key, make([]byte, 16), bad, out); err != ErrPad {
		t.Errorf("CONTROL: a bad padding: %v", err)
	}

	n, err = k.CTR(key, unhex(t, "f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff"), nist, out)
	if err != nil || hex.EncodeToString(out[:n]) != "874d6191b620e3261bef6864990db6ce9806f66b7970fdff8617187bb9fffdff5ae4df3edbd5d35e5b4f09020db03eab1e031dda2fbe03d1792170a0f3009cee" {
		t.Errorf("CTR: %x %v", out[:n], err)
	}
	iv = unhex(t, "00000000000000000000fffffffffffe") // the counter carries across bytes
	p := make([]byte, 77)
	rand.Read(p)
	k.CTR(key, iv, p, out)
	want := make([]byte, 77)
	cipher.NewCTR(must(aes.NewCipher(key)), iv).XORKeyStream(want, p)
	if !bytes.Equal(out[:77], want) {
		t.Error("CTR against Go's, carrying")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Inflate reads a zlib stream whole; CONTROL: an output too small is ErrShort, never a cut.
func TestInflate(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	text := bytes.Repeat([]byte("a node compressed "), 100)
	w.Write(text)
	w.Close()
	k := NewKit()
	out := make([]byte, 4096)
	for i := 0; i < 2; i++ { // its inflater kept and reset
		if n, err := k.Inflate(z.Bytes(), out); err != nil || !bytes.Equal(out[:n], text) {
			t.Errorf("inflate %d: %d %v", i, n, err)
		}
	}
	if _, err := k.Inflate(z.Bytes(), out[:100]); err != ErrShort {
		t.Errorf("CONTROL: short: %v", err)
	}
	if _, err := k.Inflate([]byte("not zlib"), out); err == nil {
		t.Error("CONTROL: not zlib")
	}
}

type fixed struct{ b []byte }

func (f *fixed) Read(p []byte) (int, error) { return copy(p, f.b), nil }

// XEdDSA as libsignal makes it: with the same 64 random bytes, the same signature as libsignal's
// ecc.CalculateSignature (its randomness fixed through crypto/rand.Reader, which it reads); pinned vectors; each side
// verifies the other's. CONTROLS: another message, another key, a flipped bit do not verify.
func TestXEdDSAAsLibsignal(t *testing.T) {
	k := NewKit()
	priv := arr32(t, "38611d253beea85a12a2dd1fdbb7d5b0a5bc6fad2c3e24bf02ff6e3ad8dc7158")
	var random [64]byte
	for i := range random {
		random[i] = byte(i)
	}
	msg := []byte("\x06\x01device details, our identity, the account key")
	var sig [64]byte
	k.Sign(priv, msg, &random, &sig)
	const pinned = "a8be31dc11074fbf6568d9bc8bb04a2d33bf2e7b5dd70bba11e040e7b7c512980827922c13a7c8e069f9cda617bc6898afbb9ae3aaa0b78674db4b1bb6527107"
	saved := rand.Reader
	rand.Reader = &fixed{random[:]}
	theirs := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(*priv), msg)
	rand.Reader = saved
	if sig != theirs {
		t.Fatalf("not libsignal's signature:\n%x\n%x", sig, theirs)
	}
	if hex.EncodeToString(sig[:]) != pinned { // libsignal v0.2.3's, pinned
		t.Errorf("the pinned vector: %x", sig)
	}
	var pub [32]byte
	Public(&pub, priv)
	if !k.Verify(&pub, msg, &sig) || !ecc.VerifySignature(ecc.NewDjbECPublicKey(pub), msg, sig) {
		t.Error("its signature does not verify")
	}
	for i := 0; i < 30; i++ { // random keys, both directions
		kp, _ := ecc.GenerateKeyPair()
		m := make([]byte, i*7)
		rand.Read(m)
		ls := ecc.CalculateSignature(kp.PrivateKey(), m)
		p := kp.PublicKey().PublicKey()
		if !k.Verify(&p, m, &ls) {
			t.Fatal("libsignal's signature not verified here")
		}
		var r [64]byte
		rand.Read(r[:])
		pk := kp.PrivateKey().Serialize()
		var ours [64]byte
		k.Sign(&pk, m, &r, &ours)
		if !ecc.VerifySignature(kp.PublicKey(), m, ours) {
			t.Fatal("ours not verified by libsignal")
		}
	}
	other := msg[1:]
	var otherPub [32]byte
	Public(&otherPub, arr32(t, "5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb"))
	flipped := sig
	flipped[10] ^= 4
	if k.Verify(&pub, other, &sig) || k.Verify(&otherPub, msg, &sig) || k.Verify(&pub, msg, &flipped) {
		t.Error("CONTROL: a wrong signature verified")
	}
}

// Warm, every primitive allocates nothing a call (the plugin contract's rule; the same AES key again).
// CONTROL: a new AES key each call schedules, so allocates (the count sees it).
func TestPrimitivesAllocateNothing(t *testing.T) {
	k := NewKit()
	key, iv12, iv16 := make([]byte, 32), make([]byte, 12), make([]byte, 16)
	msg, out := make([]byte, 100), make([]byte, 4096)
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(bytes.Repeat([]byte("x"), 1000))
	w.Close()
	priv := arr32(t, "77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
	peer := arr32(t, "de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
	var s32 [32]byte
	var r64, s64 [64]byte
	sealed := make([]byte, 116)
	k.GCMSeal(key, iv12, msg, iv16, sealed)
	cbc := make([]byte, 112)
	k.CBCEncrypt(key, iv16, msg, cbc)
	var pub [32]byte
	Public(&pub, priv)
	k.Sign(priv, msg, &r64, &s64)
	for name, f := range map[string]func(){
		"hmac":    func() { k.HMAC(key, msg, &s32) },
		"hkdf":    func() { k.HKDF(iv16, key, msg, out[:80]) },
		"pbkdf2":  func() { k.PBKDF2(key, iv16, 10, out[:32]) },
		"seal":    func() { k.GCMSeal(key, iv12, msg, iv16, out) },
		"open":    func() { k.GCMOpen(key, iv12, sealed, iv16, out) },
		"cbc":     func() { k.CBCEncrypt(key, iv16, msg, out) },
		"uncbc":   func() { k.CBCDecrypt(key, iv16, cbc, out) },
		"ctr":     func() { k.CTR(key, iv16, msg, out) },
		"inflate": func() { k.Inflate(z.Bytes(), out) },
		"x25519":  func() { X25519(&s32, priv, peer) },
		"sign":    func() { k.Sign(priv, msg, &r64, &s64) },
		"verify":  func() { k.Verify(&pub, msg, &s64) },
	} {
		f()
		if a := testing.AllocsPerRun(20, f); a != 0 {
			t.Errorf("%s: %v allocations a call", name, a)
		}
	}
	keys := [][]byte{make([]byte, 16), make([]byte, 32)}
	i := 0
	if a := testing.AllocsPerRun(20, func() { i++; k.GCMSeal(keys[i%2], iv12, msg, nil, out) }); a == 0 {
		t.Error("CONTROL: a new key each call counted no allocation")
	}
	_ = io.EOF
}
