package plcsim

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// S7 communication ("S7comm") as an S7-300, 400, 1200 or 1500 with PUT/GET
// permitted speaks it: over ISO transport (RFC 905 class 0) over TCP (RFC
// 1006). Siemens never published it; this follows what is generally known.

const (
	s7PDU      = 480
	s7MaxItems = 20
)

// The results of an item.
const (
	s7OK        = 0xFF
	s7Denied    = 0x03
	s7Range     = 0x05
	s7Type      = 0x06
	s7Mismatch  = 0x07
	s7NoObject  = 0x0A
	s7Forbidden = 0x8104 // of the whole request
	s7TooLong   = 0x8500
	s7NoService = 0x8104
)

var s7ItemNames = map[byte]string{s7Denied: "access denied", s7Range: "address out of range", s7Type: "data type not supported",
	s7Mismatch: "data type inconsistent", s7NoObject: "object does not exist"}

// The offsets in DB1, a block without optimized access. The numbers that can
// be set and those that can't are mixed, as in many a real one.
var s7DB1 = map[string][2]int{
	"Level": {0}, "LevelSetpoint": {4}, "FlowIn": {8}, "FlowOut": {12}, "Pressure": {16}, "Temperature": {20}, "ValveOutput": {24},
	"FlowTotal": {28}, "LevelRaw": {32}, "Heartbeat": {34}, "RunHours": {36},
	"Auto": {44, 0}, "Pump1Run": {44, 1}, "Pump2Run": {44, 2}, "FaultReset": {44, 3},
	"Pump1Running": {46, 0}, "Pump2Running": {46, 1}, "Pump1Fault": {46, 2}, "Pump2Fault": {46, 3}, "HighLevel": {46, 4}, "LowLevel": {46, 5}, "SensorFault": {46, 6},
	"Name": {48}, "Gain": {70}, "ResetTime": {74}, "Starts": {78}, "FlowExact": {86}, "FlowBCD": {94}, "HeartbeatBCD": {98},
}

type s7Memory struct {
	plc    *PLC
	blocks map[int]*plantsim.Area
	areas  map[byte]*plantsim.Area
}

func openS7(p *PLC) error {
	area := func(name string, size int) *plantsim.Area {
		return plantsim.NewArea(name, size, plantsim.Big, plantsim.Counted)
	}
	m := &s7Memory{plc: p, blocks: map[int]*plantsim.Area{1: area("DB1", 100), 2: area("DB2", 4000)},
		areas: map[byte]*plantsim.Area{0x81: area("I", 1024), 0x82: area("Q", 1024), 0x83: area("M", 8192)}}
	p.place(func(v plantsim.Var) (*plantsim.Area, int, int, string) {
		if v.Name == "Recipe" {
			return m.blocks[2], 0, 0, "DB2.DBD0"
		}
		at := s7DB1[v.Name]
		return m.blocks[1], at[0], at[1], s7Address("DB1.DB", v, at[0], at[1])
	})
	// The same again as the wires have it: inputs, outputs and bit memory.
	for _, v := range p.Program.Vars() {
		add := func(a byte, letter string, offset, bit int) {
			p.slots = append(p.slots, m.areas[a].Add(v, offset, bit, s7Address(letter, v, offset, bit)))
		}
		switch v.Name {
		case "Pump1Running":
			add(0x81, "I", 0, 0)
		case "Pump2Running":
			add(0x81, "I", 0, 1)
		case "LevelRaw":
			add(0x81, "I", 64, 0)
		case "Auto":
			add(0x83, "M", 10, 0)
		case "LevelSetpoint":
			add(0x83, "M", 12, 0)
		}
	}
	p.facts = [][2]string{{"Rack and slot", fmt.Sprintf("0, %d", p.cfg.Slot)}, {"Longest message", fmt.Sprintf("%d bytes", s7PDU)}}
	p.session = func(net.Conn) plantsim.Session { return &s7Session{m: m} }
	return nil
}

