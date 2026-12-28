package plcsim

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// The MC protocol (SLMP) of Mitsubishi's MELSEC PLCs with 3E and 4E frames,
// in binary or in ASCII, as an Ethernet port of a Q series CPU speaks it.

// The end codes.
const (
	mcReadOnly  = 0x0055 // online change is not permitted
	mcCount     = 0xC051
	mcRange     = 0xC056
	mcLength    = 0xC058
	mcCommand   = 0xC059
	mcNoDevice  = 0xC05B
	mcContent   = 0xC05C
	mcMaxWords  = 960
	mcMaxPoints = 7168 // points of a bit device read or written as bits
)

var mcErrors = map[int]string{mcReadOnly: "online change not permitted", mcCount: "too many points", mcRange: "beyond the last device",
	mcLength: "wrong length", mcCommand: "command not available", mcNoDevice: "no such device", mcContent: "wrong request"}

// mcDevice is a kind of device memory.
type mcDevice struct {
	name string
	code byte
	hex  bool // its numbers are hexadecimal
	bits bool
	area *plantsim.Area
}

type mcMemory struct {
	plc     *PLC
	devices []*mcDevice
}

func openMC(p *PLC) error {
	m := &mcMemory{plc: p}
	add := func(name string, code byte, points int, hex, bits bool) *plantsim.Area {
		size := points * 2
		if bits {
			size = points / 8
		}
		a := plantsim.NewArea(name, size, plantsim.Little, plantsim.Plain)
		m.devices = append(m.devices, &mcDevice{name, code, hex, bits, a})
		return a
	}
	d := add("D", 0xA8, 12288, false, false)
	add("W", 0xB4, 8192, true, false)
	add("R", 0xAF, 32768, false, false)
	add("ZR", 0xB0, 32768, true, false)
	add("SD", 0xA9, 2048, false, false)
	bits := add("M", 0x90, 8192, false, true)
	x := add("X", 0x9C, 8192, true, true)
	add("Y", 0x9D, 8192, true, true)
	add("B", 0xA0, 8192, true, true)
	add("L", 0x92, 8192, false, true)
	add("SM", 0x91, 2048, false, true)
	p.place(func(v plantsim.Var) (*plantsim.Area, int, int, string) {
		if v.Type == plantsim.Bool {
			n := bitOf[v.Name]
			return bits, n / 8, n % 8, fmt.Sprintf("M%d", n)
		}
		return d, 2 * wordOf[v.Name], 0, fmt.Sprintf("D%d", wordOf[v.Name])
	})
	// The pumps as their contacts are wired to an input card.
	for _, v := range p.Program.Vars() {
		if n := strings.Index("Pump1Running Pump2Running", v.Name); n >= 0 && v.Type == plantsim.Bool && strings.HasSuffix(v.Name, "Running") {
			p.slots = append(p.slots, x.Add(v, 2, n/13, fmt.Sprintf("X1%d", n/13)))
		}
	}
	coding := "binary"
	if p.cfg.ASCII {
		coding = "ASCII"
	}
	p.facts = [][2]string{{"Frames", "3E and 4E, " + coding}, {"32 bits", "the low word first"}}
	p.session = func(net.Conn) plantsim.Session { return mcSession{m} }
	p.udp = func(b []byte, _ net.Addr) []byte { return m.frame(b) }
	return nil
}

type mcSession struct{ m *mcMemory }

