package escpos

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// rasterImage builds GS v 0 with w×h bytes of image data. The data deliberately contains byte
// pairs that look like commands (a paper cut, an item line) — a walker that does not skip the
// image by its length would split the bon there or invent items.
func rasterImage(w, h int) []byte {
	data := bytes.Repeat([]byte{0xFF, 0x00, gs, 'V', 66, 0, '\n', '3', 'x', ' ', 'A', '\n', esc, '@'}, w*h/14+1)[:w*h]
	b := []byte{gs, 'v', '0', 0, byte(w), byte(w >> 8), byte(h), byte(h >> 8)}
	return append(b, data...)
}

// rasterBon is a kitchen bon as some Android POS apps send it: the whole bon rendered as one picture.
func rasterBon() []byte {
	var b bytes.Buffer
	b.Write([]byte{esc, '@'})
	b.Write(rasterImage(72, 120)) // 576 dots wide, 120 lines
	b.Write([]byte("\n\n\n"))
	b.Write([]byte{gs, 'V', 66, 0})
	return b.Bytes()
}

func TestRasterBonIsRecognised(t *testing.T) {
	p, _ := NewParser("cp852", "", "", "", "")
	parts := Split(rasterBon())
	if len(parts) != 1 {
		t.Fatalf("raster bon split into %d parts, want 1 (image data must not be read as commands)", len(parts))
	}
	tk, ok := p.Parse(parts[0])
	if ok {
		t.Fatalf("raster bon parsed as an order: %+v", tk)
	}
	if !tk.Raster || !tk.ImageOnly() {
		t.Errorf("raster = %v, image only = %v, text %q", tk.Raster, tk.ImageOnly(), tk.Raw)
	}
}

// A logo in front of a normal text bon must neither raise the warning nor disturb parsing.
func TestTextBonWithLogo(t *testing.T) {
	p, _ := NewParser("cp852", "", "", "", "")
	plain, _ := p.Parse(sampleBon("7"))
	for name, logo := range map[string][]byte{
		"GS v 0": rasterImage(48, 60),
		"ESC *":  append([]byte{esc, '*', 33, 4, 0}, bytes.Repeat([]byte{gs, 'V', 0}, 4)...),
		"GS ( L": append([]byte{gs, '(', 'L', 6, 0}, []byte{48, 112, gs, 'V', 66, 0}...),
		"GS 8 L": append([]byte{gs, '8', 'L', 6, 0, 0, 0}, []byte{48, 112, gs, 'V', 66, 0}...),
	} {
		raw := append(append([]byte{}, logo...), sampleBon("7")...)
		parts := Split(raw)
		if len(parts) != 1 {
			t.Errorf("%s: split into %d parts, want 1", name, len(parts))
			continue
		}
		tk, ok := p.Parse(parts[0])
		if !ok || !tk.Raster || tk.ImageOnly() {
			t.Errorf("%s: ok=%v raster=%v imageOnly=%v", name, ok, tk.Raster, tk.ImageOnly())
		}
		if tk.Table != plain.Table || !reflect.DeepEqual(tk.Lines, plain.Lines) {
			t.Errorf("%s: logo changed the parsed bon:\n got %+v\nwant %+v", name, tk.Lines, plain.Lines)
		}
	}
	if plain.Raster {
		t.Error("plain text bon reported as raster")
	}
}

// fakePrinter accepts connections and keeps everything it receives.
type fakePrinter struct {
	ln  net.Listener
	mu  sync.Mutex
	buf bytes.Buffer
}

func newFakePrinter(t *testing.T) *fakePrinter {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePrinter{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 4096)
				for {
					n, err := c.Read(b)
					f.mu.Lock()
					f.buf.Write(b[:n])
					f.mu.Unlock()
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return f
}

func (f *fakePrinter) bytes() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.buf.Bytes()...)
}

// syncBuffer is a log sink safe for the proxy goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The raster bon still reaches the printer byte for byte; the proxy counts it and warns in the log.
func TestProxyForwardsRasterBonAndWarns(t *testing.T) {
	var logs syncBuffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	printer := newFakePrinter(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	parser, _ := NewParser("cp852", "", "", "", "")
	var mu sync.Mutex
	var tables []string
	proxy := &Proxy{Listen: addr, Forward: printer.ln.Addr().String(), Parser: parser,
		OnTicket: func(tk Ticket) error { mu.Lock(); tables = append(tables, tk.Table); mu.Unlock(); return nil }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- proxy.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	send := func(job []byte) {
		t.Helper()
		var c net.Conn
		waitFor(t, "proxy to listen", func() bool {
			var err error
			c, err = net.Dial("tcp", addr)
			return err == nil
		})
		if _, err := c.Write(job); err != nil {
			t.Fatal(err)
		}
		c.(*net.TCPConn).CloseWrite()
		io.Copy(io.Discard, c) // the proxy closes once the job is processed
		c.Close()
	}

	raster := rasterBon()
	send(raster)
	waitFor(t, "raster bon at the printer", func() bool { return bytes.Equal(printer.bytes(), raster) })
	if st := proxy.Stats(); st.RasterBons != 1 || st.LastRasterAt == nil || st.Bons != 0 {
		t.Errorf("stats after raster bon = %+v", st)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "raster") {
		t.Errorf("no raster warning in the log:\n%s", logs.String())
	}

	// A text bon afterwards is read as usual and does not raise the counter.
	send(sampleBon("7"))
	waitFor(t, "text bon parsed", func() bool { return proxy.Stats().Bons == 1 })
	mu.Lock()
	got := append([]string(nil), tables...)
	mu.Unlock()
	if !reflect.DeepEqual(got, []string{"7"}) || proxy.Stats().RasterBons != 1 {
		t.Errorf("tables = %v, stats = %+v", got, proxy.Stats())
	}
	if want := append(append([]byte{}, raster...), sampleBon("7")...); !bytes.Equal(printer.bytes(), want) {
		t.Errorf("printer got %d bytes, want %d", len(printer.bytes()), len(want))
	}
}
