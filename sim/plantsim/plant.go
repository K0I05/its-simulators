// Package plantsim simulates a small industrial process, a tank with two
// pumps and a level control loop, and the program of the controller that
// runs it. The simulated PLCs and the simulated RTU all run this process, and
// each shows it in its own protocol.
package plantsim

import (
	"math"
	"math/rand/v2"
	"time"
)

const (
	litersPerPercent = 100.0 // a tank of 10,000 liters
	pumpFlow         = 40.0  // liters per second of one pump with the valve open
	spinUp           = 2 * time.Second
	tripAfter        = time.Second // a jammed pump trips its motor protection
)

// Plant is what is there physically: water, pumps, wires.
type Plant struct {
	Level      float64 // percent, what is really in the tank
	Inflow     float64 // liters per second that comes in on average
	WireBroken bool    // the wire of the 4-20 mA level transmitter
	Jammed     [2]bool // pumps that can't turn
	PowerLost  bool
	DoorOpen   bool
	Battery    float64 // volts

	inNow, outNow, valve, temperature, phase float64

	started [2]time.Duration // how long the motor has been switched on
	running [2]bool
	tripped [2]bool
	rand    *rand.Rand
}

func newPlant(seed uint64) *Plant {
	return &Plant{Level: 50, Inflow: 30, Battery: 13.6, valve: 75, temperature: 12, rand: rand.New(rand.NewPCG(seed, 1))}
}

// Milliamps is what the level transmitter sends.
func (p *Plant) Milliamps() float64 {
	if p.WireBroken || p.PowerLost && p.Battery < 10.5 {
		return 0
	}
	return 4 + 16*p.Level/100 + p.rand.Float64()*0.006 - 0.003
}

// InflowNow and OutflowNow are in liters per second.
func (p *Plant) InflowNow() float64  { return p.inNow }
func (p *Plant) OutflowNow() float64 { return p.outNow }

// Pressure behind the pumps, in bar.
func (p *Plant) Pressure() float64 {
	if !p.running[0] && !p.running[1] {
		return 0.3
	}
	return 4.5 - p.outNow*p.outNow/3200
}

func (p *Plant) step(dt time.Duration, run [2]bool, valve float64) {
	s := dt.Seconds()
	p.phase += s
	p.inNow = max(0, p.Inflow*(1+0.05*math.Sin(p.phase/90)+0.02*math.Sin(p.phase/7)))
	p.temperature = 12 + 1.5*math.Sin(p.phase/3000)
	// A valve takes 20 seconds from closed to open.
	if !p.PowerLost {
		p.valve += min(5*s, max(-5*s, valve-p.valve))
	}
	turning := 0.0
	for i := range run {
		on := run[i] && !p.tripped[i] && !p.PowerLost
		if !on {
			p.started[i], p.running[i] = 0, false
			continue
		}
		p.started[i] += dt
		if p.Jammed[i] {
			p.running[i] = false
			p.tripped[i] = p.started[i] >= tripAfter
			continue
		}
		p.running[i] = p.started[i] >= spinUp
		if p.running[i] {
			turning++
		}
	}
	p.outNow = turning * pumpFlow * p.valve / 100
	if p.Level <= 0 {
		p.outNow = min(p.outNow, p.inNow)
	}
	p.Level = min(100, max(0, p.Level+(p.inNow-p.outNow)*s/litersPerPercent))
	if p.PowerLost {
		p.Battery = max(9, p.Battery-0.4*s/3600)
		p.Battery = min(p.Battery, 12.7)
	} else {
		p.Battery = min(13.6, p.Battery+2*s/3600)
	}
}

// Program is the memory of the controller and what its program does with it.
// The program writes some of it in every cycle, so what a client writes there
// is gone at once, as in a real controller.
type Program struct {
	Level         float32
	LevelSetpoint float32
	FlowIn        float32
	FlowOut       float32
	Pressure      float32
	Temperature   float32
	ValveOutput   float32
	Gain          float32
	ResetTime     float32
	FlowTotal     int32
	LevelRaw      int16
	Heartbeat     int16
	RunHours      [2]float32
	Starts        [2]int32
	Auto          bool
	Run           [2]bool
	FaultReset    bool
	Running       [2]bool
	Fault         [2]bool
	HighLevel     bool
	LowLevel      bool
	SensorFault   bool
	Name          string
	Recipe        [1000]int32
	FlowExact     float64
	FlowBCD       uint32
	HeartbeatBCD  uint16

	scale    Scale
	integral float64
	total    float64 // liters
	hours    [2]float64
	beat     time.Duration
}

