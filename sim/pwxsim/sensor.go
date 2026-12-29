// Package pwxsim simulates a present weather and visibility sensor, the
// Campbell Scientific CS125, as it looks from behind a converter from serial
// to TCP. It sends its messages by itself or when it is polled. What they look
// like comes from the manual of the CS120A and CS125.
package pwxsim

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is how a sensor is set up.
type Config struct {
	Name     string
	ID       int           // 0 to 9
	Message  int           // 0 to 11
	Interval time.Duration // between messages that it sends by itself
	Polled   bool          // sends only when asked
	Weather  string        // see Weathers
	CheckCRC bool          // ignores commands with a wrong checksum
}

// Weather is what the sensor sees.
type Weather struct {
	Name       string
	Visibility float64 // m
	Rate       float64 // mm/h
	Particles  float64 // per minute
	Celsius    float64
	Synop      int
	Generic    int // the code of messages 9 to 11 that says less
	Metar      string
}

// Weathers can be chosen by name.
var Weathers = []Weather{
	{"clear", 40000, 0, 0, 8, 0, 0, "NSW"},
	{"mist", 2500, 0, 0, 4, 10, 10, "BR"},
	{"fog", 450, 0, 0, 2, 30, 30, "FG"},
	{"dense fog", 120, 0, 0, 1, 30, 30, "FG"},
	{"freezing fog", 150, 0, 0, -4, 35, 35, "FZFG"},
	{"drizzle", 4000, 0.4, 60, 6, 51, 50, "-DZ"},
	{"rain", 6000, 4, 110, 9, 62, 60, "RA"},
	{"heavy rain", 1200, 18, 420, 14, 63, 60, "+RA"},
	{"freezing rain", 1800, 3, 95, -1.5, 65, 60, "FZRA"},
	{"ice pellets", 2200, 2.5, 80, -1, 75, 40, "PL"},
	{"snow", 1100, 1.6, 300, -3, 72, 70, "SN"},
	{"heavy snow", 180, 4.5, 900, -4, 73, 70, "+SN"},
	{"hail", 1500, 25, 200, 12, 89, 40, "SMGR"},
}

func weather(name string) (Weather, error) {
	for _, w := range Weathers {
		if w.Name == name {
			return w, nil
		}
	}
	return Weather{}, fmt.Errorf("no weather %q", name)
}

// WarmUp is how long a sensor has nothing to say about particles and rate
// after it was switched on.
const WarmUp = time.Minute

// Sensor is one simulated CS125.
type Sensor struct {
	mu       sync.Mutex
	cfg      Config
	sky      Weather
	see      float64 // visibility that a person set; 0 for that of the weather
	started  time.Time
	alarms   [12]int // as the full messages have them
	silent   bool
	garbled  bool // as at a wrong speed
	badSum   bool
	conns    map[net.Conn]bool
	log      []Exchange
	seq      int
	now      func() time.Time
	random   *rand.Rand
	lastText string
}

// Exchange is a line of the page's log.
type Exchange struct {
	Seq  int       `json:"seq"`
	Time time.Time `json:"time"`
	What string    `json:"what"` // asked, sent, ignored
	Text string    `json:"text"`
}

// New makes a sensor.
func New(c Config) (*Sensor, error) {
	if c.Weather == "" {
		c.Weather = "clear"
	}
	w, err := weather(c.Weather)
	switch {
	case err != nil:
		return nil, err
	case c.ID < 0 || c.ID > 9:
		return nil, errors.New("the ID is 0 to 9")
	case c.Message < 0 || c.Message > 11:
		return nil, errors.New("the message is 0 to 11")
	case c.Interval < time.Second || c.Interval > 10*time.Hour:
		return nil, errors.New("the interval is 1 second to 10 hours")
	}
	return &Sensor{cfg: c, sky: w, conns: map[net.Conn]bool{}, now: time.Now, started: time.Now().Add(-WarmUp), random: rand.New(rand.NewPCG(uint64(c.ID), 1))}, nil
}

// checksum is the CRC-16 of CCITT, from 0, by whole bytes.
func checksum(s string) string {
	crc := uint32(0)
	for _, b := range []byte(s) {
		x := (crc>>8 ^ uint32(b)) & 0xff
		x ^= x >> 4
		crc = (crc<<8 ^ x<<12 ^ x<<5 ^ x) & 0xffff
	}
	return fmt.Sprintf("%04X", crc)
}

// severity of each alarm: what the status of the sensor becomes with it.
func severity(i, n int) int {
	switch {
	case n == 0 || i == 7: // the outside temperature is only an extra
		return 0
	case i == 1 || i == 3: // lenses
		return [...]int{0, 3, 1, 2}[min(n, 3)]
	case i == 5 || i == 11:
		return 1
	case i == 2 || i == 4 || i == 6:
		return 2
	}
	return 3
}

func (s *Sensor) status() int {
	worst := 0
	for i, n := range s.alarms {
		worst = max(worst, severity(i, n))
	}
	return worst
}

