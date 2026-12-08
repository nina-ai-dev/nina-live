package main

// The messaging layer's facilities, as a module uses them (../../wire.go): the primitives, held keys, its store,
// and the companion's side of linking by phone-number code (whatsmeow's pair-code.go), done with Nina's facilities
// only.

import (
	"encoding/hex"
	"strconv"
)

var (
	k32, iv12, iv16 [32]byte
	msg             [100]byte
	sealed          [256]byte
	buf             [4096]byte
	sig             [64]byte
	pub, peer, dh   [32]byte
	// a zlib stream of "a node compressed " ×4
	zlibbed, _ = hex.DecodeString("789c4b54c8cb4f495548cecf2d284a2d2e4e4d5148244b0400c21d1a71")
)

func b(x []byte) (uint32, uint32) { return ptr(x), uint32(len(x)) }

func call3(f func(a, b, c, d, e, f, g, h uint32) int32, x, y, z, o []byte) int32 {
	a, an := b(x)
	c, cn := b(y)
	d, dn := b(z)
	e, en := b(o)
	return f(a, an, c, cn, d, dn, e, en)
}

func fromHex(args []byte, path string) []byte {
	v, _ := hex.DecodeString(string(arg(args, path)))
	return v
}

// prims: one call of each primitive and held key, writing nothing it allocates (the allocation count's tool).
func prims() uint64 {
	if n := call3(hostHKDF, iv16[:], k32[:], msg[:10], buf[:80]); n != 80 {
		return fail("hkdf")
	}
	pp, pn := b(k32[:])
	sp, sn := b(iv16[:])
	op, on := b(buf[:32])
	if n := hostPBKDF2(pp, pn, sp, sn, 3, op, on); n != 32 {
		return fail("pbkdf2")
	}
	kp, kn := b(k32[:])
	np, nn := b(iv12[:12])
	mp, mn := b(msg[:])
	ap, an := b(iv16[:])
	sdp, sdn := b(sealed[:])
	n := hostSealAD(kp, kn, np, nn, mp, mn, ap, an, sdp, sdn)
	if n != 116 {
		return fail("seal_ad")
	}
	bp, bn := b(buf[:])
	if m := hostOpenAD(kp, kn, np, nn, sdp, uint32(n), ap, an, bp, bn); m != 100 {
		return fail("open_ad")
	}
	if n := call3(hostCBCEnc, k32[:], iv16[:16], msg[:], sealed[:]); n != 112 {
		return fail("cbc")
	}
	if n := call3(hostCBCDec, k32[:], iv16[:16], sealed[:112], buf[:]); n != 100 {
		return fail("uncbc")
	}
	if n := call3(hostCTR, k32[:], iv16[:16], msg[:], buf[:]); n != 100 {
		return fail("ctr")
	}
	zp, zn := b(zlibbed)
	if n := hostInflate(zp, zn, bp, bn); n != 72 {
		return fail("inflate")
	}
	np2, nn2 := str("noise")
	if n := hostKeyPublic(np2, nn2, ptr(pub[:]), 32); n != 32 {
		return fail("key_public")
	}
	if n := hostX25519(np2, nn2, ptr(peer[:]), 32, ptr(dh[:]), 32); n != 32 {
		return fail("x25519")
	}
	if n := hostSign(np2, nn2, mp, mn, ptr(sig[:]), 64); n != 64 {
		return fail("sign")
	}
	if hostVerify(ptr(pub[:]), 32, mp, mn, ptr(sig[:]), 64) != 1 {
		return fail("verify")
	}
	return answer(out[:0])
}

func hx(o []byte, x []byte) []byte { return hex.AppendEncode(o, x) }

