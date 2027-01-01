// Package relay is the print path that survives a server crash. It listens like the kitchen
// printer (RAW 9100), pipes the bytes to the real printer in both directions and keeps a copy of
// every print job in a bounded spool on disk until predavka-server has taken it.
//
// The relay knows nothing about bons: it never parses, so a bad menu, a bad regex or a crashed
// server cannot stop the printer.
package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Header names of the delivery request (POST <server>/api/ingest/escpos, body = raw job).
const (
	HeaderJobID = "X-Predavka-Job"    // spool id; the server uses it to take a job only once
	HeaderJobAt = "X-Predavka-Job-At" // when the job was captured, RFC 3339 with nanoseconds
)

// IngestPath is the server endpoint that accepts spooled jobs.
const IngestPath = "/api/ingest/escpos"

// MaxJob caps the copy of one job kept for the server; forwarding to the printer is never capped.
const MaxJob = 1 << 20

type Config struct {
	Listen    string        // address the POS prints to, ":9100"
	Printer   string        // real printer "<printer-ip>:9100"; "" = no printer attached (capture only)
	Server    string        // predavka-server base URL, "http://127.0.0.1:8080"
	SpoolDir  string        // jobs wait here until the server has taken them
	MaxJobs   int           // spool bound; beyond it the oldest job is dropped (default 500)
	MaxAge    time.Duration // undelivered jobs older than this are dropped (default 12 h)
	IdleFlush time.Duration // on a connection the POS keeps open, a job ends after this silence (default 2 s)
	Retry     time.Duration // pause between delivery attempts while the server is down (default 2 s)
}

func (c *Config) defaults() {
	if c.Listen == "" {
		c.Listen = ":9100"
	}
	if c.MaxJobs <= 0 {
		c.MaxJobs = 500
	}
	if c.MaxAge <= 0 {
		c.MaxAge = 12 * time.Hour
	}
	if c.IdleFlush <= 0 {
		c.IdleFlush = 2 * time.Second
	}
	if c.Retry <= 0 {
		c.Retry = 2 * time.Second
	}
	c.Server = strings.TrimRight(c.Server, "/")
}

type Relay struct {
	cfg    Config
	ln     net.Listener
	client *http.Client
	wake   chan struct{}
	mu     sync.Mutex // guards the spool directory listing and trimming
	conns  sync.WaitGroup
}

// New validates the configuration and prepares the spool directory.
func New(cfg Config) (*Relay, error) {
	cfg.defaults()
	if cfg.SpoolDir == "" {
		return nil, errors.New("relay: spool directory is required")
	}
	if cfg.Server == "" {
		return nil, errors.New("relay: server URL is required")
	}
	if err := os.MkdirAll(cfg.SpoolDir, 0o755); err != nil {
		return nil, fmt.Errorf("relay: spool: %w", err)
	}
	return &Relay{cfg: cfg, client: &http.Client{Timeout: 5 * time.Second}, wake: make(chan struct{}, 1)}, nil
}

// Listen binds the printer port. Separate from Serve so a caller learns the address first.
func (r *Relay) Listen() error {
	ln, err := net.Listen("tcp", r.cfg.Listen)
	if err != nil {
		return err
	}
	r.ln = ln
	return nil
}

// Addr is the bound address (after Listen).
func (r *Relay) Addr() string { return r.ln.Addr().String() }

// SpoolDir is where undelivered jobs wait, one <id>.job file each.
func (r *Relay) SpoolDir() string { return r.cfg.SpoolDir }

// Serve accepts print jobs and delivers the spool until ctx is done.
func (r *Relay) Serve(ctx context.Context) error {
	if r.ln == nil {
		if err := r.Listen(); err != nil {
			return err
		}
	}
	slog.Info("relay listening", "addr", r.Addr(), "printer", r.cfg.Printer, "server", r.cfg.Server, "spool", r.cfg.SpoolDir)
	go func() {
		<-ctx.Done()
		r.ln.Close()
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.deliverLoop(ctx)
	}()
	for {
		c, err := r.ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			slog.Warn("relay accept", "err", err)
			time.Sleep(time.Second)
			continue
		}
		r.conns.Add(1)
		go func() {
			defer r.conns.Done()
			r.handle(ctx, c)
		}()
	}
	r.conns.Wait()
	<-done
	return nil
}

