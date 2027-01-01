// Package check validates a configuration before service: menu, stations, bon regexes, printer
// reachability and the voice output. `predavka-server -check` prints the results and exits with
// status 1 when anything is wrong, so a broken config is found at the desk and not during the rush.
package check

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lioilsources/Kitchen/internal/config"
	"github.com/lioilsources/Kitchen/internal/ingest/escpos"
	"github.com/lioilsources/Kitchen/internal/tts"
)

type Level int

const (
	OK Level = iota
	Warn
	Fail
)

func (l Level) String() string {
	switch l {
	case Warn:
		return "POZOR"
	case Fail:
		return "CHYBA"
	}
	return "OK"
}

// Result is one finding; Area names the part of the setup it belongs to.
type Result struct {
	Level Level
	Area  string
	Msg   string
}

// Options tune the checks; the zero value is what `-check` uses.
type Options struct {
	DialTimeout time.Duration // printer reachability, default 3 s
	Speak       bool          // also synthesize and play a test sentence through the configured output
}

type report struct{ rs []Result }

func (r *report) add(l Level, area, format string, a ...any) {
	r.rs = append(r.rs, Result{l, area, fmt.Sprintf(format, a...)})
}

// Run loads the config at path and checks everything a service evening depends on.
func Run(path string, opt Options) []Result {
	if opt.DialTimeout == 0 {
		opt.DialTimeout = 3 * time.Second
	}
	r := &report{}
	cfg, err := config.Load(path)
	if err != nil {
		r.add(Fail, "konfigurace", "%s nejde načíst: %v", path, err)
		return r.rs
	}
	r.add(OK, "konfigurace", "%s (stanic: %d, jídel v menu: %d)", path, len(cfg.Stations), len(cfg.Menu))
	stations(r, cfg)
	menu(r, cfg)
	data(r, cfg)
	bons(r, cfg, opt)
	voice(r, cfg, opt)
	if u := cfg.Notify.WebhookURL; u != "" {
		if p, err := url.Parse(u); err != nil || p.Host == "" || (p.Scheme != "http" && p.Scheme != "https") {
			r.add(Fail, "push", "notify.webhook_url %q není platná adresa http(s)", u)
		}
	}
	return r.rs
}

// Failed reports whether any result is an error.
func Failed(rs []Result) bool {
	for _, x := range rs {
		if x.Level == Fail {
			return true
		}
	}
	return false
}

// Print writes one line per result and a closing verdict.
func Print(w io.Writer, rs []Result) {
	fails, warns := 0, 0
	for _, x := range rs {
		fmt.Fprintf(w, "%-5s %-12s %s\n", x.Level, x.Area, x.Msg)
		switch x.Level {
		case Fail:
			fails++
		case Warn:
			warns++
		}
	}
	switch {
	case fails > 0:
		fmt.Fprintf(w, "Konfigurace má chyby (%d). Server s ní do provozu nepouštěj.\n", fails)
	case warns > 0:
		fmt.Fprintf(w, "Konfigurace je použitelná, ale přečti si upozornění (%d).\n", warns)
	default:
		fmt.Fprintln(w, "Konfigurace je v pořádku.")
	}
}

func stations(r *report, cfg *config.Config) {
	seen := map[string]bool{}
	used := map[string]int{}
	for _, m := range cfg.Menu {
		used[m.Station]++
	}
	ok := true
	for _, s := range cfg.Stations {
		if seen[s.ID] {
			r.add(Fail, "stanice", "stanice %q je v konfiguraci dvakrát", s.ID)
			ok = false
		}
		seen[s.ID] = true
		if used[s.ID] == 0 {
			r.add(Warn, "stanice", "stanice %q nemá v menu žádné jídlo", s.ID)
		}
	}
	if ok {
		names := make([]string, 0, len(cfg.Stations))
		for _, s := range cfg.Stations {
			names = append(names, s.Name)
		}
		r.add(OK, "stanice", "%s", strings.Join(names, ", "))
	}
}

