package relay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lioilsources/Kitchen/internal/api"
	"github.com/lioilsources/Kitchen/internal/config"
	"github.com/lioilsources/Kitchen/internal/eta"
	"github.com/lioilsources/Kitchen/internal/ingest"
	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
	"github.com/lioilsources/Kitchen/internal/queue"
	"github.com/lioilsources/Kitchen/internal/relay"
	"github.com/lioilsources/Kitchen/internal/store"
	"github.com/lioilsources/Kitchen/internal/tts"
)

// --- fake printer ---

// printer is a network printer that keeps everything it was sent and answers status requests (DLE EOT n).
type printer struct {
	ln   net.Listener
	mu   sync.Mutex
	data []byte
}

const statusReply = 0x16 // "online, no error"

func newPrinter(t *testing.T) *printer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &printer{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						p.mu.Lock()
						p.data = append(p.data, buf[:n]...)
						p.mu.Unlock()
						if bytes.Contains(buf[:n], []byte{0x10, 0x04}) {
							c.Write([]byte{statusReply})
						}
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return p
}

func (p *printer) addr() string { return p.ln.Addr().String() }

func (p *printer) printed() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.data...)
}

// --- real server, restartable on one address ---

// server is predavka-server without the displays: event log, engine, bon parser and the HTTP API,
// wired like cmd/server does it. kill() stops it without any goodbye, start() brings it back on the same
// address and database, the way systemd restarts a crashed service.
type server struct {
	t    *testing.T
	cfg  *config.Config
	addr string
	http *http.Server
	st   *store.Store
	eng  *queue.Engine
	stop context.CancelFunc
}

func newServer(t *testing.T) *server {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yaml := fmt.Sprintf(`listen: "127.0.0.1:0"
data_file: %q
stations:
  - {id: teple, name: Teplá, parallelism: 2}
menu:
  - {sku: svickova, name: Svíčková, station: teple, prep: 6m, course: 1, aliases: [svickova],
     say: {one: svíčková, few: svíčkové, many: svíčkových, gender: f}}
tts: {engine: none}
escpos: {enabled: true, relay: true, charset: cp852}
`, filepath.Join(dir, "events.db"))
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// Reserve an address the server can come back to.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	s := &server{t: t, cfg: cfg, addr: addr}
	t.Cleanup(func() {
		if s.http != nil {
			s.kill()
		}
	})
	return s
}

func (s *server) url() string { return "http://" + s.addr }