func s7Address(prefix string, v plantsim.Var, offset, bit int) string {
	if v.Type == plantsim.Bool {
		if prefix == "DB1.DB" {
			prefix += "X"
		}
		return fmt.Sprintf("%s%d.%d", prefix, offset, bit)
	}
	if v.Type == plantsim.Int || v.Type == plantsim.Word {
		return fmt.Sprintf("%sW%d", prefix, offset)
	}
	if v.Type == plantsim.String || v.Type == plantsim.Lreal {
		return fmt.Sprintf("%sB%d", prefix, offset)
	}
	return fmt.Sprintf("%sD%d", prefix, offset)
}

type s7Session struct {
	m         *s7Memory
	connected bool
	pdu       int
	partial   []byte // of a message in several packets
	more      []byte // of a system status list that didn't fit
	moreSeq   byte
}

func readTPKT(r *bufio.Reader) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	if head[0] != 3 || n < 7 {
		return nil, errors.New("not a TPKT packet")
	}
	b := make([]byte, n-4)
	_, err := io.ReadFull(r, b)
	return b, err
}

func (s *s7Session) Read(r *bufio.Reader) ([]byte, error) { return readTPKT(r) }

func tpkt(cotp []byte, data ...byte) []byte {
	b := []byte{3, 0, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(4+len(cotp)+len(data)))
	return append(append(b, cotp...), data...)
}

func (s *s7Session) Handle(b []byte) ([]byte, bool) {
	if int(b[0])+1 > len(b) || b[0] < 2 {
		return nil, false
	}
	head, data := b[:b[0]+1], b[b[0]+1:]
	switch {
	case head[1]&0xF0 == 0xE0 && !s.connected && len(head) >= 7:
		return s.connect(head)
	case head[1] == 0xF0 && s.connected:
		s.partial = append(s.partial, data...)
		if len(s.partial) > 8192 {
			return nil, false
		}
		if head[2]&0x80 == 0 {
			return nil, true
		}
		msg := s.partial
		s.partial = nil
		reply, on := s.message(msg)
		if reply == nil {
			return nil, on
		}
		return tpkt([]byte{2, 0xF0, 0x80}, reply...), on
	}
	return nil, false
}

// connect answers a connection request, if it is for this CPU.
func (s *s7Session) connect(head []byte) ([]byte, bool) {
	params, to := head[7:], -1
	for p := params; len(p) >= 2 && len(p) >= 2+int(p[1]); p = p[2+p[1]:] {
		if p[0] == 0xC2 && p[1] == 2 {
			to = int(p[3])
		}
	}
	d := s.m.plc
	rack, slot := to>>5, to&0x1F
	// The CPU of an S7-1200 or 1500 answers in slot 0 as well as in 1.
	if to < 0 || rack != 0 || slot != d.cfg.Slot && !(d.cfg.Slot == 1 && slot == 0) {
		what := fmt.Sprintf("rack %d, slot %d", rack, slot)
		if to < 0 {
			what = "without a destination TSAP"
		}
		d.Note("connect", "refused", what, false)
		return tpkt([]byte{6, 0x80, head[4], head[5], 0, 0, 3}), false // address unknown
	}
	s.connected = true
	d.Note("connect", "OK", fmt.Sprintf("rack %d, slot %d", rack, slot), false)
	out := []byte{byte(6 + len(params)), 0xD0, head[4], head[5], 0, 1, 0}
	return tpkt(append(out, params...)), true
}

// s7Reply is an acknowledgement with data.
func s7Reply(ref []byte, code uint16, params, data []byte) []byte {
	b := []byte{0x32, 3, 0, 0, ref[0], ref[1], 0, 0, 0, 0, byte(code >> 8), byte(code)}
	binary.BigEndian.PutUint16(b[6:], uint16(len(params)))
	binary.BigEndian.PutUint16(b[8:], uint16(len(data)))
	return append(append(b, params...), data...)
}

