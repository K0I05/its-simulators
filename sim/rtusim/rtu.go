// Package rtusim simulates a remote terminal unit (RTU) at a pumping station:
// a DNP3 outstation that keeps events with their times while nobody asks, and
// a Modbus TCP server, both for the process of plantsim.
package rtusim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"time"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// Config says which RTU to simulate.
type Config struct {
	Name        string
	Listen      string // TCP address for DNP3
	Modbus      string // TCP address for Modbus; empty for none
	Address     uint16 // the DNP3 address of the RTU
	Master      uint16 // the one of the master that it answers
	Unsolicited bool   // send events without being asked, once the master allows it
	Events      int    // how many events it keeps; 0 for 1000
	Seed        uint64
	Now         func() time.Time
}

type kind int

const (
	binaryInput kind = iota
	binaryOutput
	counter
	analogInput
	analogOutput
	kinds
)

var kindNames = [kinds]string{"BI", "BO", "CT", "AI", "AO"}

// point is a point as DNP3 numbers them, by kind.
type point struct {
	v        plantsim.Var
	class    byte // of its events, 0 for none
	deadband float64
	last     float64 // when the last event was made
	online   bool
	wasOn    bool
}

func (p *point) value() float64 {
	switch v := p.v.Ref(0).(type) {
	case *bool:
		if *v {
			return 1
		}
	case *int32:
		return float64(uint32(*v))
	case *float32:
		return float64(*v)
	}
	return 0
}

type event struct {
	kind   kind
	index  int
	value  float64
	online bool
	time   time.Time
	class  byte
	sent   bool // in the answer that waits for a confirmation
}

type frozen struct {
	value uint32
	time  time.Time
}

// RTU is a simulated RTU.
type RTU struct {
	*plantsim.Device
	cfg    Config
	points [kinds][]*point
	frozen []frozen
	events []event
	modbus *plantsim.Modbus

	milliamps, battery float32

	local     bool          // the switch in the cabinet that locks out remote control
	drift     time.Duration // how far the RTU's own clock is off
	needTime  bool
	restarted bool
	overflow  bool
	enabled   [4]bool   // classes to send without being asked
	down      time.Time // while it restarts
	session   *session  // of the master that connected last
	starts    int       // goes up at each restart
}

// New makes an RTU.
func New(c Config) (*RTU, error) {
	if c.Address >= 0xFFF0 || c.Master >= 0xFFF0 || c.Address == c.Master {
		return nil, errors.New("the DNP3 addresses must be different and below 65520")
	}
	if c.Events == 0 {
		c.Events = 1000
	}
	if c.Events < 10 || c.Events > 100000 {
		return nil, errors.New("the RTU keeps 10 to 100000 events")
	}
	r := &RTU{cfg: c, needTime: true, restarted: true}
	r.Device = plantsim.New(plantsim.Config{Name: c.Name, Title: "RTU of a pumping station", Scale: plantsim.Scale{Low: 6400, High: 32000, Broken: 0}, Seed: c.Seed, Now: c.Now})
	vars := map[string]plantsim.Var{}
	for _, v := range r.Program.Vars() {
		vars[v.Name] = v
	}
	add := func(k kind, v plantsim.Var, class byte, deadband float64) {
		r.points[k] = append(r.points[k], &point{v: v, class: class, deadband: deadband, online: true, wasOn: true})
	}
	own := func(name string, t plantsim.Type, unit, about string, ref any) plantsim.Var {
		return plantsim.Var{Name: name, Type: t, Len: 1, Unit: unit, About: about, Ref: func(int) any { return ref }}
	}
	starts := func(i int) plantsim.Var {
		return own(fmt.Sprintf("Pump%dStarts", i+1), plantsim.Dint, "", fmt.Sprintf("Starts of pump %d", i+1), &r.Program.Starts[i])
	}
	for _, n := range []string{"Pump1Running", "Pump2Running", "Pump1Fault", "Pump2Fault", "HighLevel", "LowLevel", "SensorFault", "Auto"} {
		v := vars[n]
		v.Use = false
		add(binaryInput, v, 1, 0)
	}
	add(binaryInput, own("DoorOpen", plantsim.Bool, "", "The cabinet door is open", &r.DoorOpen), 1, 0)
	add(binaryInput, own("PowerLost", plantsim.Bool, "", "The mains power is lost; the RTU runs on its battery", &r.PowerLost), 1, 0)
	add(binaryInput, own("LocalControl", plantsim.Bool, "", "The switch in the cabinet locks out remote control", &r.local), 1, 0)
	for _, n := range []string{"Pump1Run", "Pump2Run", "Auto", "FaultReset"} {
		add(binaryOutput, vars[n], 2, 0)
	}
	add(counter, vars["FlowTotal"], 3, 1000)
	add(counter, starts(0), 3, 1)
	add(counter, starts(1), 3, 1)
	for _, a := range []struct {
		name     string
		deadband float64
	}{{"Level", 1}, {"FlowIn", 3}, {"FlowOut", 3}, {"Pressure", 0.3}, {"Temperature", 0.5}, {"ValveOutput", 5}} {
		v := vars[a.name]
		v.Use = false
		add(analogInput, v, 2, a.deadband)
	}
	add(analogInput, own("LevelCurrent", plantsim.Real, "mA", "Current of the level transmitter", &r.milliamps), 0, 0)
	add(analogInput, own("Battery", plantsim.Real, "V", "Voltage of the battery", &r.battery), 2, 0.2)
	add(analogOutput, vars["LevelSetpoint"], 2, 0.01)
	add(analogOutput, vars["ValveOutput"], 0, 0)
	r.frozen = make([]frozen, len(r.points[counter]))
	r.layModbus()
	r.OnScan = r.scan
	r.Apply()
	r.events, r.overflow = nil, false
	for _, list := range r.points {
		for _, p := range list {
			p.last = p.value()
		}
	}
	return r, nil
}

