package plantsim

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

// Modbus answers Modbus TCP (Modbus Application Protocol V1.1b3) from the
// device's memory. The areas may be the same for reading and writing.
type Modbus struct {
	Device    *Device
	Coils     *Area // bits, the first in the lowest bit
	Discretes *Area
	Holding   *Area // registers of 16 bits
	Input     *Area
	Identity  [3]string // vendor, product code, revision
	// Allow says whether a client may write there, if it is set.
	Allow func(a *Area, offset, n int) bool
}

// Open makes a session for ServeSessions.
func (m *Modbus) Open(net.Conn) Session { return m }

func (m *Modbus) Read(r *bufio.Reader) ([]byte, error) {
	b := make([]byte, 7)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(b[4:]))
	if binary.BigEndian.Uint16(b[2:]) != 0 || n < 2 || n > 254 {
		return nil, errors.New("not Modbus TCP")
	}
	b = append(b, make([]byte, n-1)...)
	_, err := io.ReadFull(r, b[7:])
	return b, err
}

var modbusErrors = map[byte]string{1: "illegal function", 2: "illegal data address", 3: "illegal data value", 4: "device failure"}

func (m *Modbus) Handle(b []byte) ([]byte, bool) {
	pdu := b[7:]
	reply, code, name, what := m.answer(pdu)
	write := pdu[0] == 5 || pdu[0] == 6 || pdu[0] >= 15 && pdu[0] <= 23
	result := "OK"
	if code != 0 {
		result, reply = fmt.Sprintf("%d, %s", code, modbusErrors[code]), []byte{pdu[0] | 0x80, code}
	}
	m.Device.Note(name, result, what, write)
	out := append([]byte(nil), b[:7]...)
	binary.BigEndian.PutUint16(out[4:], uint16(1+len(reply)))
	return append(out, reply...), true
}

