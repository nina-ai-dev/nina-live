package crypt

import (
	"errors"
	"hash/adler32"
)

// An inflater (RFC 1951) that allocates nothing: compress/flate builds its long codes' tables anew for each block it
// reads, so a compressed frame cost a few allocations a call. This one decodes a whole stream held in memory, after
// Mark Adler's puff (zlib's contrib/puff): canonical Huffman tables in fixed arrays, the output in the transcoder's
// buffer (grown only past its largest frame yet, up to its limit). Frames are small; it is fast enough.

var errInflate = errors.New("inflate: not a deflate stream")

// ErrInflated: a stream inflating past its limit (into a caller's buffer: ErrShort instead).
var ErrInflated = errors.New("inflate: past its limit")

type huffman struct {
	count  [16]int16  // codes of each length
	symbol [288]int16 // symbols in canonical order
}

// Inflater inflates deflate and zlib streams held in memory; made once, its tables and output kept (not for concurrent
// use).
type Inflater struct {
	in             []byte
	at             int
	bitbuf, bitcnt uint32
	out            []byte // the output (its len the room)
	n              int
	max            int
	into           bool // out is the caller's: never grown
	lencode, dist  huffman
	fixedLen       huffman
	fixedDist      huffman
	fixedMade      bool
	lengths        [320]int16
}

func (f *Inflater) bits(need uint32) (uint32, error) {
	val := f.bitbuf
	for f.bitcnt < need {
		if f.at >= len(f.in) {
			return 0, errInflate
		}
		val |= uint32(f.in[f.at]) << f.bitcnt
		f.at++
		f.bitcnt += 8
	}
	f.bitbuf = val >> need
	f.bitcnt -= need
	return val & (1<<need - 1), nil
}

// room makes the output hold n more bytes (grown up to max).
func (f *Inflater) room(n int) error {
	if f.n+n > f.max {
		if f.into {
			return ErrShort
		}
		return ErrInflated
	}
	if f.n+n <= len(f.out) {
		return nil
	}
	nb := make([]byte, min(max(2*len(f.out), f.n+n, 64<<10), f.max))
	copy(nb, f.out[:f.n])
	f.out = nb
	return nil
}

func (f *Inflater) stored() error {
	f.bitbuf, f.bitcnt = 0, 0
	if f.at+4 > len(f.in) {
		return errInflate
	}
	n := int(f.in[f.at]) | int(f.in[f.at+1])<<8
	if f.in[f.at+2] != ^byte(n) || f.in[f.at+3] != ^byte(n>>8) {
		return errInflate
	}
	f.at += 4
	if f.at+n > len(f.in) {
		return errInflate
	}
	if err := f.room(n); err != nil {
		return err
	}
	copy(f.out[f.n:], f.in[f.at:f.at+n])
	f.n += n
	f.at += n
	return nil
}

func (f *Inflater) decode(h *huffman) (int, error) {
	code, first, index := 0, 0, 0
	for l := 1; l < 16; l++ {
		b, err := f.bits(1)
		if err != nil {
			return 0, err
		}
		code |= int(b)
		count := int(h.count[l])
		if code-count < first {
			return int(h.symbol[index+(code-first)]), nil
		}
		index += count
		first += count
		first <<= 1
		code <<= 1
	}
	return 0, errInflate
}

// construct builds h from code lengths: < 0 over-subscribed, > 0 incomplete, 0 complete.
func construct(h *huffman, length []int16) int {
	h.count = [16]int16{}
	for _, l := range length {
		h.count[l]++
	}
	if int(h.count[0]) == len(length) {
		return 0
	}
	left := 1
	for l := 1; l < 16; l++ {
		left <<= 1
		left -= int(h.count[l])
		if left < 0 {
			return left
		}
	}
	var offs [16]int16
	for l := 1; l < 15; l++ {
		offs[l+1] = offs[l] + h.count[l]
	}
	for s, l := range length {
		if l != 0 {
			h.symbol[offs[l]] = int16(s)
			offs[l]++
		}
	}
	return left
}

var (
	lenBase  = [29]uint16{3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258}
	lenExtra = [29]uint8{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0}
	dstBase  = [30]uint16{1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577}
	dstExtra = [30]uint8{0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13}
	order    = [19]uint8{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}
)

func (f *Inflater) codes(lc, dc *huffman) error {
	for {
		sym, err := f.decode(lc)
		if err != nil {
			return err
		}
		switch {
		case sym < 256:
			if err := f.room(1); err != nil {
				return err
			}
			f.out[f.n] = byte(sym)
			f.n++
		case sym == 256:
			return nil
		default:
			sym -= 257
			if sym >= 29 {
				return errInflate
			}
			e, err := f.bits(uint32(lenExtra[sym]))
			if err != nil {
				return err
			}
			l := int(lenBase[sym]) + int(e)
			ds, err := f.decode(dc)
			if err != nil {
				return err
			}
			if ds >= 30 {
				return errInflate
			}
			e, err = f.bits(uint32(dstExtra[ds]))
			if err != nil {
				return err
			}
			d := int(dstBase[ds]) + int(e)
			if d > f.n {
				return errInflate
			}
			if err := f.room(l); err != nil {
				return err
			}
			for k := 0; k < l; k++ { // byte by byte: the copy may overlap itself
				f.out[f.n] = f.out[f.n-d]
				f.n++
			}
		}
	}
}

