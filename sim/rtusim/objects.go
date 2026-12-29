package rtusim

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"
)

var le = binary.LittleEndian

// header is the start of a request's objects.
type header struct {
	group, variation byte
	qualifier        byte
	from, to         int // of a range; all is 0 to -1
	count            int
	all              bool
	size             int // of the numbers before each object, for control
	data             []byte
}

func (h header) String() string { return fmt.Sprintf("g%dv%d", h.group, h.variation) }

// parseHeader takes a header off b. Data is what follows it.
func parseHeader(b []byte) (h header, ok bool) {
	if len(b) < 3 {
		return h, false
	}
	h = header{group: b[0], variation: b[1], qualifier: b[2]}
	b = b[3:]
	need := func(n int) bool { return len(b) >= n }
	switch h.qualifier {
	case 0x00:
		if ok = need(2); ok {
			h.from, h.to, b = int(b[0]), int(b[1]), b[2:]
		}
	case 0x01:
		if ok = need(4); ok {
			h.from, h.to, b = int(le.Uint16(b)), int(le.Uint16(b[2:])), b[4:]
		}
	case 0x06:
		h.all, ok = true, true
	case 0x07, 0x17:
		if ok = need(1); ok {
			h.count, b = int(b[0]), b[1:]
		}
	case 0x08, 0x28:
		if ok = need(2); ok {
			h.count, b = int(le.Uint16(b)), b[2:]
		}
	}
	if h.qualifier < 2 {
		ok = ok && h.to >= h.from
		h.count = h.to - h.from + 1
	}
	h.size = map[byte]int{0x17: 1, 0x28: 2}[h.qualifier]
	h.data = b
	return h, ok
}

// answer is an answer being made.
type answer struct {
	s           *session
	seq         byte
	unsolicited bool
	confirm     bool
	iin         uint16
	body        []byte
	count       int // of events
}

func (a *answer) bytes(function byte) []byte {
	r := a.s.r
	iin := a.iin
	for _, e := range r.events {
		if !e.sent {
			iin |= iinClass1 << (e.class - 1)
		}
	}
	for bit, on := range map[uint16]bool{iinNeedTime: r.needTime, iinLocal: r.local, iinRestart: r.restarted, iinOverflow: r.overflow} {
		if on {
			iin |= bit
		}
	}
	control := 0xC0 | a.seq
	if a.confirm {
		control |= 0x20
	}
	if a.unsolicited {
		control |= 0x10
	} else if a.confirm {
		a.s.confirm, a.s.confirmSeq = true, a.seq
	}
	return append([]byte{control, function, byte(iin), byte(iin >> 8)}, a.body...)
}

// room is how much more fits into the answer, less what the points
// themselves may take.
func (a *answer) room() int { return maxFragment - 4 - 512 - len(a.body) }

func (a *answer) handle(function byte, b, whole []byte) {
	r := a.s.r
	name, what := functionNames[function], ""
	if name == "" {
		name = fmt.Sprintf("function %d", function)
	}
	note := func(write bool) {
		result := "OK"
		switch {
		case a.iin&iinNoFunction != 0:
			result = "function not available"
		case a.iin&iinNoObject != 0:
			result = "no such object"
		case a.iin&iinBadRequest != 0:
			result = "wrong request"
		}
		r.Note(name, result, strings.TrimSpace(what), write)
	}
	switch function {
	case fcRead:
		what = a.read(b)
		note(false)
	case fcSelect, fcOperate, fcDirect, fcDirectNoAck:
		a.control(function, b) // makes its own notes
	case fcWrite:
		for len(b) > 0 && a.iin&iinWhatIsWrong == 0 {
			h, ok := parseHeader(b)
			if !ok {
				a.iin |= iinBadRequest
				break
			}
			what += " " + h.String()
			b = a.write(h)
		}
		note(true)
	case fcEnable, fcDisable:
		for len(b) > 0 {
			h, ok := parseHeader(b)
			if !ok || h.group != 60 || h.variation < 2 || h.variation > 4 || !h.all {
				a.iin |= iinBadRequest
				break
			}
			b = h.data
			what += fmt.Sprintf(" class %d", h.variation-1)
			if !r.cfg.Unsolicited {
				a.iin |= iinNoFunction
				break
			}
			r.enabled[h.variation-1] = function == fcEnable
		}
		note(true)
	case fcAssign:
		what = a.assign(b)
		note(true)
	case fcFreeze, fcFreezeNoAck:
		for len(b) > 0 {
			h, ok := parseHeader(b)
			if !ok || h.group != 20 || h.variation != 0 {
				a.iin |= iinNoObject
				break
			}
			b = h.data
			for i := range r.within(h, counter) {
				r.frozen[i] = frozen{uint32(r.points[counter][i].value()), r.clock(r.Clock())}
			}
			what += " " + h.String()
		}
		note(true)
	case fcDelay:
		a.body = append(a.body, 52, 2, 0x07, 1, 0, 0) // no time at all
		note(false)
	case fcRecord:
		a.s.recorded = r.Clock()
		note(false)
	case fcCold, fcWarm:
		if r.RefuseWrites {
			a.iin |= iinNoFunction
			note(true)
			return
		}
		a.body = append(a.body, 52, 2, 0x07, 1)
		a.body = le.AppendUint16(a.body, 2000)
		note(true)
		// The answer must go out before the RTU does.
		time.AfterFunc(100*time.Millisecond, func() {
			r.Mu.Lock()
			defer r.Mu.Unlock()
			r.restart(function == fcCold)
			a.s.conn.Close()
		})
	default:
		a.iin |= iinNoFunction
		note(false)
	}
}

