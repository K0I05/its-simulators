package plantsim

import (
	"context"
	"math"
	"testing"
	"time"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

type bare struct{ *Device }

func (b bare) Base() *Device                              { return b.Device }
func (b bare) Describe(*State)                            {}
func (b bare) Act(Action) error                           { return nil }
func (b bare) Start(context.Context, int) (string, error) { return "", nil }

func testDevice() (*Device, *testClock) {
	c := &testClock{time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	return New(Config{Name: "test", Scale: Scale{0, 27648, 32767}, Seed: 1, Now: c.now}), c
}

func run(d *Device, c *testClock, dt time.Duration) {
	c.t = c.t.Add(dt)
	d.Update()
}

func TestLoopHoldsLevel(t *testing.T) {
	d, c := testDevice()
	for _, want := range []float32{50, 30, 70} {
		d.Program.LevelSetpoint = want
		run(d, c, 2*time.Hour)
		if math.Abs(float64(d.Program.Level-want)) > 2 {
			t.Errorf("level %g, want %g", d.Program.Level, want)
		}
	}
	if d.Program.RunHours[0] < 1526 {
		t.Errorf("the pump ran %g hours", d.Program.RunHours[0])
	}
}

func TestBrokenWire(t *testing.T) {
	d, c := testDevice()
	d.WireBroken = true
	run(d, c, time.Second)
	valve := d.Program.ValveOutput
	run(d, c, time.Minute)
	if p := d.Program; !p.SensorFault || p.LevelRaw != 32767 || p.HighLevel || p.ValveOutput != valve {
		t.Errorf("fault %t, raw %d, high %t, valve %g then %g", p.SensorFault, p.LevelRaw, p.HighLevel, valve, p.ValveOutput)
	}
	d.WireBroken = false
	run(d, c, time.Second)
	if math.Abs(float64(d.Program.ValveOutput-valve)) > 40 || d.Program.SensorFault {
		t.Errorf("the valve jumps from %g to %g", valve, d.Program.ValveOutput)
	}
}

func TestJammedPump(t *testing.T) {
	d, c := testDevice()
	d.Jammed[0] = true
	run(d, c, 3*time.Second)
	if !d.Program.Fault[0] || d.Program.Running[0] {
		t.Fatal("the pump did not trip")
	}
	d.Program.FaultReset = true
	run(d, c, 3*time.Second)
	if !d.Program.Fault[0] || d.Program.FaultReset {
		t.Error("the fault went away though the pump is jammed, or the reset stayed")
	}
	d.Jammed[0], d.Program.FaultReset = false, true
	run(d, c, 5*time.Second)
	if d.Program.Fault[0] || !d.Program.Running[0] {
		t.Error("the pump does not run again")
	}
}

func TestStoppedProgram(t *testing.T) {
	d, c := testDevice()
	d.Stopped = true
	before := d.Program.Heartbeat
	run(d, c, 5*time.Minute)
	if d.Program.Heartbeat != before || d.OutflowNow() != 0 || d.Plant.Level < 90 {
		t.Errorf("heartbeat %d to %d, %g L/s out, level %g", before, d.Program.Heartbeat, d.OutflowNow(), d.Plant.Level)
	}
}

func TestBadNumbersAreLimited(t *testing.T) {
	d, _ := testDevice()
	nan := float32(math.NaN())
	d.Program.LevelSetpoint, d.Program.ValveOutput, d.Program.Gain, d.Program.ResetTime = nan, nan, float32(math.Inf(1)), -5
	d.Apply()
	if p := d.Program; p.LevelSetpoint != 50 || p.Gain != 100 || p.ResetTime != 1 || math.IsNaN(float64(p.ValveOutput)) {
		t.Errorf("setpoint %g, gain %g, reset time %g, valve %g", p.LevelSetpoint, p.Gain, p.ResetTime, p.ValveOutput)
	}
}

func TestActions(t *testing.T) {
	d, _ := testDevice()
	for _, a := range []Action{{Do: "jam", N: 3}, {Do: "run"}, {Do: "level", Value: 101}, {Do: "loss", Value: math.NaN()}, {Do: "skip", Value: -1}} {
		if Do(bare{d}, a) == nil {
			t.Errorf("%+v was accepted", a)
		}
	}
	if err := Do(bare{d}, Action{Do: "valve", Value: 10}); err == nil {
		t.Error("the valve was set in automatic")
	}
	if err := Do(bare{d}, Action{Do: "auto"}); err != nil {
		t.Fatal(err)
	}
	if err := Do(bare{d}, Action{Do: "valve", Value: 10}); err != nil || d.Program.ValveOutput != 10 {
		t.Error("the valve was not set in manual", err)
	}
	if s := StateOf(bare{d}); s.Tank.Auto || len(s.Controls) == 0 {
		t.Error("the state does not show it")
	}
}

func TestBCD(t *testing.T) {
	if got := bcd(1234567890); got != 0x34567890 {
		t.Errorf("%X", got)
	}
}
