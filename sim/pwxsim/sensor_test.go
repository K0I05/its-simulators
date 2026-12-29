package pwxsim

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChecksum(t *testing.T) {
	// From the manual: two messages and two commands.
	for text, want := range map[string]string{
		"5 0 0 12 20880 M 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0.00 0 24.1 -99":        "CAFA",
		"11 0 0 12 21342 M 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0.00 0 0 NSW 24.3 -99": "9AD6",
		"POLL:0:0": "3A3B", "POLL:9:0": "A4AA",
	} {
		if got := checksum(text); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
}

func sensor(t *testing.T, c Config) (*Sensor, net.Conn, *bufio.Reader) {
	t.Helper()
	if c.Interval == 0 {
		c.Interval = time.Hour
	}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(t.Context(), l)
	conn, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	return s, conn, bufio.NewReader(conn)
}

func TestMessages(t *testing.T) {
	s, conn, r := sensor(t, Config{ID: 2, Polled: true, Weather: "freezing rain", CheckCRC: true})
	fields := []int{6, 9, 20, 7, 14, 27, 7, 15, 28, 9, 16, 29} // with the checksum
	for n, want := range fields {
		if err := s.Act(Action{Do: "message", Value: float64(n)}); err != nil {
			t.Fatal(err)
		}
		io.WriteString(conn, "POLL:2:0:545B:\r\n")
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(line, "\x02") || !strings.HasSuffix(line, "\x03\r\n") {
			t.Fatalf("message %d: %q", n, line)
		}
		text := strings.Trim(line, "\x02\x03\r\n")
		cut := strings.LastIndex(text, " ")
		if f := strings.Fields(text); len(f) != want || checksum(text[:cut]) != text[cut+1:] {
			t.Errorf("message %d has %d fields, want %d: %s", n, len(f), want, text)
		}
	}
	// Neither another ID nor a wrong checksum gets an answer.
	io.WriteString(conn, "POLL:3:0:636B:\r\nPOLL:2:0:0000:\r\nhello\r\n")
	conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if line, err := r.ReadString('\n'); err == nil {
		t.Errorf("answered: %q", line)
	}
}

func TestSendsByItself(t *testing.T) {
	s, _, r := sensor(t, Config{Message: 5, Interval: time.Second, Weather: "fog"})
	s.Act(Action{Do: "alarm", Index: 1, Value: 3})
	s.Act(Action{Do: "restart"})
	line, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "\x025 0 2 1 4") || !strings.Contains(line, " -99 -99 30 2.0 -99 ") {
		t.Errorf("%q %v", line, err)
	}
}

func TestWeb(t *testing.T) {
	s, _, _ := sensor(t, Config{})
	h := Web([]*Sensor{s}, []string{"x"}, true)
	do := func(method, host, path, body string) int {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		method, host, path, body string
		want                     int
	}{
		{"GET", "localhost:8270", "/", "", http.StatusOK},
		{"GET", "evil.example", "/", "", http.StatusForbidden},
		{"POST", "localhost", "/api/devices/1/actions", `{"do":"weather","text":"dense fog"}`, http.StatusOK},
		{"POST", "localhost", "/api/devices/1/actions", `{"do":"alarm","index":99}`, http.StatusBadRequest},
		{"POST", "localhost", "/api/devices/1/actions", `{"do":"message","value":1e99}`, http.StatusBadRequest},
		{"GET", "localhost", "/api/devices/2", "", http.StatusNotFound},
	} {
		if got := do(c.method, c.host, c.path, c.body); got != c.want {
			t.Errorf("%s %s%s %s: %d", c.method, c.host, c.path, c.body, got)
		}
	}
	if st := s.State(); st.Weather != "dense fog" || st.Visibility != 120 {
		t.Errorf("%+v", st)
	}
}