// within ranges over the numbers of the points that a header asks for.
func (r *RTU) within(h header, k kind) func(func(int) bool) {
	return func(yield func(int) bool) {
		for i := range r.points[k] {
			if (h.all || i >= h.from && i <= h.to) && !yield(i) {
				return
			}
		}
	}
}

// The groups of the points and their events, with the variation that is used
// when the master leaves it open.
var staticGroups = map[byte]struct {
	kind    kind
	usually byte
}{1: {binaryInput, 2}, 10: {binaryOutput, 2}, 20: {counter, 1}, 21: {counter, 1}, 30: {analogInput, 5}, 40: {analogOutput, 3}}

var eventGroups = [kinds]struct{ group, usually byte }{{2, 2}, {11, 2}, {22, 5}, {32, 7}, {42, 7}}

// read answers a read: first the events, then the points.
func (a *answer) read(b []byte) string {
	what := ""
	var static []header
	for len(b) > 0 {
		h, ok := parseHeader(b)
		if !ok || h.size != 0 {
			a.iin |= iinBadRequest
			return what
		}
		b = h.data
		what += " " + h.String()
		most := h.count
		if h.all {
			most = 1 << 30
		}
		of := -1
		for k, g := range eventGroups {
			if g.group == h.group {
				of = k
			}
		}
		switch {
		case h.group == 60 && h.variation >= 2 && h.variation <= 4 && h.qualifier >= 6:
			a.takeEvents(func(e *event) (byte, bool) { return 0, e.class == h.variation-1 }, most)
		case of >= 0 && h.qualifier >= 6:
			if h.variation != 0 && eventObject(event{kind: kind(of)}, h.variation) == nil {
				a.iin |= iinNoObject
				continue
			}
			a.takeEvents(func(e *event) (byte, bool) { return h.variation, e.kind == kind(of) }, most)
		case h.group == 60 && h.variation == 1 && h.all:
			for _, g := range []byte{1, 10, 20, 21, 30, 40} {
				static = append(static, header{group: g, all: true})
			}
		default:
			static = append(static, h)
		}
	}
	for _, h := range static {
		a.readPoints(h)
	}
	if a.count > 0 {
		a.confirm = true
		what += fmt.Sprintf(": %d events", a.count)
	}

	return what
}

func (a *answer) readPoints(h header) {
	r := a.s.r
	if len(a.body) > maxFragment-4-512+400 { // the master asked for the same again and again
		a.iin |= iinBadRequest
		return
	}
	switch {
	case h.group == 50 && h.variation == 1:
		a.body = append(append(a.body, 50, 1, 0x07, 1), dnpTime(r.clock(r.Clock()))...)
		return
	case h.group == 110 && h.variation == 0:
		name := r.Program.Name
		if name != "" {
			a.body = append(append(a.body, 110, byte(len(name)), 0, 0, 0), name...)
		}
		return
	case h.group == 0:
		texts := map[byte]string{242: "smrtu", 247: r.Program.Name, 250: "Simulated RTU", 252: "its-simulators"}
		if s, ok := texts[h.variation]; ok {
			a.body = append(append(a.body, 0, h.variation, 0, 0, 0, 1, byte(len(s))), s...)
			return
		}
		if h.variation == 254 {
			for _, v := range []byte{242, 247, 250, 252} {
				a.readPoints(header{group: 0, variation: v})
			}
			return
		}
	}
	g, ok := staticGroups[h.group]
	if !ok || h.qualifier > 6 {
		a.iin |= iinNoObject
		return
	}
	if h.variation == 0 {
		h.variation = g.usually
	}
	list := r.points[g.kind]
	if !h.all && h.to >= len(list) {
		a.iin |= iinBadRequest
		return
	}
	from, to := h.from, h.to
	if h.all {
		from, to = 0, len(list)-1
	}
	head := []byte{h.group, h.variation, 0, byte(from), byte(to)}
	if h.variation == 1 && (g.kind == binaryInput || g.kind == binaryOutput) {
		packed := make([]byte, (to-from)/8+1)
		for i := from; i <= to; i++ {
			if list[i].value() != 0 {
				packed[(i-from)/8] |= 1 << ((i - from) % 8)
			}
		}
		a.body = append(append(a.body, head...), packed...)
		return
	}
	var objects []byte
	for i := from; i <= to; i++ {
		var o []byte
		if h.group == 21 {
			o = frozenObject(r.frozen[i], h.variation)
		} else {
			o = pointObject(g.kind, h.variation, list[i].value(), list[i].online)
		}
		if o == nil {
			a.iin |= iinNoObject
			return
		}
		objects = append(objects, o...)
	}
	a.body = append(append(a.body, head...), objects...)
}