// Scale is how an input card counts the 4-20 mA of the level transmitter.
type Scale struct {
	Low, High int16 // the counts at 4 and 20 mA
	Broken    int16 // the count when no current flows
}

func newProgram(s Scale, name string) *Program {
	p := &Program{Level: 50, LevelSetpoint: 50, ValveOutput: 75, integral: 75, Gain: 5, ResetTime: 300, Auto: true, Name: name, scale: s,
		total: 1_234_500, hours: [2]float64{1520.4, 988.7}, Starts: [2]int32{412, 230}, Run: [2]bool{true, false}}
	for i := range p.Recipe {
		p.Recipe[i] = int32(i * 1001)
	}
	return p
}

func finite(v *float32, low, high, otherwise float32) {
	if math.IsNaN(float64(*v)) {
		*v = otherwise
	}
	*v = min(high, max(low, *v))
}

func (p *Program) scan(dt time.Duration, plant *Plant) {
	s := dt.Seconds()
	// Inputs.
	ma := plant.Milliamps()
	p.LevelRaw = p.scale.Broken
	if ma > 0 {
		p.LevelRaw = int16(math.Round(float64(p.scale.Low) + (ma-4)/16*float64(p.scale.High-p.scale.Low)))
	}
	p.SensorFault = ma < 3.6
	p.Level = float32(100 * float64(int(p.LevelRaw)-int(p.scale.Low)) / float64(int(p.scale.High)-int(p.scale.Low)))
	p.FlowIn, p.FlowOut = float32(plant.inNow), float32(plant.outNow)
	p.Pressure, p.Temperature = float32(plant.Pressure()), float32(plant.temperature)
	p.Running, p.Fault = plant.running, plant.tripped
	p.HighLevel = !p.SensorFault && p.Level > 90
	p.LowLevel = !p.SensorFault && p.Level < 10

	if p.FaultReset {
		plant.tripped, p.FaultReset = [2]bool{}, false
	}
	finite(&p.LevelSetpoint, 0, 100, 50)
	finite(&p.ValveOutput, 0, 100, 0)
	finite(&p.Gain, 0, 100, 5)
	finite(&p.ResetTime, 1, 36000, 300)
	// The loop opens the valve behind the pumps when the level is too high.
	// Without a reading it holds the valve where it is.
	gap := float64(p.Level - p.LevelSetpoint)
	switch {
	case !p.Auto || p.SensorFault:
		p.integral = float64(p.ValveOutput)
		if !p.SensorFault {
			p.integral -= float64(p.Gain) * gap
		}
	default:
		p.integral += float64(p.Gain) * gap * s / float64(p.ResetTime)
		out := p.integral + float64(p.Gain)*gap
		if limited := min(100, max(0, out)); limited != out {
			p.integral, out = limited-float64(p.Gain)*gap, limited
		}
		p.ValveOutput = float32(out)
	}
	p.total += plant.outNow * s
	p.FlowTotal = int32(uint32(uint64(p.total)))
	p.FlowExact, p.FlowBCD = p.total/1000, bcd(uint64(p.total/1000))
	for i := range p.Running {
		if p.Running[i] {
			p.hours[i] += s / 3600
		}
		p.RunHours[i] = float32(p.hours[i])
	}
	for p.beat += dt; p.beat >= time.Second; p.beat -= time.Second {
		p.Heartbeat = (p.Heartbeat + 1) & 0x7FFF
	}
	p.HeartbeatBCD = uint16(bcd(uint64(p.Heartbeat) % 10000))
}

// bcd writes a number with four bits for each of its last eight digits.
func bcd(n uint64) (out uint32) {
	for i := range 8 {
		out |= uint32(n%10) << (4 * i)
		n /= 10
	}
	return out
}

// motors is which pumps the program switches on: those asked for, unless the
// tank is about to run dry.
func (p *Program) motors() [2]bool {
	dry := !p.SensorFault && p.Level < 3
	return [2]bool{p.Run[0] && !dry, p.Run[1] && !dry}
}

// Type is the type of a value in the controller.
type Type string

