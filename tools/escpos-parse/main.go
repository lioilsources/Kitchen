// escpos-parse shows what the bon parser reads from captured printer data: table, items, modifiers
// and — with a config — which bon names do not match any dish in the menu.
//
//	go run ./tools/escpos-parse -config config.yaml run/captures/bon-*.bin
//
// With -add the sample becomes a regression test of the parser in one step:
//
//	go run ./tools/escpos-parse -config config.yaml -add pilot-obed run/captures/bon-001.bin
//
// writes internal/ingest/escpos/testdata/pilot-obed.bin and .json (parser settings and the
// expected result); `go test ./internal/ingest/escpos` then checks every sample in that directory.
// The repository is public: a real bon carries the name of the venue and of the waiter, so capture
// the sample from a test order or check the bytes before committing.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/lioilsources/Kitchen/internal/config"
	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
)

func main() {
	cfgPath := flag.String("config", "", "config with the menu and escpos settings (optional)")
	charset := flag.String("charset", "", "code page when no config is given: cp852 (default), cp1250, utf8")
	add := flag.String("add", "", "store the sample as parser test data under this name")
	dir := flag.String("testdata", "internal/ingest/escpos/testdata", "where -add writes")
	raw := flag.Bool("raw", false, "also print the text left after removing printer commands")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "použití: escpos-parse [-config config.yaml] [-add jméno] soubor.bin …")
		os.Exit(2)
	}
	if *add != "" && flag.NArg() != 1 {
		log.Fatal("-add bere právě jeden soubor")
	}

	set := escpos.Settings{Charset: *charset}
	var cfg *config.Config
	if *cfgPath != "" {
		var err error
		if cfg, err = config.Load(*cfgPath); err != nil {
			log.Fatalf("konfigurace: %v", err)
		}
		e := cfg.EscPOS
		set = escpos.Settings{Charset: e.Charset, TableRe: e.TableRe, ItemRe: e.ItemRe, ModRe: e.ModRe, CourseRe: e.CourseRe}
		if *charset != "" {
			set.Charset = *charset
		}
	}
	p, err := set.Parser()
	if err != nil {
		log.Fatal(err)
	}

	parsed, raster := 0, 0
	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			log.Fatal(err)
		}
		res := escpos.ParseJob(p, data)
		fmt.Printf("%s: %d B, bonů %d\n", path, len(data), len(res))
		for i, r := range res {
			parsed += show(i+1, r, cfg, *raw)
			if !r.OK && r.Raster {
				raster++
			}
		}
		if *add != "" {
			if err := store(*dir, *add, data, set, res); err != nil {
				log.Fatal(err)
			}
		}
	}
	if parsed == 0 && raster > 0 {
		fmt.Println("Pokladna tiskne bon jako obrázek, text v něm není. Přepni v pokladně tisk bonů na text (ne grafický režim), nebo objednávky zadávej na tabletu.")
		os.Exit(1)
	}
	if parsed == 0 {
		fmt.Println("Žádný kuchyňský bon se nepodařilo přečíst. Zkus jinou kódovou stránku (-charset cp1250), -raw pro pohled na text, nebo uprav regexy v konfiguraci (escpos.table_re, item_re).")
		os.Exit(1)
	}
}

// show prints one bon and returns 1 when it parsed as a kitchen bon.
func show(n int, r escpos.Sample, cfg *config.Config, raw bool) int {
	switch {
	case r.OK:
		fmt.Printf("  bon %d: stůl %s\n", n, r.Table)
	case r.Raster:
		fmt.Printf("  bon %d: OBRÁZEK (rastrový tisk) — text v něm parser nepřečte\n", n)
	default:
		fmt.Printf("  bon %d: není kuchyňský bon (chybí stůl nebo položky)\n", n)
	}
	var unknown []string
	for _, l := range r.Lines {
		course := ""
		if l.Course > 0 {
			course = fmt.Sprintf("  [chod %d]", l.Course)
		}
		match := ""
		if cfg != nil {
			if m := cfg.Find("", l.Name); m != nil {
				match = fmt.Sprintf("  → %s (%s)", m.SKU, m.Station)
			} else {
				match = "  → NEPŘIŘAZENO"
				unknown = append(unknown, l.Name)
			}
		}
		fmt.Printf("    %d× %s%s%s\n", l.Qty, l.Name, course, match)
		for _, m := range l.Mods {
			fmt.Printf("       - %s\n", m)
		}
	}
	if len(unknown) > 0 {
		fmt.Printf("  nepřiřazené názvy (doplň do menu jako aliases): %s\n", strings.Join(unknown, " | "))
	}
	if raw {
		fmt.Printf("  --- text ---\n%s\n  ------------\n", indent(r.Raw))
	}
	if r.OK {
		return 1
	}
	return 0
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ")
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func store(dir, name string, data []byte, set escpos.Settings, res []escpos.Sample) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("-add %q: jméno jen z malých písmen, číslic a pomlček", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	bin := filepath.Join(dir, name+".bin")
	if err := os.WriteFile(bin, data, 0o644); err != nil {
		return err
	}
	golden, err := escpos.MarshalGolden(set, res)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), golden, 0o644); err != nil {
		return err
	}
	fmt.Printf("uloženo: %s a %s.json\n", bin, strings.TrimSuffix(bin, ".bin"))
	fmt.Println("Zkontroluj očekávaný výsledek v .json (je to to, co parser čte teď) a spusť: go test ./internal/ingest/escpos")
	fmt.Println("Repo je veřejné: vzorek nesmí obsahovat jméno podniku ani obsluhy.")
	return nil
}
