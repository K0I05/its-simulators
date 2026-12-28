package plantsim

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// Controller is a simulated PLC or RTU.
type Controller interface {
	Base() *Device
	// Describe adds what is particular to the kind. Mu is held.
	Describe(*State)
	// Act carries out an action that the Device doesn't know. Mu is held.
	Act(Action) error
	// Start serves the controller's protocols until ctx ends, on the nth
	// ports, from 0, and says where.
	Start(ctx context.Context, n int) (address string, err error)
}

// State is what the page shows.
type State struct {
	Name     string      `json:"name"`
	Title    string      `json:"title"`
	Clock    string      `json:"clock"`
	Tank     TankState   `json:"tank"`
	Facts    [][2]string `json:"facts"`
	Tags     [][5]string `json:"tags"` // name, address, type, value, about
	Controls []Control   `json:"controls"`
	Log      []Exchange  `json:"log"`
}

// TankState is the plant to draw.
type TankState struct {
	Level    float64 `json:"level"`
	Setpoint float64 `json:"setpoint"`
	In       float64 `json:"in"`
	Out      float64 `json:"out"`
	Valve    float64 `json:"valve"`
	Pressure float64 `json:"pressure"`
	MA       float64 `json:"ma"`
	Running  [2]bool `json:"running"`
	Tripped  [2]bool `json:"tripped"`
	Auto     bool    `json:"auto"`
	Stopped  bool    `json:"stopped"`
}

// Control is something that a person can change, by sending the action Do.
type Control struct {
	Group string  `json:"group"`
	Label string  `json:"label"`
	Do    string  `json:"do"`
	N     int     `json:"n"`
	Type  string  `json:"type"` // toggle, number or button
	Value any     `json:"value"`
	Max   float64 `json:"max"`
	Unit  string  `json:"unit"`
}

// Action is something a person does to the device, or that befalls it.
type Action struct {
	Do    string  `json:"do"`
	N     int     `json:"n"`
	On    bool    `json:"on"`
	Value float64 `json:"value"`
}

// StateOf is what the page shows of a controller.
func StateOf(c Controller) State {
	d := c.Base()
	d.Mu.Lock()
	defer d.Mu.Unlock()
	d.Update()
	p := &d.Program
	s := State{Name: d.Cfg.Name, Title: d.Cfg.Title, Clock: d.Clock().Format("2006-01-02 15:04:05"), Facts: [][2]string{}, Tags: [][5]string{},
		Log: slices.Clone(d.log),
		Tank: TankState{d.Plant.Level, float64(p.LevelSetpoint), d.inNow, d.outNow, d.valve, d.Plant.Pressure(), d.Milliamps(),
			d.running, d.tripped, p.Auto, d.Stopped}}
	if s.Log == nil {
		s.Log = []Exchange{}
	}
	const plant, panel, network = "Plant", "Operator panel at the controller", "Controller and network"
	s.Controls = []Control{
		{Group: plant, Label: "Flow into the tank", Do: "inflow", Type: "number", Value: d.Inflow, Max: 100, Unit: "L/s"},
		{Group: plant, Label: "Level", Do: "level", Type: "number", Value: round(d.Plant.Level), Max: 100, Unit: "%"},
		{Group: plant, Label: "Pump 1 jammed", Do: "jam", N: 1, Type: "toggle", Value: d.Jammed[0]},
		{Group: plant, Label: "Pump 2 jammed", Do: "jam", N: 2, Type: "toggle", Value: d.Jammed[1]},
		{Group: plant, Label: "Level transmitter's wire broken", Do: "wire", Type: "toggle", Value: d.WireBroken},
		{Group: panel, Label: "Loop in automatic", Do: "auto", Type: "toggle", Value: p.Auto},
		{Group: panel, Label: "Level setpoint", Do: "setpoint", Type: "number", Value: round(float64(p.LevelSetpoint)), Max: 100, Unit: "%"},
		{Group: panel, Label: "Valve, in manual", Do: "valve", Type: "number", Value: round(float64(p.ValveOutput)), Max: 100, Unit: "%"},
		{Group: panel, Label: "Pump 1 shall run", Do: "run", N: 1, Type: "toggle", Value: p.Run[0]},
		{Group: panel, Label: "Pump 2 shall run", Do: "run", N: 2, Type: "toggle", Value: p.Run[1]},
		{Group: panel, Label: "Pump faults", Do: "reset", Type: "button", Unit: "Reset"},
		{Group: network, Label: "Program runs", Do: "program", Type: "toggle", Value: !d.Stopped},
		{Group: network, Label: "Refuses writes", Do: "protect", Type: "toggle", Value: d.RefuseWrites},
		{Group: network, Label: "Answers the network", Do: "communications", Type: "toggle", Value: !d.silent},
		{Group: network, Label: "Requests lost", Do: "loss", Type: "number", Value: d.loss, Max: 100, Unit: "%"},
		{Group: network, Label: "Slow to answer", Do: "delay", Type: "number", Value: int(d.delay / time.Millisecond), Max: 60000, Unit: "ms"},
		{Group: network, Label: fmt.Sprintf("Connections, %d now, at most", len(d.conns)), Do: "connections", Type: "number", Value: d.limit, Max: 1000},
		{Group: network, Label: "All connections", Do: "drop", Type: "button", Unit: "Cut off"},
		{Group: network, Label: "Move the clock on", Do: "skip", Type: "button", Value: 1, Unit: "1 min"},
		{Group: network, Do: "skip", Type: "button", Value: 60, Unit: "1 hour"},
	}
	c.Describe(&s)
	return s
}