// handle pipes one POS connection to the printer and spools what the POS sent.
func (r *Relay) handle(ctx context.Context, pos net.Conn) {
	defer pos.Close()
	defer context.AfterFunc(ctx, func() { pos.Close() })() // shutdown must not wait for an idle POS
	var printer net.Conn
	if r.cfg.Printer != "" {
		d := net.Dialer{Timeout: 3 * time.Second}
		var err error
		printer, err = d.DialContext(ctx, "tcp", r.cfg.Printer)
		if err != nil {
			// No paper path. Take the bon only if the kitchen will at least see it on the displays;
			// otherwise refuse, so the POS reports the failure like it does with the printer alone.
			if !r.serverUp(ctx) {
				slog.Error("relay: printer and server both unreachable, refusing the job", "printer", r.cfg.Printer, "err", err)
				return
			}
			slog.Error("relay: printer unreachable, bon goes to the displays only", "printer", r.cfg.Printer, "err", err)
		} else {
			defer printer.Close()
		}
	}
	var back sync.WaitGroup
	if printer != nil {
		// Printer status replies (DLE EOT, ASB) back to the POS.
		back.Add(1)
		go func() {
			defer back.Done()
			io.Copy(pos, printer)
		}()
	}
	var job []byte
	flush := func() {
		if len(job) > 0 {
			if err := r.spool(job); err != nil {
				slog.Error("relay: spool failed, the server will not see this bon", "err", err)
			}
			job = nil
		}
	}
	buf := make([]byte, 32*1024)
	idle := false
	for {
		// While a job is open, a short silence ends it; an idle connection may stay open for long.
		wait := 10 * time.Minute
		if len(job) > 0 {
			wait = r.cfg.IdleFlush
		}
		pos.SetReadDeadline(time.Now().Add(wait))
		n, err := pos.Read(buf)
		if n > 0 {
			idle = false
			if printer != nil {
				if _, werr := printer.Write(buf[:n]); werr != nil {
					slog.Error("relay: write to printer failed", "err", werr)
					printer.Close()
					printer = nil
				}
			}
			if room := MaxJob - len(job); room > 0 {
				job = append(job, buf[:min(n, room)]...)
			}
		}
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() && ctx.Err() == nil {
				if len(job) > 0 {
					flush() // POS keeps the connection open between bons
					continue
				}
				if !idle {
					idle = true
					continue
				}
			} else if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				slog.Warn("relay read", "err", err)
			}
			break
		}
	}
	flush()
	if printer != nil {
		if tc, ok := printer.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		printer.SetReadDeadline(time.Now().Add(2 * time.Second)) // let the last status replies through
	}
	back.Wait()
}

func (r *Relay) serverUp(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.cfg.Server+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// --- spool ---

const jobExt = ".job"

// newID returns a spool id that sorts by capture time: unix nanoseconds plus a random suffix.
func newID(at time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%020d-%s", at.UnixNano(), hex.EncodeToString(b[:]))
}

// jobTime recovers the capture time from a spool id.
func jobTime(id string) time.Time {
	ns, err := strconv.ParseInt(strings.SplitN(id, "-", 2)[0], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// spool stores one job durably (write, fsync, rename) and wakes the delivery loop.
func (r *Relay) spool(job []byte) error {
	id := newID(time.Now())
	tmp := filepath.Join(r.cfg.SpoolDir, id+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(job); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(r.cfg.SpoolDir, id+jobExt))
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	slog.Info("relay: job spooled", "id", id, "bytes", len(job))
	r.trim()
	select {
	case r.wake <- struct{}{}:
	default:
	}
	return nil
}

// Pending lists the spooled job ids, oldest first.
func (r *Relay) Pending() []string {
	entries, err := os.ReadDir(r.cfg.SpoolDir)
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if name := e.Name(); strings.HasSuffix(name, jobExt) {
			ids = append(ids, strings.TrimSuffix(name, jobExt))
		}
	}
	sort.Strings(ids)
	return ids
}

// trim keeps the spool bounded: too many jobs or too old ones are dropped, oldest first.
func (r *Relay) trim() {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := r.Pending()
	for i, id := range ids {
		over := len(ids)-i > r.cfg.MaxJobs
		old := time.Since(jobTime(id)) > r.cfg.MaxAge
		if !over && !old {
			break
		}
		slog.Warn("relay: dropping undelivered job", "id", id, "too_many", over, "too_old", old)
		os.Remove(filepath.Join(r.cfg.SpoolDir, id+jobExt))
	}
}

// --- delivery ---

func (r *Relay) deliverLoop(ctx context.Context) {
	t := time.NewTicker(r.cfg.Retry)
	defer t.Stop()
	down := false
	for {
		r.trim()
		err := r.deliverAll(ctx)
		switch {
		case err != nil && !down:
			down = true
			slog.Warn("relay: server not taking jobs, keeping them in the spool", "err", err, "pending", len(r.Pending()))
		case err == nil && down:
			down = false
			slog.Info("relay: server is back, spool delivered")
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-t.C:
		}
	}
}

// errRejected marks a job the server refused for good (it would be refused again).
var errRejected = errors.New("rejected by server")

// deliverAll sends the spool in order and stops at the first job the server does not take.
func (r *Relay) deliverAll(ctx context.Context) error {
	for _, id := range r.Pending() {
		path := filepath.Join(r.cfg.SpoolDir, id+jobExt)
		data, err := os.ReadFile(path)
		if err != nil {
			continue // trimmed in the meantime
		}
		err = r.deliver(ctx, id, data)
		if errors.Is(err, errRejected) {
			slog.Error("relay: server rejected the job, dropping it", "id", id, "err", err)
			err = nil
		}
		if err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (r *Relay) deliver(ctx context.Context, id string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.cfg.Server+IngestPath, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set(HeaderJobID, id)
	req.Header.Set(HeaderJobAt, jobTime(id).UTC().Format(time.RFC3339Nano))
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode/100 == 2:
		slog.Info("relay: job delivered", "id", id, "reply", strings.TrimSpace(string(body)))
		return nil
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %s %s", errRejected, resp.Status, strings.TrimSpace(string(body)))
	default:
		// 404 from an older server, 5xx while it starts: keep the job and try again.
		return fmt.Errorf("server replied %s", resp.Status)
	}
}
