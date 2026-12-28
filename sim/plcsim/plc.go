// Package plcsim simulates PLCs of the makes that are met most: what their
// memory looks like and how it is read and written over the network. The
// program in them is always the one of plantsim.
package plcsim

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// Config says which PLC to simulate.
type Config struct {
	Make   string // one of Makes
	Name   string
	Listen string // TCP address, and UDP where the make has it; empty for the usual port
	Slot   int    // of the CPU in its rack, for siemens and rockwell; -1 for the usual one
	ASCII  bool   // mitsubishi: the protocol in ASCII instead of binary
	Seed   uint64
	Now    func() time.Time
}

// Make is a make of PLC with its protocol.
type Make struct {
	Name     string
	Title    string
	Protocol string
	Port     int
	Slot     int
	UDP      bool
	scale    plantsim.Scale
	open     func(*PLC) error
}

// Makes lists them. The counts of the input cards are those of common 4-20 mA
// cards of the make.
var Makes = []Make{
	{"siemens", "Siemens S7 PLC", "S7 communication", 1102, 1, false, plantsim.Scale{Low: 0, High: 27648, Broken: 32767}, openS7},
	{"rockwell", "Rockwell Logix PLC", "EtherNet/IP", 44818, 0, true, plantsim.Scale{Low: 6240, High: 31200, Broken: 0}, openLogix},
	{"mitsubishi", "Mitsubishi MELSEC PLC", "MC protocol", 5007, 0, true, plantsim.Scale{Low: 0, High: 4000, Broken: -1000}, openMC},
	{"omron", "Omron CJ PLC", "FINS", 9600, 0, true, plantsim.Scale{Low: 0, High: 4000, Broken: -200}, openFINS},
	{"omron-nj", "Omron NJ controller", "EtherNet/IP", 44818, 0, true, plantsim.Scale{Low: 0, High: 8000, Broken: -400}, openNJ},
	{"schneider", "Schneider Modicon PLC", "Modbus TCP", 5020, 0, false, plantsim.Scale{Low: 0, High: 10000, Broken: -10000}, openModbus},
}

// MakeNames lists the names of Makes.
func MakeNames() string {
	var out []string
	for _, m := range Makes {
		out = append(out, m.Name)
	}
	return strings.Join(out, ", ")
}

// PLC is a simulated PLC.
type PLC struct {
	*plantsim.Device
	cfg     Config
	brand   Make
	session func(net.Conn) plantsim.Session
	udp     func(b []byte, from net.Addr) []byte
	slots   []*plantsim.Slot
	facts   [][2]string

	forbidden bool // siemens: PUT/GET is not permitted
}

// New makes a PLC.
func New(c Config) (*PLC, error) {
	for _, m := range Makes {
		if m.Name != c.Make {
			continue
		}
		if c.Listen == "" {
			c.Listen = fmt.Sprintf(":%d", m.Port)
		}
		if c.Slot < 0 {
			c.Slot = m.Slot
		}
		if c.Name == "" {
			c.Name = m.Name
		}
		p := &PLC{cfg: c, brand: m, Device: plantsim.New(plantsim.Config{Name: c.Name, Title: m.Title, Scale: m.scale, Seed: c.Seed, Now: c.Now})}
		return p, m.open(p)
	}
	return nil, fmt.Errorf("the make is one of %s", MakeNames())
}

func (p *PLC) Base() *plantsim.Device { return p.Device }

// Serve answers on a TCP listener until ctx ends.
func (p *PLC) Serve(ctx context.Context, l net.Listener) error {
	return p.ServeSessions(ctx, l, p.session)
}

// ServePacket answers on a UDP socket, for the makes that do.
func (p *PLC) ServePacket(ctx context.Context, conn net.PacketConn) error {
	if p.udp == nil {
		return errors.New("this make has no UDP")
	}
	return p.ServeUDP(ctx, conn, p.udp)
}

// Start implements plantsim.Controller.
func (p *PLC) Start(ctx context.Context, n int) (string, error) {
	address, err := plantsim.Port(p.cfg.Listen, n)
	if err != nil {
		return "", err
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return "", err
	}
	go p.Serve(ctx, l)
	where := "TCP " + l.Addr().String()
	if p.brand.UDP {
		conn, err := net.ListenPacket("udp", address)
		if err != nil {
			return "", err
		}
		go p.ServePacket(ctx, conn)
		where = "TCP and UDP " + l.Addr().String()
	}
	return fmt.Sprintf("%s (%s)", where, p.brand.Protocol), nil
}

// Describe implements plantsim.Controller.
func (p *PLC) Describe(s *plantsim.State) {
	s.Facts = append(s.Facts, [2]string{"Protocol", p.brand.Protocol})
	s.Facts = append(s.Facts, p.facts...)
	for _, slot := range p.slots {
		s.Tags = append(s.Tags, plantsim.Row(slot.Var, slot.Address))
	}
	if p.cfg.Make == "siemens" {
		s.Controls = append(s.Controls, plantsim.Control{Group: "Controller and network", Label: "Permits PUT/GET", Do: "putget", Type: "toggle", Value: !p.forbidden})
	}
}

// Act implements plantsim.Controller.
func (p *PLC) Act(a plantsim.Action) error {
	if a.Do == "putget" && p.cfg.Make == "siemens" {
		p.forbidden = !a.On
		return nil
	}
	return fmt.Errorf("no such action: %q", a.Do)
}

// place puts the variables into the memory of the make. Where returns the
// area, the offset in bytes, the bit and the address of one.
func (p *PLC) place(where func(v plantsim.Var) (a *plantsim.Area, offset, bit int, address string)) {
	for _, v := range p.Program.Vars() {
		if a, offset, bit, address := where(v); a != nil {
			p.slots = append(p.slots, a.Add(v, offset, bit, address))
		}
	}
}

// The words where the makes without names keep the numbers, and the bits. A
// value of 32 bits takes two words. All those that can be set are together.
var wordOf = map[string]int{
	"Level": 0, "FlowIn": 2, "FlowOut": 4, "Pressure": 6, "Temperature": 8, "FlowTotal": 10, "LevelRaw": 12, "Heartbeat": 13,
	"RunHours": 14, "Starts": 18, "FlowExact": 22, "FlowBCD": 26, "HeartbeatBCD": 28,
	"LevelSetpoint": 100, "ValveOutput": 102, "Gain": 104, "ResetTime": 106, "Name": 110, "Recipe": 1000,
}

var bitOf = map[string]int{
	"Auto": 0, "Pump1Run": 1, "Pump2Run": 2, "FaultReset": 3,
	"Pump1Running": 16, "Pump2Running": 17, "Pump1Fault": 18, "Pump2Fault": 19, "HighLevel": 20, "LowLevel": 21, "SensorFault": 22,
}

func words(n int) string { return plural(n, "word") }

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func named(address, names string) string {
	if names == "" {
		return address
	}
	return address + ": " + names
}