func round(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// Row describes a value for the page.
func Row(v Var, address string) [5]string {
	kind, value := string(v.Type), Show(v.Ref(0))
	if v.Len > 1 {
		kind = fmt.Sprintf("%s[%d]", v.Type, v.Len)
		for i := 1; i < min(v.Len, 4); i++ {
			value += ", " + Show(v.Ref(i))
		}
		if v.Len > 4 {
			value += " …"
		}
	}
	about := v.About
	if v.Use {
		about += " (can be set)"
	}
	if v.Unit != "" {
		value += " " + v.Unit
	}
	return [5]string{v.Name, address, kind, value, about}
}

// Show formats what a Var's Ref points to.
func Show(ref any) string {
	switch v := ref.(type) {
	case *bool:
		return strconv.FormatBool(*v)
	case *int16:
		return strconv.Itoa(int(*v))
	case *int32:
		return strconv.Itoa(int(*v))
	case *uint16:
		return fmt.Sprintf("16#%04X", *v)
	case *uint32:
		return fmt.Sprintf("16#%08X", *v)
	case *float64:
		return strconv.FormatFloat(*v, 'f', 3, 64)
	case *float32:
		return strconv.FormatFloat(float64(*v), 'f', 2, 32)
	case *string:
		return *v
	}
	return ""
}

// Do carries out an action.
func Do(c Controller, a Action) error {
	d := c.Base()
	d.Mu.Lock()
	defer d.Mu.Unlock()
	d.Update()
	p := &d.Program
	for _, limit := range []struct {
		do        string
		low, high float64
	}{{"inflow", 0, 100}, {"level", 0, 100}, {"setpoint", 0, 100}, {"valve", 0, 100}, {"loss", 0, 100}, {"delay", 0, 60000},
		{"connections", 0, 1000}, {"skip", 1, 1440}, {"jam", 1, 2}, {"run", 1, 2}} {
		v := a.Value
		if a.Do == "jam" || a.Do == "run" {
			v = float64(a.N)
		}
		if a.Do == limit.do && !(v >= limit.low && v <= limit.high) {
			return fmt.Errorf("the value must be %g to %g", limit.low, limit.high)
		}
	}
	switch a.Do {
	case "inflow":
		d.Inflow = a.Value
	case "level":
		d.Plant.Level = a.Value
	case "jam":
		d.Jammed[a.N-1] = a.On
	case "wire":
		d.WireBroken = a.On
	case "auto":
		p.Auto = a.On
	case "setpoint":
		p.LevelSetpoint = float32(a.Value)
	case "valve":
		if p.Auto {
			return errors.New("the loop sets the valve; switch it to manual first")
		}
		p.ValveOutput = float32(a.Value)
	case "run":
		p.Run[a.N-1] = a.On
	case "reset":
		p.FaultReset = true
	case "program":
		d.Stopped = !a.On
	case "protect":
		d.RefuseWrites = a.On
	case "communications":
		d.silent = !a.On
	case "loss":
		d.loss = int(a.Value)
	case "delay":
		d.delay = time.Duration(a.Value) * time.Millisecond
	case "connections":
		d.limit = int(a.Value)
	case "drop":
		d.dropAll()
	case "skip":
		d.skip += time.Duration(a.Value) * time.Minute
		d.Update()
	default:
		if err := c.Act(a); err != nil {
			return err
		}
	}
	d.Apply()
	return nil
}

//go:embed page.html
var pageHTML []byte

// Web serves a page that shows the controllers and breaks them on request.
// With localOnly it answers only requests addressed to this computer, so that
// a web site can't reach it by pointing a name of its own here.
func Web(list []Controller, addresses []string, localOnly bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Write(pageHTML)
	})
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]string{}
		for i, c := range list {
			out = append(out, map[string]string{"name": c.Base().Cfg.Name, "address": addresses[i]})
		}
		reply(w, out)
	})
	find := func(w http.ResponseWriter, r *http.Request) Controller {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 || n > len(list) {
			http.Error(w, "no such device", http.StatusNotFound)
			return nil
		}
		return list[n-1]
	}
	mux.HandleFunc("GET /api/devices/{n}", func(w http.ResponseWriter, r *http.Request) {
		if c := find(w, r); c != nil {
			reply(w, StateOf(c))
		}
	})
	mux.HandleFunc("POST /api/devices/{n}/actions", func(w http.ResponseWriter, r *http.Request) {
		c := find(w, r)
		if c == nil {
			return
		}
		var a Action
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<16))
		if err == nil {
			err = json.Unmarshal(b, &a)
		}
		if err == nil {
			err = Do(c, a)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, StateOf(c))
	})
	guarded := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if localOnly && !isLocal(r.Host) {
			http.Error(w, "open this page by localhost or 127.0.0.1", http.StatusForbidden)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

func isLocal(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	a, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && a.IsLoopback() || host == "[::1]"
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// Port moves the port of an address on by n.
func Port(address string, n int) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", err
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p+n > 65535 {
		return "", fmt.Errorf("no port %d after %q", n, address)
	}
	return net.JoinHostPort(host, strconv.Itoa(p+n)), nil
}

// Run serves controllers and their page until the program is interrupted.
// Make gets the number of a controller, from 1.
func Run(count int, web string, make func(n int) (Controller, error)) error {
	if count < 1 || count > 5000 {
		return errors.New("count must be 1 to 5000")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var list []Controller
	var addresses []string
	for i := range count {
		c, err := make(i + 1)
		if err != nil {
			return err
		}
		address, err := c.Start(ctx, i)
		if err != nil {
			return err
		}
		list, addresses = append(list, c), append(addresses, address)
	}
	fmt.Printf("simulated: %s, on %s\n", list[0].Base().Cfg.Title, addresses[0])
	if count > 1 {
		fmt.Printf("and so on, %d of them, up to %s\n", count, addresses[count-1])
	}
	if web == "" {
		<-ctx.Done()
		return nil
	}
	l, err := net.Listen("tcp", web)
	if err != nil {
		return err
	}
	local := l.Addr().(*net.TCPAddr).IP.IsLoopback()
	fmt.Printf("web page on http://%s (Ctrl-C to stop)\n", web)
	srv := &http.Server{Handler: Web(list, addresses, local), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
