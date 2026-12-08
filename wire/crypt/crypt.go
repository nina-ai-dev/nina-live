// Package crypt holds the primitives of Nina's messaging layer (docs/design/messaging-layer.md): what a channel's
// pairing, Noise channel and Signal sessions are built of, for her Go and, through wasmplug's facilities, for a
// module. X25519 (RFC 7748), XEdDSA signatures as libsignal makes them (Curve25519 keys signing as Ed25519), HKDF and
// PBKDF2 over HMAC-SHA256, AES-GCM with additional data, AES-CBC (PKCS#7), AES-CTR, zlib inflate.
//
// A Kit is made once (per plugin, per socket) and used by one caller at a time: its hashes, its last AES key's
// schedule and its inflater are kept, so a call allocates nothing once warm (a new AES key schedules once; the same
// key again allocates nothing). Nothing here is WhatsApp's: the pairing code's base32, its iteration count and its
// labels are the caller's parameters.
package crypt

import (
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"hash"
	"hash/adler32"
	"io"
	"strconv"

	"filippo.io/edwards25519"
	"filippo.io/edwards25519/field"
)

// Kit is one caller's reusable state (not safe for two callers at once).
type Kit struct {
	in, out hash.Hash // HMAC-SHA256's two digests
	s512    hash.Hash
	ipad    [64]byte
	opad    [64]byte
	t       [32]byte // HKDF's and PBKDF2's running block
	u       [32]byte
	ctr     [4]byte // HKDF's and PBKDF2's block counter
	inner   [32]byte
	kb      [32]byte
	prk     [32]byte
	h       [64]byte // SHA-512 sums
	enc     [32]byte
	blk     [16]byte // AES blocks
	prev    [16]byte
	cur     [16]byte
	one     [1]byte

	key   [32]byte // the AES key whose schedule is kept
	keyN  int
	block cipher.Block
	gcm   cipher.AEAD

	zr  io.ReadCloser // the inflater, reset per call
	src bytes.Reader
}

// NewKit makes a kit.
func NewKit() *Kit {
	return &Kit{in: sha256.New(), out: sha256.New(), s512: sha512.New()}
}

var (
	ErrShort  = errors.New("the output is too small")
	ErrKey    = errors.New("an AES key is 16, 24 or 32 bytes")
	ErrOpen   = errors.New("it does not authenticate")
	ErrPad    = errors.New("its padding is wrong")
	ErrLength = errors.New("its length is not a whole number of blocks")
	ErrZero   = errors.New("a low-order point: the shared secret is zero")
)

// --- HMAC, HKDF, PBKDF2 (SHA-256) ---

// hmacKey prepares HMAC-SHA256 with key: inner and outer pads, the inner digest started.
func (k *Kit) hmacKey(key []byte) {
	if len(key) > 64 {
		k.in.Reset()
		k.in.Write(key)
		key = k.in.Sum(k.kb[:0])
	}
	for i := range k.ipad {
		var c byte
		if i < len(key) {
			c = key[i]
		}
		k.ipad[i], k.opad[i] = c^0x36, c^0x5c
	}
	k.in.Reset()
	k.in.Write(k.ipad[:])
}

// hmacSum ends the inner digest and writes the MAC into out (32 bytes).
func (k *Kit) hmacSum(out *[32]byte) {
	k.in.Sum(k.inner[:0])
	k.out.Reset()
	k.out.Write(k.opad[:])
	k.out.Write(k.inner[:])
	k.out.Sum(out[:0])
}

// HMAC writes HMAC-SHA256(key, msg) into out.
func (k *Kit) HMAC(key, msg []byte, out *[32]byte) {
	k.hmacKey(key)
	k.in.Write(msg)
	k.hmacSum(out)
}

// HKDF fills out with HKDF-SHA256 (RFC 5869) of ikm with salt and info; out is at most 255×32 bytes.
func (k *Kit) HKDF(salt, ikm, info, out []byte) error {
	if len(out) > 255*32 {
		return errors.New("hkdf: at most 8160 bytes")
	}
	if len(salt) == 0 {
		salt = zeros[:]
	}
	k.HMAC(salt, ikm, &k.prk)
	n := 0
	for i := byte(1); n < len(out); i++ {
		k.hmacKey(k.prk[:])
		if i > 1 {
			k.in.Write(k.t[:])
		}
		k.in.Write(info)
		k.ctr[0] = i
		k.in.Write(k.ctr[:1])
		k.hmacSum(&k.t)
		n += copy(out[n:], k.t[:])
	}
	return nil
}