func (s *s7Session) message(b []byte) ([]byte, bool) {
	if len(b) < 10 || b[0] != 0x32 {
		return nil, false
	}
	np, nd := int(binary.BigEndian.Uint16(b[6:])), int(binary.BigEndian.Uint16(b[8:]))
	if len(b) != 10+np+nd || np < 1 {
		return nil, false
	}
	kind, ref, params, data, d := b[1], b[4:6], b[10:10+np], b[10+np:], s.m.plc
	if kind == 7 {
		return s.userdata(ref, params, data), true
	}
	if kind != 1 {
		return nil, false
	}
	if s.pdu == 0 && params[0] != 0xF0 {
		return nil, false // nothing goes before the setup
	}
	if s.pdu > 0 && len(b) > s.pdu {
		d.Note("request", "too long", fmt.Sprintf("%d bytes", len(b)), false)
		return s7Reply(ref, s7TooLong, nil, nil), true
	}
	switch params[0] {
	case 0xF0:
		if np < 8 {
			return nil, false
		}
		calling, called := min(binary.BigEndian.Uint16(params[2:]), 8), min(binary.BigEndian.Uint16(params[4:]), 8)
		s.pdu = min(s7PDU, max(112, int(binary.BigEndian.Uint16(params[6:]))))
		d.Note("setup", "OK", fmt.Sprintf("messages up to %d bytes", s.pdu), false)
		out := []byte{0xF0, 0, 0, byte(max(1, calling)), 0, byte(max(1, called)), 0, 0}
		binary.BigEndian.PutUint16(out[6:], uint16(s.pdu))
		return s7Reply(ref, 0, out, nil), true
	case 0x04, 0x05:
		write, name := params[0] == 0x05, "read"
		if write {
			name = "write"
		}
		if d.forbidden {
			d.Note(name, "PUT/GET is not permitted", "", write)
			return s7Reply(ref, s7Forbidden, nil, nil), true
		}
		if np < 2 || params[1] == 0 || params[1] > s7MaxItems || np != 2+12*int(params[1]) {
			return s7Reply(ref, s7TooLong, nil, nil), true
		}
		if write {
			return s.write(ref, params, data), true
		}
		return s.read(ref, params), true
	}
	d.Note(fmt.Sprintf("function %02X", params[0]), "not available", "", params[0] >= 0x1A)
	return s7Reply(ref, s7NoService, params[:1], nil), true
}

// s7Item is a request for one stretch of memory.
type s7Item struct {
	area    *plantsim.Area
	offset  int
	bit     int
	size    int // bytes, 1 for a bit
	kind    byte
	result  byte
	address string
}

// The bytes of an element of each transport size.
var s7Sizes = map[byte]int{1: 1, 2: 1, 3: 1, 4: 2, 5: 2, 6: 4, 7: 4, 8: 4, 9: 2, 0x0B: 4, 0x0C: 8, 0x0F: 8}

func (m *s7Memory) item(b []byte) s7Item {
	if b[0] != 0x12 || b[1] != 0x0A || b[2] != 0x10 {
		// Such as the names of an optimized block.
		return s7Item{result: s7Type, address: "an address of another kind"}
	}
	count, db := int(binary.BigEndian.Uint16(b[4:])), int(binary.BigEndian.Uint16(b[6:]))
	at := int(b[9])<<16 | int(b[10])<<8 | int(b[11])
	it := s7Item{kind: b[3], offset: at / 8, bit: at % 8, result: s7OK}
	switch b[8] {
	case 0x84:
		it.area = m.blocks[db]
		it.address = fmt.Sprintf("DB%d", db)
	default:
		it.area = m.areas[b[8]]
		it.address = fmt.Sprintf("area %02X", b[8])
	}
	if it.area == nil {
		it.result = s7NoObject
		return it
	}
	unit := s7Sizes[it.kind]
	it.size = unit * count
	it.address = fmt.Sprintf("%s from byte %d, %d bytes", it.area.Name, it.offset, it.size)
	if it.kind == 1 {
		it.address = fmt.Sprintf("%s bit %d.%d", it.area.Name, it.offset, it.bit)
	}
	switch {
	case unit == 0 || it.kind == 1 && count != 1 || it.kind != 1 && it.bit != 0:
		it.result = s7Type
	case count == 0 || !it.area.Within(it.offset, it.size):
		it.result = s7Range
	case it.kind == 1:
		it.address = named(it.address, it.area.BitName(it.offset, it.bit))
	default:
		it.address = named(it.address, it.area.Names(it.offset, it.size))
	}
	return it
}

