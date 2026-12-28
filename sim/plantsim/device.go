package plantsim

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"time"
)

// Config is what all simulated controllers have in common.
type Config struct {
	Name  string
	Title string // such as "Siemens S7 PLC"
	Scale Scale  // of the analog input card
	Seed  uint64
	Now   func() time.Time // for tests; nil for the real time
}

// Device is a controller with the plant that it runs. Mu guards everything.
type Device struct {
	Mu sync.Mutex
	Plant
	Program Program
	Cfg     Config

	// Stopped is a controller whose program doesn't run: the memory stays as
	// it is and the outputs are off.
	Stopped bool
	// RefuseWrites is a controller whose memory is protected.
	RefuseWrites bool
	// OnScan is called after every cycle, with the time it was for.
	OnScan func(t time.Time)

	silent bool
	loss   int
	delay  time.Duration
	limit  int
	skip   time.Duration
	last   time.Time
	was    [2]bool

	log   []Exchange
	seq   int
	conns map[net.Conn]bool
}

// Exchange is a request and what became of it.
type Exchange struct {
	Seq     int       `json:"seq"`
	Time    time.Time `json:"time"`
	Request string    `json:"request"`
	Result  string    `json:"result"` // "OK" or what went wrong
	What    string    `json:"what"`
	Write   bool      `json:"write"`
}

// New makes a device whose loop has settled.
func New(c Config) *Device {
	if c.Now == nil {
		c.Now = time.Now
	}
	d := &Device{Plant: *newPlant(c.Seed), Program: *newProgram(c.Scale, c.Name), Cfg: c, limit: 16, conns: map[net.Conn]bool{}}
	d.last = d.Clock().Add(-10 * time.Second)
	d.Update()
	return d
}

// Clock is the time in the simulated place.
func (d *Device) Clock() time.Time { return d.Cfg.Now().Add(d.skip) }

// Update runs the plant and the program up to now. Call it with Mu held.
func (d *Device) Update() {
	now := d.Clock()
	if d.last.After(now) { // the computer's clock was set back
		d.last = now
	}
	d.last = maxTime(d.last, now.Add(-7*24*time.Hour))
	for {
		dt := 100 * time.Millisecond
		if now.Sub(d.last) > 10*time.Minute {
			dt = time.Second
		}
		if d.last.Add(dt).After(now) {
			return
		}
		d.last = d.last.Add(dt)
		d.cycle(dt)
	}
}

// Apply runs one cycle at once, so that what was just written has its effect.
func (d *Device) Apply() { d.cycle(0) }

func (d *Device) cycle(dt time.Duration) {
	motors, valve := [2]bool{}, d.valve
	if !d.Stopped {
		motors, valve = d.Program.motors(), float64(d.Program.ValveOutput)
	}
	d.Plant.step(dt, motors, valve)
	for i, r := range d.running {
		if r && !d.was[i] && !d.Stopped {
			d.Program.Starts[i]++
		}
	}
	d.was = d.running
	if !d.Stopped {
		d.Program.scan(dt, &d.Plant)
	}
	if d.OnScan != nil {
		d.OnScan(d.last)
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Note adds a request to the log of the page. Call it with Mu held.
func (d *Device) Note(request, result, what string, write bool) {
	d.seq++
	d.log = append(d.log, Exchange{d.seq, time.Now(), request, result, what, write})
	if len(d.log) > 200 {
		d.log = slices.Delete(d.log, 0, len(d.log)-200)
	}
}

// Pass waits as long as the device is slow, and says whether it answers at
// all. Call it without Mu.
func (d *Device) Pass(ctx context.Context) bool {
	d.Mu.Lock()
	ok := !d.silent && rand.IntN(100) >= d.loss
	delay := d.delay
	d.Mu.Unlock()
	if !ok || delay == 0 {
		return ok
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return true
	}
}

// Silent says whether the network cable is out. Call it with Mu held.
func (d *Device) Silent() bool { return d.silent }

// ServeTCP gives each connection to serve, up to the most that the device
// takes, until ctx ends.
func (d *Device) ServeTCP(ctx context.Context, l net.Listener, serve func(context.Context, net.Conn)) error {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		d.Mu.Lock()
		full := len(d.conns) >= d.limit
		if full {
			d.Note("connect", "refused", fmt.Sprintf("%s: all %d connections are taken", conn.RemoteAddr(), d.limit), false)
		} else {
			d.conns[conn] = true
			d.Note("connect", "OK", conn.RemoteAddr().String(), false)
		}
		d.Mu.Unlock()
		if full {
			conn.Close()
			continue
		}
		go func() {
			ctx, cancel := context.WithCancel(ctx)
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer func() {
				cancel()
				stop()
				conn.Close()
				d.Mu.Lock()
				delete(d.conns, conn)
				d.Mu.Unlock()
			}()
			serve(ctx, conn)
		}()
	}
}

// Session answers the frames of one connection. Handle is called with the
// device up to date and Mu held. It returns the reply, or nil for none, and
// whether to go on.
type Session interface {
	Read(r *bufio.Reader) ([]byte, error)
	Handle(frame []byte) (reply []byte, on bool)
}

// ServeSessions answers requests over TCP, one after another on each
// connection.
func (d *Device) ServeSessions(ctx context.Context, l net.Listener, open func(net.Conn) Session) error {
	return d.ServeTCP(ctx, l, func(ctx context.Context, conn net.Conn) {
		s, r := open(conn), bufio.NewReader(conn)
		for {
			frame, err := s.Read(r)
			if err != nil {
				return
			}
			if !d.Pass(ctx) {
				continue
			}
			d.Mu.Lock()
			d.Update()
			reply, on := s.Handle(frame)
			d.Mu.Unlock()
			if len(reply) > 0 {
				conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if _, err := conn.Write(reply); err != nil {
					return
				}
			}
			if !on {
				return
			}
		}
	})
}

// ServeUDP answers each datagram with what handle returns, which is called
// with the device up to date and Mu held.
func (d *Device) ServeUDP(ctx context.Context, conn net.PacketConn, handle func(b []byte, from net.Addr) []byte) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	buf := make([]byte, 65536)
	for {
		n, from, err := conn.ReadFrom(buf)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil { // Windows reports that an earlier reply reached nobody
			continue
		}
		frame := slices.Clone(buf[:n])
		go func() {
			if !d.Pass(ctx) {
				return
			}
			d.Mu.Lock()
			d.Update()
			reply := handle(frame, from)
			d.Mu.Unlock()
			if len(reply) > 0 {
				conn.WriteTo(reply, from)
			}
		}()
	}
}

func (d *Device) dropAll() {
	for c := range d.conns {
		c.Close()
	}
}