// PBKDF2 fills out with PBKDF2-HMAC-SHA256 (RFC 8018) of pass with salt and iterations.
func (k *Kit) PBKDF2(pass, salt []byte, iterations int, out []byte) error {
	if iterations < 1 || iterations > 10_000_000 {
		return errors.New("pbkdf2: 1 to 10,000,000 iterations")
	}
	n := 0
	for i := uint32(1); n < len(out); i++ {
		k.hmacKey(pass)
		k.in.Write(salt)
		k.ctr = [4]byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)}
		k.in.Write(k.ctr[:])
		k.hmacSum(&k.u)
		k.t = k.u
		for j := 1; j < iterations; j++ {
			k.hmacKey(pass)
			k.in.Write(k.u[:])
			k.hmacSum(&k.u)
			for x := range k.t {
				k.t[x] ^= k.u[x]
			}
		}
		n += copy(out[n:], k.t[:])
	}
	return nil
}

// --- AES ---

// aesKey schedules key (kept for the next call with the same key).
func (k *Kit) aesKey(key []byte) error {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return ErrKey
	}
	if k.block != nil && k.keyN == len(key) && bytes.Equal(k.key[:k.keyN], key) {
		return nil
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	k.block, k.gcm, k.keyN = b, nil, copy(k.key[:], key)
	return nil
}

func (k *Kit) aead(key, nonce []byte) (cipher.AEAD, error) {
	if err := k.aesKey(key); err != nil {
		return nil, err
	}
	if k.gcm == nil {
		g, err := cipher.NewGCM(k.block)
		if err != nil {
			return nil, err
		}
		k.gcm = g
	}
	if len(nonce) != k.gcm.NonceSize() {
		return nil, errors.New("aes-gcm: a nonce of 12 bytes")
	}
	return k.gcm, nil
}

// GCMSeal writes AES-GCM(key, nonce, plain, ad) (the ciphertext and its 16-byte tag) into out: its length.
func (k *Kit) GCMSeal(key, nonce, plain, ad, out []byte) (int, error) {
	g, err := k.aead(key, nonce)
	if err != nil {
		return 0, err
	}
	if len(out) < len(plain)+g.Overhead() {
		return len(plain) + g.Overhead(), ErrShort
	}
	return len(g.Seal(out[:0], nonce, plain, ad)), nil
}

// GCMOpen writes the plaintext of sealed into out: its length (ErrOpen when it does not authenticate).
func (k *Kit) GCMOpen(key, nonce, sealed, ad, out []byte) (int, error) {
	g, err := k.aead(key, nonce)
	if err != nil {
		return 0, err
	}
	if len(sealed) < g.Overhead() {
		return 0, ErrOpen
	}
	if len(out) < len(sealed)-g.Overhead() {
		return len(sealed) - g.Overhead(), ErrShort
	}
	b, err := g.Open(out[:0], nonce, sealed, ad)
	if err != nil {
		return 0, ErrOpen
	}
	return len(b), nil
}

// CBCEncrypt writes AES-CBC(key, iv) of plain padded by PKCS#7 into out: its length.
func (k *Kit) CBCEncrypt(key, iv, plain, out []byte) (int, error) {
	if err := k.aesKey(key); err != nil {
		return 0, err
	}
	if len(iv) != aes.BlockSize {
		return 0, errors.New("aes-cbc: an iv of 16 bytes")
	}
	n := (len(plain)/aes.BlockSize + 1) * aes.BlockSize
	if len(out) < n {
		return n, ErrShort
	}
	pad := byte(n - len(plain))
	copy(k.prev[:], iv)
	for at := 0; at < n; at += aes.BlockSize {
		for i := range k.blk {
			if at+i < len(plain) {
				k.blk[i] = plain[at+i]
			} else {
				k.blk[i] = pad
			}
		}
		subtle.XORBytes(k.blk[:], k.blk[:], k.prev[:])
		k.block.Encrypt(out[at:at+aes.BlockSize], k.blk[:])
		copy(k.prev[:], out[at:at+aes.BlockSize])
	}
	return n, nil
}