func dnpTime(t time.Time) []byte { return le.AppendUint64(nil, uint64(max(0, t.UnixMilli())))[:6] }

func flags(online bool) byte {
	if online {
		return 0x01
	}
	return 0
}

// number writes a value of an analog point: 0 for 32 bits, 1 for 16, 2 for
// single and 3 for double precision. It says whether the value fits.
func number(form byte, v float64) ([]byte, bool) {
	limit := func(low, high float64) (int64, bool) {
		v = math.Round(v)
		return int64(max(low, min(high, v))), v >= low && v <= high
	}
	switch form {
	case 0:
		n, ok := limit(math.MinInt32, math.MaxInt32)
		return le.AppendUint32(nil, uint32(n)), ok
	case 1:
		n, ok := limit(math.MinInt16, math.MaxInt16)
		return le.AppendUint16(nil, uint16(n)), ok
	case 2:
		return le.AppendUint32(nil, math.Float32bits(float32(v))), true
	}
	return le.AppendUint64(nil, math.Float64bits(v)), true
}

const overRange = 0x20

func analog(form byte, v float64, online bool) []byte {
	b, ok := number(form, v)
	f := flags(online)
	if !ok {
		f |= overRange
	}
	return append([]byte{f}, b...)
}

// pointObject writes a point as groups 1, 10, 20, 30 and 40 have it, or nil
// if there is no such variation.
func pointObject(k kind, variation byte, v float64, online bool) []byte {
	switch k {
	case binaryInput, binaryOutput:
		if variation == 2 {
			return []byte{flags(online) | byte(v)<<7}
		}
	case counter:
		switch variation {
		case 1:
			return le.AppendUint32([]byte{flags(online)}, uint32(v))
		case 2:
			return le.AppendUint16([]byte{flags(online)}, uint16(uint32(v)))
		case 5:
			return le.AppendUint32(nil, uint32(v))
		case 6:
			return le.AppendUint16(nil, uint16(uint32(v)))
		}
	case analogInput:
		switch variation {
		case 1, 2:
			return analog(variation-1, v, online)
		case 3, 4:
			b, _ := number(variation-3, v)
			return b
		case 5, 6:
			return analog(variation-3, v, online)
		}
	case analogOutput:
		if variation >= 1 && variation <= 4 {
			return analog(variation-1, v, online)
		}
	}
	return nil
}

func frozenObject(f frozen, variation byte) []byte {
	on := flags(!f.time.IsZero()) // not online before the first freeze
	switch variation {
	case 1:
		return le.AppendUint32([]byte{on}, f.value)
	case 2:
		return le.AppendUint16([]byte{on}, uint16(f.value))
	case 5:
		return append(le.AppendUint32([]byte{on}, f.value), dnpTime(f.time)...)
	case 6:
		return append(le.AppendUint16([]byte{on}, uint16(f.value)), dnpTime(f.time)...)
	case 9:
		return le.AppendUint32(nil, f.value)
	case 10:
		return le.AppendUint16(nil, uint16(f.value))
	}
	return nil
}

