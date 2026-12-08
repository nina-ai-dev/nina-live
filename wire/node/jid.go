// Copyright (c) 2021 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// Derived from whatsmeow's types/jid.go and binary/encoder.go (go.mau.fi/whatsmeow v0.0.0-20261125185702-10b99a98616e):
// a JID's text form (ParseJID, String) and its binary forms (writeJID, readJIDPair, readADJID, readFBJID,
// readInteropJID), on bytes, without allocating. In nina-live (GPL-3.0) under the MPL-2.0, as NOTICE says.

package node

import "strconv"

// A JID (an address: user, agent, device, server) crosses the boundary as text, as whatsmeow writes it
// (user.agent:device@server, user:device@server, user@server), with two differences so that every form comes back
// as it went: a JID without a user is "@server" (whatsmeow: "server"), and an interop JID's integrator is written
// where an agent would be (user.integrator:device@interop; whatsmeow drops it).

// The servers whose binary forms differ (the format's own, shared by WhatsApp and Messenger).
const (
	srvUser      = "s.whatsapp.net"
	srvLID       = "lid"
	srvHosted    = "hosted"
	srvHostedLID = "hosted.lid"
	srvMessenger = "msgr"
	srvInterop   = "interop"
)

// The same as bytes (an AD JID's server, read back).
var bUser, bLID, bHosted, bHostedLID = []byte(srvUser), []byte(srvLID), []byte(srvHosted), []byte(srvHostedLID)

// The agent byte of an AD JID that names a domain (whatsmeow's WhatsAppDomain, LIDDomain, HostedDomain, HostedLIDDomain).
const (
	domUser      = 0
	domLID       = 1
	domHosted    = 128
	domHostedLID = 129
)

type jid struct {
	user, server []byte
	agent        uint8  // raw agent (an AD JID whose agent names no domain)
	device       uint16 //
	integrator   uint16 // an interop JID's
}

// parseJID reads user[.agent][:device]@server (an interop JID's integrator where the agent is). ok false: not one
// (no single '@', numbers that are not numbers, an empty server).
func parseJID(s []byte) (j jid, ok bool) {
	at := -1
	for i, c := range s {
		if c == '@' {
			if at >= 0 {
				return j, false
			}
			at = i
		}
	}
	if at < 0 || at == len(s)-1 {
		return j, false
	}
	j.user, j.server = s[:at], s[at+1:]
	u := j.user
	dot, colon := -1, -1
	for i, c := range u {
		switch c {
		case '.':
			if dot >= 0 || colon >= 0 {
				return j, false
			}
			dot = i
		case ':':
			if colon >= 0 {
				return j, false
			}
			colon = i
		}
	}
	end := len(u)
	if colon >= 0 {
		d, ok := number(u[colon+1:], 65535)
		if !ok {
			return j, false
		}
		j.device, end = uint16(d), colon
	}
	if dot >= 0 {
		a, ok := number(u[dot+1:end], 65535)
		if !ok {
			return j, false
		}
		if string(j.server) == srvInterop {
			j.integrator = uint16(a)
		} else if a > 255 {
			return j, false
		} else {
			j.agent = uint8(a)
		}
		end = dot
	}
	j.user = u[:end]
	return j, true
}

// number: decimal digits, at most max.
func number(b []byte, max int) (int, bool) {
	if len(b) == 0 || len(b) > 5 {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, n <= max
}

// appendJID writes j as text (whatsmeow's String, with the two differences above).
func appendJID(b []byte, j jid) []byte {
	b = append(b, j.user...)
	switch {
	case string(j.server) == srvInterop && j.integrator > 0:
		b = append(b, '.')
		b = strconv.AppendUint(b, uint64(j.integrator), 10)
		b = append(b, ':')
		b = strconv.AppendUint(b, uint64(j.device), 10)
	case j.agent > 0:
		b = append(b, '.')
		b = strconv.AppendUint(b, uint64(j.agent), 10)
		b = append(b, ':')
		b = strconv.AppendUint(b, uint64(j.device), 10)
	case j.device > 0:
		b = append(b, ':')
		b = strconv.AppendUint(b, uint64(j.device), 10)
	}
	b = append(b, '@')
	return append(b, j.server...)
}

// The binary forms of a JID (whatsmeow's writeJID).
const (
	formPair = iota
	formAD
	formFB
	formInterop
)

// actualAgent is the agent byte an AD JID is written with (whatsmeow's ActualAgent).
func actualAgent(j jid) uint8 {
	switch string(j.server) {
	case srvUser:
		return domUser
	case srvLID:
		return domLID
	case srvHosted:
		return domHosted
	case srvHostedLID:
		return domHostedLID
	}
	return j.agent
}

// form is the binary form j is written in, and the JID that form reads back as (what a decoder makes of it).
func form(j jid) (int, jid) {
	s := string(j.server)
	switch {
	case (s == srvUser || s == srvLID) && j.device > 0 || s == srvHosted || s == srvHostedLID:
		return formAD, adJID(j.user, actualAgent(j), uint8(j.device))
	case s == srvMessenger:
		return formFB, jid{user: j.user, device: j.device, server: j.server}
	case s == srvInterop:
		return formInterop, jid{user: j.user, device: j.device, integrator: j.integrator, server: j.server}
	}
	return formPair, jid{user: j.user, server: j.server}
}

// adJID reads an AD JID's parts (whatsmeow's NewADJID): its agent names its server, or is a raw agent.
func adJID(user []byte, agent, device uint8) jid {
	j := jid{user: user, device: uint16(device)}
	switch agent {
	case domLID:
		j.server = bLID
	case domHosted:
		j.server = bHosted
	case domHostedLID:
		j.server = bHostedLID
	case domUser:
		j.server = bUser
	default:
		j.server, j.agent = bUser, agent
	}
	return j
}
