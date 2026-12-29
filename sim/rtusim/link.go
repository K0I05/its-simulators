package rtusim

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// The data link layer and the transport function of DNP3 (IEEE 1815).

// crc is the checksum of each block, made from the polynomial 0x3D65.
func crc(b []byte) uint16 {
	var c uint16
	for _, v := range b {
		c ^= uint16(v)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ 0xA6BC
			} else {
				c >>= 1
			}
		}
	}
	return ^c
}

type linkFrame struct {
	control  byte
	to, from uint16
	data     []byte
}

func (f linkFrame) bytes() []byte {
	b := []byte{0x05, 0x64, byte(5 + len(f.data)), f.control}
	b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, f.to), f.from)
	b = binary.LittleEndian.AppendUint16(b, crc(b))
	for d := f.data; len(d) > 0; {
		n := min(16, len(d))
		b = binary.LittleEndian.AppendUint16(append(b, d[:n]...), crc(d[:n]))
		d = d[n:]
	}
	return b
}

var errChecksum = errors.New("wrong checksum")

// readLink reads the next frame. After errChecksum the next one can be read.
func readLink(r *bufio.Reader) (f linkFrame, err error) {
	for { // find the start
		b, err := r.ReadByte()
		if err != nil {
			return f, err
		}
		if b != 0x05 {
			continue
		}
		if next, err := r.Peek(1); err != nil {
			return f, err
		} else if next[0] == 0x64 {
			r.Discard(1)
			break
		}
	}
	head := make([]byte, 10)
	head[0], head[1] = 0x05, 0x64
	if _, err := io.ReadFull(r, head[2:]); err != nil {
		return f, err
	}
	if binary.LittleEndian.Uint16(head[8:]) != crc(head[:8]) || head[2] < 5 {
		return f, errChecksum
	}
	f = linkFrame{control: head[3], to: binary.LittleEndian.Uint16(head[4:]), from: binary.LittleEndian.Uint16(head[6:])}
	good := true
	for left := int(head[2]) - 5; left > 0; {
		n := min(16, left)
		block := make([]byte, n+2)
		if _, err := io.ReadFull(r, block); err != nil {
			return f, err
		}
		good = good && binary.LittleEndian.Uint16(block[n:]) == crc(block[:n])
		f.data = append(f.data, block[:n]...)
		left -= n
	}
	if !good {
		return f, errChecksum
	}
	return f, nil
}

// transport puts fragments together from segments and takes them apart.
type transport struct {
	in      []byte
	active  bool
	inNext  byte
	outNext byte
}

// add takes a segment and returns the fragment when it is complete.
func (t *transport) add(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	first, last, seq := b[0]&0x40 != 0, b[0]&0x80 != 0, b[0]&0x3F
	switch {
	case first:
		t.in, t.active = nil, true
	case !t.active || seq != t.inNext:
		t.active = false
		return nil
	}
	t.inNext = (seq + 1) & 0x3F
	t.in = append(t.in, b[1:]...)
	if len(t.in) > maxFragment {
		t.active = false
		return nil
	}
	if !last {
		return nil
	}
	t.active = false
	return t.in
}

func (t *transport) split(fragment []byte) (out [][]byte) {
	for first := true; first || len(fragment) > 0; first = false {
		n := min(249, len(fragment))
		head := t.outNext
		t.outNext = (t.outNext + 1) & 0x3F
		if first {
			head |= 0x40
		}
		if n == len(fragment) {
			head |= 0x80
		}
		out = append(out, append([]byte{head}, fragment[:n]...))
		fragment = fragment[n:]
	}
	return out
}