// message writes the text between STX and ETX, with its checksum. Mu is held.
func (s *Sensor) message() string {
	jitter := func(v float64) float64 { return v * (0.97 + 0.06*s.random.Float64()) }
	visibility := s.see
	if visibility == 0 {
		visibility = jitter(s.sky.Visibility)
	}
	visibility = math.Max(5, math.Min(visibility, 100000))
	size, kind := s.cfg.Message%3, s.cfg.Message/3
	f := []string{strconv.Itoa(s.cfg.Message), strconv.Itoa(s.cfg.ID), strconv.Itoa(s.status())}
	add := func(v ...string) { f = append(f, v...) }
	if size > 0 {
		add(strconv.Itoa(int(s.cfg.Interval / time.Second)))
	}
	add(strconv.FormatFloat(visibility, 'f', 0, 64), "M")
	if size == 2 {
		add("1") // minutes of the average
	}
	if size > 0 {
		add("0", "0") // alarms of the user
	}
	if size == 2 {
		n := len(s.alarms)
		if kind == 0 {
			n = 10 // the CS120A has no more
		}
		for _, a := range s.alarms[:n] {
			add(strconv.Itoa(a))
		}
	}
	particles, rate := "-99", "-99"
	if s.now().Sub(s.started) >= WarmUp {
		particles, rate = strconv.FormatFloat(jitter(s.sky.Particles), 'f', 0, 64), strconv.FormatFloat(jitter(s.sky.Rate), 'f', 2, 64)
	}
	if kind > 0 && size > 0 {
		add(particles, rate)
	}
	synop := strconv.Itoa(s.sky.Synop)
	switch {
	case kind == 1:
		add(synop)
	case kind == 2 && size > 0:
		add(synop, s.sky.Metar)
	case kind == 2:
		add(s.sky.Metar)
	case kind == 3:
		add(strconv.Itoa(s.sky.Generic), synop, s.sky.Metar)
	}
	if kind > 0 && size > 0 {
		celsius := strconv.FormatFloat(s.sky.Celsius, 'f', 1, 64)
		if s.alarms[7] == 3 {
			celsius = "-99"
		}
		add(celsius, "-99") // no sensor for humidity
	}
	body := strings.Join(f, " ")
	sum := checksum(body)
	if s.badSum {
		sum = checksum(body + "!")
	}
	return body + " " + sum
}

func (s *Sensor) note(what, text string) {
	s.seq++
	s.log = append(s.log, Exchange{s.seq, s.now(), what, text})
	if len(s.log) > 200 {
		s.log = slices.Delete(s.log, 0, len(s.log)-200)
	}
}

// send writes a message to some connections. Mu is held.
func (s *Sensor) send(to ...net.Conn) {
	if s.silent {
		return
	}
	text := s.message()
	s.lastText = text
	out := []byte("\x02" + text + "\x03\r\n")
	if s.garbled {
		for i := range out {
			out[i] = out[i]<<1 | 0x80
		}
	}
	s.note("sent", text)
	for _, c := range to {
		c.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := c.Write(out); err != nil {
			c.Close()
		}
	}
}

// command answers a line that came in. Mu is held.
func (s *Sensor) command(c net.Conn, line string) {
	if s.silent {
		return
	}
	p := strings.Split(strings.ToUpper(strings.ReplaceAll(line, " ", "")), ":")
	switch {
	case s.garbled:
		s.note("ignored", "something unreadable")
	case len(p) < 4 || p[0] != "POLL":
		s.note("ignored", fmt.Sprintf("%.60q is no command that this simulator knows", line))
	case p[1] != strconv.Itoa(s.cfg.ID):
		s.note("ignored", fmt.Sprintf("%.60s is for another sensor", line))
	case s.cfg.CheckCRC && p[3] != checksum(strings.Join(p[:3], ":")):
		s.note("ignored", fmt.Sprintf("%.60s has a wrong checksum", line))
	default:
		s.note("asked", line)
		s.send(c)
	}
}

// Serve is the line until ctx ends. Like behind most converters, everybody
// who is connected hears what the sensor sends by itself.
func (s *Sensor) Serve(ctx context.Context, l net.Listener) {
	go func() {
		<-ctx.Done()
		l.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		for c := range s.conns {
			c.Close()
		}
	}()
	go s.tell(ctx)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go s.talk(c)
	}
}

func (s *Sensor) tell(ctx context.Context) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	last := s.now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.mu.Lock()
		if now := s.now(); !s.cfg.Polled && now.Sub(last) >= s.cfg.Interval {
			last = now
			if len(s.conns) > 0 {
				all := []net.Conn{}
				for c := range s.conns {
					all = append(all, c)
				}
				s.send(all...)
			}
		}
		s.mu.Unlock()
	}
}

func (s *Sensor) talk(c net.Conn) {
	s.mu.Lock()
	s.conns[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		c.Close()
	}()
	r := bufio.NewReaderSize(c, 512)
	for {
		line, err := r.ReadSlice('\n')
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
		if text := strings.TrimSpace(string(line)); text != "" {
			s.mu.Lock()
			s.command(c, text)
			s.mu.Unlock()
		}
	}
}
