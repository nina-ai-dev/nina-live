package main

// Asynchronous requests and a channel's messages, as a channel module uses them (../../async.go): http_start a long
// poll and go on answering; its end comes to nina_recv (kind 5 an answer, 6 a failure, 4 refused); chat_in a message.

import "strconv"

//go:wasmimport nina http_start
func hostHTTPStart(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina http_cancel
func hostHTTPCancel(id uint32) int32

//go:wasmimport nina chat_in
func hostChatIn(p, n, outP, outCap uint32) int32

var (
	reqs      [8]uint32 // its requests under way (ids)
	reqEvents []byte    // their ends, a line each: "id kind first bytes"
	reqEnds   int
	quiet     bool // count their ends only (the allocation test)
)

func isReq(id uint32) bool {
	for _, r := range reqs {
		if r == id && id != 0 {
			return true
		}
	}
	return false
}

func reqEvent(id, kind uint32, p []byte) uint64 {
	reqEnds++
	if quiet {
		return answer(out[:0])
	}
	for i, r := range reqs {
		if r == id {
			reqs[i] = 0
		}
	}
	if len(reqEvents) < 16<<10 {
		reqEvents = strconv.AppendInt(reqEvents, int64(id), 10)
		reqEvents = append(reqEvents, ' ')
		reqEvents = strconv.AppendInt(reqEvents, int64(kind), 10)
		reqEvents = append(reqEvents, ' ')
		reqEvents = append(reqEvents, p[:min(len(p), 80)]...)
		reqEvents = append(reqEvents, '\n')
	}
	return answer(out[:0])
}

func asyncTool(name string, args []byte) uint64 {
	switch name {
	case "start": // {"url", "wait"}: a GET, its Nina-Timeout wait seconds
		req := append(append(in[:0:0], "GET "...), arg(args, "url")...)
		req = append(req, "\nX-From: the guest"...)
		if w := arg(args, "wait"); len(w) > 0 {
			req = append(append(req, "\nNina-Timeout: "...), w...)
		}
		req = append(req, "\n\n"...)
		n := hostHTTPStart(ptr(req), uint32(len(req)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail(string(out[:-n]))
		}
		for i, r := range reqs {
			if r == 0 {
				reqs[i] = uint32(n)
				break
			}
		}
		return answer(strconv.AppendInt(out[:0], int64(n), 10))
	case "cancel":
		id, _ := strconv.Atoi(string(arg(args, "id")))
		return answer(strconv.AppendInt(out[:0], int64(hostHTTPCancel(uint32(id))), 10))
	case "ended":
		return answer(append(out[:0], reqEvents...))
	case "ends": // from now on its ends are counted only
		quiet = true
		return answer(strconv.AppendInt(out[:0], int64(reqEnds), 10))
	case "chat":
		msg := append(in[:0:0], arg(args, "msg")...)
		n := hostChatIn(ptr(msg), uint32(len(msg)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail(string(out[:-n]))
		}
		return answer(out[:n])
	}
	return fail("no tool " + name)
}
