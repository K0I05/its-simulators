// Command smpwx simulates a present weather and visibility sensor, the
// Campbell Scientific CS125, behind a converter from serial to TCP, for testing
// software that reads one. It shows itself on a web page, where the weather can
// be changed and the sensor broken.
//
//	smpwx                    sends a message every minute and answers polls on TCP port 4001, page on http://localhost:8270
//	smpwx -polled            only answers polls
//	smpwx -weather "dense fog"
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/K0I05/its-simulators/sim/pwxsim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smpwx:", err)
		os.Exit(1)
	}
}

func run() error {
	var names []string
	for _, w := range pwxsim.Weathers {
		names = append(names, w.Name)
	}
	var c pwxsim.Config
	listen := flag.String("listen", ":4001", "TCP address of the line")
	web := flag.String("web", "localhost:8270", `address of the web page; "" for none. Anyone who can open it can control the sensor`)
	count := flag.Int("count", 1, "how many sensors, on ports one after another")
	flag.IntVar(&c.ID, "id", 0, "ID of the sensor, 0 to 9")
	flag.IntVar(&c.Message, "message", 5, "which of its messages it sends, 0 to 11")
	flag.DurationVar(&c.Interval, "every", time.Minute, "how often it sends by itself")
	flag.BoolVar(&c.Polled, "polled", false, "send only when asked")
	flag.BoolVar(&c.CheckCRC, "check", false, "ignore commands with a wrong checksum")
	flag.StringVar(&c.Weather, "weather", "clear", strings.Join(names, ", "))
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	return pwxsim.Run(*count, *listen, *web, c)
}