func (s *server) start() {
	s.t.Helper()
	st, err := store.Open(s.cfg.DataFile)
	if err != nil {
		s.t.Fatal(err)
	}
	learner, err := eta.NewLearner(st, s.cfg.MenuBySKU())
	if err != nil {
		s.t.Fatal(err)
	}
	speaker, err := tts.New(s.cfg.TTS)
	if err != nil {
		s.t.Fatal(err)
	}
	ann := tts.NewAnnouncer(speaker, 0, nil)
	eng, err := queue.New(s.cfg, st, learner, ann)
	if err != nil {
		s.t.Fatal(err)
	}
	e := s.cfg.EscPOS
	parser, err := escpos.NewParser(e.Charset, e.TableRe, e.ItemRe, e.ModRe, e.CourseRe)
	if err != nil {
		s.t.Fatal(err)
	}
	proxy := &escpos.Proxy{Parser: parser, OnTicket: ingest.EscPOS(eng)}
	apiSrv := &api.Server{Engine: eng, WS: http.NotFoundHandler(), Web: fstest.MapFS{},
		Latency: func() time.Duration { return 0 }, Clients: func() int { return 0 },
		Ingest: ingest.Jobs(proxy, e.MaxJobAge.D())}
	var ln net.Listener
	for range 50 { // the address may take a moment to be free again after kill()
		if ln, err = net.Listen("tcp", s.addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go ann.Run(ctx)
	s.http, s.st, s.eng, s.stop = &http.Server{Handler: apiSrv.Handler()}, st, eng, cancel
	go s.http.Serve(ln)
}

// kill cuts the server off mid-flight: listener and open connections are closed at once.
func (s *server) kill() {
	s.http.Close()
	s.stop()
	s.st.Close()
	s.http = nil
}

// tables returns the table of every order line the kitchen sees, sorted: a doubled order shows up as a repeat.
func (s *server) tables() []string {
	var out []string
	for _, it := range s.eng.Snapshot().Items {
		out = append(out, it.Table)
	}
	sort.Strings(out)
	return out
}

// --- POS and helpers ---

// bon is a text kitchen bon the way a POS prints it: init, table, one item, feed and cut.
func bon(table string) []byte {
	return []byte("\x1b@Stul " + table + "\n1x Svickova\n\n\n\x1dV\x00")
}

func startRelay(t *testing.T, cfg relay.Config) *relay.Relay {
	t.Helper()
	cfg.Listen = "127.0.0.1:0"
	if cfg.SpoolDir == "" {
		cfg.SpoolDir = filepath.Join(t.TempDir(), "spool")
	}
	if cfg.IdleFlush == 0 {
		cfg.IdleFlush = 150 * time.Millisecond
	}
	cfg.Retry = 30 * time.Millisecond
	r, err := relay.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return r
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func send(t *testing.T, addr string, data []byte) {
	t.Helper()
	c := dial(t, addr)
	if _, err := c.Write(data); err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// eventually polls until ok() holds; what() describes the state for the failure message.
func eventually(t *testing.T, what func() string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second) // generous: CI runners and -race are slow
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what())
}

func equal(a, b []string) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// --- tests ---

// The acceptance test of the relay: the server is killed in the middle of a print job. The printer still
// gets the whole bon, bons keep printing while the server is down, and once it is back it takes the spooled
// jobs exactly once — also when a job is delivered again after its acknowledgement got lost.
func TestPrintingSurvivesServerCrash(t *testing.T) {
	prn := newPrinter(t)
	srv := newServer(t)
	srv.start()
	r := startRelay(t, relay.Config{Printer: prn.addr(), Server: srv.url()})

	// Normal operation: printed and shown.
	bonA, bonB, bonC := bon("7"), bon("8"), bon("9")
	send(t, r.Addr(), bonA)
	eventually(t, func() string { return fmt.Sprintf("tables %v", srv.tables()) }, func() bool { return equal(srv.tables(), []string{"7"}) })

	// The POS starts a job; the server dies before the job is complete.
	pos := dial(t, r.Addr())
	half := len(bonB) / 2
	if _, err := pos.Write(bonB[:half]); err != nil {
		t.Fatal(err)
	}
	wantSoFar := append(append([]byte(nil), bonA...), bonB[:half]...)
	eventually(t, func() string { return fmt.Sprintf("printer has %d B", len(prn.printed())) },
		func() bool { return bytes.Equal(prn.printed(), wantSoFar) })
	srv.kill()
	if _, err := pos.Write(bonB[half:]); err != nil {
		t.Fatalf("POS could not finish the job after the server died: %v", err)
	}
	pos.Close()
	want := append(append([]byte(nil), bonA...), bonB...)
	eventually(t, func() string { return fmt.Sprintf("printer has %d B, want %d", len(prn.printed()), len(want)) },
		func() bool { return bytes.Equal(prn.printed(), want) })

	// A whole job while the server is down.
	send(t, r.Addr(), bonC)
	want = append(want, bonC...)
	eventually(t, func() string { return fmt.Sprintf("printer has %d B, want %d", len(prn.printed()), len(want)) },
		func() bool { return bytes.Equal(prn.printed(), want) })
	eventually(t, func() string { return fmt.Sprintf("spool %v", r.Pending()) }, func() bool { return len(r.Pending()) == 2 })

	// Keep a copy of a spooled job to deliver it once more later.
	lost := r.Pending()[0]
	lostData, err := os.ReadFile(filepath.Join(r.SpoolDir(), lost+".job"))
	if err != nil {
		t.Fatal(err)
	}

	// The server comes back (same database): the spool empties and every bon is there once.
	srv.start()
	eventually(t, func() string { return fmt.Sprintf("spool %v", r.Pending()) }, func() bool { return len(r.Pending()) == 0 })
	if got := srv.tables(); !equal(got, []string{"7", "8", "9"}) {
		t.Fatalf("after the restart the kitchen sees %v, want each of 7, 8, 9 once", got)
	}

	// The acknowledgement of a delivery got lost, the relay brings the job again: no second order.
	redeliver := func() escpos.Result {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.url()+relay.IngestPath, bytes.NewReader(lostData))
		req.Header.Set(relay.HeaderJobID, lost)
		req.Header.Set(relay.HeaderJobAt, time.Now().UTC().Format(time.RFC3339Nano))
		// A fresh connection every time: a kept-alive one would still point at the server killed above.
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var res escpos.Result
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&res) != nil {
			t.Fatalf("redelivery: status %s", resp.Status)
		}
		return res
	}
	if res := redeliver(); res.Orders != 0 || res.Duplicates != 1 {
		t.Errorf("redelivered job: %+v, want 0 orders and 1 duplicate", res)
	}
	// And the same after one more crash: what was taken is remembered in the event log.
	srv.kill()
	srv.start()
	if res := redeliver(); res.Orders != 0 || res.Duplicates != 1 {
		t.Errorf("redelivered job after another restart: %+v, want 0 orders and 1 duplicate", res)
	}
	if got := srv.tables(); !equal(got, []string{"7", "8", "9"}) {
		t.Errorf("kitchen sees %v, want each of 7, 8, 9 once", got)
	}
}

