package ingest

import (
	"testing"
	"time"

	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
)

// A job that waited in the relay's spool longer than max_job_age is taken off the spool (no error, so the
// relay does not bring it again) but makes no order: the table it belongs to is long gone.
func TestOldJobIsAcknowledgedButNotShown(t *testing.T) {
	parser, err := escpos.NewParser("cp852", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var tickets []escpos.Ticket
	proxy := &escpos.Proxy{Parser: parser, OnTicket: func(tk escpos.Ticket) error { tickets = append(tickets, tk); return nil }}
	take := Jobs(proxy, 10*time.Minute)
	bon := []byte("\x1b@Stul 7\n1x Svickova\n\n\x1dV\x00")

	res, err := take("job-old", time.Now().Add(-11*time.Minute), bon)
	if err != nil || len(tickets) != 0 {
		t.Fatalf("old job: err=%v, tickets=%d; want it acknowledged and not parsed", err, len(tickets))
	}
	if m, ok := res.(map[string]any); !ok || m["too_old"] != true {
		t.Errorf("old job: reply %v does not say why nothing happened", res)
	}

	printed := time.Now().Add(-3 * time.Minute)
	res, err = take("job-new", printed, bon)
	if err != nil || len(tickets) != 1 {
		t.Fatalf("recent job: err=%v, tickets=%d", err, len(tickets))
	}
	if r, ok := res.(escpos.Result); !ok || r.Orders != 1 {
		t.Errorf("recent job: reply %+v, want one order", res)
	}
	if tk := tickets[0]; tk.Key != "job-new#0" || !tk.PrintedAt.Equal(printed) || tk.Table != "7" {
		t.Errorf("ticket = table %q key %q printed %v", tk.Table, tk.Key, tk.PrintedAt)
	}
}