func (s *s7Session) note(name string, it s7Item, write bool) {
	result := "OK"
	if it.result != s7OK {
		result = s7ItemNames[it.result]
	}
	s.m.plc.Note(name, result, it.address, write)
}

func (s *s7Session) read(ref, params []byte) []byte {
	var out []byte
	for i := range int(params[1]) {
		it := s.m.item(params[2+12*i:])
		s.note("read", it, false)
		if len(out)%2 == 1 {
			out = append(out, 0)
		}
		if it.result != s7OK {
			out = append(out, it.result, 0, 0, 0)
			continue
		}
		it.area.Fill()
		b, kind, length := it.area.Data[it.offset:it.offset+it.size], byte(4), it.size*8
		switch it.kind {
		case 1:
			kind, length, b = 3, 1, []byte{b[0] >> it.bit & 1}
		case 8:
			kind, length = 7, it.size
		}
		out = append(out, s7OK, kind, byte(length>>8), byte(length))
		out = append(out, b...)
	}
	if 12+2+len(out) > s.pdu {
		s.m.plc.Note("read", "the answer would be too long", fmt.Sprintf("%d bytes", 14+len(out)), false)
		return s7Reply(ref, s7TooLong, nil, nil)
	}
	return s7Reply(ref, 0, []byte{4, params[1]}, out)
}

func (s *s7Session) write(ref, params, data []byte) []byte {
	var out []byte
	for i := range int(params[1]) {
		it := s.m.item(params[2+12*i:])
		if len(data) < 4 {
			return s7Reply(ref, s7TooLong, nil, nil)
		}
		n := int(binary.BigEndian.Uint16(data[2:]))
		if data[1] == 3 || data[1] == 4 || data[1] == 5 { // these count bits
			n = (n + 7) / 8
		}
		if len(data) < 4+n {
			return s7Reply(ref, s7TooLong, nil, nil)
		}
		kind, value := data[1], data[4:4+n]
		data = data[min(len(data), 4+n+n%2):]
		switch {
		case it.result != s7OK:
		case n != it.size || (kind == 3) != (it.kind == 1):
			it.result = s7Mismatch
		case s.m.plc.RefuseWrites:
			it.result = s7Denied
		default:
			it.area.Fill()
			if it.kind == 1 {
				it.area.SetBit(it.offset*8+it.bit, value[0]&1 != 0)
			} else {
				copy(it.area.Data[it.offset:], value)
			}
			it.area.Take(it.offset, it.size)
			s.m.plc.Apply()
		}
		s.note("write", it, true)
		out = append(out, it.result)
	}
	return s7Reply(ref, 0, []byte{5, params[1]}, out)
}

