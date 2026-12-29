package plcsim

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// FINS, the protocol of Omron's CS, CJ and CP series, over TCP and UDP.

// The end codes.
const (
	finsNoCommand = 0x0401
	finsTooLong   = 0x1001
	finsTooShort  = 0x1002
	finsMismatch  = 0x1003
	finsNoArea    = 0x1101
	finsRange     = 0x1103
	finsReplyLong = 0x110B
	finsReadOnly  = 0x2101
	finsMaxWords  = 999
)

var finsErrors = map[uint16]string{finsNoCommand: "command not available", finsTooLong: "too long", finsTooShort: "too short", finsMismatch: "count and data differ",
	finsNoArea: "no such area", finsRange: "address out of range", finsReplyLong: "the answer would be too long", finsReadOnly: "protected"}

type finsMemory struct {
	plc   *PLC
	areas map[byte]*plantsim.Area // by the code for words
}

// finsBits gives the code for words of an area's code for bits.
var finsBits = map[byte]byte{0x30: 0xB0, 0x31: 0xB1, 0x32: 0xB2, 0x33: 0xB3, 0x02: 0x82}

func openFINS(p *PLC) error {
	area := func(name string, words int) *plantsim.Area {
		return plantsim.NewArea(name, 2*words, plantsim.Swapped, plantsim.Plain)
	}
	m := &finsMemory{plc: p, areas: map[byte]*plantsim.Area{0xB0: area("CIO ", 6144), 0xB1: area("W", 512), 0xB2: area("H", 512), 0xB3: area("A", 960),
		0x82: area("D", 32768)}}
	p.place(func(v plantsim.Var) (*plantsim.Area, int, int, string) {
		if v.Type == plantsim.Bool {
			n := bitOf[v.Name]
			offset, bit := finsBit(n/16, n%16)
			return m.areas[0xB1], offset, bit, fmt.Sprintf("W%d.%02d", n/16, n%16)
		}
		return m.areas[0x82], 2 * wordOf[v.Name], 0, fmt.Sprintf("D%d", wordOf[v.Name])
	})
	p.facts = [][2]string{{"FINS address", "0.1.0"}, {"32 bits", "the low word first"}}
	p.session = func(net.Conn) plantsim.Session { return &finsSession{m: m} }
	p.udp = func(b []byte, _ net.Addr) []byte { return m.frame(b) }
	return nil
}

// finsBit finds a bit of a word whose high byte comes first.
func finsBit(word, bit int) (offset, of int) { return 2*word + 1 - bit/8, bit % 8 }

type finsSession struct {
	m    *finsMemory
	node byte // of the client, once it has one
}

func (s *finsSession) Read(r *bufio.Reader) ([]byte, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(b[4:]))
	if string(b[:4]) != "FINS" || n < 8 || n > 2100 {
		return nil, errors.New("not a FINS/TCP frame")
	}
	b = append(b, make([]byte, n-8)...)
	_, err := io.ReadFull(r, b[16:])
	return b, err
}

func finsTCP(command, code uint32, body []byte) []byte {
	b := append([]byte("FINS"), make([]byte, 12)...)
	binary.BigEndian.PutUint32(b[4:], uint32(8+len(body)))
	binary.BigEndian.PutUint32(b[8:], command)
	binary.BigEndian.PutUint32(b[12:], code)
	return append(b, body...)
}

func (s *finsSession) Handle(b []byte) ([]byte, bool) {
	const server = 1
	body := b[16:]
	switch binary.BigEndian.Uint32(b[8:]) {
	case 0: // the client asks for its node address, or tells it
		if len(body) != 4 || s.node != 0 {
			return finsTCP(3, 0x21, nil), false
		}
		if s.node = body[3]; s.node == 0 {
			s.node = 239
		}
		s.m.plc.Note("connect", "OK", fmt.Sprintf("node %d", s.node), false)
		return finsTCP(1, 0, []byte{0, 0, 0, s.node, 0, 0, 0, server}), true
	case 2:
		if s.node == 0 {
			s.m.plc.Note("request", "refused", "before the exchange of node addresses", false)
			return finsTCP(3, 0x23, nil), false
		}
		if reply := s.m.frame(body); reply != nil {
			return finsTCP(2, 0, reply), true
		}
		return nil, true
	}
	return finsTCP(3, 3, nil), false // no such command
}

func (m *finsMemory) frame(b []byte) []byte {
	if len(b) < 12 || b[0]&0x40 != 0 {
		return nil
	}
	command := binary.BigEndian.Uint16(b[10:])
	code, data := m.command(command, b[12:])
	if b[0]&1 != 0 { // no answer wanted
		return nil
	}
	// The way back is the way there, the other way round.
	out := []byte{b[0] | 0x40, 0, 2, b[6], b[7], b[8], b[3], b[4], b[5], b[9], b[10], b[11], byte(code >> 8), byte(code)}
	return append(out, data...)
}

