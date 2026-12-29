package rtusim

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

const (
	maxFragment    = 2048
	confirmTimeout = 5 * time.Second
	selectTimeout  = 10 * time.Second
	holdEvents     = time.Second // before events are sent without being asked
)

// The function codes.
const (
	fcConfirm     = 0
	fcRead        = 1
	fcWrite       = 2
	fcSelect      = 3
	fcOperate     = 4
	fcDirect      = 5
	fcDirectNoAck = 6
	fcFreeze      = 7
	fcFreezeNoAck = 8
	fcCold        = 13
	fcWarm        = 14
	fcEnable      = 20
	fcDisable     = 21
	fcAssign      = 22
	fcDelay       = 23
	fcRecord      = 24
	fcResponse    = 129
	fcUnsolicited = 130
)

var functionNames = map[byte]string{fcRead: "read", fcWrite: "write", fcSelect: "select", fcOperate: "operate", fcDirect: "direct operate",
	fcDirectNoAck: "direct operate, no answer", fcFreeze: "freeze", fcFreezeNoAck: "freeze, no answer", fcCold: "cold restart", fcWarm: "warm restart",
	fcEnable: "enable unsolicited", fcDisable: "disable unsolicited", fcAssign: "assign class", fcDelay: "measure delay", fcRecord: "record time"}

// The bits of the internal indications, IIN1 in the low byte.
const (
	iinBroadcast   = 0x0001
	iinClass1      = 0x0002
	iinNeedTime    = 0x0010
	iinLocal       = 0x0020
	iinRestart     = 0x0080
	iinNoFunction  = 0x0100
	iinNoObject    = 0x0200
	iinBadRequest  = 0x0400
	iinOverflow    = 0x0800
	iinWhatIsWrong = iinNoFunction | iinNoObject | iinBadRequest
)

// session is a connection of a master. The device's Mu guards all but the
// writing.
type session struct {
	r     *RTU
	conn  net.Conn
	write sync.Mutex // held while something is made and sent, before Mu
	tp    transport
	born  int // r.starts when it began

	lastRequest, lastAnswer []byte

	confirm      bool // an answer waits for a confirmation, with this number
	confirmSeq   byte
	selected     []byte // the objects of a select
	selectSeq    byte
	selectTime   time.Time
	recorded     time.Time // by the function "record time"
	unsol        []byte    // sent without being asked, waits for a confirmation
	unsolSeq     byte
	unsolSent    time.Time
	unsolStarted bool   // the first empty one was confirmed
	deferred     []byte // a read that came while unsol waited
}

func (r *RTU) serveMaster(ctx context.Context, conn net.Conn) {
	r.Mu.Lock()
	for r.isDown() { // the master hears nothing until the RTU is back
		r.Mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
		r.Mu.Lock()
	}
	s := &session{r: r, conn: conn, born: r.starts}
	if r.session != nil { // the master comes back and the RTU did not notice that it was gone
		r.session.conn.Close()
	}
	r.session = s
	for i := range r.events {
		r.events[i].sent = false
	}
	r.Mu.Unlock()
	defer func() {
		r.Mu.Lock()
		if r.session == s {
			r.session = nil
		}
		r.Mu.Unlock()
	}()
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.send(s.tick)
			}
		}
	}()
	in := bufio.NewReader(conn)
	for {
		f, err := readLink(in)
		if errors.Is(err, errChecksum) {
			r.Mu.Lock()
			r.Note("frame", err.Error(), "", false)
			r.Mu.Unlock()
			continue
		}
		if err != nil {
			return
		}
		if !r.Pass(ctx) {
			continue
		}
		s.send(func() [][]byte { return s.link(f) })
	}
}

// send makes frames with Mu held and sends them.
func (s *session) send(make func() [][]byte) {
	s.write.Lock()
	defer s.write.Unlock()
	s.r.Mu.Lock()
	var frames [][]byte
	if s.r.session == s && !s.r.isDown() && s.born == s.r.starts {
		s.r.Update()
		frames = make()
	}
	over := s.r.session != s || s.born != s.r.starts
	s.r.Mu.Unlock()
	if len(frames) > 0 {
		s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		s.conn.Write(bytes.Join(frames, nil))
	}
	if over {
		s.conn.Close()
	}
}