func (r *RTU) Base() *plantsim.Device { return r.Device }

// layModbus numbers the same points for Modbus: a number takes two
// registers, the high word first.
func (r *RTU) layModbus() {
	area := func(name string, size int) *plantsim.Area {
		return plantsim.NewArea(name, size, plantsim.Big, plantsim.Plain)
	}
	m := &plantsim.Modbus{Device: r.Device, Coils: area("coil", 2), Discretes: area("discrete input", 2), Holding: area("holding register", 2*100),
		Input: area("input register", 2*200), Identity: [3]string{"its-simulators", "SMRTU", "V1.0"}, Locked: func() bool { return r.local }}
	for k, list := range r.points {
		for i, p := range list {
			switch kind(k) {
			case binaryInput:
				m.Discretes.Add(p.v, i/8, i%8, "")
			case binaryOutput:
				m.Coils.Add(p.v, i/8, i%8, "")
			case analogInput:
				m.Input.Add(p.v, 4*i, 0, "")
			case counter:
				m.Input.Add(p.v, 2*(100+2*i), 0, "")
			case analogOutput:
				m.Holding.Add(p.v, 4*i, 0, "")
			}
		}
	}
	r.modbus = m
}

func (r *RTU) address(k kind, i int) string {
	where := map[kind]string{binaryInput: fmt.Sprintf("discrete input %d", i), binaryOutput: fmt.Sprintf("coil %d", i),
		analogInput: fmt.Sprintf("input register %d", 2*i), counter: fmt.Sprintf("input register %d", 100+2*i), analogOutput: fmt.Sprintf("holding register %d", 2*i)}[k]
	if r.cfg.Modbus == "" {
		return fmt.Sprintf("%s %d", kindNames[k], i)
	}
	return fmt.Sprintf("%s %d, %s", kindNames[k], i, where)
}

// clock is what the RTU believes the time is.
func (r *RTU) clock(t time.Time) time.Time { return t.Add(r.drift) }

// scan makes events of what has changed.
func (r *RTU) scan(t time.Time) {
	r.milliamps, r.battery = float32(r.Milliamps()), float32(r.Battery)
	r.points[analogInput][0].online = !r.Program.SensorFault
	for k, list := range r.points {
		for i, p := range list {
			v := p.value()
			if p.class == 0 || p.online == p.wasOn && (v == p.last || math.Abs(v-p.last) < p.deadband) {
				continue
			}
			p.last, p.wasOn = v, p.online
			r.events = append(r.events, event{kind: kind(k), index: i, value: v, online: p.online, time: r.clock(t), class: p.class})
			if len(r.events) > r.cfg.Events {
				r.events, r.overflow = r.events[1:], true
			}
		}
	}
}

// Serve answers DNP3 masters until ctx ends.
func (r *RTU) Serve(ctx context.Context, l net.Listener) error {
	return r.ServeTCP(ctx, l, r.serveMaster)
}