// userdata answers questions about the CPU: its system status lists and its
// clock.
func (s *s7Session) userdata(ref, params, data []byte) []byte {
	if len(params) < 8 || !bytes.Equal(params[:3], []byte{0, 1, 0x12}) {
		return nil
	}
	group, sub, d := params[5]&0x0F, params[6], s.m.plc
	answer := func(seq, last byte, code uint16, body []byte) []byte {
		p := []byte{0, 1, 0x12, 8, 0x12, 0x80 | group, sub, seq, 0, last, byte(code >> 8), byte(code)}
		out := []byte{0x0A, 0, 0, 0}
		if code == 0 {
			out = append([]byte{0xFF, 9, byte(len(body) >> 8), byte(len(body))}, body...)
		}
		b := []byte{0x32, 7, 0, 0, ref[0], ref[1], 0, 12, byte(len(out) >> 8), byte(len(out))}
		return append(append(b, p...), out...)
	}
	part := func(seq byte, body []byte) []byte {
		room := s.pdu - 10 - 12 - 4
		if len(body) <= room {
			s.more = nil
			return answer(seq, 0, 0, body)
		}
		s.more, s.moreSeq = body[room:], seq
		return answer(seq, 1, 0, body[:room])
	}
	switch {
	case s.pdu == 0:
		return nil
	case group == 4 && sub == 1 && len(params) >= 12 && s.more != nil: // the rest
		return part(s.moreSeq, s.more)
	case group == 4 && sub == 1 && len(data) >= 8:
		id, index := binary.BigEndian.Uint16(data[4:]), binary.BigEndian.Uint16(data[6:])
		list := s.m.statusList(id, index)
		what := fmt.Sprintf("status list %04X, index %d", id, index)
		if list == nil {
			d.Note("read", "no such list", what, false)
			return answer(1, 0, 0xD401, nil)
		}
		d.Note("read", "OK", what, false)
		return part(1, list)
	case group == 7 && sub == 1:
		t := d.Clock()
		d.Note("read", "OK", "the clock", false)
		two := func(n int) byte { return byte(n/10<<4 | n%10) }
		return answer(1, 0, 0, []byte{0, two(t.Year() / 100), two(t.Year() % 100), two(int(t.Month())), two(t.Day()), two(t.Hour()), two(t.Minute()), two(t.Second()),
			two(t.Nanosecond() / 1e7), byte(t.Nanosecond()/1e6%10<<4) | byte(t.Weekday()+1)})
	}
	d.Note("request", "not available", fmt.Sprintf("function group %d, %d", group, sub), false)
	return answer(1, 0, 0x8104, nil)
}

func (m *s7Memory) statusList(id, index uint16) []byte {
	var records [][]byte
	text := func(n uint16, s string, size int) {
		b := make([]byte, 2+size)
		binary.BigEndian.PutUint16(b, n)
		copy(b[2:], s)
		records = append(records, b)
	}
	const order = "SMPLC SIMULATED CPU "
	switch id {
	case 0x0011: // the module
		for _, n := range []uint16{1, 6, 7} {
			b := make([]byte, 28)
			binary.BigEndian.PutUint16(b, n)
			copy(b[2:22], order)
			copy(b[24:], []byte{'V', 1, 0, 0})
			records = append(records, b)
		}
	case 0x001C: // the names of its parts
		for _, r := range []struct {
			n uint16
			s string
		}{{1, m.plc.Cfg.Name}, {2, "smplc"}, {3, "Tank"}, {4, "Simulated"}, {5, "SMPLC-" + m.plc.Cfg.Name}, {7, "Simulated CPU"}, {8, ""}, {9, ""}, {10, ""}, {11, ""}} {
			text(r.n, r.s, 32)
		}
	case 0x0131:
		if index != 1 {
			return nil
		}
		b := make([]byte, 40)
		binary.BigEndian.PutUint16(b, 1)
		binary.BigEndian.PutUint16(b[2:], s7PDU)
		binary.BigEndian.PutUint16(b[4:], 16)
		records = append(records, b)
	case 0x0424: // whether it runs
		b := make([]byte, 20)
		copy(b, []byte{0x51, 0x44, 0xFF, 8})
		if m.plc.Stopped {
			b[1], b[3] = 0x43, 4
		}
		records = append(records, b)
	default:
		return nil
	}
	out := binary.BigEndian.AppendUint16(nil, id)
	out = binary.BigEndian.AppendUint16(out, index)
	out = binary.BigEndian.AppendUint16(out, uint16(len(records[0])))
	out = binary.BigEndian.AppendUint16(out, uint16(len(records)))
	for _, r := range records {
		out = append(out, r...)
	}
	return out
}
