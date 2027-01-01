// predavka-relay keeps the kitchen printer working when predavka-server does not: the POS prints
// to this process (RAW 9100), the bytes go straight to the real printer and a copy of every job
// waits in a spool on disk until the server has taken it. See docs/relay.md.
//
//	predavka-relay -printer <printer-ip>:9100 -server http://127.0.0.1:8080 -spool /var/lib/predavka-relay
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lioilsources/Kitchen/internal/relay"
)

func main() {
	var cfg relay.Config
	flag.StringVar(&cfg.Listen, "listen", ":9100", "address the POS prints to")
	flag.StringVar(&cfg.Printer, "printer", "", "real kitchen printer host:9100 (empty = no printer, capture only)")
	flag.StringVar(&cfg.Server, "server", "http://127.0.0.1:8080", "predavka-server URL")
	flag.StringVar(&cfg.SpoolDir, "spool", "spool", "directory where jobs wait for the server")
	flag.IntVar(&cfg.MaxJobs, "max-jobs", 500, "spool bound; the oldest job is dropped beyond it")
	flag.DurationVar(&cfg.MaxAge, "max-age", 12*time.Hour, "undelivered jobs older than this are dropped")
	flag.DurationVar(&cfg.IdleFlush, "idle-flush", 2*time.Second, "silence that ends a job on a connection the POS keeps open")
	flag.DurationVar(&cfg.Retry, "retry", 2*time.Second, "pause between delivery attempts while the server is down")
	debug := flag.Bool("debug", false, "debug logging")
	flag.Parse()
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	r, err := relay.New(cfg)
	if err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := r.Serve(ctx); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}