func (m *finsMemory) command(command uint16, b []byte) (code uint16, data []byte) {
	name, what, write := "read", "", command == 0x0102 || command == 0x0103
	if write {
		name = "write"
	}
	defer func() {
		result := "OK"
		if code != 0 {
			result = fmt.Sprintf("%04X, %s", code, finsErrors[code])
		}
		m.plc.Note(name, result, what, write)
	}()
	if write && m.plc.RefuseWrites {
		return finsReadOnly, nil
	}
	switch command {
	case 0x0101, 0x0102, 0x0103:
		if len(b) < 6 {
			return finsTooShort, nil
		}
		count := int(binary.BigEndian.Uint16(b[4:]))
		a, offset, bit, code := m.find(b)
		if a == nil {
			what = fmt.Sprintf("area %02X", b[0])
			return code, nil
		}
		values := b[6:]
		if command == 0x0101 && len(values) > 0 {
			return finsTooLong, nil
		}
		if bit < 0 {
			what = fmt.Sprintf("%s%d, %s", a.Name, offset/2, words(count))
			if code != 0 || !a.Within(offset, 2*count) || count == 0 {
				return finsRange, nil
			}
			if count > finsMaxWords && command != 0x0103 {
				return finsReplyLong, nil
			}
			a.Fill()
			what = named(what, a.Names(offset, 2*count))
			part := a.Data[offset : offset+2*count]
			switch {
			case command == 0x0101:
				return 0, append([]byte(nil), part...)
			case command == 0x0102 && len(values) != len(part), command == 0x0103 && len(values) != 2:
				return finsMismatch, nil
			case command == 0x0102:
				copy(part, values)
			default:
				for i := range part {
					part[i] = values[i%2]
				}
			}
			a.Take(offset, 2*count)
			m.plc.Apply()
			return 0, nil
		}
		word := offset / 2
		what = fmt.Sprintf("%s%d.%02d, %s", a.Name, word, bit, plural(count, "bit"))
		if code != 0 || count == 0 || !a.Within(offset, (bit+count+15)/16*2) {
			return finsRange, nil
		}
		if command == 0x0103 || command == 0x0102 && len(values) != count {
			return finsMismatch, nil
		}
		if count > 2*finsMaxWords {
			return finsReplyLong, nil
		}
		a.Fill()
		for i := range count {
			o, of := finsBit(word+(bit+i)/16, (bit+i)%16)
			if count == 1 {
				what = named(fmt.Sprintf("%s%d.%02d", a.Name, word, bit), a.BitName(o, of))
			}
			if write {
				a.SetBit(8*o+of, values[i]&1 != 0)
			} else {
				data = append(data, a.Data[o]>>of&1)
			}
		}
		if write {
			a.Take(offset, (bit+count+15)/16*2)
			m.plc.Apply()
		}
		return 0, data
	case 0x0104: // single words and bits, each after the code of its area
		if len(b) == 0 || len(b)%4 != 0 {
			return finsTooShort, nil
		}
		for ; len(b) > 0; b = b[4:] {
			a, offset, bit, code := m.find(b)
			if code != 0 {
				return code, nil
			}
			a.Fill()
			data = append(data, b[0])
			if bit < 0 {
				data = append(data, a.Data[offset:offset+2]...)
				what += fmt.Sprintf(" %s%d", a.Name, offset/2)
			} else {
				o, of := finsBit(offset/2, bit)
				data = append(data, a.Data[o]>>of&1)
				what += fmt.Sprintf(" %s%d.%02d", a.Name, offset/2, bit)
			}
		}
		return 0, data
	case 0x0501: // the model
		what = "model"
		data = make([]byte, 92)
		copy(data, fmt.Sprintf("%-20s%-20s", "SMPLC-CJ", "01.00"))
		return 0, data
	case 0x0601: // whether it runs
		what = "status"
		data = make([]byte, 26)
		if !m.plc.Stopped {
			data[0], data[1] = 1, 4
		}
		return 0, data
	case 0x0701: // the clock
		what = "clock"
		t := m.plc.Clock()
		two := func(n int) byte { return byte(n/10<<4 | n%10) }
		return 0, []byte{two(t.Year() % 100), two(int(t.Month())), two(t.Day()), two(t.Hour()), two(t.Minute()), two(t.Second()), byte(t.Weekday())}
	}
	name, what = "request", fmt.Sprintf("command %04X", command)
	return finsNoCommand, nil
}

// find reads an address: the code of the area, the word and the bit, which is
// -1 for a code of words.
func (m *finsMemory) find(b []byte) (a *plantsim.Area, offset, bit int, code uint16) {
	word, bit := int(binary.BigEndian.Uint16(b[1:])), -1
	area := b[0]
	if of, ok := finsBits[area]; ok {
		area, bit = of, int(b[3])
	}
	a = m.areas[area]
	switch {
	case a == nil:
		return nil, 0, 0, finsNoArea
	case bit > 15 || !a.Within(2*word, 2) || bit < 0 && b[3] != 0:
		return a, 2 * word, bit, finsRange
	}
	return a, 2 * word, bit, 0
}