func menu(r *report, cfg *config.Config) {
	if len(cfg.Menu) == 0 {
		r.add(Fail, "menu", "menu je prázdné: jídla z bonu by šla jako neznámá na první stanici a hlas by je neuměl skloňovat")
		return
	}
	// A bon name must lead to exactly one dish; the matcher ignores case and diacritics.
	owner := map[string]string{}
	clashes := map[string]bool{}
	for _, m := range cfg.Menu {
		for _, n := range append([]string{m.Name, m.SKU}, m.Aliases...) {
			k := config.Fold(n)
			if k == "" {
				continue
			}
			if prev, ok := owner[k]; ok && prev != m.SKU {
				a, b := prev, m.SKU
				if a > b {
					a, b = b, a
				}
				clashes[fmt.Sprintf("název %q vede na dvě jídla (%s a %s)", n, a, b)] = true
				continue
			}
			owner[k] = m.SKU
		}
	}
	msgs := make([]string, 0, len(clashes))
	for m := range clashes {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	for _, m := range msgs {
		r.add(Fail, "menu", "%s; uprav name nebo aliases", m)
	}
	courses := map[int]bool{}
	for _, m := range cfg.Menu {
		courses[m.Course] = true
		if m.PrepP90 < m.Prep {
			r.add(Warn, "menu", "%s: prep_p90 (%s) je kratší než prep (%s)", m.SKU, m.PrepP90.D(), m.Prep.D())
		}
		if cfg.ArtDir != "" && m.Image != "" {
			if _, err := os.Stat(filepath.Join(cfg.ArtDir, m.Image)); err != nil {
				r.add(Warn, "menu", "%s: obrázek %s není v art_dir", m.SKU, m.Image)
			}
		}
	}
	var missing []string
	for c := range courses {
		if c > 1 && cfg.CourseNames[c] == "" {
			missing = append(missing, fmt.Sprint(c))
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		r.add(Warn, "menu", "chod %s nemá jméno v course_names; hlas řekne „připravit další chod“", strings.Join(missing, ", "))
	}
	if len(msgs) == 0 {
		r.add(OK, "menu", "%d jídel, názvy z bonu jsou jednoznačné", len(cfg.Menu))
	}
}

func data(r *report, cfg *config.Config) {
	dir := filepath.Dir(cfg.DataFile)
	f, err := os.CreateTemp(dir, ".predavka-check-*")
	if err != nil {
		r.add(Fail, "data", "do adresáře %s (data_file) nejde zapisovat: %v", dir, err)
		return
	}
	f.Close()
	os.Remove(f.Name())
	for _, d := range []struct{ key, path string }{{"art_dir", cfg.ArtDir}, {"app_dir", cfg.AppDir}} {
		if d.path == "" {
			continue
		}
		if st, err := os.Stat(d.path); err != nil || !st.IsDir() {
			r.add(Fail, "data", "%s: adresář %s neexistuje", d.key, d.path)
		}
	}
	r.add(OK, "data", "event log %s", cfg.DataFile)
}

func bons(r *report, cfg *config.Config, opt Options) {
	e := cfg.EscPOS
	if !e.Enabled {
		r.add(Warn, "bony", "escpos.enabled: false — objednávky z pokladny se nečtou (jen tablet a API)")
		return
	}
	ok := true
	for _, g := range []struct {
		key, src, def string
		groups        []string
	}{
		{"table_re", e.TableRe, escpos.DefaultTableRe, []string{"table"}},
		{"item_re", e.ItemRe, escpos.DefaultItemRe, []string{"qty", "name"}},
		{"mod_re", e.ModRe, escpos.DefaultModRe, []string{"mod"}},
		{"course_re", e.CourseRe, escpos.DefaultCourseRe, nil},
	} {
		src := g.src
		if src == "" {
			src = g.def
		}
		re, err := regexp.Compile(src)
		if err != nil {
			r.add(Fail, "bony", "escpos.%s není platný regulární výraz: %v", g.key, err)
			ok = false
			continue
		}
		for _, name := range g.groups {
			if re.SubexpIndex(name) < 0 {
				r.add(Fail, "bony", "escpos.%s nemá skupinu (?P<%s>…); bez ní parser nic nenajde", g.key, name)
				ok = false
			}
		}
	}
	if _, err := escpos.NewParser(e.Charset, e.TableRe, e.ItemRe, e.ModRe, e.CourseRe); err != nil && ok {
		r.add(Fail, "bony", "%v", err)
		ok = false
	}
	switch strings.ToLower(e.Charset) {
	case "", "cp852", "pc852", "ibm852", "cp1250", "windows-1250", "wpc1250", "cp1252", "windows-1252", "utf8", "utf-8":
	default:
		r.add(Fail, "bony", "escpos.charset %q neznám (cp852, cp1250, utf8)", e.Charset)
		ok = false
	}
	if e.Relay {
		// The relay owns the printer port and the printer; it prints whether this server runs or not.
		if ok {
			r.add(OK, "bony", "regexy a kódová stránka v pořádku, bony dodává predavka-relay")
		}
		r.add(OK, "tiskárna", "tisk obstarává predavka-relay (systemctl status predavka-relay)")
		return
	}
	if ok {
		r.add(OK, "bony", "regexy a kódová stránka v pořádku, poslouchám na %s", e.Listen)
	}
	if e.Forward == "" {
		r.add(Warn, "tiskárna", "escpos.forward je prázdné — bony se čtou, ale netisknou")
		return
	}
	c, err := net.DialTimeout("tcp", e.Forward, opt.DialTimeout)
	if err != nil {
		r.add(Fail, "tiskárna", "%s neodpovídá: %v", e.Forward, err)
		return
	}
	c.Close()
	r.add(OK, "tiskárna", "%s odpovídá", e.Forward)
}

func voice(r *report, cfg *config.Config, opt Options) {
	t := cfg.TTS
	ok := true
	fail := func(format string, a ...any) {
		r.add(Fail, "hlas", format, a...)
		ok = false
	}
	file := func(key, path string) {
		if path == "" {
			fail("tts.%s chybí", key)
		} else if st, err := os.Stat(path); err != nil || st.IsDir() {
			fail("tts.%s: soubor %s neexistuje", key, path)
		}
	}
	prog := func(key, name string) {
		if _, err := exec.LookPath(name); err != nil {
			fail("tts.%s: program %s není k nalezení", key, name)
		}
	}
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	switch t.Engine {
	case "", "none":
		r.add(Warn, "hlas", "tts.engine: none — hlášky se jen zapisují do logu")
		return
	case "piperd":
		prog("piper_python", or(t.PiperPython, "python3"))
		file("piperd_script", or(t.PiperdScript, "deploy/piperd.py"))
		file("piper_model", t.PiperModel)
		if t.PiperModel != "" {
			file("piper_model (.json vedle modelu)", t.PiperModel+".json")
		}
	case "piper":
		prog("piper_bin", or(t.PiperBin, "piper"))
		file("piper_model", t.PiperModel)
	case "say":
		prog("engine", "say")
	default:
		fail("tts.engine %q neznám (piperd, piper, say, none)", t.Engine)
	}
	switch t.Output {
	case "", "none":
		r.add(Warn, "hlas", "tts.output: none — hlášky nebudou slyšet")
	case "play":
		switch {
		case len(t.PlayCmd) > 0:
			prog("play_cmd", t.PlayCmd[0])
		case !tts.NativePlayback(): // Windows plays through winmm, no program needed
			prog("play_cmd", "aplay")
		}
	case "snapfifo":
		if t.SnapFIFO == "" {
			fail("tts.snap_fifo chybí")
		} else if st, err := os.Stat(t.SnapFIFO); err != nil {
			fail("tts.snap_fifo: %s neexistuje — běží snapserver?", t.SnapFIFO)
		} else if st.Mode()&os.ModeNamedPipe == 0 {
			fail("tts.snap_fifo: %s není roura (FIFO)", t.SnapFIFO)
		} else if f, err := os.OpenFile(t.SnapFIFO, os.O_RDWR, 0); err != nil {
			fail("tts.snap_fifo: do %s nejde zapisovat: %v", t.SnapFIFO, err)
		} else {
			f.Close()
		}
	default:
		fail("tts.output %q neznám (play, snapfifo, none)", t.Output)
	}
	if t.ToneFile != "" {
		file("tone_file", t.ToneFile)
	}
	if !ok {
		return
	}
	r.add(OK, "hlas", "%s → %s", t.Engine, or(t.Output, "none"))
	if opt.Speak {
		speak(r, t)
	}
}

// speak runs one sentence through the real pipeline and reports how long the voice took to start.
func speak(r *report, t config.TTS) {
	sp, err := tts.New(t)
	if err != nil {
		r.add(Fail, "hlas", "%v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t0 := time.Now()
	var latency time.Duration
	if err := sp.Speak(ctx, "Zkouška hlasu. Stůl sedm, kompletní.", func() { latency = time.Since(t0) }); err != nil {
		r.add(Fail, "hlas", "zkušební hláška selhala: %v", err)
		return
	}
	r.add(OK, "hlas", "zkušební hláška přehrána, začátek zvuku za %d ms (první věta po startu bývá pomalejší)", latency.Milliseconds())
}