// eventObject writes an event as groups 2, 11, 22, 32 and 42 have it, or nil
// if there is no such variation.
func eventObject(e event, variation byte) []byte {
	var b []byte
	timed := false
	switch e.kind {
	case binaryInput, binaryOutput:
		if variation == 1 || variation == 2 {
			b, timed = []byte{flags(e.online) | byte(e.value)<<7}, variation == 2
		}
	case counter:
		switch variation {
		case 1, 5:
			b = le.AppendUint32([]byte{flags(e.online)}, uint32(e.value))
		case 2, 6:
			b = le.AppendUint16([]byte{flags(e.online)}, uint16(uint32(e.value)))
		}
		timed = variation >= 5
	default:
		// 1 and 2 are whole numbers, 3 and 4 the same with the time, 5 and 6
		// single and double precision, 7 and 8 the same with the time.
		if variation >= 1 && variation <= 8 {
			b = analog((variation-1)%2+(variation-1)/4*2, e.value, e.online)
			timed = (variation-1)/2%2 == 1
		}
	}
	if b != nil && timed {
		b = append(b, dnpTime(e.time)...)
	}
	return b
}

// takeEvents adds up to most events that want chooses, with a variation or 0
// for the usual one. They stay until the master confirms.
func (a *answer) takeEvents(want func(*event) (variation byte, ok bool), most int) {
	last, countAt, count := [2]byte{}, 0, 0
	for i := range a.s.r.events {
		e := &a.s.r.events[i]
		if e.sent || most == 0 {
			continue
		}
		variation, ok := want(e)
		if !ok {
			continue
		}
		g := eventGroups[e.kind]
		if variation == 0 {
			variation = g.usually
		}
		if a.room() < 20 {
			return
		}
		if kind := [2]byte{g.group, variation}; kind != last || count == 0 {
			a.body = append(a.body, g.group, variation, 0x28, 0, 0)
			last, countAt, count = kind, len(a.body)-2, 0
		}
		a.body = le.AppendUint16(a.body, uint16(e.index))
		a.body = append(a.body, eventObject(*e, variation)...)
		count++
		le.PutUint16(a.body[countAt:], uint16(count))
		e.sent = true
		a.count++
		most--
	}
}

// write carries out a header of a write and returns what follows it.
func (a *answer) write(h header) []byte {
	r := a.s.r
	switch {
	case h.group == 80 && h.variation == 1 && h.qualifier < 2:
		n := (h.count + 7) / 8
		if len(h.data) < n {
			break
		}
		if h.from != 7 || h.to != 7 || h.data[0]&1 != 0 { // only the restart can be cleared
			break
		}
		r.restarted = false
		return h.data[n:]
	case h.group == 50 && (h.variation == 1 || h.variation == 3) && h.count == 1 && h.qualifier >= 7:
		if len(h.data) < 6 || h.size != 0 {
			break
		}
		var raw [8]byte
		copy(raw[:], h.data[:6])
		t := time.UnixMilli(int64(le.Uint64(raw[:])))
		since := time.Duration(0)
		if h.variation == 3 { // it was so late when the master said "record"
			if a.s.recorded.IsZero() {
				break
			}
			since = r.Clock().Sub(a.s.recorded)
			a.s.recorded = time.Time{}
		}
		r.drift, r.needTime = t.Add(since).Sub(r.Clock()), false
		return h.data[6:]
	case h.group != 80 && h.group != 50:
		a.iin |= iinNoObject
		return nil
	}
	a.iin |= iinBadRequest
	return nil
}

// assign puts points into classes.
func (a *answer) assign(b []byte) string {
	class, what := -1, ""
	for len(b) > 0 {
		h, ok := parseHeader(b)
		if !ok {
			a.iin |= iinBadRequest
			return what
		}
		b = h.data
		what += " " + h.String()
		if h.group == 60 && h.variation >= 1 && h.variation <= 4 && h.all {
			class = int(h.variation - 1)
			continue
		}
		g, ok := staticGroups[h.group]
		if !ok || h.group == 21 || class < 0 || h.qualifier > 6 {
			a.iin |= iinNoObject
			return what
		}
		for i := range a.s.r.within(h, g.kind) {
			a.s.r.points[g.kind][i].class = byte(class)
		}
	}
	return what
}

// The results of a control.
const (
	ctlOK           = 0
	ctlTimeout      = 1
	ctlNoSelect     = 2
	ctlFormat       = 3
	ctlNotSupported = 4
	ctlLocal        = 7
	ctlNotAllowed   = 9
	ctlAutomation   = 10
	ctlOutOfRange   = 12
)

var controlResults = map[byte]string{ctlOK: "OK", ctlTimeout: "too long after the select", ctlNoSelect: "without a select", ctlFormat: "format error",
	ctlNotSupported: "not supported", ctlLocal: "switched to local", ctlNotAllowed: "not authorized", ctlAutomation: "the loop is in automatic",
	ctlOutOfRange: "out of range"}

