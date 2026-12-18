package check

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const goodConfig = `
data_file: "%DIR%/p.db"
stations:
  - {id: gril, name: Gril}
  - {id: teple, name: Teplá}
menu:
  - {sku: rizek, name: Řízek, station: gril, prep: 9m, course: 2, aliases: [smažený řízek]}
  - {sku: polevka, name: Polévka dne, station: teple, prep: 2m, course: 1, aliases: [polévka]}
tts: {engine: none, output: none}
escpos: {enabled: true, listen: ":9100", forward: "%PRINTER%", charset: cp852}
`

// write stores a config in a temp dir; edit changes the known-good text into the case under test.
func write(t *testing.T, printer string, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	text := strings.NewReplacer("%DIR%", dir, "%PRINTER%", printer).Replace(goodConfig)
	if edit != nil {
		text = edit(text)
	}
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// printer is a listening socket standing in for the bon printer.
func printer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

// deadAddr is an address nothing listens on.
func deadAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func failures(rs []Result) []string {
	var out []string
	for _, r := range rs {
		if r.Level == Fail {
			out = append(out, r.Area+": "+r.Msg)
		}
	}
	return out
}

func TestGoodConfigPasses(t *testing.T) {
	rs := Run(write(t, printer(t), nil), Options{})
	if Failed(rs) {
		t.Fatalf("good config failed: %q", failures(rs))
	}
	var buf bytes.Buffer
	Print(&buf, rs)
	for _, want := range []string{"stanic: 2, jídel v menu: 2", "Gril, Teplá", "odpovídá", "Konfigurace je použitelná"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, buf.String())
		}
	}
}

// Every broken config must fail, and the message must name what to fix.
func TestBrokenConfigsFail(t *testing.T) {
	replace := func(old, new string) func(string) string {
		return func(s string) string {
			if !strings.Contains(s, old) {
				t.Fatalf("test setup: %q not in the config", old)
			}
			return strings.Replace(s, old, new, 1)
		}
	}
	for _, tc := range []struct {
		name string
		edit func(string) string
		want string // part of the message
	}{
		{"yaml syntax", replace("stations:", "stations: ["), "nejde načíst"},
		{"unknown station", replace("station: gril", "station: grill"), `unknown station "grill"`},
		{"no stations", replace("  - {id: gril, name: Gril}\n  - {id: teple, name: Teplá}\n", ""), "no stations"},
		{"duplicate sku", replace("sku: polevka", "sku: rizek"), `duplicate sku "rizek"`},
		{"bad duration", replace("prep: 9m", "prep: devět"), "nejde načíst"},
		{"empty menu", func(s string) string {
			return s[:strings.Index(s, "menu:")] + "menu: []\n" + s[strings.Index(s, "tts:"):]
		}, "menu je prázdné"},
		{"ambiguous bon name", replace("aliases: [polévka]", "aliases: [polévka, RIZEK]"), "vede na dvě jídla (polevka a rizek)"},
		{"duplicate station", replace("- {id: teple, name: Teplá}", "- {id: teple, name: Teplá}\n  - {id: gril, name: Gril 2}"), `stanice "gril" je v konfiguraci dvakrát`},
		{"broken regex", replace("charset: cp852", `charset: cp852, table_re: "st[ůu"`), "escpos.table_re není platný regulární výraz"},
		{"regex without group", replace("charset: cp852", `charset: cp852, item_re: "^(\\d+)x (.+)$"`), "escpos.item_re nemá skupinu (?P<qty>…)"},
		{"unknown charset", replace("charset: cp852", "charset: latin2"), `escpos.charset "latin2" neznám`},
		{"unknown voice engine", replace("engine: none", "engine: festival"), `tts.engine "festival" neznám`},
		{"missing voice model", replace("tts: {engine: none, output: none}", `tts: {engine: piper, piper_bin: sh, piper_model: /nonexistent/cs.onnx, output: none}`), "soubor /nonexistent/cs.onnx neexistuje"},
		{"bad webhook", replace("escpos:", "notify: {webhook_url: \"ntfy.local/kuchyn\"}\nescpos:"), "notify.webhook_url"},
		{"missing art dir", replace("stations:", "art_dir: /nonexistent/art\nstations:"), "art_dir: adresář /nonexistent/art neexistuje"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := Run(write(t, printer(t), tc.edit), Options{})
			if !Failed(rs) {
				t.Fatalf("config passed, want a failure mentioning %q", tc.want)
			}
			if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, tc.want) {
				t.Errorf("failures do not mention %q:\n%s", tc.want, got)
			}
		})
	}
}

