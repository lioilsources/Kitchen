// escpos-capture records what a POS sends to its kitchen printer. It listens like the printer
// (RAW 9100), saves every print job as raw bytes and, with -forward, passes it on so the bon is
// printed as usual. It runs the same proxy code as predavka-server.
//
//	go run ./tools/escpos-capture -out run/captures                              # nothing is printed
//	go run ./tools/escpos-capture -out run/captures -forward <printer-ip>:9100   # bon is printed too
//
// Point the POS kitchen printer at this machine, send one test order and read the result with
// tools/escpos-parse. Stop with Ctrl+C.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
)

func main() {
	listen := flag.String("listen", ":9100", "address the POS prints to")
	forward := flag.String("forward", "", "real printer host:9100 (empty = capture only, nothing is printed)")
	out := flag.String("out", "run/captures", "directory for the captured jobs")
	charset := flag.String("charset", "", "code page for the summary line: cp852 (default), cp1250, utf8")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	p, err := escpos.NewParser(*charset, "", "", "", "")
	if err != nil {
		log.Fatal(err)
	}
	var n atomic.Int64
	proxy := &escpos.Proxy{Listen: *listen, Forward: *forward, Parser: p,
		OnJob: func(raw []byte) {
			name := fmt.Sprintf("bon-%s-%03d.bin", time.Now().Format("20060102-150405"), n.Add(1))
			path := filepath.Join(*out, name)
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				log.Printf("uložení selhalo: %v", err)
				return
			}
			fmt.Printf("%s  %d B", path, len(raw))
			for _, s := range escpos.ParseJob(p, raw) {
				switch {
				case s.OK:
					fmt.Printf("  stůl %s, položek %d", s.Table, len(s.Lines))
				case s.Raster:
					fmt.Print("  OBRÁZEK (rastrový tisk)")
				default:
					fmt.Print("  nerozpoznáno")
				}
			}
			fmt.Println()
		}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *forward == "" {
		fmt.Printf("Poslouchám na %s, tiskárna není připojená (jen záznam do %s). Ctrl+C ukončí.\n", *listen, *out)
	} else {
		fmt.Printf("Poslouchám na %s, přeposílám na %s, záznam do %s. Ctrl+C ukončí.\n", *listen, *forward, *out)
	}
	if err := proxy.Run(ctx); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Zachyceno úloh: %d. Další krok: go run ./tools/escpos-parse -config config.yaml %s/*.bin\n", n.Load(), *out)
}