// ServeModbus answers Modbus clients until ctx ends.
func (r *RTU) ServeModbus(ctx context.Context, l net.Listener) error {
	return r.ServeSessions(ctx, l, r.modbus.Open)
}

// Start implements plantsim.Controller.
func (r *RTU) Start(ctx context.Context, n int) (string, error) {
	address, err := plantsim.Port(r.cfg.Listen, n)
	if err != nil {
		return "", err
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return "", err
	}
	go r.Serve(ctx, l)
	where := fmt.Sprintf("TCP %s (DNP3, address %d, master %d)", l.Addr(), r.cfg.Address, r.cfg.Master)
	if r.cfg.Modbus == "" {
		return where, nil
	}
	if address, err = plantsim.Port(r.cfg.Modbus, n); err != nil {
		return "", err
	}
	if l, err = net.Listen("tcp", address); err != nil {
		return "", err
	}
	go r.ServeModbus(ctx, l)
	return fmt.Sprintf("%s and TCP %s (Modbus)", where, l.Addr()), nil
}

// restart is what happens to the RTU when it starts again. After a cold
// restart the events are gone.
func (r *RTU) restart(cold bool) {
	r.starts++
	r.restarted, r.needTime, r.enabled = true, true, [4]bool{}
	r.down = r.Cfg.Now().Add(2 * time.Second)
	if cold {
		r.events, r.overflow = nil, false
	}
	for i := range r.events {
		r.events[i].sent = false
	}
}

func (r *RTU) isDown() bool { return r.Cfg.Now().Before(r.down) }

// Describe implements plantsim.Controller.
func (r *RTU) Describe(s *plantsim.State) {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	var waiting [4]int
	for _, e := range r.events {
		waiting[e.class]++
	}
	s.Clock = r.clock(r.Clock()).Format("2006-01-02 15:04:05")
	mode := "off"
	if r.cfg.Unsolicited {
		mode = "waits for the master to allow it"
		if r.enabled != [4]bool{} {
			mode = "allowed by the master"
		}
	}
	s.Facts = append(s.Facts, [2]string{"DNP3 addresses", fmt.Sprintf("RTU %d, master %d", r.cfg.Address, r.cfg.Master)},
		[2]string{"Events waiting", fmt.Sprintf("%d in class 1, %d in class 2, %d in class 3, of at most %d", waiting[1], waiting[2], waiting[3], r.cfg.Events)},
		[2]string{"Events were lost", yes(r.overflow)}, [2]string{"Sends by itself", mode},
		[2]string{"Wants to be told the time", yes(r.needTime)}, [2]string{"Restart not yet noticed", yes(r.restarted)},
		[2]string{"Battery", fmt.Sprintf("%.2f V", r.Battery)})
	for k, list := range r.points {
		for i, p := range list {
			row := plantsim.Row(p.v, r.address(kind(k), i))
			if !p.online {
				row[3] += ", not online"
			}
			s.Tags = append(s.Tags, row)
		}
	}
	const plant, cabinet = "Plant", "RTU"
	s.Controls = append(s.Controls,
		plantsim.Control{Group: plant, Label: "Mains power lost", Do: "power", Type: "toggle", Value: r.PowerLost},
		plantsim.Control{Group: cabinet, Label: "Cabinet door open", Do: "door", Type: "toggle", Value: r.DoorOpen},
		plantsim.Control{Group: cabinet, Label: "Switch on local: remote control locked out", Do: "local", Type: "toggle", Value: r.local},
		plantsim.Control{Group: cabinet, Label: "Its clock is ahead by", Do: "drift", Type: "number", Value: int(r.drift.Round(time.Second) / time.Second), Max: 86400, Unit: "s"},
		plantsim.Control{Group: cabinet, Label: "Power cycle", Do: "restart", Type: "button", Unit: "Restart"})
}

// Act implements plantsim.Controller.
func (r *RTU) Act(a plantsim.Action) error {
	switch a.Do {
	case "power":
		r.PowerLost = a.On
	case "door":
		r.DoorOpen = a.On
	case "local":
		r.local = a.On
	case "drift":
		if !(math.Abs(a.Value) <= 86400) {
			return errors.New("the value must be -86400 to 86400")
		}
		r.drift = time.Duration(a.Value) * time.Second
	case "restart":
		r.restart(true)
		if r.session != nil {
			r.session.conn.Close()
		}
	default:
		return fmt.Errorf("no such action: %q", a.Do)
	}
	return nil
}