func TestPrinterReachability(t *testing.T) {
	dead := deadAddr(t)
	rs := Run(write(t, dead, nil), Options{DialTimeout: time.Second})
	if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, "tiskárna: "+dead+" neodpovídá") {
		t.Errorf("unreachable printer not reported:\n%s", got)
	}
	// No printer configured is allowed (capture only), but worth a warning.
	rs = Run(write(t, "", nil), Options{})
	if Failed(rs) {
		t.Fatalf("config without a printer failed: %q", failures(rs))
	}
	warned := false
	for _, r := range rs {
		warned = warned || (r.Level == Warn && r.Area == "tiskárna")
	}
	if !warned {
		t.Error("no warning for an empty escpos.forward")
	}
}

// With predavka-relay in front, the printer is the relay's business: the server must not fail its check
// (and refuse to start after an update) because the printer happens to be off.
func TestRelayModeLeavesThePrinterToTheRelay(t *testing.T) {
	path := write(t, deadAddr(t), func(s string) string { return strings.Replace(s, "charset: cp852}", "charset: cp852, relay: true}", 1) })
	rs := Run(path, Options{DialTimeout: time.Second})
	if Failed(rs) {
		t.Fatalf("relay mode failed on an unreachable printer: %q", failures(rs))
	}
	var out bytes.Buffer
	Print(&out, rs)
	if !strings.Contains(out.String(), "predavka-relay") {
		t.Errorf("the check does not say who prints:\n%s", out.String())
	}
}

func TestVoiceOutput(t *testing.T) {
	voice := func(tts string) []Result {
		return Run(write(t, printer(t), func(s string) string {
			return strings.Replace(s, "tts: {engine: none, output: none}", tts, 1)
		}), Options{})
	}
	// `sh` exists everywhere, so the engine is fine and only the output is under test.
	model := filepath.Join(t.TempDir(), "cs.onnx")
	os.WriteFile(model, nil, 0o644)
	engine := `engine: piper, piper_bin: sh, piper_model: "` + model + `"`

	if rs := voice(`tts: {` + engine + `, output: play, play_cmd: [sh]}`); Failed(rs) {
		t.Errorf("valid play output failed: %q", failures(rs))
	}
	rs := voice(`tts: {` + engine + `, output: play, play_cmd: [no-such-player-xyz]}`)
	if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, "program no-such-player-xyz není k nalezení") {
		t.Errorf("missing player not reported:\n%s", got)
	}
	rs = voice(`tts: {` + engine + `, output: snapfifo, snap_fifo: "` + model + `"}`)
	if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, "není roura (FIFO)") {
		t.Errorf("regular file accepted as the Snapcast pipe:\n%s", got)
	}
	rs = voice(`tts: {` + engine + `, output: snapfifo, snap_fifo: /nonexistent/snapfifo}`)
	if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, "/nonexistent/snapfifo neexistuje") {
		t.Errorf("missing Snapcast pipe not reported:\n%s", got)
	}
	rs = voice(`tts: {` + engine + `, output: loudspeaker}`)
	if got := strings.Join(failures(rs), "\n"); !strings.Contains(got, `tts.output "loudspeaker" neznám`) {
		t.Errorf("unknown output not reported:\n%s", got)
	}
}

// The example config in docs must stay loadable: the installer renders the real config from it.
func TestRepoConfigsHaveNoMenuOrRegexErrors(t *testing.T) {
	for _, path := range []string{"../../config.dev.yaml", "../../config.kids.yaml", "../../docs/config.example.yaml"} {
		for _, r := range Run(path, Options{DialTimeout: 200 * time.Millisecond}) {
			// Printer and voice depend on the machine; menu, stations and bon regexes do not.
			if r.Level == Fail && r.Area != "tiskárna" && r.Area != "hlas" && r.Area != "data" {
				t.Errorf("%s: %s: %s", path, r.Area, r.Msg)
			}
		}
	}
}
