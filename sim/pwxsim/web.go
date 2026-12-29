package pwxsim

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

// State is what the page shows.
type State struct {
	Name        string     `json:"name"`
	ID          int        `json:"id"`
	Weather     string     `json:"weather"`
	Weathers    []string   `json:"weathers"`
	Visibility  float64    `json:"visibility"` // of the weather, or as set
	Set         bool       `json:"set"`
	Rate        float64    `json:"rate"`
	Celsius     float64    `json:"celsius"`
	Synop       int        `json:"synop"`
	Metar       string     `json:"metar"`
	Status      int        `json:"status"`
	Alarms      [12]int    `json:"alarms"`
	Message     int        `json:"message"`
	Polled      bool       `json:"polled"`
	Interval    int        `json:"interval"` // seconds
	Warm        bool       `json:"warm"`
	Answers     bool       `json:"answers"`
	Garbled     bool       `json:"garbled"`
	BadSum      bool       `json:"badSum"`
	Connections int        `json:"connections"`
	Last        string     `json:"last"`
	Log         []Exchange `json:"log"`
}

// State is what the page shows now.
func (s *Sensor) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := State{Name: s.cfg.Name, ID: s.cfg.ID, Weather: s.sky.Name, Visibility: s.sky.Visibility, Rate: s.sky.Rate, Celsius: s.sky.Celsius, Synop: s.sky.Synop,
		Metar: s.sky.Metar, Status: s.status(), Alarms: s.alarms, Message: s.cfg.Message, Polled: s.cfg.Polled, Interval: int(s.cfg.Interval / time.Second),
		Warm: s.now().Sub(s.started) >= WarmUp, Answers: !s.silent, Garbled: s.garbled, BadSum: s.badSum, Connections: len(s.conns), Last: s.lastText,
		Log: append([]Exchange{}, s.log...)}
	if s.see > 0 {
		out.Visibility, out.Set = s.see, true
	}
	for _, w := range Weathers {
		out.Weathers = append(out.Weathers, w.Name)
	}
	return out
}

// Action is something a person does to the sensor, or that befalls it.
type Action struct {
	Do    string  `json:"do"`
	On    bool    `json:"on"`
	Value float64 `json:"value"`
	Index int     `json:"index"` // which alarm, from 0
	Text  string  `json:"text"`
}

// Act carries out an action.
func (s *Sensor) Act(a Action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	within := func(low, high float64) error {
		if !(a.Value >= low && a.Value <= high) || a.Value != float64(int(a.Value)) {
			return fmt.Errorf("the value must be a whole number from %g to %g", low, high)
		}
		return nil
	}
	switch a.Do {
	case "weather":
		w, err := weather(a.Text)
		if err != nil {
			return err
		}
		s.sky, s.see = w, 0
	case "visibility": // 0 goes back to that of the weather
		if err := within(0, 100000); err != nil {
			return err
		}
		s.see = a.Value
	case "alarm":
		most := []int{2, 3, 3, 3, 3, 1, 3, 3, 4, 1, 1, 1}
		if a.Index < 0 || a.Index >= len(most) {
			return errors.New("no such alarm")
		}
		if err := within(0, float64(most[a.Index])); err != nil {
			return err
		}
		s.alarms[a.Index] = int(a.Value)
	case "message":
		if err := within(0, 11); err != nil {
			return err
		}
		s.cfg.Message = int(a.Value)
	case "interval":
		if err := within(1, 36000); err != nil {
			return err
		}
		s.cfg.Interval = time.Duration(a.Value) * time.Second
	case "polled":
		s.cfg.Polled = a.On
	case "restart":
		s.started = s.now()
	case "communications":
		s.silent = !a.On
	case "garbled":
		s.garbled = a.On
	case "badSum":
		s.badSum = a.On
	case "drop":
		for c := range s.conns {
			c.Close()
		}
	default:
		return fmt.Errorf("no action %q", a.Do)
	}
	return nil
}

//go:embed page.html
var page []byte

// Web serves a page that shows the sensors and breaks them on request. With
// localOnly it answers only requests addressed to this computer, so that a
// web site can't reach it by pointing a name of its own here.
func Web(list []*Sensor, addresses []string, localOnly bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Write(page)
	})
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]string{}
		for i, s := range list {
			out = append(out, map[string]string{"name": s.cfg.Name, "address": addresses[i]})
		}
		reply(w, out)
	})
	find := func(w http.ResponseWriter, r *http.Request) *Sensor {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 || n > len(list) {
			http.Error(w, "no such device", http.StatusNotFound)
			return nil
		}
		return list[n-1]
	}
	mux.HandleFunc("GET /api/devices/{n}", func(w http.ResponseWriter, r *http.Request) {
		if s := find(w, r); s != nil {
			reply(w, s.State())
		}
	})
	mux.HandleFunc("POST /api/devices/{n}/actions", func(w http.ResponseWriter, r *http.Request) {
		s := find(w, r)
		if s == nil {
			return
		}
		var a Action
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<16))
		if err == nil {
			err = json.Unmarshal(b, &a)
		}
		if err == nil {
			err = s.Act(a)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, s.State())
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

// Run serves sensors, on ports one after another, and their page until the
// program is interrupted.
func Run(count int, listen, web string, c Config) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	first, err := strconv.Atoi(port)
	if err != nil || first < 1 || count < 1 || count > 5000 || first+count-1 > 65535 {
		return fmt.Errorf("can't have %d sensors from port %q on", count, port)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var list []*Sensor
	var addresses []string
	for i := range count {
		c.Name = fmt.Sprintf("visibility-%d", i+1)
		s, err := New(c)
		if err != nil {
			return err
		}
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(first+i)))
		if err != nil {
			return err
		}
		go s.Serve(ctx, l)
		list, addresses = append(list, s), append(addresses, l.Addr().String())
	}
	fmt.Printf("simulated present weather and visibility sensor on TCP %s\n", addresses[0])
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
	fmt.Printf("web page on http://%s (Ctrl-C to stop)\n", web)
	srv := &http.Server{Handler: Web(list, slices.Clone(addresses), l.Addr().(*net.TCPAddr).IP.IsLoopback()), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