// control carries out commands and echoes them with their results.
func (a *answer) control(function byte, b []byte) {
	s, r := a.s, a.s.r
	whole := byte(ctlOK)
	if function == fcOperate {
		switch {
		case s.selected == nil || !bytes.Equal(s.selected, b) || a.seq != (s.selectSeq+1)&0x0F:
			whole = ctlNoSelect
		case r.Cfg.Now().Sub(s.selectTime) > selectTimeout:
			whole = ctlTimeout
		}
	}
	s.selected = nil
	good := true
	for rest := b; len(rest) > 0; {
		h, ok := parseHeader(rest)
		size := 0
		switch {
		case h.group == 12 && h.variation == 1:
			size = 11
		case h.group == 41 && h.variation >= 1 && h.variation <= 4:
			size = []int{5, 3, 5, 9}[h.variation-1]
		}
		if !ok || size == 0 || h.size == 0 || h.count == 0 || len(h.data) < h.count*(h.size+size) || len(a.body)+len(rest) > maxFragment-4 {
			a.iin |= iinBadRequest
			if ok && size == 0 {
				a.iin = a.iin&^iinBadRequest | iinNoObject
			}
			r.Note(functionNames[function], "wrong request", h.String(), true)
			return
		}
		a.body = append(a.body, rest[:len(rest)-len(h.data)]...)
		for range h.count {
			o := h.data[:h.size+size]
			h.data = h.data[h.size+size:]
			index := int(o[0])
			if h.size == 2 {
				index = int(le.Uint16(o))
			}
			var result byte
			var do func()
			var what string
			if h.group == 12 {
				result, do, what = r.relay(index, o[h.size:])
			} else {
				result, do, what = r.setpoint(index, h.variation, o[h.size:])
			}
			if whole != ctlOK {
				result = whole
			}
			if result == ctlOK && function != fcSelect {
				do()
				r.Apply()
			}
			good = good && result == ctlOK
			r.Note(functionNames[function], controlResults[result], what, true)
			a.body = append(append(a.body, o[:len(o)-1]...), result)
		}
		rest = h.data
	}
	if function == fcSelect && good {
		s.selected, s.selectSeq, s.selectTime = bytes.Clone(b), a.seq, r.Cfg.Now()
	}
}

func (r *RTU) allowed() byte {
	switch {
	case r.local:
		return ctlLocal
	case r.RefuseWrites:
		return ctlNotAllowed
	}
	return ctlOK
}

// relay checks a control relay output block and says how to carry it out.
func (r *RTU) relay(index int, o []byte) (result byte, do func(), what string) {
	code, count := o[0], o[1]
	if index >= len(r.points[binaryOutput]) {
		return ctlNotSupported, nil, fmt.Sprintf("BO %d", index)
	}
	v := r.points[binaryOutput][index].v
	on, ok := false, count == 1
	switch code {
	case 0x01, 0x03, 0x41: // pulse on, latch on, pulse on the closing coil
		on = true
	case 0x04, 0x81: // latch off, pulse on the tripping coil
		ok = ok && v.Name != "FaultReset"
	default:
		ok = false
	}
	what = fmt.Sprintf("BO %d: %s = %t", index, v.Name, on)
	if !ok {
		return ctlNotSupported, nil, fmt.Sprintf("BO %d: %s, code %02X, %d times", index, v.Name, code, count)
	}
	return r.allowed(), func() { *v.Ref(0).(*bool) = on }, what
}

// setpoint does the same for an analog output.
func (r *RTU) setpoint(index int, variation byte, o []byte) (result byte, do func(), what string) {
	var value float64
	switch variation {
	case 1:
		value = float64(int32(le.Uint32(o)))
	case 2:
		value = float64(int16(le.Uint16(o)))
	case 3:
		value = float64(math.Float32frombits(le.Uint32(o)))
	case 4:
		value = math.Float64frombits(le.Uint64(o))
	}
	if index >= len(r.points[analogOutput]) {
		return ctlNotSupported, nil, fmt.Sprintf("AO %d", index)
	}
	v := r.points[analogOutput][index].v
	what = fmt.Sprintf("AO %d: %s = %g", index, v.Name, value)
	result = r.allowed()
	switch {
	case result != ctlOK:
	case !(value >= 0 && value <= 100):
		result = ctlOutOfRange
	case v.Name == "ValveOutput" && r.Program.Auto:
		result = ctlAutomation
	}
	return result, func() { *v.Ref(0).(*float32) = float32(value) }, what
}
