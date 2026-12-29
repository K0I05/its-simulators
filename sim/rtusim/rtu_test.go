package rtusim

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

type fixture struct {
	*testing.T
	r   *RTU
	s   *session
	now time.Time
}

func setUp(t *testing.T, c Config) *fixture {
	t.Helper()
	f := &fixture{T: t, now: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	c.Address, c.Master, c.Seed, c.Now = 10, 1, 1, func() time.Time { return f.now }
	r, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	f.r, f.s = r, &session{r: r}
	r.session = f.s
	return f
}

func (f *fixture) wait(d time.Duration) { f.now = f.now.Add(d); f.r.Update() }

func (f *fixture) ask(request string) []byte { return f.s.fragment(unhex(request), false) }

func (f *fixture) want(what, request, reply string) {
	f.Helper()
	if got := f.ask(request); !bytes.Equal(got, unhex(reply)) {
		f.Errorf("%s:\ngot  % X\nwant % X", what, got, unhex(reply))
	}
}

func TestLink(t *testing.T) {
	// A reset of the link that is often given as an example.
	want := unhex("0564 05 C0 0100 0004 E921")
	if got := (linkFrame{control: 0xC0, to: 1, from: 1024}).bytes(); !bytes.Equal(got, want) {
		t.Errorf("% X", got)
	}
	long := linkFrame{control: 0x44, to: 1, from: 10, data: bytes.Repeat([]byte{5, 0x64, 7}, 15)}
	b := append([]byte{1, 5, 5}, long.bytes()...)
	got, err := readLink(bufio.NewReader(bytes.NewReader(b[2:])))
	if err != nil || !bytes.Equal(got.data, long.data) || got.from != 10 {
		t.Errorf("%+v, %v", got, err)
	}
	b[20] ^= 1
	if _, err := readLink(bufio.NewReader(bytes.NewReader(b[2:]))); err != errChecksum {
		t.Error("a wrong byte was not noticed:", err)
	}
}

func TestTransport(t *testing.T) {
	var out, in transport
	fragment := bytes.Repeat([]byte("abcde"), 150)
	segments := out.split(fragment)
	if len(segments) != 4 {
		t.Fatal(len(segments), "segments")
	}
	var got []byte
	for _, s := range segments {
		got = in.add(s)
	}
	if !bytes.Equal(got, fragment) {
		t.Error("the fragment did not come through")
	}
	in.add(segments[0])
	if in.add(segments[2]); in.add(segments[3]) != nil {
		t.Error("a missing segment was not noticed")
	}
}

func TestStartOfConversation(t *testing.T) {
	f := setUp(t, Config{})
	f.want("read binary outputs", "C0 01 0A 00 06", "C0 81 9000 0A02 00 0003 81 01 81 01")
	f.want("clear the restart", "C1 02 5001 00 0707 00", "C1 81 1000")
	f.want("set the time", "C2 02 3201 07 01 0050B1A19B01", "C2 81 0000")
	f.want("read the time", "C3 01 3200 06", "C3 81 0002")
	f.want("read the time", "C4 01 3201 07 01", "C4 81 0000 3201 07 01 0050B1A19B01")
	f.want("read inputs packed", "C5 01 0101 00 0007", "C5 81 0000 0101 00 0007 81")
	f.want("beyond the last point", "C6 01 0102 00 0063", "C6 81 0004")
	f.want("a group that isn't there", "C7 01 6300 06", "C7 81 0002")
	f.want("a function that isn't there", "C8 1E", "C8 81 0001")
}

func TestEventsStayUntilConfirmed(t *testing.T) {
	f := setUp(t, Config{})
	f.r.DoorOpen = true
	f.wait(time.Second)
	opened := f.now
	f.r.DoorOpen = false
	f.wait(time.Hour) // nobody asks for an hour
	first := f.ask("C0 01 3C02 06")
	if first[0] != 0xE0 || !bytes.Equal(first[4:12], unhex("0202 28 0200 0800 81")) {
		t.Fatalf("% X", first)
	}
	when := time.UnixMilli(int64(le.Uint64(append(bytes.Clone(first[12:18]), 0, 0))))
	if d := opened.Sub(when); d < 0 || d > time.Second {
		t.Errorf("the event is %v off", d)
	}
	second := f.ask("C1 01 3C02 06")
	if !bytes.Equal(first[4:], second[4:]) {
		t.Error("unconfirmed events did not come again")
	}
	f.ask("C5 00") // confirms something else
	if n := len(f.ask("C2 01 3C02 06")); n != len(first) {
		t.Error("a wrong confirmation counted")
	}
	f.ask("C2 00")
	if got := f.ask("C3 01 3C02 06"); len(got) != 4 {
		t.Errorf("confirmed events came again: % X", got)
	}
}

func TestOverflow(t *testing.T) {
	f := setUp(t, Config{Events: 10})
	if got := f.ask("C0 01 3C02 06"); got[3]&0x08 != 0 {
		t.Error("events were lost before anything happened")
	}
	for i := range 30 {
		f.r.DoorOpen = i%2 == 0
		f.wait(time.Second)
	}
	if got := f.ask("C0 01 3C02 06"); got[3]&0x08 == 0 || len(f.r.events) != 10 {
		t.Errorf("% X with %d events", got[:4], len(f.r.events))
	}
	f.ask("C0 00")
	if got := f.ask("C1 01 3C02 06"); got[3]&0x08 != 0 {
		t.Error("the overflow stays")
	}
}

func TestControl(t *testing.T) {
	const on = "0C01 28 0100 0100 03 01 64000000 64000000"
	f := setUp(t, Config{})
	f.ask("C0 02 5001 00 0707 00")
	f.r.needTime = false
	f.want("operate without a select", "C1 04"+on+"00", "C1 81 0000"+on+"02")
	f.want("select", "C2 03"+on+"00", "C2 81 0000"+on+"00")
	if f.r.Program.Run[1] {
		t.Error("the select already did it")
	}
	f.want("operate", "C3 04"+on+"00", "C3 81 0400"+on+"00")
	if !f.r.Program.Run[1] {
		t.Error("the pump was not switched on")
	}
	f.r.Program.Run[1] = false
	f.want("the same again", "C3 04"+on+"00", "C3 81 0400"+on+"00")
	if f.r.Program.Run[1] {
		t.Error("a repeated request was carried out again")
	}
	f.ask("C4 03" + on + "00")
	f.now = f.now.Add(11 * time.Second)
	f.want("operate too late", "C5 04"+on+"00", "C5 81 0400"+on+"01")
	f.want("setpoint 44.5", "C6 05 2903 28 0100 0000 00003242 00", "C6 81 0400 2903 28 0100 0000 00003242 00")
	if f.r.Program.LevelSetpoint != 44.5 {
		t.Error("the setpoint is", f.r.Program.LevelSetpoint)
	}
	f.want("setpoint 150", "C7 05 2902 17 01 00 9600 00", "C7 81 0400 2902 17 01 00 9600 0C")
	f.want("valve in automatic", "C8 05 2902 17 01 01 1400 00", "C8 81 0400 2902 17 01 01 1400 0A")
	f.r.local = true
	f.want("switched to local", "C9 05"+on+"00", "C9 81 2400"+on+"07")
}

func TestUnsolicited(t *testing.T) {
	f := setUp(t, Config{Unsolicited: true})
	next := func() []byte {
		var tp transport
		var out []byte
		for _, b := range f.s.tick() {
			l, err := readLink(bufio.NewReader(bytes.NewReader(b)))
			if err != nil {
				t.Fatal(err)
			}
			out = tp.add(l.data)
		}
		return out
	}
	if got := next(); !bytes.Equal(got, unhex("F0 82 9000")) {
		t.Fatalf("the first is % X", got)
	}
	if next() != nil {
		t.Error("it came again too early")
	}
	if got := f.ask("C0 01 0A00 06"); got != nil {
		t.Error("a read was answered before the confirmation")
	}
	if got := f.ask("D0 00"); len(got) < 5 {
		t.Error("the read was not answered after it")
	}
	f.r.DoorOpen = true
	f.wait(3 * time.Second)
	if next() != nil {
		t.Error("events were sent though the master did not allow it")
	}
	f.ask("C1 14 3C02 06")
	got := next()
	if len(got) < 12 || got[0] != 0xF1 || got[4] != 2 {
		t.Fatalf("% X", got)
	}
	f.wait(6 * time.Second) // no confirmation
	next()
	f.wait(2 * time.Second)
	if again := next(); !bytes.Equal(again[4:], got[4:]) {
		t.Errorf("not sent again: % X", again)
	}
	f.ask("D1 00")
	f.wait(2 * time.Second)
	if next() != nil {
		t.Error("sent again after the confirmation")
	}
}

func TestSensorAndModbus(t *testing.T) {
	f := setUp(t, Config{})
	f.r.WireBroken = true
	f.wait(time.Second)
	if got := f.ask("C0 01 1E05 00 0000"); got[9] != 0 {
		t.Errorf("a level without a sensor has the flags %02X", got[9])
	}
	ask := func(request string) string {
		b, _ := f.r.modbus.Handle(unhex(request))
		return hex.EncodeToString(b[7:])
	}
	if got := ask("0001 0000 000B 01 10 0000 0002 04 4232 0000"); got != "1000000002" || f.r.Program.LevelSetpoint != 44.5 {
		t.Error(got, f.r.Program.LevelSetpoint)
	}
	if got := ask("0001 0000 0006 01 02 0000 000B"); got != "0202c100" {
		t.Error("inputs", got)
	}
	f.r.local = true
	if got := ask("0001 0000 0006 01 05 0001 FF00"); got != "8504" {
		t.Error("switched to local", got)
	}
}

func TestGarbage(t *testing.T) {
	list := []string{"C0 01 3C02 06 3C03 06 3C04 06 3C01 06", "C1 03 0C01 28 0100 0100 03 01 64000000 64000000 00", "C2 05 2903 28 0100 0000 00003242 00",
		"C3 02 5001 00 0707 00", "C4 02 3201 07 01 0050B1A19B01", "C5 16 3C02 06 1E00 06", "C6 01 1E02 01 0000 0300", "C7 07 1400 06", "C8 14 3C02 06", "C9 01 0000 00 0000", "C0 00"}
	f := setUp(t, Config{Unsolicited: true})
	r := rand.New(rand.NewPCG(1, 2))
	for range 50000 {
		b := unhex(list[r.IntN(len(list))])
		for range r.IntN(3) {
			b[r.IntN(len(b))] = []byte{0, 1, 0xFF, 6, byte(r.Uint32())}[r.IntN(5)]
		}
		if b[1] == fcCold || b[1] == fcWarm {
			continue
		}
		f.now = f.now.Add(100 * time.Millisecond)
		if err := f.r.Act(plantsim.Action{Do: "door", On: r.IntN(2) == 0}); err != nil {
			t.Fatal(err)
		}
		f.r.Update()
		if got := f.s.fragment(b[:2+r.IntN(len(b)-1)], false); len(got) > maxFragment {
			t.Fatalf("%d bytes for % X", len(got), b)
		}
		f.s.tick()
	}
}