const (
	Bool   Type = "BOOL"
	Int    Type = "INT"
	Dint   Type = "DINT"
	Real   Type = "REAL"
	Lreal  Type = "LREAL"
	Word   Type = "WORD"  // 16 bits, here 4 decimal digits in BCD
	Dword  Type = "DWORD" // 32 bits, here 8 decimal digits in BCD
	String Type = "STRING"
)

// Var is a value in the controller's memory, or an array of them.
type Var struct {
	Name  string
	Type  Type
	Len   int // more than 1 for an array
	Unit  string
	About string
	// Use says that a client may set it with effect. The program overwrites
	// the others.
	Use bool
	// Ref points to element i: *bool, *int16, *uint16, *int32, *uint32,
	// *float32, *float64 or *string.
	Ref func(i int) any
}

// Vars lists the memory.
func (p *Program) Vars() []Var {
	one := func(v any) func(int) any { return func(int) any { return v } }
	return []Var{
		{"Level", Real, 1, "%", "Level of the tank", false, one(&p.Level)},
		{"LevelSetpoint", Real, 1, "%", "Level that the loop aims at", true, one(&p.LevelSetpoint)},
		{"FlowIn", Real, 1, "L/s", "Flow into the tank", false, one(&p.FlowIn)},
		{"FlowOut", Real, 1, "L/s", "Flow out of the tank", false, one(&p.FlowOut)},
		{"Pressure", Real, 1, "bar", "Pressure behind the pumps", false, one(&p.Pressure)},
		{"Temperature", Real, 1, "°C", "Temperature of the water", false, one(&p.Temperature)},
		{"ValveOutput", Real, 1, "%", "Output of the loop; can be set in manual", true, one(&p.ValveOutput)},
		{"Gain", Real, 1, "", "Gain of the loop", true, one(&p.Gain)},
		{"ResetTime", Real, 1, "s", "Reset time of the loop", true, one(&p.ResetTime)},
		{"FlowTotal", Dint, 1, "L", "Liters pumped", false, one(&p.FlowTotal)},
		{"LevelRaw", Int, 1, "", "What the input card counts for 4-20 mA", false, one(&p.LevelRaw)},
		{"Heartbeat", Int, 1, "", "Goes up by 1 every second", false, one(&p.Heartbeat)},
		{"RunHours", Real, 2, "h", "Hours that each pump ran", false, func(i int) any { return &p.RunHours[i] }},
		{"Starts", Dint, 2, "", "Starts of each pump", false, func(i int) any { return &p.Starts[i] }},
		{"Auto", Bool, 1, "", "The loop is in automatic", true, one(&p.Auto)},
		{"Pump1Run", Bool, 1, "", "Pump 1 shall run", true, one(&p.Run[0])},
		{"Pump2Run", Bool, 1, "", "Pump 2 shall run", true, one(&p.Run[1])},
		{"FaultReset", Bool, 1, "", "Resets the pump faults, then clears itself", true, one(&p.FaultReset)},
		{"Pump1Running", Bool, 1, "", "Pump 1 runs", false, one(&p.Running[0])},
		{"Pump2Running", Bool, 1, "", "Pump 2 runs", false, one(&p.Running[1])},
		{"Pump1Fault", Bool, 1, "", "Pump 1 has tripped", false, one(&p.Fault[0])},
		{"Pump2Fault", Bool, 1, "", "Pump 2 has tripped", false, one(&p.Fault[1])},
		{"HighLevel", Bool, 1, "", "Level above 90 %", false, one(&p.HighLevel)},
		{"LowLevel", Bool, 1, "", "Level below 10 %", false, one(&p.LowLevel)},
		{"SensorFault", Bool, 1, "", "The level transmitter sends less than 3.6 mA", false, one(&p.SensorFault)},
		{"Name", String, 1, "", "Name of the station, 20 characters", true, one(&p.Name)},
		{"FlowExact", Lreal, 1, "m³", "Cubic meters pumped", false, one(&p.FlowExact)},
		{"FlowBCD", Dword, 1, "m³", "Cubic meters pumped, in BCD", false, one(&p.FlowBCD)},
		{"HeartbeatBCD", Word, 1, "", "The last 4 digits of the heartbeat, in BCD", false, one(&p.HeartbeatBCD)},
		{"Recipe", Dint, len(p.Recipe), "", "Values without a meaning, for long reads", true, func(i int) any { return &p.Recipe[i] }},
	}
}

// StringLen is how many characters the String values have room for.
const StringLen = 20
