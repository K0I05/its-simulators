package plcsim

import (
	"fmt"

	"github.com/K0I05/its-simulators/sim/plantsim"
)

// openModbus lays the memory out as Schneider's Modicon PLCs do: the same
// words and bits whether they are read as inputs or not, the low word of 32
// bits first, and the first character of a string in the low byte.
func openModbus(p *PLC) error {
	words := plantsim.NewArea("%MW", 2*32768, plantsim.Swapped, plantsim.PlainTurned)
	bits := plantsim.NewArea("%M", 4096, plantsim.Swapped, plantsim.Plain)
	p.place(func(v plantsim.Var) (*plantsim.Area, int, int, string) {
		if v.Type == plantsim.Bool {
			n := bitOf[v.Name]
			return bits, n / 8, n % 8, fmt.Sprintf("%%M%d", n)
		}
		return words, 2 * wordOf[v.Name], 0, fmt.Sprintf("%%MW%d", wordOf[v.Name])
	})
	m := &plantsim.Modbus{Device: p.Device, Coils: bits, Discretes: bits, Holding: words, Input: words, Identity: [3]string{"its-simulators", "SMPLC-M", "V1.0"}}
	p.facts = [][2]string{{"32 bits", "the low word first"}, {"Unit", "any"}}
	p.session = m.Open
	return nil
}
