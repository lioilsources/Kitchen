// report prints the pilot metrics of every service day in the event log and can write one CSV per day:
// median and p90 of READY → PICKED, escalations, orders per hour.
//
//	go run ./tools/report -db predavka.db
//	go run ./tools/report -db predavka.db -from 2026-12-01 -to 2026-12-28 -csv run/reports
//
// The database is opened read-only, so it is safe to run next to a live server.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/lioilsources/Kitchen/internal/report"
	"github.com/lioilsources/Kitchen/internal/store"
)

func main() {
	db := flag.String("db", "predavka.db", "event log (data_file from the config)")
	from := flag.String("from", "", "first service day, YYYY-MM-DD (default: first day in the log)")
	to := flag.String("to", "", "last service day, YYYY-MM-DD (default: last day in the log)")
	dayStart := flag.Duration("day-start", 4*time.Hour, "when a service day starts (evenings past midnight stay in one day)")
	csvDir := flag.String("csv", "", "directory for report-YYYY-MM-DD.csv files (empty = text only)")
	flag.Parse()

	opt := report.Options{DayStart: *dayStart}
	var err error
	if opt.From, err = day(*from); err != nil {
		log.Fatalf("-from: %v", err)
	}
	if opt.To, err = day(*to); err != nil {
		log.Fatalf("-to: %v", err)
	}
	st, err := store.OpenReadOnly(*db)
	if err != nil {
		log.Fatalf("databáze: %v", err)
	}
	defer st.Close()
	days, err := report.Build(st, opt)
	if err != nil {
		log.Fatalf("event log: %v", err)
	}
	if len(days) == 0 {
		fmt.Println("V zadaném období nejsou žádné události.")
		return
	}
	if *csvDir != "" {
		if err := os.MkdirAll(*csvDir, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	for _, d := range days {
		fmt.Print(summary(d))
		if *csvDir == "" {
			continue
		}
		path := filepath.Join(*csvDir, "report-"+d.Date.Format("2006-01-02")+".csv")
		f, err := os.Create(path)
		if err != nil {
			log.Fatal(err)
		}
		if err := report.WriteCSV(f, d); err != nil {
			log.Fatalf("%s: %v", path, err)
		}
		if err := f.Close(); err != nil {
			log.Fatalf("%s: %v", path, err)
		}
		fmt.Printf("  → %s\n", path)
	}
}

func day(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.ParseInLocation("2006-01-02", s, time.Local)
}

var weekdays = []string{"ne", "po", "út", "st", "čt", "pá", "so"}

func summary(d *report.Day) string {
	s := fmt.Sprintf("%s (%s)  objednávek %d · položek %d", d.Date.Format("2006-01-02"), weekdays[d.Date.Weekday()], d.Orders(), d.Items())
	if p := d.PeakHour(); p != nil {
		s += fmt.Sprintf(" · špička %02d:00 (%d obj./h) · průměr %.1f obj./h (%d h s objednávkou)",
			p.Clock, p.Orders, float64(d.Orders())/float64(d.ActiveHours()), d.ActiveHours())
	}
	s += "\n"
	if n := len(d.Pickups()); n > 0 {
		s += fmt.Sprintf("  předávka READY → PICKED: medián %s · p90 %s · n=%d", clock(d.PickupMedian()), clock(d.PickupP90()), n)
	} else {
		s += "  předávka READY → PICKED: žádné vyzvednutí v logu"
	}
	if d.Unpicked > 0 {
		s += fmt.Sprintf(" · bez odkliknutí %d", d.Unpicked)
	}
	wc, pa, rep := d.Escalations()
	s += fmt.Sprintf("\n  eskalace: čeká na kuchaře %d · stárne na předávce %d (+%d opakování)\n", wc, pa, rep)
	return s
}

// clock formats a duration as m:ss.
func clock(d time.Duration) string {
	sec := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