func (s mcSession) Read(r *bufio.Reader) ([]byte, error) {
	ascii := s.m.plc.cfg.ASCII
	unit := 1
	if ascii {
		unit = 2
	}
	b := make([]byte, 2*unit)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	rest := 7
	switch strings.ToUpper(string(b)) {
	case "\x50\x00", "5000":
	case "\x54\x00", "5400":
		rest = 11
	default:
		return nil, errors.New("neither a 3E nor a 4E frame")
	}
	b = append(b, make([]byte, rest*unit)...)
	if _, err := io.ReadFull(r, b[2*unit:]); err != nil {
		return nil, err
	}
	n := 0
	if ascii {
		v, err := strconv.ParseUint(string(b[len(b)-4:]), 16, 16)
		if err != nil {
			return nil, err
		}
		n = int(v)
	} else {
		n = int(binary.LittleEndian.Uint16(b[len(b)-2:]))
	}
	if n > 8192 {
		return nil, errors.New("frame too long")
	}
	head := len(b)
	b = append(b, make([]byte, n)...)
	_, err := io.ReadFull(r, b[head:])
	return b, err
}

func (s mcSession) Handle(b []byte) ([]byte, bool) {
	reply := s.m.frame(b)
	return reply, reply != nil
}

// mcReader takes a request apart in either coding.
type mcReader struct {
	b     []byte
	ascii bool
	bad   bool
}