// Printer status replies have to reach the POS: some refuse to print without them.
func TestStatusRepliesReachThePOS(t *testing.T) {
	prn := newPrinter(t)
	r := startRelay(t, relay.Config{Printer: prn.addr(), Server: "http://127.0.0.1:1"}) // no server at all
	pos := dial(t, r.Addr())
	defer pos.Close()
	if _, err := pos.Write([]byte{0x10, 0x04, 0x01}); err != nil { // DLE EOT 1: printer status
		t.Fatal(err)
	}
	pos.SetReadDeadline(time.Now().Add(3 * time.Second))
	reply := make([]byte, 1)
	if _, err := io.ReadFull(pos, reply); err != nil || reply[0] != statusReply {
		t.Fatalf("status reply = %#x, %v; want %#x", reply[0], err, statusReply)
	}
}

// A POS that keeps its connection to the printer open never "closes the job". A short silence ends it,
// so the order is on the displays within a moment, not when the POS hangs up.
func TestSilenceEndsAJobOnAnOpenConnection(t *testing.T) {
	prn := newPrinter(t)
	srv := newServer(t)
	srv.start()
	r := startRelay(t, relay.Config{Printer: prn.addr(), Server: srv.url()})
	pos := dial(t, r.Addr())
	defer pos.Close()
	for i, table := range []string{"3", "4"} {
		if _, err := pos.Write(bon(table)); err != nil {
			t.Fatal(err)
		}
		want := []string{"3", "4"}[:i+1]
		eventually(t, func() string { return fmt.Sprintf("tables %v, want %v (connection still open)", srv.tables(), want) },
			func() bool { return equal(srv.tables(), want) })
	}
}

// The spool is bounded: with the server down for long, the oldest jobs go and the disk does not fill.
// Printing is not affected.
func TestSpoolIsBounded(t *testing.T) {
	prn := newPrinter(t)
	r := startRelay(t, relay.Config{Printer: prn.addr(), Server: "http://127.0.0.1:1", MaxJobs: 3})
	var want []byte
	for i := 1; i <= 5; i++ {
		b := bon(fmt.Sprint(i))
		want = append(want, b...)
		send(t, r.Addr(), b)
		eventually(t, func() string { return fmt.Sprintf("printer has %d B, want %d", len(prn.printed()), len(want)) },
			func() bool { return bytes.Equal(prn.printed(), want) })
	}
	// What is left are the newest three. The printer gets the bytes before the bon reaches the spool,
	// so the spool is polled until the fifth bon is in and the second one is gone.
	wantKept := append(append(bon("3"), bon("4")...), bon("5")...)
	var kept []byte
	eventually(t, func() string { return fmt.Sprintf("spool keeps %q, want the three newest bons", kept) }, func() bool {
		kept = nil
		for _, id := range r.Pending() {
			b, err := os.ReadFile(filepath.Join(r.SpoolDir(), id+".job"))
			if err != nil {
				return false // dropped between listing and reading
			}
			kept = append(kept, b...)
		}
		return bytes.Equal(kept, wantKept)
	})
}

// With neither printer nor server there is nobody to take the bon. The relay must not swallow it:
// the POS has to see the failure, like it does when the printer alone is off.
func TestJobIsRefusedWhenNothingCanTakeIt(t *testing.T) {
	r := startRelay(t, relay.Config{Printer: "127.0.0.1:1", Server: "http://127.0.0.1:1"})
	pos := dial(t, r.Addr())
	defer pos.Close()
	pos.Write(bon("7"))
	pos.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := pos.Read(make([]byte, 1)); err == nil {
		t.Fatal("POS got data instead of a closed connection")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("connection stayed open although neither printer nor server is reachable")
	}
	time.Sleep(300 * time.Millisecond)
	if got := r.Pending(); len(got) != 0 {
		t.Errorf("job was spooled although it was refused: %v", got)
	}
}