func wire(name string, args []byte) uint64 {
	switch name {
	case "prims":
		return prims()
	case "keys": // make "noise" and a peer for prims; and the controls
		np, nn := str("noise")
		if hostKeyNew(np, nn, ptr(pub[:]), 32) != 32 {
			return fail("key_new")
		}
		rp, rn := str("peer")
		hostKeyNew(rp, rn, ptr(peer[:]), 32)
		o := hx(out[:0], pub[:])
		for _, bad := range []string{"signal.identity", "Bad/Name"} {
			bp, bn := str(bad)
			n := hostKeyNew(bp, bn, ptr(scratch[:]), uint32(len(scratch)))
			o = append(o, ' ')
			o = append(o, scratch[:-n]...)
		}
		sp, sn := str("signal.identity")
		o = append(o, ' ')
		o = strconv.AppendInt(o, int64(hostKeyDel(sp, sn)), 10)
		return answer(o)
	case "kats": // known answers through her facilities
		o := out[:0]
		salt, ikm, info := fromHex(args, "salt"), fromHex(args, "ikm"), fromHex(args, "info")
		n := call3(hostHKDF, salt, ikm, info, scratch[:42])
		o = hx(o, scratch[:n])
		pass, s2 := []byte("passwd"), []byte("salt")
		pp, pn := b(pass)
		sp, sn := b(s2)
		n = hostPBKDF2(pp, pn, sp, sn, 1, ptr(scratch[:]), 64)
		o = hx(append(o, ' '), scratch[:n])
		key, nonce, plain, ad := fromHex(args, "gk"), fromHex(args, "gn"), fromHex(args, "gp"), fromHex(args, "ga")
		kp, kn := b(key)
		np, nn := b(nonce)
		mp, mn := b(plain)
		ap, an := b(ad)
		n = hostSealAD(kp, kn, np, nn, mp, mn, ap, an, ptr(scratch[:]), uint32(len(scratch)))
		o = hx(append(o, ' '), scratch[:n])
		n = hostSealAD(kp, kn, np, nn, mp, mn, ap, an, ptr(scratch[:]), 10) // too small: its size, never cut
		o = append(append(o, ' '), scratch[:-n]...)
		return answer(o)
	case "pair_hello":
		return pairHello(args)
	case "pair_finish":
		return pairFinish(args)
	case "kv":
		return kvTool(args)
	}
	return fail("no tool " + name)
}

var pairSalt, pairIV [32]byte

// pairHello: the companion's first step of linking by code: an ephemeral key held by Nina, its public half wrapped
// with the code (PBKDF2-SHA256, 2<<16 iterations; AES-CTR): salt(32) iv(16) wrapped(32), as hex.
func pairHello(args []byte) uint64 {
	code := append([]byte(nil), arg(args, "code")...)
	np, nn := str("pair")
	if hostKeyNew(np, nn, ptr(pub[:]), 32) != 32 {
		return fail("key_new")
	}
	hostRandom(ptr(pairSalt[:]), 32)
	hostRandom(ptr(pairIV[:]), 16)
	cp, cn := b(code)
	sp, sn := b(pairSalt[:])
	if hostPBKDF2(cp, cn, sp, sn, 2<<16, ptr(k32[:]), 32) != 32 {
		return fail("pbkdf2")
	}
	var wrapped [32]byte
	if call3(hostCTR, k32[:], pairIV[:16], pub[:], wrapped[:]) != 32 {
		return fail("ctr")
	}
	o := hx(out[:0], pairSalt[:])
	o = hx(o, pairIV[:16])
	return answer(hx(o, wrapped[:]))
}