func (r *mcReader) take(n int) []byte {
	if len(r.b) < n {
		r.bad, r.b = true, nil
		return make([]byte, n)
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *mcReader) num(size int) int {
	v := 0
	if r.ascii {
		n, err := strconv.ParseUint(string(r.take(2*size)), 16, 64)
		r.bad = r.bad || err != nil
		return int(n)
	}
	for i, c := range r.take(size) {
		v |= int(c) << (8 * i)
	}
	return v
}

// device takes a device and its number. Wide is the form of the iQ-R series.
func (r *mcReader) device(m *mcMemory, wide bool) (*mcDevice, int) {
	if !r.ascii {
		size, codeSize := 3, 1
		if wide {
			size, codeSize = 4, 2
		}
		n, code := r.num(size), r.num(codeSize)
		for _, d := range m.devices {
			if int(d.code) == code {
				return d, n
			}
		}
		return nil, n
	}
	size, codeSize := 6, 2
	if wide {
		size, codeSize = 8, 4
	}
	code, number := strings.TrimRight(string(r.take(codeSize)), "* "), strings.TrimSpace(string(r.take(size)))
	for _, d := range m.devices {
		if d.name == code {
			base := 10
			if d.hex {
				base = 16
			}
			n, err := strconv.ParseUint(number, base, 32)
			r.bad = r.bad || err != nil
			return d, int(n)
		}
	}
	return nil, 0
}

// mcWriter builds a reply in either coding.
type mcWriter struct {
	b     []byte
	ascii bool
}

func (w *mcWriter) num(v, size int) {
	if w.ascii {
		w.b = fmt.Appendf(w.b, "%0*X", 2*size, v&(1<<(8*size)-1))
		return
	}
	for i := range size {
		w.b = append(w.b, byte(v>>(8*i)))
	}
}

func (m *mcMemory) frame(b []byte) []byte {
	r := &mcReader{b: b, ascii: m.plc.cfg.ASCII}
	w := &mcWriter{ascii: r.ascii}
	// The subheader and the serial number go back as they are.
	head := 2
	four := false
	if r.ascii {
		head = 4
		four = len(b) > 0 && string(b[:min(4, len(b))]) == "5400"
	} else {
		four = len(b) > 0 && b[0] == 0x54
	}
	if four {
		head *= 3
	}
	first := append([]byte(nil), r.take(head)...)
	if r.bad || (!r.ascii && first[0] != 0x50 && !four) || (r.ascii && string(first[:4]) != "5000" && !four) {
		return nil
	}
	if r.ascii {
		first[0] = 'D'
	} else {
		first[0] += 0x80
	}
	network, station, module, multidrop := r.num(1), r.num(1), r.num(2), r.num(1)
	length := r.num(2)
	if r.bad || length != len(r.b) {
		m.plc.Note("request", mcErrors[mcLength], "", false)
		return nil
	}
	r.num(2) // how long to wait for the CPU
	command, sub := r.num(2), r.num(2)
	code := mcContent
	if !r.bad {
		code = m.command(command, sub, r, w)
	}
	out := &mcWriter{b: first, ascii: r.ascii}
	out.num(network, 1)
	out.num(station, 1)
	out.num(module, 2)
	out.num(multidrop, 1)
	if code != 0 {
		w.b = nil
		w.num(network, 1)
		w.num(station, 1)
		w.num(module, 2)
		w.num(multidrop, 1)
		w.num(command, 2)
		w.num(sub, 2)
	}
	size := 2 + len(w.b)
	if r.ascii {
		size += 2
	}
	out.num(size, 2)
	out.num(code, 2)
	return append(out.b, w.b...)
}

// span checks a stretch of points. In is whether they are counted in words.
func (m *mcMemory) span(d *mcDevice, from, count int, in bool) (offset, size, code int) {
	switch {
	case d == nil:
		return 0, 0, mcNoDevice
	case d.bits && in: // 16 points for each word
		offset, size = from/8, count*2
		if from%16 != 0 {
			return 0, 0, mcContent
		}
	case d.bits:
		offset, size = from/8, (from%8+count+7)/8
	default:
		offset, size = from*2, count*2
	}
	if !d.area.Within(offset, size) {
		return 0, 0, mcRange
	}
	return offset, size, 0
}

func (d *mcDevice) at(n int) string {
	if d == nil {
		return "?"
	}
	if d.hex {
		return fmt.Sprintf("%s%X", d.name, n)
	}
	return fmt.Sprintf("%s%d", d.name, n)
}

func (m *mcMemory) command(command, sub int, r *mcReader, w *mcWriter) (code int) {
	name, what, write := "read", "", command == 0x1401 || command == 0x1402
	if write {
		name = "write"
	}
	defer func() {
		result := "OK"
		if code != 0 {
			result = fmt.Sprintf("%04X, %s", code, mcErrors[code])
		}
		m.plc.Note(name, result, what, write)
	}()
	wide, asBits := sub&2 != 0, sub&1 != 0
	if command != 0x0101 && command != 0x0619 && sub > 3 {
		name, what = "request", fmt.Sprintf("command %04X, subcommand %04X", command, sub)
		return mcCommand
	}
	if write && m.plc.RefuseWrites {
		return mcReadOnly
	}
	switch command {
	case 0x0401, 0x1401: // a stretch
		d, from := r.device(m, wide)
		count := r.num(2)
		unit := "word"
		if asBits {
			unit = "bit"
		}
		what = fmt.Sprintf("%s, %s", d.at(from), plural(count, unit))
		if r.bad || !write && len(r.b) > 0 {
			return mcContent
		}
		if asBits && d != nil && !d.bits {
			return mcContent
		}
		if count == 0 || !asBits && count > mcMaxWords || count > mcMaxPoints {
			return mcCount
		}
		offset, size, code := m.span(d, from, count, !asBits)
		if code != 0 {
			return code
		}
		d.area.Fill()
		what = named(what, d.area.Names(offset, size))
		if asBits && count == 1 {
			what = named(d.at(from), d.area.BitName(offset, from%8))
		}
		if !write {
			m.get(d, from, offset, count, asBits, w)
			return 0
		}
		if !m.set(d, from, offset, count, asBits, r) {
			return mcLength
		}
		d.area.Take(offset, size)
		m.plc.Apply()
		return 0
	case 0x0403: // single words and double words
		n, double := r.num(1), r.num(1)
		if asBits || n+double == 0 || n+double > 192 {
			return mcCount
		}
		for i := range n + double {
			d, from := r.device(m, wide)
			count := 1
			if i >= n {
				count = 2
			}
			offset, size, code := m.span(d, from, count, true)
			if r.bad {
				return mcContent
			}
			if code != 0 {
				what = d.at(from)
				return code
			}
			d.area.Fill()
			if i < 6 {
				what += " " + named(d.at(from), d.area.Names(offset, size))
			}
			if count == 2 {
				w.num(int(binary.LittleEndian.Uint32(d.area.Data[offset:])), 4)
			} else {
				w.num(int(binary.LittleEndian.Uint16(d.area.Data[offset:])), 2)
			}
		}
		return 0
	case 0x1402:
		return m.randomWrite(r, wide, asBits, &what)
	case 0x0101: // the type of the CPU
		what = "type of the CPU"
		w.b = fmt.Appendf(w.b, "%-16s", "SMPLC-Q")
		w.num(0x0268, 2)
		return 0
	case 0x0619: // loopback
		name, what = "test", "loopback"
		n := r.num(2)
		if r.bad || n != len(r.b) || n > 960 {
			return mcLength
		}
		w.num(n, 2)
		w.b = append(w.b, r.b...)
		return 0
	}
	name, what = "request", fmt.Sprintf("command %04X", command)
	return mcCommand
}

func (m *mcMemory) get(d *mcDevice, from, offset, count int, asBits bool, w *mcWriter) {
	if !asBits {
		for i := range count {
			w.num(int(binary.LittleEndian.Uint16(d.area.Data[offset+2*i:])), 2)
		}
		return
	}
	// A bit is half a byte: the first of two is in the upper half.
	digits := make([]byte, count)
	for i := range digits {
		digits[i] = '0'
		if d.area.GetBit(from + i) {
			digits[i] = '1'
		}
	}
	if !w.ascii {
		if count%2 == 1 {
			digits = append(digits, '0')
		}
		digits, _ = hex.DecodeString(string(digits))
	}
	w.b = append(w.b, digits...)
}

func (m *mcMemory) set(d *mcDevice, from, offset, count int, asBits bool, r *mcReader) bool {
	if !asBits {
		want := 2 * count
		if r.ascii {
			want *= 2
		}
		if len(r.b) != want {
			return false
		}
		for i := range count {
			binary.LittleEndian.PutUint16(d.area.Data[offset+2*i:], uint16(r.num(2)))
		}
		return !r.bad
	}
	digits := string(r.b)
	if !r.ascii {
		digits = hex.EncodeToString(r.b)
	}
	if len(digits) != count && (r.ascii || len(digits) != count+1) {
		return false
	}
	for i := range count {
		d.area.SetBit(from+i, digits[i] == '1')
	}
	return true
}

func (m *mcMemory) randomWrite(r *mcReader, wide, asBits bool, what *string) int {
	n, double := r.num(1), 0
	if !asBits {
		double = r.num(1)
	}
	if n+double == 0 || n+double > 188 {
		return mcCount
	}
	type change struct {
		d                         *mcDevice
		from, offset, size, value int
	}
	var all []change
	for i := range n + double { // nothing is written unless all is right
		d, from := r.device(m, wide)
		count := 1
		if i >= n {
			count = 2
		}
		offset, size, code := m.span(d, from, count, !asBits)
		c := change{d, from, offset, size, 0}
		switch {
		case !asBits:
			c.value = r.num(size)
		case wide:
			c.value = r.num(2)
		default:
			c.value = r.num(1)
		}
		if i < 6 {
			*what += " " + d.at(from)
		}
		if r.bad || asBits && d != nil && !d.bits {
			return mcContent
		}
		if code != 0 {
			return code
		}
		all = append(all, c)
	}
	if len(r.b) > 0 {
		return mcLength
	}
	for _, c := range all {
		c.d.area.Fill()
		switch {
		case asBits:
			c.d.area.SetBit(c.from, c.value&1 != 0)
		case c.size == 4:
			binary.LittleEndian.PutUint32(c.d.area.Data[c.offset:], uint32(c.value))
		default:
			binary.LittleEndian.PutUint16(c.d.area.Data[c.offset:], uint16(c.value))
		}
		c.d.area.Take(c.offset, c.size)
	}
	m.plc.Apply()
	return 0
}
