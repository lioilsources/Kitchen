// Package ingest connects order sources to the queue.
package ingest

import (
	"errors"
	"log/slog"
	"time"

	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
	"github.com/lioilsources/Kitchen/internal/queue"
)

// DefaultMaxJobAge is used when escpos.max_job_age is not set.
const DefaultMaxJobAge = 10 * time.Minute

// Jobs returns the handler for print jobs delivered by predavka-relay (POST /api/ingest/escpos).
// A job older than maxAge is acknowledged without making an order: it was printed while the server was down
// and the kitchen cooked it from paper long ago; a table that left an hour ago has no place on the displays.
func Jobs(p *escpos.Proxy, maxAge time.Duration) func(id string, printedAt time.Time, raw []byte) (any, error) {
	if maxAge <= 0 {
		maxAge = DefaultMaxJobAge
	}
	return func(id string, printedAt time.Time, raw []byte) (any, error) {
		if age := time.Since(printedAt); age > maxAge {
			slog.Warn("escpos: spooled job too old, not shown", "job", id, "age", age.Round(time.Second), "max_job_age", maxAge)
			return map[string]any{"too_old": true}, nil
		}
		return p.Process(id, printedAt, raw)
	}
}

// EscPOS returns the handler that turns parsed kitchen bons into orders (escpos.Proxy.OnTicket).
// A bon that arrives a second time (a spooled job delivered again) makes no second order.
func EscPOS(eng *queue.Engine) func(escpos.Ticket) error {
	return func(t escpos.Ticket) error {
		in := queue.NewOrder{Table: t.Table, Source: "escpos", IngestKey: t.Key, PrintedAt: t.PrintedAt}
		for _, l := range t.Lines {
			in.Items = append(in.Items, queue.OrderLine{Name: l.Name, Qty: l.Qty, Mods: l.Mods, Course: l.Course})
		}
		_, err := eng.AddOrder(in)
		if errors.Is(err, queue.ErrDuplicate) {
			return escpos.ErrSeen
		}
		return err
	}
}
