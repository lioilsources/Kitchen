package escpos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// maxJob caps one print job held in memory (bony jsou malé; obrázky/loga se jen přepošlou).
const maxJob = 1 << 20

// Proxy listens like a network printer (RAW 9100), forwards everything to the real printer
// and hands every parsed bon to OnTicket. With predavka-relay in front, Run is not used: the relay
// owns the printer port and delivers the jobs through Process.
type Proxy struct {
	Listen  string
	Forward string // "" = jen odposlech (tiskárna není připojena — např. test s `nc`)
	Parser  *Parser
	// OnTicket turns a bon into an order. ErrSeen means the bon was taken before (redelivered job);
	// any other error means the order was not stored and the job should come again.
	OnTicket func(Ticket) error
	// OnJob gets the raw bytes of every print job before it is parsed (tools/escpos-capture).
	OnJob func(raw []byte)

	mu    sync.Mutex
	stats Stats
}

// Stats counts what the proxy has read since the server started (GET /api/stats → admin page).
type Stats struct {
	Bons         int        `json:"bons"`                     // kitchen bons turned into orders
	RasterBons   int        `json:"raster_bons"`              // bons printed as a picture: forwarded, not readable
	LastRasterAt *time.Time `json:"last_raster_at,omitempty"` // when the last such bon came
}

// Stats returns a copy of the counters.
func (p *Proxy) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *Proxy) Run(ctx context.Context) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", p.Listen)
	if err != nil {
		return err
	}
	slog.Info("escpos proxy listening", "addr", p.Listen, "forward", p.Forward)
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("escpos accept", "err", err)
			time.Sleep(time.Second)
			continue
		}
		go p.handle(ctx, c)
	}
}

func (p *Proxy) handle(ctx context.Context, pos net.Conn) {
	defer pos.Close()
	var printer net.Conn
	if p.Forward != "" {
		d := net.Dialer{Timeout: 3 * time.Second}
		var err error
		printer, err = d.DialContext(ctx, "tcp", p.Forward)
		if err != nil {
			// Bon se stejně zpracuje (kuchyň ho uvidí na displeji), jen se nevytiskne.
			slog.Error("escpos: printer unreachable, bon will not be printed", "printer", p.Forward, "err", err)
		} else {
			defer printer.Close()
		}
	}
	var wg sync.WaitGroup
	if printer != nil {
		// Stavové odpovědi tiskárny (DLE EOT) zpět do pokladny.
		wg.Add(1)
		go func() {
			defer wg.Done()
			io.Copy(pos, printer)
		}()
	}
	var job []byte
	truncated := false
	buf := make([]byte, 32*1024)
	for {
		pos.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, err := pos.Read(buf)
		if n > 0 {
			if printer != nil {
				if _, werr := printer.Write(buf[:n]); werr != nil {
					slog.Error("escpos: forward failed", "err", werr)
					printer.Close()
					printer = nil
				}
			}
			// Past the cap the job is still forwarded, but nothing more is kept: a copy with a hole
			// in the middle would parse as garbage.
			if !truncated && len(job)+n <= maxJob {
				job = append(job, buf[:n]...)
			} else if !truncated {
				truncated = true
				slog.Warn("escpos: print job over the size limit, only its beginning is read", "limit", maxJob)
			}
		}
		if err != nil {
			var ne net.Error
			if !errors.Is(err, io.EOF) && !(errors.As(err, &ne) && ne.Timeout()) {
				slog.Warn("escpos read", "err", err)
			}
			break
		}
	}
	if printer != nil {
		if tc, ok := printer.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		printer.SetReadDeadline(time.Now().Add(2 * time.Second)) // dočíst případné stavové odpovědi
	}
	if p.OnJob != nil && len(job) > 0 {
		p.OnJob(job)
	}
	if _, err := p.Process("", time.Time{}, job); err != nil {
		slog.Error("escpos: order not stored", "err", err)
	}
	wg.Wait()
}

// ErrSeen is what OnTicket returns for a bon it has already turned into an order.
var ErrSeen = errors.New("bon already taken")

// Result says what one print job contained (reply of POST /api/ingest/escpos).
type Result struct {
	Bons       int `json:"bons"`       // kitchen bons found in the job
	Orders     int `json:"orders"`     // of those, new orders
	Duplicates int `json:"duplicates"` // of those, taken before (the job was delivered again)
	Raster     int `json:"raster"`     // bons printed as a picture
	Skipped    int `json:"skipped"`    // other print-outs (not a kitchen bon)
}

// Process parses one print job and hands its bons to OnTicket. id names the job when it comes from the relay's
// spool ("" = read off the wire); printedAt is when the relay captured it. An error means some order was not
// stored: the caller should deliver the same job again, bons already taken are then reported as duplicates.
func (p *Proxy) Process(id string, printedAt time.Time, job []byte) (Result, error) {
	var res Result
	var failed error
	for i, bon := range Split(job) {
		t, ok := p.Parser.Parse(bon)
		if !ok {
			if t.ImageOnly() {
				// The printer got the bytes; only the kitchen displays and the voice miss this order.
				now := time.Now()
				p.mu.Lock()
				p.stats.RasterBons++
				p.stats.LastRasterAt = &now
				n := p.stats.RasterBons
				p.mu.Unlock()
				slog.Warn("escpos: bon printed as an image (raster), cannot be read — switch the POS to text printing or use the tablet",
					"bytes", len(bon), "raster_bons", n)
				res.Raster++
				continue
			}
			slog.Info("escpos: not a kitchen bon (skipped)", "text", t.Raw)
			res.Skipped++
			continue
		}
		res.Bons++
		if id != "" {
			t.Key, t.PrintedAt = fmt.Sprintf("%s#%d", id, i), printedAt
		}
		var err error
		if p.OnTicket != nil {
			err = p.OnTicket(t)
		}
		switch {
		case errors.Is(err, ErrSeen):
			res.Duplicates++
			slog.Info("escpos: bon already taken (job delivered again)", "table", t.Table, "key", t.Key)
		case err != nil:
			failed = errors.Join(failed, fmt.Errorf("table %s: %w", t.Table, err))
		default:
			res.Orders++
			p.mu.Lock()
			p.stats.Bons++
			p.mu.Unlock()
			slog.Info("escpos: bon", "table", t.Table, "lines", len(t.Lines))
		}
	}
	return res, failed
}
