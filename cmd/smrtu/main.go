// Command smrtu simulates a remote terminal unit (RTU) at a pumping station,
// for testing software that collects its data and controls it. It speaks DNP3
// and Modbus TCP, and shows itself on a web page, where the plant can be
// changed and the RTU broken.
//
//	smrtu                   DNP3 on TCP port 20000, Modbus on 5021, page on http://localhost:8260
//	smrtu -unsolicited      one that sends its events without being asked
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/K0I05/its-simulators/sim/plantsim"
	"github.com/K0I05/its-simulators/sim/rtusim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smrtu:", err)
		os.Exit(1)
	}
}

func run() error {
	var c rtusim.Config
	flag.StringVar(&c.Listen, "listen", ":20000", "TCP address to answer DNP3 on")
	flag.StringVar(&c.Modbus, "modbus", ":5021", `TCP address to answer Modbus on; "" for none`)
	address := flag.Uint("address", 10, "DNP3 address of the RTU")
	master := flag.Uint("master", 1, "DNP3 address of the master that it answers")
	flag.BoolVar(&c.Unsolicited, "unsolicited", false, "send events without being asked, once the master allows it")
	flag.IntVar(&c.Events, "events", 1000, "how many events it keeps while nobody fetches them")
	web := flag.String("web", "localhost:8260", `address of the web page; "" for none. Anyone who can open it can control the RTU`)
	count := flag.Int("count", 1, "how many RTUs, on ports one after another")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	if *address > 65519 || *master > 65519 {
		return fmt.Errorf("a DNP3 address is 0 to 65519")
	}
	c.Address, c.Master = uint16(*address), uint16(*master)
	return plantsim.Run(*count, *web, func(n int) (plantsim.Controller, error) {
		c.Name, c.Seed = fmt.Sprintf("rtu-%d", n), uint64(n)
		return rtusim.New(c)
	})
}