// CBCDecrypt writes the plaintext of AES-CBC(key, iv) sealed, its PKCS#7 padding removed, into out: its length.
func (k *Kit) CBCDecrypt(key, iv, sealed, out []byte) (int, error) {
	if err := k.aesKey(key); err != nil {
		return 0, err
	}
	if len(iv) != aes.BlockSize {
		return 0, errors.New("aes-cbc: an iv of 16 bytes")
	}
	if len(sealed) == 0 || len(sealed)%aes.BlockSize != 0 {
		return 0, ErrLength
	}
	if len(out) < len(sealed) {
		return len(sealed), ErrShort
	}
	copy(k.prev[:], iv)
	for at := 0; at < len(sealed); at += aes.BlockSize {
		copy(k.cur[:], sealed[at:at+aes.BlockSize]) // sealed and out may be the same memory
		k.block.Decrypt(out[at:at+aes.BlockSize], k.cur[:])
		subtle.XORBytes(out[at:at+aes.BlockSize], out[at:at+aes.BlockSize], k.prev[:])
		k.prev = k.cur
	}
	pad := int(out[len(sealed)-1])
	if pad == 0 || pad > aes.BlockSize {
		return 0, ErrPad
	}
	for _, c := range out[len(sealed)-pad : len(sealed)] {
		if int(c) != pad {
			return 0, ErrPad
		}
	}
	return len(sealed) - pad, nil
}

// CTR writes AES-CTR(key, iv) of in into out (the same both ways): its length. The counter is the whole 16-byte
// block, big-endian, as Go's cipher.NewCTR counts.
func (k *Kit) CTR(key, iv, in, out []byte) (int, error) {
	if err := k.aesKey(key); err != nil {
		return 0, err
	}
	if len(iv) != aes.BlockSize {
		return 0, errors.New("aes-ctr: an iv of 16 bytes")
	}
	if len(out) < len(in) {
		return len(in), ErrShort
	}
	copy(k.prev[:], iv) // the counter
	for at := 0; at < len(in); at += aes.BlockSize {
		k.block.Encrypt(k.blk[:], k.prev[:])
		end := min(at+aes.BlockSize, len(in))
		subtle.XORBytes(out[at:end], in[at:end], k.blk[:end-at])
		for i := aes.BlockSize - 1; i >= 0; i-- {
			if k.prev[i]++; k.prev[i] != 0 {
				break
			}
		}
	}
	return len(in), nil
}

// --- zlib ---

// Inflate writes the zlib stream in (RFC 1950), decompressed, into out: its length (ErrShort when it does not fit:
// never cut). Its header and Adler-32 are checked here and the deflate stream read by a kept flate reader (zlib's own
// reader allocates its checksum at each reset).
func (k *Kit) Inflate(in, out []byte) (int, error) {
	if len(in) < 6 || in[0]&0x0f != 8 || (uint16(in[0])<<8|uint16(in[1]))%31 != 0 || in[1]&0x20 != 0 {
		return 0, errors.New("inflate: not a zlib stream (or one with a preset dictionary)")
	}
	k.src.Reset(in[2:])
	if k.zr == nil {
		k.zr = flate.NewReader(&k.src)
	} else if err := k.zr.(flate.Resetter).Reset(&k.src, nil); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(k.zr, out)
	switch err {
	case io.ErrUnexpectedEOF, io.EOF:
	case nil:
		if m, _ := k.zr.Read(k.one[:]); m > 0 {
			return 0, ErrShort
		}
	default:
		return 0, errors.New("inflate: " + err.Error())
	}
	sum := k.ctr[:]
	if _, err := io.ReadFull(&k.src, sum); err != nil ||
		uint32(sum[0])<<24|uint32(sum[1])<<16|uint32(sum[2])<<8|uint32(sum[3]) != adler32.Checksum(out[:n]) {
		return 0, errors.New("inflate: its checksum is wrong")
	}
	return n, nil
}

// --- Curve25519 ---

var zeros [32]byte

// basepoint is Curve25519's u = 9.
var basepoint = [32]byte{9}

// X25519 writes the X25519 function of scalar and point (RFC 7748) into dst; ErrZero for a low-order point.
func X25519(dst, scalar, point *[32]byte) error {
	var e [32]byte
	copy(e[:], scalar[:])
	e[0] &= 248
	e[31] &= 127
	e[31] |= 64
	var x1, x2, z2, x3, z3, tmp0, tmp1 field.Element
	x1.SetBytes(point[:]) // its top bit ignored, as RFC 7748 asks
	x2.One()
	x3.Set(&x1)
	z3.One()
	swap := 0
	for pos := 254; pos >= 0; pos-- {
		b := int(e[pos/8]>>uint(pos&7)) & 1
		swap ^= b
		x2.Swap(&x3, swap)
		z2.Swap(&z3, swap)
		swap = b
		tmp0.Subtract(&x3, &z3)
		tmp1.Subtract(&x2, &z2)
		x2.Add(&x2, &z2)
		z2.Add(&x3, &z3)
		z3.Multiply(&tmp0, &x2)
		z2.Multiply(&z2, &tmp1)
		tmp0.Square(&tmp1)
		tmp1.Square(&x2)
		x3.Add(&z3, &z2)
		z2.Subtract(&z3, &z2)
		x2.Multiply(&tmp1, &tmp0)
		tmp1.Subtract(&tmp1, &tmp0)
		z2.Square(&z2)
		z3.Mult32(&tmp1, 121666)
		x3.Square(&x3)
		tmp0.Add(&tmp0, &z3)
		z3.Multiply(&x1, &z2)
		z2.Multiply(&tmp1, &tmp0)
	}
	x2.Swap(&x3, swap)
	z2.Swap(&z3, swap)
	z2.Invert(&z2)
	x2.Multiply(&x2, &z2)
	var out [32]byte
	copy(out[:], x2.Bytes())
	var zero [32]byte
	if subtle.ConstantTimeCompare(out[:], zero[:]) == 1 {
		return ErrZero
	}
	*dst = out
	return nil
}

