// predavka-server: one binary on the restaurant LAN — ingest, queue, ETA, escalations, TTS, displays.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lioilsources/Kitchen/internal/api"
	"github.com/lioilsources/Kitchen/internal/check"
	"github.com/lioilsources/Kitchen/internal/config"
	"github.com/lioilsources/Kitchen/internal/eta"
	"github.com/lioilsources/Kitchen/internal/hub"
	"github.com/lioilsources/Kitchen/internal/ingest"
	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
	"github.com/lioilsources/Kitchen/internal/notify"
	"github.com/lioilsources/Kitchen/internal/queue"
	"github.com/lioilsources/Kitchen/internal/relay"
	"github.com/lioilsources/Kitchen/internal/store"
	"github.com/lioilsources/Kitchen/internal/tts"
	"github.com/lioilsources/Kitchen/web"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config")
	debug := flag.Bool("debug", false, "debug logging")
	checkOnly := flag.Bool("check", false, "check the config (menu, stations, bon regexes, printer, voice output) and exit; status 1 when something is wrong")
	speak := flag.Bool("speak", false, "with -check: also play a test sentence through the configured voice output")
	flag.Parse()
	if *checkOnly {
		os.Exit(runCheck(*cfgPath, *speak, os.Stdout))
	}
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))
	if err := run(*cfgPath); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// runCheck validates the config without starting anything and returns the process exit status.
func runCheck(cfgPath string, speak bool, w io.Writer) int {
	results := check.Run(cfgPath, check.Options{Speak: speak})
	check.Print(w, results)
	if check.Failed(results) {
		return 1
	}
	return 0
}

func run(cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(cfg.DataFile)
	if err != nil {
		return err
	}
	defer st.Close()
	learner, err := eta.NewLearner(st, cfg.MenuBySKU())
	if err != nil {
		return err
	}
	speaker, err := tts.New(cfg.TTS)
	if err != nil {
		return err
	}

	var h *hub.Hub
	webhook := notify.NewWebhook(cfg.Notify.WebhookURL, cfg.Notify.Kinds)
	ann := tts.NewAnnouncer(speaker, cfg.Settings.AnnounceMinGap.D(), func(a tts.Announcement) {
		h.Send("announce", a)
		webhook.Send(string(a.Kind), a.Text, a.Table)
	})
	eng, err := queue.New(cfg, st, learner, ann)
	if err != nil {
		return err
	}
	h = hub.New(func() any { return eng.Snapshot() })
	eng.OnChange(h.Notify)

	go ann.Run(ctx)
	go eng.Run(ctx)
	go h.Run(ctx)

	var bonStats func() any
	var ingestJob func(id string, at time.Time, raw []byte) (any, error)
	if cfg.EscPOS.Enabled {
		p, err := escpos.NewParser(cfg.EscPOS.Charset, cfg.EscPOS.TableRe, cfg.EscPOS.ItemRe, cfg.EscPOS.ModRe, cfg.EscPOS.CourseRe)
		if err != nil {
			return err
		}
		proxy := &escpos.Proxy{Listen: cfg.EscPOS.Listen, Forward: cfg.EscPOS.Forward, Parser: p, OnTicket: ingest.EscPOS(eng)}
		bonStats = func() any { return proxy.Stats() }
		ingestJob = ingest.Jobs(proxy, cfg.EscPOS.MaxJobAge.D())
		if cfg.EscPOS.Relay {
			slog.Info("escpos: bons come from predavka-relay", "endpoint", relay.IngestPath)
		} else {
			go func() {
				if err := proxy.Run(ctx); err != nil {
					slog.Error("escpos proxy", "err", err)
					stop()
				}
			}()
		}
	}

	apiSrv := &api.Server{Engine: eng, WS: h, Web: web.FS, Latency: ann.LastLatency, Clients: h.Clients, EscPOS: bonStats,
		Voice: func() any { return ann.Voice() }, Ingest: ingestJob}
	if cfg.AppDir != "" {
		apiSrv.App = os.DirFS(cfg.AppDir)
	}
	if cfg.ArtDir != "" {
		apiSrv.Art = os.DirFS(cfg.ArtDir)
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	slog.Info("predavka-server listening", "addr", cfg.Listen, "tts", cfg.TTS.Engine+"/"+cfg.TTS.Output, "escpos", cfg.EscPOS.Enabled)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
