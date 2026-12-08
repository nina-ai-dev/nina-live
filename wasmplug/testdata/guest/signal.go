package main

// Signal sessions as a module uses them (../../signal.go): its identity and prekeys, a device's bundle, messages
// sealed and opened, group sender keys, an older store imported. The test plays the other device on plain libsignal.

import "strconv"

//go:wasmimport nina signal_identity
func hostSigIdentity(outP, outCap uint32) int32

//go:wasmimport nina signal_prekeys
func hostSigPrekeys(count, outP, outCap uint32) int32

//go:wasmimport nina signal_bundle
func hostSigBundle(aP, aN, jP, jN, outP, outCap uint32) int32

//go:wasmimport nina signal_encrypt
func hostSigEncrypt(aP, aN, pP, pN, outP, outCap uint32) int64

//go:wasmimport nina signal_decrypt
func hostSigDecrypt(aP, aN, typ, sP, sN, outP, outCap uint32) int32

//go:wasmimport nina signal_group_key
func hostSigGroupKey(gP, gN, sP, sN, outP, outCap uint32) int32

//go:wasmimport nina signal_group_process
func hostSigGroupProcess(gP, gN, sP, sN, kP, kN, outP, outCap uint32) int32

//go:wasmimport nina signal_group_encrypt
func hostSigGroupEncrypt(gP, gN, sP, sN, pP, pN, outP, outCap uint32) int32

//go:wasmimport nina signal_group_decrypt
func hostSigGroupDecrypt(gP, gN, sP, sN, cP, cN, outP, outCap uint32) int32

//go:wasmimport nina signal_forget
func hostSigForget(aP, aN, outP, outCap uint32) int32

//go:wasmimport nina signal_import
func hostSigImport(outP, outCap uint32) int32

//go:wasmimport nina signal_reset
func hostSigReset(outP, outCap uint32) int32

var sigOut [64 << 10]byte

func own(args []byte, path string) []byte { return append([]byte{}, arg(args, path)...) }

// sigAnswer: the output as hex (or as text: asText), or "error: " and the reason.
func sigAnswer(n int32, asText bool) uint64 {
	if n < 0 {
		return answer(append(append(out[:0], "error: "...), sigOut[:-n]...))
	}
	if asText {
		return answer(append(out[:0], sigOut[:n]...))
	}
	return answer(hx(out[:0], sigOut[:n]))
}

func sigTool(args []byte) uint64 {
	op := string(own(args, "op"))
	addr, group, sender := own(args, "addr"), own(args, "group"), own(args, "sender")
	data := fromHex(args, "hex")
	o, oc := ptr(sigOut[:]), uint32(len(sigOut))
	switch op {
	case "identity":
		return sigAnswer(hostSigIdentity(o, oc), false)
	case "prekeys":
		c, _ := strconv.Atoi(string(arg(args, "count")))
		return sigAnswer(hostSigPrekeys(uint32(c), o, oc), true)
	case "bundle":
		j := own(args, "json")
		return sigAnswer(hostSigBundle(ptr(addr), uint32(len(addr)), ptr(j), uint32(len(j)), o, oc), true)
	case "encrypt":
		r := hostSigEncrypt(ptr(addr), uint32(len(addr)), ptr(data), uint32(len(data)), o, oc)
		if r < 0 {
			return sigAnswer(int32(r), false)
		}
		b := strconv.AppendInt(out[:0], r>>32, 10)
		return answer(hx(append(b, ' '), sigOut[:uint32(r)]))
	case "decrypt":
		typ, _ := strconv.Atoi(string(arg(args, "type")))
		return sigAnswer(hostSigDecrypt(ptr(addr), uint32(len(addr)), uint32(typ), ptr(data), uint32(len(data)), o, oc), true)
	case "gkey":
		return sigAnswer(hostSigGroupKey(ptr(group), uint32(len(group)), ptr(sender), uint32(len(sender)), o, oc), false)
	case "gprocess":
		return sigAnswer(hostSigGroupProcess(ptr(group), uint32(len(group)), ptr(sender), uint32(len(sender)), ptr(data), uint32(len(data)), o, oc), true)
	case "gencrypt":
		return sigAnswer(hostSigGroupEncrypt(ptr(group), uint32(len(group)), ptr(sender), uint32(len(sender)), ptr(data), uint32(len(data)), o, oc), false)
	case "gdecrypt":
		return sigAnswer(hostSigGroupDecrypt(ptr(group), uint32(len(group)), ptr(sender), uint32(len(sender)), ptr(data), uint32(len(data)), o, oc), true)
	case "forget":
		return sigAnswer(hostSigForget(ptr(addr), uint32(len(addr)), o, oc), true)
	case "reset":
		return sigAnswer(hostSigReset(o, oc), true)
	case "import":
		n := hostSigImport(o, oc)
		if n < 0 {
			return sigAnswer(n, true)
		}
		return answer(strconv.AppendInt(out[:0], int64(n), 10))
	}
	return fail("no op " + op)
}