// Public writes priv's public key (X25519 with the base point) into pub.
func Public(pub, priv *[32]byte) {
	X25519(pub, priv, &basepoint) // the base point is never low order
}

// Clamp makes 32 random bytes a Curve25519 private key (as libsignal keeps them: clamped).
func Clamp(priv *[32]byte) {
	priv[0] &= 248
	priv[31] &= 127
	priv[31] |= 64
}

// --- XEdDSA (libsignal's Curve25519 signatures) ---

var diversifier = [32]byte{0xFE, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}

// Sign writes the signature of msg by the Curve25519 private key priv into sig, with random's 64 bytes (fresh for
// each signature), exactly as libsignal's ecc.CalculateSignature: the Ed25519 key of the clamped scalar, its sign bit
// carried in the signature's last byte.
func (k *Kit) Sign(priv *[32]byte, msg []byte, random *[64]byte, sig *[64]byte) {
	var a edwards25519.Scalar
	a.SetBytesWithClamping(priv[:])
	var A edwards25519.Point
	A.ScalarBaseMult(&a)
	pub := &k.kb
	copy(pub[:], A.Bytes())

	k.s512.Reset()
	k.s512.Write(diversifier[:])
	k.s512.Write(priv[:])
	k.s512.Write(msg)
	k.s512.Write(random[:])
	k.s512.Sum(k.h[:0])
	var r edwards25519.Scalar
	r.SetUniformBytes(k.h[:])
	var R edwards25519.Point
	R.ScalarBaseMult(&r)
	copy(k.enc[:], R.Bytes())

	k.s512.Reset()
	k.s512.Write(k.enc[:])
	k.s512.Write(pub[:])
	k.s512.Write(msg)
	k.s512.Sum(k.h[:0])
	var c, s edwards25519.Scalar
	c.SetUniformBytes(k.h[:])
	s.MultiplyAdd(&c, &a, &r)
	copy(sig[:32], k.enc[:])
	copy(sig[32:], s.Bytes())
	sig[63] |= pub[31] & 0x80
}

// Verify: sig is pub's signature of msg (libsignal's ecc.VerifySignature: the Montgomery key's Edwards form, its
// sign bit from the signature, then Ed25519's check).
func (k *Kit) Verify(pub *[32]byte, msg []byte, sig *[64]byte) bool {
	var u, one, um, up, y field.Element
	var p [32]byte = *pub
	p[31] &= 0x7F
	if _, err := u.SetBytes(p[:]); err != nil {
		return false
	}
	one.One()
	um.Subtract(&u, &one)
	up.Add(&u, &one)
	up.Invert(&up)
	y.Multiply(&um, &up)
	ed := &k.enc
	copy(ed[:], y.Bytes())
	ed[31] |= sig[63] & 0x80
	var S [32]byte
	copy(S[:], sig[32:])
	S[31] &= 0x7F

	var A edwards25519.Point
	if _, err := A.SetBytes(ed[:]); err != nil {
		return false
	}
	var s edwards25519.Scalar
	if _, err := s.SetCanonicalBytes(S[:]); err != nil {
		return false
	}
	k.s512.Reset()
	k.s512.Write(sig[:32])
	k.s512.Write(ed[:])
	k.s512.Write(msg)
	k.s512.Sum(k.h[:0])
	var c edwards25519.Scalar
	c.SetUniformBytes(k.h[:])
	var minusA, R edwards25519.Point
	minusA.Negate(&A)
	R.VarTimeDoubleScalarBaseMult(&c, &minusA, &s)
	return subtle.ConstantTimeCompare(R.Bytes(), sig[:32]) == 1
}

// Need is the reason a too-small output gives: "needs N bytes" (the contract's words).
func Need(n int) string { return "needs " + strconv.Itoa(n) + " bytes" }