func (f *Inflater) fixed() error {
	if !f.fixedMade {
		l := f.lengths[:288]
		for s := range l {
			switch {
			case s < 144:
				l[s] = 8
			case s < 256:
				l[s] = 9
			case s < 280:
				l[s] = 7
			default:
				l[s] = 8
			}
		}
		construct(&f.fixedLen, l)
		d := f.lengths[:30]
		for s := range d {
			d[s] = 5
		}
		construct(&f.fixedDist, d)
		f.fixedMade = true
	}
	return f.codes(&f.fixedLen, &f.fixedDist)
}

func (f *Inflater) dynamic() error {
	nlen, err := f.bits(5)
	if err != nil {
		return err
	}
	ndist, err := f.bits(5)
	if err != nil {
		return err
	}
	ncode, err := f.bits(4)
	if err != nil {
		return err
	}
	nl, nd := int(nlen)+257, int(ndist)+1
	if nl > 286 || nd > 30 {
		return errInflate
	}
	l := f.lengths[:]
	for k := 0; k < 19; k++ {
		v := uint32(0)
		if k < int(ncode)+4 {
			if v, err = f.bits(3); err != nil {
				return err
			}
		}
		l[order[k]] = int16(v)
	}
	if construct(&f.lencode, l[:19]) != 0 {
		return errInflate
	}
	for k := 0; k < nl+nd; {
		sym, err := f.decode(&f.lencode)
		if err != nil {
			return err
		}
		if sym < 16 {
			l[k] = int16(sym)
			k++
			continue
		}
		var v int16
		var rep uint32
		switch sym {
		case 16:
			if k == 0 {
				return errInflate
			}
			v = l[k-1]
			rep, err = f.bits(2)
			rep += 3
		case 17:
			rep, err = f.bits(3)
			rep += 3
		default:
			rep, err = f.bits(7)
			rep += 11
		}
		if err != nil {
			return err
		}
		if k+int(rep) > nl+nd {
			return errInflate
		}
		for ; rep > 0; rep-- {
			l[k] = v
			k++
		}
	}
	if l[256] == 0 {
		return errInflate
	}
	if e := construct(&f.lencode, l[:nl]); e < 0 || e > 0 && nl-int(f.lencode.count[0]) != 1 {
		return errInflate
	}
	if e := construct(&f.dist, l[nl:nl+nd]); e < 0 || e > 0 && nd-int(f.dist.count[0]) != 1 {
		return errInflate
	}
	return f.codes(&f.lencode, &f.dist)
}

// inflate decodes the deflate stream in: the output, and the bytes after the stream (a zlib trailer).
func (f *Inflater) inflate(in []byte) ([]byte, []byte, error) {
	f.in, f.at, f.bitbuf, f.bitcnt, f.n = in, 0, 0, 0, 0
	f.out = f.out[:cap(f.out)]
	for {
		last, err := f.bits(1)
		if err != nil {
			return nil, nil, err
		}
		typ, err := f.bits(2)
		if err != nil {
			return nil, nil, err
		}
		switch typ {
		case 0:
			err = f.stored()
		case 1:
			err = f.fixed()
		case 2:
			err = f.dynamic()
		default:
			err = errInflate
		}
		if err != nil {
			return nil, nil, err
		}
		if last == 1 {
			return f.out[:f.n], in[f.at:], nil
		}
	}
}

// Zlib inflates the zlib stream in (RFC 1950: its header and Adler-32 checked) into its own buffer, grown up to max
// and kept: the output, valid until its next call.
func (f *Inflater) Zlib(in []byte, max int) ([]byte, error) {
	f.max, f.into = max, false
	return f.zlib(in)
}

// ZlibInto inflates the zlib stream in into out: its length (ErrShort when it does not fit: never cut).
func (f *Inflater) ZlibInto(in, out []byte) (int, error) {
	kept := f.out
	f.out, f.max, f.into = out, len(out), true
	b, err := f.zlib(in)
	f.out, f.into = kept, false
	return len(b), err
}

func (f *Inflater) zlib(z []byte) ([]byte, error) {
	if len(z) < 6 || z[0]&0x0f != 8 || (uint(z[0])<<8|uint(z[1]))%31 != 0 || z[1]&0x20 != 0 {
		return nil, errors.New("inflate: not a zlib stream (or one with a preset dictionary)")
	}
	out, rest, err := f.inflate(z[2:])
	if err != nil {
		return nil, err
	}
	if len(rest) < 4 || uint32(rest[0])<<24|uint32(rest[1])<<16|uint32(rest[2])<<8|uint32(rest[3]) != adler32.Checksum(out) {
		return nil, errors.New("inflate: its checksum is wrong")
	}
	return out, nil
}
