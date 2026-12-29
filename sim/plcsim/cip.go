package plcsim

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// EtherNet/IP with the services by which clients read and write tags by name:
// in Rockwell's Logix controllers (publication 1756-PM020) and, with small
// differences, Omron's NJ and NX.

// The types of tags.
const (
	cipBool  = 0xC1
	cipSint  = 0xC2
	cipInt   = 0xC3
	cipDint  = 0xC4
	cipLint  = 0xC5
	cipUdint = 0xC8
	cipReal  = 0xCA
	cipLreal = 0xCB
	cipText  = 0xD0
	cipWord  = 0xD2
	cipDword = 0xD3
)

var cipSizes = map[uint16]int{cipBool: 1, cipSint: 1, cipInt: 2, cipDint: 4, cipLint: 8, cipUdint: 4, cipReal: 4, cipLreal: 8, cipWord: 2, cipDword: 4}

var cipTypes = map[plantsim.Type]uint16{plantsim.Bool: cipBool, plantsim.Int: cipInt, plantsim.Dint: cipDint, plantsim.Real: cipReal,
	plantsim.Lreal: cipLreal, plantsim.Word: cipWord, plantsim.Dword: cipDword}

// The statuses of an answer.
const (
	cipConnection = 0x01
	cipPath       = 0x04
	cipNoObject   = 0x05
	cipPartial    = 0x06
	cipNoService  = 0x08
	cipNoWrite    = 0x0F
	cipShort      = 0x13
	cipNoAttr     = 0x14
	cipLong       = 0x15
	cipEmbedded   = 0x1E
	cipGeneral    = 0xFF // with an extended status
	cipBeyond     = 0x2105
	cipMismatch   = 0x2107
)

var cipErrors = map[int]string{cipConnection: "connection failure", cipPath: "no such tag", cipNoObject: "no such object", cipPartial: "part of it",
	cipNoService: "service not available", cipNoWrite: "permission denied", cipShort: "too short", cipNoAttr: "no such attribute", cipLong: "too long",
	cipEmbedded: "one of them failed", cipBeyond: "beyond the end of the tag", cipMismatch: "wrong data type"}

type cipMember struct {
	name   string
	kind   uint16
	offset int
	bit    int // of a BOOL
	count  int // of an array
}

type cipStruct struct {
	id, handle uint16
	name       string // as the template has it
	size       int
	members    []cipMember
}

type cipTag struct {
	name  string
	kind  uint16
	of    *cipStruct // for a structure
	count int        // of an array, else 0
	area  *plantsim.Area
}

type cipController struct {
	plc     *PLC
	omron   bool
	tags    []*cipTag // the instance of tag i is i+1
	structs []*cipStruct
	ids     uint32
}

func (c *cipController) add(name string, kind uint16, of *cipStruct, count int) *cipTag {
	size := cipSizes[kind]
	switch {
	case of != nil:
		size = of.size
	case kind == cipText:
		size = plantsim.StringLen
	}
	text := plantsim.Logix
	if c.omron {
		text = plantsim.Plain
	}
	t := &cipTag{name, kind, of, count, plantsim.NewArea(name, size*max(1, count), plantsim.Little, text)}
	c.tags = append(c.tags, t)
	return t
}

// addVars makes a tag of each value of the program, without those in BCD if
// the make has no such thing.
func (c *cipController) addVars(text *cipStruct, bcd bool) map[string]plantsim.Var {
	vars := map[string]plantsim.Var{}
	for _, v := range c.plc.Program.Vars() {
		vars[v.Name] = v
		if (v.Type == plantsim.Word || v.Type == plantsim.Dword) && !bcd {
			continue
		}
		kind, count, of := cipTypes[v.Type], 0, (*cipStruct)(nil)
		if v.Len > 1 {
			count = v.Len
		}
		if v.Type == plantsim.String {
			kind, of = cipText, text
		}
		c.plc.slots = append(c.plc.slots, c.add(v.Name, kind, of, count).area.Add(v, 0, 0, v.Name))
	}
	// Types that the process has no use for.
	copy(c.add("Signed8", cipSint, nil, 0).area.Data, []byte{0x9C})
	binary.LittleEndian.PutUint64(c.add("Signed64", cipLint, nil, 0).area.Data, 1234567890123)
	binary.LittleEndian.PutUint32(c.add("Unsigned32", cipUdint, nil, 0).area.Data, 4000000000)
	c.plc.facts = append(c.plc.facts, [2]string{"Other tags", "Signed8 (SINT, -100), Signed64 (LINT, 1234567890123), Unsigned32 (UDINT, 4000000000)"})
	return vars
}

