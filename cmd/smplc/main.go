// Command smplc simulates programmable logic controllers (PLCs) of the makes
// that are met most, for testing software that reads and writes them. Each
// runs a tank with two pumps and a level control loop, and shows itself on a
// web page, where the plant can be changed and the PLC broken.
//
//	smplc                      a Siemens S7: TCP port 1102, page on http://localhost:8250
//	smplc -make rockwell       a Rockwell Logix over EtherNet/IP: 44818
//	smplc -make mitsubishi     a Mitsubishi MELSEC over the MC protocol: 5007
//	smplc -make omron          an Omron CJ over FINS: 9600
//	smplc -make omron-nj       an Omron NJ over EtherNet/IP: 44818
//	smplc -make schneider      a Schneider Modicon over Modbus TCP: 5020
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/K0I05/its-simulators/sim/plantsim"
	"github.com/K0I05/its-simulators/sim/plcsim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smplc:", err)
		os.Exit(1)
	}
}

func run() error {
	var c plcsim.Config
	flag.StringVar(&c.Make, "make", "siemens", "make of the PLC: "+plcsim.MakeNames())
	flag.StringVar(&c.Listen, "listen", "", "address to answer on (default the port of the make: 1102, 44818, 5007, 9600, 44818 or 5020)")
	flag.IntVar(&c.Slot, "slot", -1, "slot of the CPU, for siemens (default 1) and rockwell (default 0)")
	flag.BoolVar(&c.ASCII, "ascii", false, "a mitsubishi that talks ASCII instead of binary")
	web := flag.String("web", "localhost:8250", `address of the web page; "" for none. Anyone who can open it can control the PLC`)
	count := flag.Int("count", 1, "how many PLCs, on ports one after another")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	return plantsim.Run(*count, *web, func(n int) (plantsim.Controller, error) {
		c.Name, c.Seed = fmt.Sprintf("%s-%d", c.Make, n), uint64(n)
		return plcsim.New(c)
	})
}
