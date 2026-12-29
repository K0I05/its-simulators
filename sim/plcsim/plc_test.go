package plcsim

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math/rand/v2"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

func testPLC(t *testing.T, c Config) *PLC {
	t.Helper()
	at := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	c.Slot, c.Seed, c.Now = -1, 1, func() time.Time { return at }
	p, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// ask sends a request the way the network would and returns the answer.
func ask(t *testing.T, s plantsim.Session, request []byte) []byte {
	t.Helper()
	frame, err := s.Read(bufio.NewReader(bytes.NewReader(request)))
	if err != nil {
		t.Fatalf("%X: %v", request, err)
	}
	reply, _ := s.Handle(frame)
	return reply
}

type exchange struct{ name, request, reply string }

func exchanges(t *testing.T, s plantsim.Session, list []exchange) {
	t.Helper()
	for _, e := range list {
		if got := ask(t, s, unhex(e.request)); !bytes.Equal(got, unhex(e.reply)) {
			t.Errorf("%s:\ngot  % X\nwant % X", e.name, got, unhex(e.reply))
		}
	}
}

var anyone net.Conn = &net.TCPConn{}

// 44.5 is 0x42320000. The third DINT of the recipe is 2002, 0x7D2.

func TestSiemens(t *testing.T) {
	p := testPLC(t, Config{Make: "siemens"})
	s := p.session(anyone)
	exchanges(t, s, []exchange{
		{"connect", "03000016 11E00000 000100 C0010A C1020100 C2020101", "03000016 11D00001 000100 C0010A C1020100 C2020101"},
		{"setup", "03000019 02F080 32010000 0001 0008 0000 F0000001000101E0", "0300001B 02F080 32030000 0001 0008 0000 0000 F0000001000101E0"},
		{"write 44.5 to DB1.DBD4", "03000027 02F080 32010000 0002 000E 0008 0501 120A1002 0004 0001 84 000020 0004 0020 42320000", "03000016 02F080 32030000 0002 0002 0001 0000 0501 FF"},
		{"read it", "0300001F 02F080 32010000 0003 000E 0000 0401 120A1002 0004 0001 84 000020", "0300001D 02F080 32030000 0003 0002 0008 0000 0401 FF040020 42320000"},
		{"write bit DB1.DBX44.2", "03000024 02F080 32010000 0004 000E 0005 0501 120A1001 0001 0001 84 000162 0003 0001 01", "03000016 02F080 32030000 0004 0002 0001 0000 0501 FF"},
		{"read DB2 element 2", "0300001F 02F080 32010000 0005 000E 0000 0401 120A1002 0004 0002 84 000040", "0300001D 02F080 32030000 0005 0002 0008 0000 0401 FF040020 000007D2"},
		{"a block that isn't there", "0300001F 02F080 32010000 0006 000E 0000 0401 120A1002 0004 0009 84 000040", "03000019 02F080 32030000 0006 0002 0004 0000 0401 0A000000"},
		{"beyond the end", "0300001F 02F080 32010000 0007 000E 0000 0401 120A1002 0004 0001 84 000310", "03000019 02F080 32030000 0007 0002 0004 0000 0401 05000000"},
	})
	if !p.Program.Run[1] || p.Program.LevelSetpoint != 44.5 {
		t.Error("the writes did not reach the program")
	}
	p.RefuseWrites = true
	exchanges(t, s, []exchange{{"protected", "03000027 02F080 32010000 0002 000E 0008 0501 120A1002 0004 0001 84 000020 0004 0020 42320000", "03000016 02F080 32030000 0002 0002 0001 0000 0501 03"}})
	p.forbidden = true
	exchanges(t, s, []exchange{{"no PUT/GET", "0300001F 02F080 32010000 0003 000E 0000 0401 120A1002 0004 0001 84 000020", "03000013 02F080 32030000 0003 0000 0000 8104"}})
	if reply, on := p.session(anyone).Handle(unhex("11E00000 000100 C0010A C1020100 C2020103")); on || reply[5] != 0x80 {
		t.Errorf("another slot answers % X", reply)
	}
}

func cipRequest(session uint32, message []byte) []byte {
	le := binary.LittleEndian
	b := make([]byte, 24)
	le.PutUint16(b, 0x6F)
	le.PutUint32(b[4:], session)
	b = append(b, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0xB2, 0)
	b = append(le.AppendUint16(b, uint16(len(message))), message...)
	le.PutUint16(b[2:], uint16(len(b)-24))
	return b
}

func TestLogixAndNJ(t *testing.T) {
	const setpoint = "91 0D 4C6576656C536574706F696E74 00" // LevelSetpoint
	for name, bool := range map[string]string{"rockwell": "00", "omron-nj": "0000"} {
		p := testPLC(t, Config{Make: name})
		s := p.session(anyone)
		id := binary.LittleEndian.Uint32(ask(t, s, unhex("6500 0400 00000000 00000000 0000000000000000 00000000 0100 0000"))[4:])
		check := func(what, message, want string) {
			t.Helper()
			if got := ask(t, s, cipRequest(id, unhex(message)))[40:]; !bytes.Equal(got, unhex(want)) {
				t.Errorf("%s, %s:\ngot  % X\nwant % X", name, what, got, unhex(want))
			}
		}
		check("write", "4D 08"+setpoint+"CA00 0100 00003242", "CD000000")
		check("read", "4C 08"+setpoint+"0100", "CC000000 CA00 00003242")
		check("read over the backplane", "52 02 2006 2401 0A0E 1400 4C 08"+setpoint+"0100 01 00 0100", "CC000000 CA00 00003242")
		check("read a bit", "4C 05 91 08 50756D703252756E 0100", "CC000000 C100"+bool)
		check("an element", "4C 05 91 06 526563697065 2802 0100", "CC000000 C400 D2070000")
		check("no such tag", "4C 03 91 04 4E6F7065 0100", "CC000401 0000")
		check("wrong type", "4D 08"+setpoint+"C300 0100 0100", "CD00FF01 0721")
		check("beyond the end", "4C 06 91 06 526563697065 2900E703 0200", "CC00FF01 0521")
		check("two at once", "0A 02 2002 2401 0200 0600 1A00 4C08"+setpoint+"0100 4C03 91 04 4E6F7065 0100",
			"8A001E00 0200 0600 1000 CC000000CA0000003242 CC0004010000")
		check("no CPU in slot 3", "52 02 2006 2401 0A0E 1400 4C 08"+setpoint+"0100 01 00 0103", "D2000101 1203 0000")
	}
}

func TestLogixFragments(t *testing.T) {
	p := testPLC(t, Config{Make: "rockwell"})
	s := p.session(anyone)
	id := binary.LittleEndian.Uint32(ask(t, s, unhex("6500 0400 00000000 00000000 0000000000000000 00000000 0100 0000"))[4:])
	var all []byte
	for part := 0; ; part++ {
		request := binary.LittleEndian.AppendUint32(unhex("52 04 91 06 526563697065 E803"), uint32(len(all)))
		got := ask(t, s, cipRequest(id, append(unhex("52 04 91 06 526563697065 E803")[:0:0], request...)))[40:]
		all = append(all, got[6:]...)
		if got[2] == 0 {
			break
		}
		if got[2] != 6 || part > 20 {
			t.Fatalf("status %X in part %d", got[2], part)
		}
	}
	if len(all) != 4000 || binary.LittleEndian.Uint32(all[3996:]) != 999999 {
		t.Errorf("%d bytes", len(all))
	}
}

func TestMitsubishi(t *testing.T) {
	p := testPLC(t, Config{Make: "mitsubishi"})
	exchanges(t, p.session(anyone), []exchange{
		{"write 44.5 to D100", "5000 00 FF FF03 00 1000 1000 0114 0000 640000 A8 0200 0000 3242", "D000 00 FF FF03 00 0200 0000"},
		{"read it", "5000 00 FF FF03 00 0C00 1000 0104 0000 640000 A8 0200", "D000 00 FF FF03 00 0600 0000 0000 3242"},
		{"set M2 and clear M3", "5000 00 FF FF03 00 0D00 1000 0114 0100 020000 90 0200 10", "D000 00 FF FF03 00 0200 0000"},
		{"read M0 to M2 as bits", "5000 00 FF FF03 00 0C00 1000 0104 0100 000000 90 0300", "D000 00 FF FF03 00 0400 0000 11 10"},
		{"4E", "5400 3412 0000 00 FF FF03 00 0C00 1000 0104 0000 EC0300 A8 0200", "D400 3412 0000 00 FF FF03 00 0600 0000 D207 0000"},
		{"beyond the end", "5000 00 FF FF03 00 0C00 1000 0104 0000 FF2F00 A8 0200", "D000 00 FF FF03 00 0B00 56C0 00 FF FF03 00 0104 0000"},
	})
	p = testPLC(t, Config{Make: "mitsubishi", ASCII: true})
	p.Program.LevelSetpoint = 44.5
	got := ask(t, p.session(anyone), []byte("500000FF03FF000018001004010000D*0001000002"))
	if want := "D00000FF03FF00000C000000004232"; string(got) != want {
		t.Errorf("ASCII:\ngot  %s\nwant %s", got, want)
	}
}

func TestOmron(t *testing.T) {
	p := testPLC(t, Config{Make: "omron"})
	s := p.session(anyone)
	const head, back = "80000200 0100 00 0500 07", "C0000200 0500 00 0100 07"
	exchanges(t, s, []exchange{
		{"node address", "46494E53 0000000C 00000000 00000000 00000005", "46494E53 00000010 00000001 00000000 00000005 00000001"},
		{"write 44.5 to D100", "46494E53 0000001E 00000002 00000000" + head + "0102 82006400 0002 00004232", "46494E53 00000016 00000002 00000000" + back + "0102 0000"},
		{"read it", "46494E53 0000001A 00000002 00000000" + head + "0101 82006400 0002", "46494E53 0000001A 00000002 00000000" + back + "0101 0000 00004232"},
		{"set W0.02", "46494E53 0000001B 00000002 00000000" + head + "0102 31000002 0001 01", "46494E53 00000016 00000002 00000000" + back + "0102 0000"},
		{"read W0.00 to 02", "46494E53 0000001A 00000002 00000000" + head + "0101 31000000 0003", "46494E53 00000019 00000002 00000000" + back + "0101 0000 010101"},
		{"beyond the end", "46494E53 0000001A 00000002 00000000" + head + "0101 827FFF00 0002", "46494E53 00000016 00000002 00000000" + back + "0101 1103"},
	})
	if p.Program.LevelSetpoint != 44.5 || !p.Program.Run[1] {
		t.Error("the writes did not reach the program")
	}
}

func TestSchneider(t *testing.T) {
	p := testPLC(t, Config{Make: "schneider"})
	s := p.session(anyone)
	exchanges(t, s, []exchange{
		{"write 44.5 to %MW100", "0001 0000 000B 01 10 0064 0002 04 0000 4232", "0001 0000 0006 01 10 0064 0002"},
		{"read it", "0002 0000 0006 01 03 0064 0002", "0002 0000 0007 01 03 04 0000 4232"},
		{"set %M2", "0003 0000 0006 01 05 0002 FF00", "0003 0000 0006 01 05 0002 FF00"},
		{"read %M0 to 2", "0004 0000 0006 01 01 0000 0003", "0004 0000 0004 01 01 01 07"},
		{"beyond the end", "0005 0000 0006 01 03 FFFF 0002", "0005 0000 0003 01 83 02"},
		{"too many", "0006 0000 0006 01 03 0000 007E", "0006 0000 0003 01 83 03"},
		{"no such function", "0007 0000 0002 01 63", "0007 0000 0003 01 E3 01"},
	})
	p.RefuseWrites = true
	exchanges(t, s, []exchange{{"protected", "0001 0000 0006 01 06 0064 0001", "0001 0000 0003 01 86 04"}})
}

// Whatever comes in, the simulator must not fall over.
func TestGarbage(t *testing.T) {
	seeds := map[string][]string{
		"siemens": {"0300001F 02F080 32010000 0003 000E 0000 0401 120A1002 0004 0001 84 000020", "03000021 02F080 32070000 0500 0008 0008 0001120411440100 FF090004 001C0000",
			"03000027 02F080 32010000 0002 000E 0008 0501 120A1002 0004 0001 84 000020 0004 0020 42320000"},
		"rockwell": {hex.EncodeToString(cipRequest(0x10001, unhex("0A 02 2002 2401 0200 0600 1000 4C03 9105 4C6576656C00 0100 5204 9106526563697065 E803 00000000"))),
			hex.EncodeToString(cipRequest(0x10001, unhex("55 03 206B 25000000 0200 0100 0200"))), hex.EncodeToString(cipRequest(0x10001, unhex("4C 03 206C 2500A201 00000000 6400"))),
			hex.EncodeToString(cipRequest(0x10001, unhex("54 02 2006 2401 0A0E 01000000 02000000 0300 0400 05000000 00000000 00002000 F443 00002000 F443 A3 03 0100 2002 2401")))},
		"omron-nj":   {hex.EncodeToString(cipRequest(0x10001, unhex("4C 08 9106526563697065 8003 00000000 1000 0100")))},
		"mitsubishi": {"5000 00 FF FF03 00 0C00 1000 0104 0000 640000 A8 0200", "5000 00 FF FF03 00 1000 1000 0304 0000 0101 000000 A8 640000 A8", "5000 00 FF FF03 00 1000 1000 0214 0000 0100 000000 A8 0100"},
		"omron":      {"46494E53 0000001E 00000002 00000000 80000200 0100 00 0500 07 0102 82006400 0002 00004232", "46494E53 0000001A 00000002 00000000 80000200 0100 00 0500 07 0101 31000000 0003"},
		"schneider":  {"0001 0000 000B 01 10 0064 0002 04 0000 4232", "0004 0000 0006 01 01 0000 0003", "0001 0000 000D 01 17 0000 0001 0005 0001 02 0001"},
	}
	start := map[string][]string{
		"siemens":  {"03000016 11E00000 000100 C0010A C1020100 C2020101", "03000019 02F080 32010000 0001 0008 0000 F0000001000101E0"},
		"rockwell": {"6500 0400 00000000 00000000 0000000000000000 00000000 0100 0000"}, "omron-nj": {"6500 0400 00000000 00000000 0000000000000000 00000000 0100 0000"},
		"omron": {"46494E53 0000000C 00000000 00000000 00000005"},
	}
	r := rand.New(rand.NewPCG(1, 2))
	for name, list := range seeds {
		p := testPLC(t, Config{Make: name})
		open := func() plantsim.Session {
			s := p.session(anyone)
			if c, ok := s.(*cipSession); ok {
				c.c.ids = 0 // so that the session number is that of the requests
			}
			for _, b := range start[name] {
				ask(t, s, unhex(b))
			}
			return s
		}
		s := open()
		for range 30000 {
			b := unhex(list[r.IntN(len(list))])
			for range r.IntN(4) {
				b[r.IntN(len(b))] = []byte{0, 1, 0xFF, 0x7F, 0x80, byte(r.Uint32())}[r.IntN(6)]
			}
			b = append(b, make([]byte, r.IntN(8))...)
			frame, err := s.Read(bufio.NewReader(bytes.NewReader(b)))
			if err != nil {
				continue
			}
			if _, on := s.Handle(frame); !on {
				s = open()
			}
			if p.udp != nil {
				p.udp(b, nil)
			}
		}
	}
}