func openLogix(p *PLC) error {
	c := &cipController{plc: p}
	text := &cipStruct{0xFCE, 0x0FCE, "ASCIISTRING82", 88, []cipMember{{"LEN", cipDint, 0, 0, 0}, {"DATA", cipSint, 4, 0, 82}}}
	pump := &cipStruct{0x1A2, 0x5E21, "PumpData", 12, []cipMember{{"ZZZZZZZZZZPumpData0", cipSint, 0, 0, 0}, {"Run", cipBool, 0, 0, 0},
		{"Running", cipBool, 0, 1, 0}, {"Fault", cipBool, 0, 2, 0}, {"Hours", cipReal, 4, 0, 0}, {"Starts", cipDint, 8, 0, 0}}}
	c.structs = []*cipStruct{text, pump}
	vars := c.addVars(text, false)
	one := func(name string, i int) plantsim.Var {
		v := vars[name]
		all := v.Ref
		v.Len, v.Ref = 1, func(int) any { return all(i) }
		return v
	}
	also := func(t *cipTag, v plantsim.Var, offset, bit int, address string) {
		p.slots = append(p.slots, t.area.Add(v, offset, bit, address))
	}
	pumps := c.add("Pumps", 0, pump, 2)
	for i, n := range []string{"Pump1", "Pump2"} {
		at := fmt.Sprintf("Pumps[%d].", i)
		also(pumps, vars[n+"Run"], 12*i, 0, at+"Run")
		also(pumps, vars[n+"Running"], 12*i, 1, at+"Running")
		also(pumps, vars[n+"Fault"], 12*i, 2, at+"Fault")
		also(pumps, one("RunHours", i), 12*i+4, 0, at+"Hours")
		also(pumps, one("Starts", i), 12*i+8, 0, at+"Starts")
	}
	alarms := c.add("Alarms", cipDword, nil, 1)
	for i, n := range []string{"Pump1Fault", "Pump2Fault", "HighLevel", "LowLevel", "SensorFault"} {
		also(alarms, vars[n], 0, i, fmt.Sprintf("Alarms[%d]", i))
	}
	also(c.add("Program:MainProgram.Beat", cipInt, nil, 0), vars["Heartbeat"], 0, 0, "Program:MainProgram.Beat")
	p.facts = append([][2]string{{"Slot", fmt.Sprint(p.cfg.Slot)}}, p.facts...)
	c.serve()
	return nil
}

func openNJ(p *PLC) error {
	c := &cipController{plc: p, omron: true}
	c.addVars(nil, true)
	c.serve()
	return nil
}

func (c *cipController) serve() {
	c.plc.session = func(conn net.Conn) plantsim.Session {
		return &cipSession{c: c, local: conn.LocalAddr(), connections: map[uint32]*cipConnected{}}
	}
	c.plc.udp = func(b []byte, _ net.Addr) []byte {
		if len(b) < 24 {
			return nil
		}
		switch binary.LittleEndian.Uint16(b) {
		case 0x04, 0x63:
			s := &cipSession{c: c}
			reply, _ := s.Handle(b)
			return reply
		}
		return nil
	}
}

// cipConnected is a connection that a client opened within its session.
type cipConnected struct {
	to     uint32 // the client's number of it
	size   int    // the longest answer
	serial [8]byte
}

type cipSession struct {
	c           *cipController
	local       net.Addr
	id          uint32
	connections map[uint32]*cipConnected
}

func (s *cipSession) Read(r *bufio.Reader) ([]byte, error) {
	b := make([]byte, 24)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	b = append(b, make([]byte, binary.LittleEndian.Uint16(b[2:]))...)
	_, err := io.ReadFull(r, b[24:])
	return b, err
}