func (m *Modbus) answer(p []byte) (reply []byte, code byte, name, what string) {
	fn := p[0]
	name = fmt.Sprintf("function %d", fn)
	word := func(i int) int { return int(binary.BigEndian.Uint16(p[i:])) }
	registers := func(a *Area, at, n int) string {
		return fmt.Sprintf("%s %d, %d: %s", a.Name, at, n, a.Names(2*at, 2*n))
	}
	bits := func(a *Area, at, n int) string {
		if n == 1 {
			return fmt.Sprintf("%s %d: %s", a.Name, at, a.BitName(at/8, at%8))
		}
		return fmt.Sprintf("%s %d, %d: %s", a.Name, at, n, a.Names(at/8, (at%8+n+7)/8))
	}
	refused := func(a *Area, offset, n int) bool { return m.Allow != nil && !m.Allow(a, offset, n) }
	readRegisters := func(a *Area, at, n int) []byte {
		a.Fill()
		return append([]byte{fn, byte(2 * n)}, a.Data[2*at:2*(at+n)]...)
	}
	writeRegisters := func(a *Area, at int, data []byte) {
		a.Fill()
		copy(a.Data[2*at:], data)
		a.Take(2*at, len(data))
		m.Device.Apply()
	}
	switch fn {
	case 1, 2, 3, 4:
		if len(p) != 5 {
			return nil, 3, name, ""
		}
		a := []*Area{m.Coils, m.Discretes, m.Holding, m.Input}[fn-1]
		at, n := word(1), word(3)
		if fn >= 3 {
			what = fmt.Sprintf("%s %d, %d", a.Name, at, n)
			if n < 1 || n > 125 {
				return nil, 3, name, what
			}
			if !a.Within(2*at, 2*n) {
				return nil, 2, name, what
			}
			return readRegisters(a, at, n), 0, name, registers(a, at, n)
		}
		what = fmt.Sprintf("%s %d, %d", a.Name, at, n)
		if n < 1 || n > 2000 {
			return nil, 3, name, what
		}
		if at+n > 8*len(a.Data) {
			return nil, 2, name, what
		}
		a.Fill()
		reply = append([]byte{fn, byte((n + 7) / 8)}, make([]byte, (n+7)/8)...)
		for i := range n {
			if a.GetBit(at + i) {
				reply[2+i/8] |= 1 << (i % 8)
			}
		}
		return reply, 0, name, bits(a, at, n)
	case 5, 15:
		if len(p) < 5 || fn == 5 && len(p) != 5 {
			return nil, 3, name, ""
		}
		a, at, n, data := m.Coils, word(1), 1, []byte{p[3] & 1}
		if fn == 5 && word(3) != 0 && word(3) != 0xFF00 {
			return nil, 3, name, fmt.Sprintf("%s %d", a.Name, at)
		}
		if fn == 15 {
			n = word(3)
			if n < 1 || n > 1968 || len(p) != 6+(n+7)/8 || int(p[5]) != (n+7)/8 {
				return nil, 3, name, fmt.Sprintf("%s %d", a.Name, at)
			}
			data = p[6:]
		}
		if at+n > 8*len(a.Data) || refused(a, at/8, (at%8+n+7)/8) {
			return nil, 2, name, fmt.Sprintf("%s %d", a.Name, at)
		}
		what = bits(a, at, n)
		if m.Device.RefuseWrites {
			return nil, 4, name, what
		}
		a.Fill()
		for i := range n {
			a.SetBit(at+i, data[i/8]>>(i%8)&1 != 0)
		}
		a.Take(at/8, (at%8+n+7)/8)
		m.Device.Apply()
		return p[:5], 0, name, what
	case 6, 16, 22, 23:
		if len(p) < 5 || fn == 6 && len(p) != 5 || fn == 22 && len(p) != 7 || fn == 23 && len(p) < 10 {
			return nil, 3, name, ""
		}
		a, at, n, data := m.Holding, word(1), 1, p[3:]
		if fn == 16 {
			if n = word(3); n < 1 || n > 123 || len(p) != 6+2*n || int(p[5]) != 2*n {
				return nil, 3, name, fmt.Sprintf("%s %d", a.Name, at)
			}
			data = p[6:]
		}
		from, count := 0, 0
		if fn == 23 {
			from, count = at, word(3)
			if at, n = word(5), word(7); n < 1 || n > 121 || count < 1 || count > 125 || len(p) != 10+2*n || int(p[9]) != 2*n {
				return nil, 3, name, fmt.Sprintf("%s %d", a.Name, at)
			}
			data = p[10:]
		}
		if !a.Within(2*at, 2*n) || !a.Within(2*from, 2*count) || refused(a, 2*at, 2*n) {
			return nil, 2, name, fmt.Sprintf("%s %d", a.Name, at)
		}
		what = registers(a, at, n)
		if m.Device.RefuseWrites {
			return nil, 4, name, what
		}
		if fn == 22 {
			a.Fill()
			now, and, or := binary.BigEndian.Uint16(a.Data[2*at:]), uint16(word(3)), uint16(word(5))
			data = binary.BigEndian.AppendUint16(nil, now&and|or&^and)
		}
		writeRegisters(a, at, data)
		if fn == 23 {
			return readRegisters(a, from, count), 0, name, what
		}
		return p[:min(len(p), map[byte]int{6: 5, 16: 5, 22: 7}[fn])], 0, name, what
	case 43:
		if len(p) != 4 || p[1] != 14 {
			return nil, 1, name, ""
		}
		if p[2] < 1 || p[2] > 4 {
			return nil, 3, name, ""
		}
		from, to := 0, len(m.Identity)
		if p[2] == 4 {
			if int(p[3]) >= to {
				return nil, 2, name, "identity"
			}
			from, to = int(p[3]), int(p[3])+1
		}
		reply = []byte{43, 14, p[2], 0x81, 0, 0, byte(to - from)}
		for i := from; i < to; i++ {
			reply = append(append(reply, byte(i), byte(len(m.Identity[i]))), m.Identity[i]...)
		}
		return reply, 0, name, "identity"
	}
	return nil, 1, name, ""
}