// link answers a frame of the data link layer.
func (s *session) link(f linkFrame) [][]byte {
	broadcast := f.to >= 0xFFFD
	if f.to != s.r.cfg.Address && !broadcast || f.control&0x80 == 0 {
		s.r.Note("frame", "not for this RTU", fmt.Sprintf("from address %d to %d", f.from, f.to), false)
		return nil
	}
	if f.from != s.r.cfg.Master {
		s.r.Note("frame", "unknown master", fmt.Sprintf("address %d", f.from), false)
		return nil
	}
	answer := func(function byte) [][]byte {
		return [][]byte{linkFrame{control: function, to: f.from, from: s.r.cfg.Address}.bytes()}
	}
	if f.control&0x40 == 0 { // an answer to something the RTU never asks
		return nil
	}
	switch f.control & 0x0F {
	case 0, 2: // reset the link, test it
		if broadcast {
			return nil
		}
		return answer(0)
	case 9: // is there anybody
		if broadcast {
			return nil
		}
		return answer(11)
	case 3, 4: // data, with or without a confirmation of the link
		var out [][]byte
		if f.control&0x0F == 3 && !broadcast {
			out = answer(0)
		}
		if fragment := s.tp.add(f.data); fragment != nil {
			out = append(out, s.pack(s.fragment(fragment, broadcast))...)
		}
		return out
	}
	return answer(15) // not supported
}

// pack puts a fragment into frames.
func (s *session) pack(fragment []byte) (out [][]byte) {
	if fragment == nil {
		return nil
	}
	for _, segment := range s.tp.split(fragment) {
		out = append(out, linkFrame{control: 0x44, to: s.r.cfg.Master, from: s.r.cfg.Address, data: segment}.bytes())
	}
	return out
}

// fragment answers a request of the application layer.
func (s *session) fragment(b []byte, broadcast bool) []byte {
	if len(b) < 2 {
		return nil
	}
	control, function, r := b[0], b[1], s.r
	seq := control & 0x0F
	if function == fcConfirm {
		return s.confirmed(seq, control&0x10 != 0)
	}
	if control&0xC0 != 0xC0 || control&0x10 != 0 { // requests are of one fragment
		r.Note("request", "wrong control field", fmt.Sprintf("%02X", control), false)
		return nil
	}
	if s.unsol != nil && function == fcRead {
		s.deferred = b
		return nil
	}
	s.deferred = nil
	if bytes.Equal(b, s.lastRequest) && function != fcRead && s.lastAnswer != nil {
		r.Note(functionNames[function], "repeated", "the same answer again", false)
		return s.lastAnswer
	}
	if s.confirm { // nobody confirmed the last answer
		s.confirm = false
		r.unsend()
	}
	a := &answer{s: s, seq: seq}
	a.handle(function, b[2:], b)
	if broadcast || function == fcDirectNoAck || function == fcFreezeNoAck {
		return nil
	}
	out := a.bytes(fcResponse)
	s.lastRequest, s.lastAnswer = bytes.Clone(b), out
	return out
}

func (r *RTU) unsend() {
	for i := range r.events {
		r.events[i].sent = false
	}
}

func (s *session) confirmed(seq byte, unsolicited bool) []byte {
	r := s.r
	switch {
	case unsolicited && s.unsol != nil && seq == s.unsolSeq:
		s.unsol, s.unsolStarted = nil, true
		s.unsolSeq = (s.unsolSeq + 1) & 0x0F
	case !unsolicited && s.confirm && seq == s.confirmSeq:
		s.confirm = false
	default:
		r.Note("confirm", "not expected", "", false)
		return nil
	}
	n := 0
	kept := r.events[:0]
	for _, e := range r.events {
		if e.sent {
			n++
		} else {
			kept = append(kept, e)
		}
	}
	r.events = kept
	if n > 0 {
		r.overflow = false
	}
	r.Note("confirm", "OK", fmt.Sprintf("%d events have arrived", n), false)
	return s.resume()
}

// resume answers a read that had to wait.
func (s *session) resume() []byte {
	b := s.deferred
	if b == nil {
		return nil
	}
	s.deferred = nil
	return s.fragment(b, false)
}

// tick sends what is to be sent without being asked.
func (s *session) tick() [][]byte {
	r := s.r
	if !r.cfg.Unsolicited || r.Silent() {
		return nil
	}
	now := r.Cfg.Now()
	if s.unsol != nil {
		if now.Sub(s.unsolSent) < confirmTimeout {
			return nil
		}
		if s.deferred != nil || s.unsolStarted { // give up; the events stay
			s.unsol = nil
			r.unsend()
			s.unsolSent = now
			return s.pack(s.resume())
		}
		s.unsolSent = now
		return s.pack(s.unsol)
	}
	if s.confirm {
		return nil
	}
	a := &answer{s: s, seq: s.unsolSeq, unsolicited: true}
	if s.unsolStarted {
		waits := false
		for _, e := range r.events {
			waits = waits || r.enabled[e.class] && r.clock(r.Clock()).Sub(e.time) >= holdEvents
		}
		if !waits || now.Sub(s.unsolSent) < holdEvents {
			return nil
		}
		a.takeEvents(func(e *event) (byte, bool) { return 0, r.enabled[e.class] }, 1<<30)
		r.Note("send unasked", "OK", fmt.Sprintf("%d events", a.count), false)
	} else {
		r.Note("send unasked", "OK", "nothing, to say that the RTU is there", false)
	}
	a.confirm = true
	s.unsol = a.bytes(fcUnsolicited)
	s.unsolSent = now
	return s.pack(s.unsol)
}