func (s *cipSession) Handle(b []byte) ([]byte, bool) {
	le := binary.LittleEndian
	command, body := le.Uint16(b), b[24:]
	answer := func(status uint32, body []byte) []byte {
		out := append([]byte(nil), b[:24]...)
		le.PutUint16(out[2:], uint16(len(body)))
		le.PutUint32(out[4:], s.id)
		le.PutUint32(out[8:], status)
		return append(out, body...)
	}
	switch command {
	case 0x00:
		return nil, true
	case 0x04: // list services
		item := append([]byte{1, 0, 0, 1, 20, 0, 1, 0, 0x20, 0}, "Communications\x00\x00"...)
		return answer(0, item), true
	case 0x63: // list identity
		id := s.c.identity()
		item := []byte{1, 0, 0x0C, 0, 0, 0, 1, 0, 0, 2}
		address, port := net.IPv4zero.To4(), 44818
		if a, ok := s.local.(*net.TCPAddr); ok {
			port = a.Port
			if v4 := a.IP.To4(); v4 != nil {
				address = v4
			}
		}
		item = append(item, byte(port>>8), byte(port))
		item = append(append(item, address...), make([]byte, 8)...)
		item = append(append(item, id...), 3)
		le.PutUint16(item[4:], uint16(len(item)-6))
		return answer(0, item), true
	case 0x64: // list interfaces
		return answer(0, []byte{0, 0}), true
	case 0x65: // register session
		if len(body) != 4 || le.Uint16(body) != 1 || s.id != 0 {
			return answer(0x69, body), true
		}
		s.c.ids++
		s.id = 0x10000 + s.c.ids
		s.c.plc.Note("connect", "OK", "session registered", false)
		return answer(0, body), true
	case 0x66:
		return nil, false
	case 0x6F, 0x70:
		if s.id == 0 || le.Uint32(b[4:]) != s.id {
			return answer(0x64, nil), true
		}
		if reply := s.items(command == 0x70, body); reply != nil {
			return answer(0, reply), true
		}
		return answer(3, nil), true
	}
	return answer(1, nil), true
}

// items takes the message out of its packet, has it answered and packs the
// answer.
func (s *cipSession) items(connected bool, b []byte) []byte {
	le := binary.LittleEndian
	if len(b) < 8 || le.Uint16(b[6:]) < 2 {
		return nil
	}
	var kinds [2]uint16
	var data [2][]byte
	rest := b[8:]
	for i := range data {
		if len(rest) < 4 || len(rest) < 4+int(le.Uint16(rest[2:])) {
			return nil
		}
		n := int(le.Uint16(rest[2:]))
		kinds[i], data[i], rest = le.Uint16(rest), rest[4:4+n], rest[4+n:]
	}
	pack := func(a, d uint16, address, message []byte) []byte {
		out := []byte{0, 0, 0, 0, 0, 0, 2, 0}
		out = le.AppendUint16(le.AppendUint16(out, a), uint16(len(address)))
		out = append(out, address...)
		out = le.AppendUint16(le.AppendUint16(out, d), uint16(len(message)))
		return append(out, message...)
	}
	if !connected {
		if kinds != [2]uint16{0, 0xB2} || len(data[1]) < 2 {
			return nil
		}
		return pack(0, 0xB2, nil, s.message(data[1], 504))
	}
	if kinds != [2]uint16{0xA1, 0xB1} || len(data[0]) != 4 || len(data[1]) < 4 {
		return nil
	}
	c := s.connections[le.Uint32(data[0])]
	if c == nil {
		return nil
	}
	reply := append(append([]byte(nil), data[1][:2]...), s.message(data[1][2:], c.size-2)...)
	return pack(0xA1, 0xB1, le.AppendUint32(nil, c.to), reply)
}

// cipSegment is a step of a path: a name, an element, or a class, instance or
// attribute.
type cipSegment struct {
	kind byte // 's' name, 'e' element, 'c', 'i', 'a', or 'd' a part of the data
	name string
	n    int // for 'd' where the part begins
	size int // of the part
}