// pairFinish: the phone's wrapped ephemeral key unwrapped with the code, the key bundle sealed, the ADV secret
// derived, the ephemeral key forgotten: "bundle advsecret" as hex.
func pairFinish(args []byte) uint64 {
	code := append([]byte(nil), arg(args, "code")...)
	wrappedPrimary := fromHex(args, "wrapped")
	primaryID := fromHex(args, "identity")
	if len(wrappedPrimary) < 80 || len(primaryID) != 32 {
		return fail("bad arguments")
	}
	cp, cn := b(code)
	sp, sn := b(wrappedPrimary[:32])
	if hostPBKDF2(cp, cn, sp, sn, 2<<16, ptr(k32[:]), 32) != 32 {
		return fail("pbkdf2")
	}
	var primaryEph, ephShared, idShared, myID [32]byte
	call3(hostCTR, k32[:], wrappedPrimary[32:48], wrappedPrimary[48:80], primaryEph[:])
	np, nn := str("pair")
	if hostX25519(np, nn, ptr(primaryEph[:]), 32, ptr(ephShared[:]), 32) != 32 {
		return fail("x25519 pair")
	}
	var advRandom, kbSalt [32]byte
	var kbNonce [12]byte
	hostRandom(ptr(advRandom[:]), 32)
	hostRandom(ptr(kbSalt[:]), 32)
	hostRandom(ptr(kbNonce[:]), 12)
	var kbKey [32]byte
	call3(hostHKDF, kbSalt[:], ephShared[:], []byte("link_code_pairing_key_bundle_encryption_key"), kbKey[:]) // salt, ikm
	ip, in := str("signal.identity")
	if hostKeyPublic(ip, in, ptr(myID[:]), 32) != 32 {
		return fail("key_public signal.identity")
	}
	plain := append(append(append([]byte(nil), myID[:]...), primaryID...), advRandom[:]...)
	kp, kn := b(kbKey[:])
	nP, nN := b(kbNonce[:])
	mp, mn := b(plain)
	n := hostSealAD(kp, kn, nP, nN, mp, mn, 0, 0, ptr(sealed[:]), uint32(len(sealed)))
	if n < 0 {
		return fail("seal")
	}
	if hostX25519(ip, in, ptr(primaryID), 32, ptr(idShared[:]), 32) != 32 {
		return fail("x25519 identity")
	}
	var adv [32]byte
	input := append(append(append([]byte(nil), ephShared[:]...), idShared[:]...), advRandom[:]...)
	call3(hostHKDF, nil, input, []byte("adv_secret"), adv[:])
	if hostKeyDel(np, nn) != 0 {
		return fail("key_del")
	}
	o := hx(out[:0], kbSalt[:])
	o = hx(o, kbNonce[:])
	o = hx(o, sealed[:n])
	o = append(o, ' ')
	return answer(hx(o, adv[:]))
}

// kvTool: {"op": "set"|"get"|"del"|"scan", "key", "value", "prefix", "from", "flags", "cap"}.
func kvTool(args []byte) uint64 {
	op := string(arg(args, "op"))
	key := append([]byte(nil), arg(args, "key")...)
	kp, kn := b(key)
	switch op {
	case "set":
		v := append([]byte(nil), arg(args, "value")...)
		if n, _ := strconv.Atoi(string(arg(args, "size"))); n > 0 {
			v = make([]byte, n)
		}
		vp, vn := b(v)
		return answer(strconv.AppendInt(out[:0], int64(hostKVSet(kp, kn, vp, vn)), 10))
	case "get":
		n := hostKVGet(kp, kn, ptr(scratch[:]), uint32(len(scratch)))
		if n < 0 {
			return fail(string(scratch[:-n]))
		}
		return answer(out[:copy(out[:], scratch[:n])])
	case "del":
		return answer(strconv.AppendInt(out[:0], int64(hostKVDel(kp, kn)), 10))
	case "scan":
		pre := append([]byte(nil), arg(args, "prefix")...)
		from := append([]byte(nil), arg(args, "from")...)
		flags, _ := strconv.Atoi(string(arg(args, "flags")))
		capacity, _ := strconv.Atoi(string(arg(args, "cap")))
		if capacity == 0 {
			capacity = len(scratch)
		}
		pp, pn := b(pre)
		fp, fn := b(from)
		n := hostKVScan(pp, pn, fp, fn, uint32(flags), ptr(scratch[:]), uint32(capacity))
		if n < 0 {
			return fail(string(scratch[:-n]))
		}
		o := out[:0]
		for at := 0; at < int(n); {
			l := int(scratch[at])<<24 | int(scratch[at+1])<<16 | int(scratch[at+2])<<8 | int(scratch[at+3])
			o = append(o, scratch[at+4:at+4+l]...)
			at += 4 + l
			l = int(scratch[at])<<24 | int(scratch[at+1])<<16 | int(scratch[at+2])<<8 | int(scratch[at+3])
			o = append(append(o, '='), scratch[at+4:at+4+l]...)
			o = append(o, ' ')
			at += 4 + l
		}
		return answer(o)
	}
	return fail("kv: no op " + op)
}