func cipParsePath(b []byte) (out []cipSegment, ok bool) {
	for len(b) > 0 {
		switch b[0] {
		case 0x91:
			if len(b) < 2 || len(b) < 2+int(b[1])+int(b[1])%2 || b[1] == 0 {
				return nil, false
			}
			n := int(b[1])
			// Some clients put the whole name into one segment.
			for part := range strings.SplitSeq(string(b[2:2+n]), ".") {
				out = append(out, cipSegment{kind: 's', name: part})
			}
			b = b[2+n+n%2:]
			continue
		case 0x20, 0x24, 0x28, 0x30:
			if len(b) < 2 {
				return nil, false
			}
			out = append(out, cipSegment{kind: map[byte]byte{0x20: 'c', 0x24: 'i', 0x28: 'e', 0x30: 'a'}[b[0]], n: int(b[1])})
			b = b[2:]
		case 0x21, 0x25, 0x29, 0x31:
			if len(b) < 4 {
				return nil, false
			}
			out = append(out, cipSegment{kind: map[byte]byte{0x21: 'c', 0x25: 'i', 0x29: 'e', 0x31: 'a'}[b[0]], n: int(binary.LittleEndian.Uint16(b[2:]))})
			b = b[4:]
		case 0x26, 0x2A:
			if len(b) < 6 {
				return nil, false
			}
			out = append(out, cipSegment{kind: map[byte]byte{0x26: 'i', 0x2A: 'e'}[b[0]], n: int(binary.LittleEndian.Uint32(b[2:]) & 0x7FFFFFFF)})
			b = b[6:]
		case 0x80: // a simple data segment, by which Omron reads a part
			if len(b) < 8 || b[1] != 3 {
				return nil, false
			}
			out = append(out, cipSegment{kind: 'd', n: int(binary.LittleEndian.Uint32(b[2:]) & 0x7FFFFFFF), size: int(binary.LittleEndian.Uint16(b[6:]))})
			b = b[8:]
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
}

func cipReply(service byte, status int, data []byte) []byte {
	if status > 0xFF {
		return append([]byte{service | 0x80, 0, cipGeneral, 1, byte(status), byte(status >> 8)}, data...)
	}
	if status == cipPath || status == cipNoObject {
		return []byte{service | 0x80, 0, byte(status), 1, 0, 0}
	}
	return append([]byte{service | 0x80, 0, byte(status), 0}, data...)
}

// message answers one request with at most room bytes.
func (s *cipSession) message(b []byte, room int) []byte {
	service, n := b[0], 2*int(b[1])
	if len(b) < 2+n {
		return cipReply(service, cipShort, nil)
	}
	path, ok := cipParsePath(b[2 : 2+n])
	data, c := b[2+n:], s.c
	if !ok {
		return cipReply(service, cipPath, nil)
	}
	class, instance := -1, 0
	if path[0].kind == 'c' {
		class = path[0].n
		if len(path) > 1 && path[1].kind == 'i' {
			instance = path[1].n
		}
	}
	switch {
	case class == 0x06:
		return s.connectionManager(service, data)
	case class == 0x02 && service == 0x0A:
		return s.multiple(data, room)
	case service == 0x55 && !c.omron:
		return c.list(path, data, room)
	case class == -1 || class == 0x6B && len(path) > 1:
		return c.access(service, path, data, room)
	}
	status, out := c.object(service, class, instance, path, data, room)
	result := "OK"
	if status != 0 {
		result = fmt.Sprintf("%02X, %s", status, cipErrors[status])
	}
	c.plc.Note("read", result, fmt.Sprintf("class %02X, instance %d, service %02X", class, instance, service), false)
	return cipReply(service, status, out)
}

func (s *cipSession) multiple(b []byte, room int) []byte {
	le := binary.LittleEndian
	if len(b) < 2 {
		return cipReply(0x0A, cipShort, nil)
	}
	n := int(le.Uint16(b))
	if n == 0 || len(b) < 2+2*n {
		return cipReply(0x0A, cipShort, nil)
	}
	head, body, status := le.AppendUint16(nil, uint16(n)), []byte(nil), 0
	for i := range n {
		from, to := int(le.Uint16(b[2+2*i:])), len(b)
		if i+1 < n {
			to = int(le.Uint16(b[4+2*i:]))
		}
		if from < 2+2*n || to > len(b) || from+2 > to {
			return cipReply(0x0A, cipShort, nil)
		}
		head = le.AppendUint16(head, uint16(2+2*n+len(body)))
		reply := s.message(b[from:to], room-4-2-2*n-len(body)-4*(n-1-i))
		if reply[2] != 0 {
			status = cipEmbedded
		}
		body = append(body, reply...)
	}
	return cipReply(0x0A, status, append(head, body...))
}

func (s *cipSession) connectionManager(service byte, b []byte) []byte {
	le, d := binary.LittleEndian, s.c.plc
	refuse := func(extended uint16, serial []byte, what string) []byte {
		d.Note("connect", fmt.Sprintf("refused, %04X", extended), what, false)
		out := []byte{service | 0x80, 0, cipConnection, 1, byte(extended), byte(extended >> 8)}
		return append(append(out, serial...), 0, 0)
	}
	// The way to the CPU over the backplane. A client that leaves it out
	// talks to whatever has the address, which is the CPU as well.
	here := func(path []byte) bool {
		return len(path) < 2 || path[0] != 1 || int(path[1]) == d.cfg.Slot
	}
	switch service {
	case 0x52: // unconnected send
		if len(b) < 4 {
			return cipReply(service, cipShort, nil)
		}
		n := int(le.Uint16(b[2:]))
		end := 4 + n + n%2
		if len(b) < end+2 || n < 2 || len(b) < end+2+2*int(b[end]) {
			return cipReply(service, cipShort, nil)
		}
		if route := b[end+2 : end+2+2*int(b[end])]; !here(route) {
			return refuse(0x0312, nil, fmt.Sprintf("no CPU in slot %d", route[1]))
		}
		return s.message(b[4:4+n], 504)
	case 0x54, 0x5B: // forward open, large forward open
		wide := 2
		if service == 0x5B {
			wide = 4
		}
		head := 22 + 4 + wide + 4 + wide
		if len(b) < head+2 || len(b) < head+2+2*int(b[head+1]) {
			return cipReply(service, cipShort, nil)
		}
		c := &cipConnected{to: le.Uint32(b[6:])}
		copy(c.serial[:], b[10:18])
		if path := b[head+2:]; !here(path) {
			return refuse(0x0312, c.serial[:], fmt.Sprintf("no CPU in slot %d", path[1]))
		}
		if wide == 2 {
			c.size = int(le.Uint16(b[30+wide:]) & 0x1FF)
		} else {
			c.size = int(le.Uint16(b[30+wide:]))
		}
		if c.size < 32 || c.size > 4002 {
			return refuse(0x0109, c.serial[:], fmt.Sprintf("connection of %d bytes", c.size))
		}
		for _, other := range s.connections {
			if other.serial == c.serial {
				return refuse(0x0100, c.serial[:], "connection exists already")
			}
		}
		if len(s.connections) >= 32 {
			return refuse(0x0113, c.serial[:], "too many connections")
		}
		s.c.ids++
		id := 0x20000000 + s.c.ids
		s.connections[id] = c
		d.Note("connect", "OK", fmt.Sprintf("answers up to %d bytes", c.size), false)
		out := le.AppendUint32(nil, id)
		out = append(le.AppendUint32(out, c.to), c.serial[:]...)
		out = append(out, b[22:26]...) // the packet intervals as asked for
		out = append(out, b[26+wide:30+wide]...)
		return cipReply(service, 0, append(out, 0, 0))
	case 0x4E: // forward close
		if len(b) < 10 {
			return cipReply(service, cipShort, nil)
		}
		for id, c := range s.connections {
			if bytes.Equal(c.serial[:], b[2:10]) {
				delete(s.connections, id)
				return cipReply(service, 0, append(c.serial[:], 0, 0))
			}
		}
		return refuse(0x0107, b[2:10], "no such connection")
	}
	return cipReply(service, cipNoService, nil)
}

// cipPlace is what a path leads to.
type cipPlace struct {
	tag     *cipTag
	kind    uint16
	of      *cipStruct
	offset  int
	bit     int // of a BOOL within a structure, else -1
	count   int // elements from there to the end
	size    int // of an element
	address string
}

func (c *cipController) find(path []cipSegment) *cipPlace {
	var t *cipTag
	if path[0].kind == 'c' {
		if path[1].n < 1 || path[1].n > len(c.tags) {
			return nil
		}
		t, path = c.tags[path[1].n-1], path[2:]
	} else {
		name := path[0].name
		path = path[1:]
		if strings.HasPrefix(strings.ToLower(name), "program:") && len(path) > 0 {
			name, path = name+"."+path[0].name, path[1:]
		}
		for _, other := range c.tags {
			if strings.EqualFold(other.name, name) {
				t = other
			}
		}
		if t == nil {
			return nil
		}
	}
	p := &cipPlace{tag: t, kind: t.kind, of: t.of, bit: -1, count: max(1, t.count), address: t.name}
	array := t.count > 0
	for _, s := range path {
		p.size = p.element()
		switch {
		case s.kind == 'e' && array && s.n < p.count:
			p.offset += s.n * p.size
			p.count -= s.n
			p.address += fmt.Sprintf("[%d]", s.n)
			array = false
		case s.kind == 's' && p.of != nil:
			var m *cipMember
			for i := range p.of.members {
				if strings.EqualFold(p.of.members[i].name, s.name) {
					m = &p.of.members[i]
				}
			}
			if m == nil {
				return nil
			}
			p.offset += m.offset
			p.kind, p.of, p.count, array = m.kind, nil, max(1, m.count), m.count > 0
			if m.kind == cipBool {
				p.bit = m.bit
			}
			p.address += "." + m.name
		default:
			return nil
		}
	}
	p.size = p.element()
	return p
}

func (p *cipPlace) element() int {
	switch {
	case p.of != nil:
		return p.of.size
	case p.kind == cipText:
		return plantsim.StringLen
	}
	return cipSizes[p.kind]
}

// header is the type as it stands before data.
func (p *cipPlace) header() []byte {
	if p.of != nil {
		return []byte{0xA0, 2, byte(p.of.handle), byte(p.of.handle >> 8)}
	}
	return []byte{byte(p.kind), 0}
}

// access reads and writes tags.
func (c *cipController) access(service byte, path []cipSegment, b []byte, room int) []byte {
	name, write, what := "read", service == 0x4D || service == 0x53 || service == 0x4E, ""
	if write {
		name = "write"
	}
	done := func(status int, data []byte) []byte {
		result := "OK"
		if status != 0 {
			result = fmt.Sprintf("%02X, %s", status, cipErrors[status])
		}
		c.plc.Note(name, result, what, write)
		return cipReply(service, status, data)
	}
	var part *cipSegment
	if last := &path[len(path)-1]; c.omron && last.kind == 'd' && len(path) > 1 {
		part, path = last, path[:len(path)-1]
	}
	p := c.find(path)
	if p == nil {
		for _, s := range path {
			what = strings.TrimPrefix(what+"."+s.name, ".")
		}
		return done(cipPath, nil)
	}
	what = p.address
	le, area := binary.LittleEndian, p.tag.area
	if write && c.plc.RefuseWrites {
		return done(cipNoWrite, nil)
	}
	if part != nil && p.kind != cipBool && p.kind != cipText {
		size := part.size
		if p.offset != 0 || part.n+size > p.count*p.size || size == 0 || size > room-4-2 {
			return done(cipBeyond, nil)
		}
		what += fmt.Sprintf(", bytes %d to %d", part.n, part.n+size-1)
		area.Fill()
		if service == 0x4C {
			return done(0, append(p.header(), area.Data[part.n:part.n+size]...))
		}
		if service != 0x4D || len(b) != 4+size {
			return done(cipShort, nil)
		}
		if !bytes.Equal(b[:2], p.header()) {
			return done(cipMismatch, nil)
		}
		copy(area.Data[part.n:], b[4:])
		area.Take(part.n, size)
		c.plc.Apply()
		return done(0, nil)
	}
	if service == 0x01 && c.omron { // the type of a variable
		what = "type of " + what
		out := le.AppendUint32(nil, uint32(p.size))
		if p.tag.count == 0 || p.offset != 0 {
			return done(0, append(append(out, byte(p.kind)), make([]byte, 19)...))
		}
		out = append(out, 0xA3, byte(p.kind), 1, 0)
		out = le.AppendUint32(out, uint32(p.count))
		return done(0, append(out, make([]byte, 20)...))
	}
	switch service {
	case 0x4C, 0x52: // read, read a fragment
		want := 2
		if service == 0x52 {
			want = 6
		}
		if len(b) != want {
			return done(cipShort, nil)
		}
		n, skip := int(le.Uint16(b)), 0
		if service == 0x52 {
			skip = int(le.Uint32(b[2:]))
		}
		if n != 1 {
			what += ", " + plural(n, "element")
		}
		size := n * p.size
		if n < 1 || n > p.count || skip < 0 || skip >= size {
			return done(cipBeyond, nil)
		}
		area.Fill()
		if p.kind == cipBool {
			value := area.Data[p.offset] & 1
			if p.bit >= 0 {
				value = area.Data[p.offset] >> p.bit & 1
			}
			data := append(p.header(), value)
			if c.omron { // a second byte says whether the value is forced
				data = append(data, 0)
			}
			return done(0, data)
		}
		if p.kind == cipText && c.omron {
			text := bytes.TrimRight(area.Data[p.offset:p.offset+p.size], "\x00")
			return done(0, append(append(p.header(), byte(len(text)), 0), text...))
		}
		data, status := area.Data[p.offset+skip:p.offset+size], 0
		if most := room - 4 - len(p.header()); len(data) > most {
			unit := p.size
			if p.of != nil {
				unit = 4
			}
			if most -= most % unit; most <= 0 || c.omron {
				return done(0x11, nil) // the answer is too long
			}
			data, status = data[:most], cipPartial
		}
		return done(status, append(p.header(), data...))
	case 0x4D, 0x53: // write, write a fragment
		head := p.header()
		if len(b) < len(head)+2 {
			return done(cipShort, nil)
		}
		if !bytes.Equal(b[:len(head)], head) {
			return done(cipMismatch, nil)
		}
		n, data, skip := int(le.Uint16(b[len(head):])), b[len(head)+2:], 0
		if n != 1 {
			what += ", " + plural(n, "element")
		}
		size := n * p.size
		if service == 0x53 {
			if len(data) < 4 {
				return done(cipShort, nil)
			}
			skip, data = int(le.Uint32(data)), data[4:]
		}
		if n < 1 || n > p.count || skip < 0 {
			return done(cipBeyond, nil)
		}
		if skip+len(data) > size && p.kind != cipBool && p.kind != cipText {
			return done(cipLong, nil)
		}
		area.Fill()
		switch {
		case p.kind == cipBool:
			if len(data) < 1 || len(data) > 2 {
				return done(cipShort, nil)
			}
			area.SetBit(8*p.offset+max(0, p.bit), data[0] != 0)
			area.Take(p.offset, 1)
			c.plc.Apply()
			return done(0, nil)
		case p.kind == cipText && c.omron:
			if len(data) < 2 || len(data)-2 < int(le.Uint16(data)) || int(le.Uint16(data)) > p.size {
				return done(cipLong, nil)
			}
			clear(area.Data)
			copy(area.Data, data[2:2+le.Uint16(data)])
		case service == 0x4D && len(data) != size:
			return done(cipShort, nil)
		default:
			copy(area.Data[p.offset+skip:], data)
		}
		area.Take(p.offset+skip, max(1, len(data)))
		c.plc.Apply()
		return done(0, nil)
	case 0x4E: // change some bits
		if len(b) < 2 || int(le.Uint16(b)) != p.size || len(b) != 2+2*p.size || p.of != nil || p.kind == cipReal || p.kind == cipLreal || c.omron {
			return done(cipShort, nil)
		}
		area.Fill()
		for i := range p.size {
			area.Data[p.offset+i] = (area.Data[p.offset+i] | b[2+i]) & b[2+p.size+i]
		}
		area.Take(p.offset, p.size)
		c.plc.Apply()
		return done(0, nil)
	}
	name, what = "request", fmt.Sprintf("service %02X for %s", service, what)
	return done(cipNoService, nil)
}

// list answers which tags there are, from an instance on.
func (c *cipController) list(path []cipSegment, b []byte, room int) []byte {
	const service = 0x55
	program := ""
	if path[0].kind == 's' {
		program, path = path[0].name+".", path[1:]
	}
	le := binary.LittleEndian
	if len(path) < 1 || path[0].kind != 'c' || path[0].n != 0x6B || len(b) < 2 || len(b) != 2+2*int(le.Uint16(b)) {
		return cipReply(service, cipPath, nil)
	}
	from := 0
	if len(path) > 1 {
		from = path[1].n
	}
	var out []byte
	status := 0
	entry := func(id int, name string, kind uint16, count, size int) bool {
		e := le.AppendUint32(nil, uint32(id))
		for i := 2; i < len(b); i += 2 {
			switch le.Uint16(b[i:]) {
			case 1:
				e = append(le.AppendUint16(e, uint16(len(name))), name...)
			case 2:
				e = le.AppendUint16(e, kind)
			case 3, 5, 6:
				e = le.AppendUint32(e, uint32(0x1000*id))
			case 7:
				e = le.AppendUint16(e, uint16(size))
			case 8:
				e = append(le.AppendUint32(e, uint32(count)), make([]byte, 8)...)
			case 10:
				e = append(e, 0) // read and write
			default:
				status = cipNoAttr
				return false
			}
		}
		if len(out)+len(e) > room-4 {
			status = cipPartial
			return false
		}
		out = append(out, e...)
		return true
	}
	what := "list of tags"
	if program != "" {
		what += " of " + strings.TrimSuffix(program, ".")
	}
	for i, t := range c.tags {
		name, inside := strings.CutPrefix(t.name, program)
		if i+1 < from || !inside || program == "" && strings.HasPrefix(name, "Program:") {
			continue
		}
		kind, size := t.kind, cipSizes[t.kind]
		if t.of != nil {
			kind, size = 0x8000|t.of.id, t.of.size
		}
		if t.count > 0 {
			kind |= 0x2000
		}
		if !entry(i+1, name, kind, t.count, size) {
			break
		}
	}
	if last := len(c.tags) + 1; program == "" && status == 0 && from <= last {
		entry(last, "Program:MainProgram", 0x1068, 0, 0)
	}
	c.plc.Note("read", map[bool]string{true: "OK", false: "part of it"}[status == 0], what, false)
	return cipReply(service, status, out)
}

// identity is vendor, type, product code, revision, status, serial number and
// name.
func (c *cipController) identity() []byte {
	le := binary.LittleEndian
	vendor, code, name := uint16(1), uint16(0xFFF0), "SMPLC LOGIX SIMULATOR"
	if c.omron {
		vendor, name = 47, "SMPLC NJ SIMULATOR"
	}
	status := uint16(0x3060) // remote run
	if c.plc.Stopped {
		status = 0x3070
	}
	out := le.AppendUint16(nil, vendor)
	out = le.AppendUint16(out, 0x0E)
	out = le.AppendUint16(out, code)
	out = le.AppendUint16(append(out, 32, 11), status)
	out = le.AppendUint32(out, 0x51000000+uint32(c.plc.Cfg.Seed))
	return append(append(out, byte(len(name))), name...)
}

// object answers questions about the controller itself.
func (c *cipController) object(service byte, class, instance int, path []cipSegment, b []byte, room int) (int, []byte) {
	le := binary.LittleEndian
	var attributes func(n uint16) []byte
	switch class {
	case 0x01:
		id := c.identity()
		if service == 0x01 {
			return 0, id
		}
		attributes = func(n uint16) []byte {
			switch n {
			case 1, 2, 3, 4, 5:
				return id[2*n-2 : 2*n]
			case 6:
				return id[10:14]
			case 7:
				return id[14:]
			}
			return nil
		}
	case 0x64: // the name of the program
		if service == 0x01 && !c.omron {
			return 0, append(le.AppendUint16(nil, uint16(len(c.plc.Cfg.Name))), c.plc.Cfg.Name...)
		}
	case 0x6C:
		var s *cipStruct
		for _, other := range c.structs {
			if int(other.id) == instance {
				s = other
			}
		}
		if s == nil {
			return cipNoObject, nil
		}
		definition := s.definition()
		if service == 0x4C {
			if len(b) != 6 {
				return cipShort, nil
			}
			from, n := int(le.Uint32(b)), int(le.Uint16(b[4:]))
			if from < 0 || from > len(definition) {
				return cipBeyond, nil
			}
			part := definition[from:min(len(definition), from+n)]
			if len(part) > room-4 {
				return cipPartial, part[:room-4]
			}
			return 0, part
		}
		attributes = func(n uint16) []byte {
			switch n {
			case 1:
				return le.AppendUint16(nil, s.handle)
			case 2:
				return le.AppendUint16(nil, uint16(len(s.members)))
			case 3:
				return []byte{0, 0} // clients ask for it, though nobody says what it is
			case 4: // in words of 32 bits, with 20 bytes that are not read
				return le.AppendUint32(nil, uint32((len(definition)+20)/4))
			case 5:
				return le.AppendUint32(nil, uint32(s.size))
			}
			return nil
		}
	case 0x8B: // the clock
		attributes = func(n uint16) []byte {
			if n == 6 || n == 0x0B {
				return le.AppendUint64(nil, uint64(c.plc.Clock().UnixMicro()))
			}
			return nil
		}
	}
	switch {
	case attributes == nil:
		return cipNoObject, nil
	case instance != 1 && class != 0x6C:
		return cipNoObject, nil
	case service == 0x0E:
		if last := path[len(path)-1]; last.kind == 'a' {
			if v := attributes(uint16(last.n)); v != nil {
				return 0, v
			}
		}
		return cipNoAttr, nil
	case service == 0x03:
		if len(b) < 2 || len(b) != 2+2*int(le.Uint16(b)) {
			return cipShort, nil
		}
		out, status := append([]byte(nil), b[:2]...), 0
		for i := 2; i < len(b); i += 2 {
			v := attributes(le.Uint16(b[i:]))
			out = append(out, b[i], b[i+1])
			if v == nil {
				out, status = append(out, cipNoAttr, 0), 0x0A
				continue
			}
			out = append(append(out, 0, 0), v...)
		}
		return status, out
	}
	return cipNoService, nil
}

// definition is a template: the members, then the names.
func (s *cipStruct) definition() []byte {
	le := binary.LittleEndian
	var out []byte
	names, rights := "", ";n"
	for _, m := range s.members {
		info, kind := m.count, m.kind
		if m.kind == cipBool {
			info = m.bit
		} else if m.count > 0 {
			kind |= 0x2000
		}
		out = le.AppendUint32(le.AppendUint16(le.AppendUint16(out, uint16(info)), kind), uint32(m.offset))
		names += m.name + "\x00"
		if strings.HasPrefix(m.name, "ZZZZ") {
			rights += "H@" // hidden
		} else {
			rights += "HC"
		}
	}
	out = append(out, s.name+rights+"\x00"+names...)
	return append(out, make([]byte, (4-len(out)%4)%4)...)
}
