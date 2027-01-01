package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lioilsources/Kitchen/docs"
	"github.com/lioilsources/Kitchen/internal/config"
)

// winbox is a fake Windows 11 machine: it answers the system tools the installer asks and
// remembers what the installer changed.
type winbox struct {
	admin     bool
	edition   string // EditionID: Core (Home) | Professional
	name      string // computer name (pending after a rename)
	tz        string
	python    bool
	piper     bool
	files     map[string][]byte
	dirs      map[string]bool
	reg       map[string]map[string]int
	power     map[string]int // powercfg alias → AC index
	rules     map[string]bool
	svc       *winsvc
	task      bool
	proc      bool // predavka-server.exe runs outside the service (logon task)
	checkFail bool
	changes   []string
}

type winsvc struct {
	cmd     string
	auto    bool
	running bool
}

const winSrc = `E:\predavka-server-windows-amd64.exe`

func newWinbox() *winbox {
	return &winbox{admin: true, edition: "Core", name: "DESKTOP-ABC123", tz: "UTC", python: true,
		files: map[string][]byte{winSrc: []byte("server v1")},
		dirs:  map[string]bool{}, reg: map[string]map[string]int{},
		power: map[string]int{"STANDBYIDLE": 1800, "HIBERNATEIDLE": 10800}, rules: map[string]bool{}}
}

func (w *winbox) Euid() int { return -1 }

func (w *winbox) Probe(name string, args ...string) (string, error) {
	fail := errors.New("exit status 1")
	all := strings.Join(args, " ")
	switch {
	case name == "net" && all == "session":
		if w.admin {
			return "", nil
		}
		return "System error 5 has occurred.", fail
	case name == "hostname":
		return w.name, nil
	case name == "tzutil" && all == "/g":
		return w.tz, nil
	case name == "reg" && args[0] == "query":
		switch args[1] {
		case regComputerName:
			return "\r\n" + args[1] + "\r\n    ComputerName    REG_SZ    " + w.name + "\r\n", nil
		case regEdition:
			return "\r\n" + args[1] + "\r\n    EditionID    REG_SZ    " + w.edition + "\r\n", nil
		}
		vals, ok := w.reg[args[1]]
		if !ok {
			return "ERROR: The system was unable to find the specified registry key or value.", fail
		}
		out := "\r\n" + args[1] + "\r\n"
		for k, v := range vals {
			out += fmt.Sprintf("    %s    REG_DWORD    0x%x\r\n", k, v)
		}
		return out, nil
	case name == "py" || name == "python":
		if w.python && name == "py" {
			return "Python 3.12.4", nil
		}
		return "Python was not found; run without arguments to install from the Microsoft Store", fail
	case strings.HasSuffix(name, `\venv\Scripts\python.exe`):
		if w.piper {
			return "", nil
		}
		return "ModuleNotFoundError", fail
	case name == "powercfg" && args[0] == "/query":
		// Czech Windows: the labels are translated, the numbers are not.
		return fmt.Sprintf("Minimální možné nastavení: 0x00000000\r\nMaximální možné nastavení: 0xffffffff\r\n"+
			"Index aktuálního nastavení střídavého proudu: 0x%08x\r\nIndex aktuálního nastavení stejnosměrného proudu: 0x00000384\r\n", w.power[args[3]]), nil
	case name == "netsh" && args[3] == "rule":
		if w.rules[strings.TrimPrefix(args[4], "name=")] {
			return "Rule Name: " + args[4], nil
		}
		return "No rules match the specified criteria.", fail
	case name == "sc" && args[0] == "query":
		if w.svc == nil {
			return "[SC] EnumQueryServicesStatus:OpenService FAILED 1060", fail
		}
		state := "1  STOPPED"
		if w.svc.running {
			state = "4  RUNNING"
		}
		return "SERVICE_NAME: predavka\r\n        TYPE               : 10  WIN32_OWN_PROCESS\r\n        STATE              : " + state + "\r\n", nil
	case name == "sc" && args[0] == "qc":
		if w.svc == nil {
			return "[SC] OpenService FAILED 1060", fail
		}
		start := "3   DEMAND_START"
		if w.svc.auto {
			start = "2   AUTO_START"
		}
		return "        START_TYPE         : " + start + "\r\n        BINARY_PATH_NAME   : " + w.svc.cmd + "\r\n", nil
	case name == "tasklist":
		if w.proc || (w.svc != nil && w.svc.running) {
			return `"predavka-server.exe","4242","Services","0","48 000 K"`, nil
		}
		return "INFO: No tasks are running which match the specified criteria.", nil
	case name == "schtasks" && args[0] == "/Query":
		if w.task {
			return "Predavka  N/A  Ready", nil
		}
		return "ERROR: The system cannot find the file specified.", fail
	case (name == winSrc || strings.HasSuffix(name, `\`+winExe)) && args[0] == "-check":
		if w.checkFail {
			return "CHYBA tiskárna     neodpovídá", fail
		}
		return "Konfigurace je v pořádku.", nil
	}
	return "", errors.New("unexpected probe: " + name + " " + all)
}

func (w *winbox) Do(_ []string, name string, args ...string) error {
	w.changes = append(w.changes, name+" "+strings.Join(args, " "))
	switch {
	case name == "powershell":
		w.name = strings.Split(args[len(args)-1], "'")[1]
	case name == "tzutil":
		w.tz = args[1]
	case name == "py":
		w.files[args[len(args)-1]+`\Scripts\python.exe`] = []byte("python")
	case strings.HasSuffix(name, `\venv\Scripts\python.exe`):
		w.piper = true
	case name == "powercfg":
		w.power[map[string]string{"standby-timeout-ac": "STANDBYIDLE", "hibernate-timeout-ac": "HIBERNATEIDLE"}[args[1]]] = 0
	case name == "reg" && args[0] == "add":
		if w.reg[args[1]] == nil {
			w.reg[args[1]] = map[string]int{}
		}
		var n int
		fmt.Sscan(args[7], &n)
		w.reg[args[1]][args[3]] = n
	case name == "netsh":
		w.rules[strings.TrimPrefix(args[4], "name=")] = true
	case name == "sc":
		switch args[0] {
		case "create":
			w.svc = &winsvc{cmd: args[3], auto: args[5] == "auto"}
		case "config":
			w.svc.cmd, w.svc.auto = args[3], args[5] == "auto"
		case "start":
			if _, ok := w.files[`C:\Predavka\`+winExe]; !ok {
				return errors.New("sc start: the binary is missing")
			}
			w.svc.running = true
		case "stop":
			w.svc.running = false
		case "delete":
			w.svc = nil
		}
	case name == "taskkill":
		w.proc = false
	case name == "schtasks":
		switch args[0] {
		case "/Create":
			w.task = true
		case "/Run":
			w.proc = true
		case "/Delete":
			w.task = false
		}
	}
	return nil
}

func (w *winbox) Exists(p string) bool {
	_, ok := w.files[p]
	return ok || w.dirs[p]
}

func (w *winbox) ReadFile(p string) ([]byte, error) {
	if b, ok := w.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}

func (w *winbox) WriteFile(p string, data []byte, _ os.FileMode) error {
	if strings.HasSuffix(p, winExe) && (w.proc || (w.svc != nil && w.svc.running)) {
		return errors.New("the process cannot access the file because it is being used by another process")
	}
	w.changes = append(w.changes, "write "+p)
	w.files[p] = append([]byte(nil), data...)
	return nil
}

func (w *winbox) MkdirAll(p string, _ os.FileMode) error {
	if !w.dirs[p] {
		w.changes = append(w.changes, "mkdir "+p)
		w.dirs[p] = true
	}
	return nil
}

func (w *winbox) Download(url, p string) error {
	w.changes = append(w.changes, "download "+url)
	w.files[p] = []byte("voice")
	return nil
}

func (w *winbox) Healthy(string) bool { return w.proc || (w.svc != nil && w.svc.running) }
func (w *winbox) Sleep(time.Duration) {}

func (w *winbox) did(prefix string) bool {
	return slices.ContainsFunc(w.changes, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

func winInstall(t *testing.T, w *winbox, o options) (string, error) {
	t.Helper()
	// The defaults of the flags on Windows (cmd/install/main.go).
	def := options{Windows: true, Bin: winSrc, Prefix: `C:\Predavka`, Timezone: "Central Europe Standard Time",
		Audio: "play", Voice: "cs_CZ-jirka-medium", Start: "service", Edition: "auto", ActiveHours: "9-3"}
	if o.Prefix != "" {
		def.Prefix = o.Prefix
	}
	def.Hostname = o.Hostname
	if o.Start != "" {
		def.Start = o.Start
	}
	if o.Edition != "" {
		def.Edition = o.Edition
	}
	if o.Audio != "" {
		def.Audio = o.Audio
	}
	def.DryRun, def.Printer, def.Restart = o.DryRun, o.Printer, o.Restart
	var out bytes.Buffer
	w.changes = nil
	err := (&installer{o: def, sys: w, out: &out}).run()
	return out.String(), err
}

// Acceptance: one command on a clean Windows 11 leaves a running service that starts with the
// machine, and repeating the command changes nothing.
func TestWindowsInstallIsIdempotent(t *testing.T) {
	w := newWinbox()
	o := options{Printer: "printer.example:9100", Hostname: "predavka"}
	out, err := winInstall(t, w, o)
	if err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	wantCmd := `"C:\Predavka\predavka-server.exe" -config "C:\Predavka\config.yaml" -log "C:\Predavka\predavka.log"`
	if w.svc == nil || !w.svc.running || !w.svc.auto || w.svc.cmd != wantCmd {
		t.Fatalf("service = %+v, want running, automatic, command %s", w.svc, wantCmd)
	}
	for _, want := range []string{
		"sc failure predavka reset= 86400 actions= restart/5000/restart/5000/restart/60000",
		"sc failureflag predavka 1",
		"netsh advfirewall firewall add rule name=Predavka 8080 dir=in action=allow protocol=TCP localport=8080 profile=any",
		"netsh advfirewall firewall add rule name=Predavka 9100 dir=in action=allow protocol=TCP localport=9100 profile=any",
		"powercfg /change standby-timeout-ac 0",
		"powercfg /change hibernate-timeout-ac 0",
		"tzutil /s Central Europe Standard Time",
		`py -3 -m venv C:\Predavka\venv`,
		`write C:\Predavka\piperd.py`,
	} {
		if !slices.Contains(w.changes, want) {
			t.Errorf("first run did not do: %s", want)
		}
	}
	if w.name != "predavka" || !strings.Contains(out, "RESTARTUJ") {
		t.Errorf("name = %q; the output must ask for a reboot after renaming:\n%s", w.name, out)
	}
	if w.task || w.did("schtasks") {
		t.Error("service mode must not create a scheduled task")
	}
	if !strings.Contains(out, "http://predavka.local:8080") {
		t.Errorf("output does not tell where the displays are:\n%s", out)
	}

	out, err = winInstall(t, w, o)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if len(w.changes) != 0 {
		t.Errorf("second run changed the machine: %v", w.changes)
	}
	if !strings.Contains(out, "změněno kroků: 0") {
		t.Errorf("second run should report no change:\n%s", out)
	}
}

// By default the machine keeps its name (the first real installation ran on somebody's own
// computer). An empty value typed in PowerShell as -hostname '""' arrives, depending on the
// PowerShell version, as nothing or as the two quote characters: both mean "keep the name".
func TestWindowsKeepsMachineName(t *testing.T) {
	for _, hostname := range []string{"", `""`, "''"} {
		w := newWinbox()
		out, err := winInstall(t, w, options{Hostname: hostname})
		if err != nil {
			t.Fatalf("-hostname %q: %v\n%s", hostname, err, out)
		}
		if w.name != "DESKTOP-ABC123" || w.did("powershell") || strings.Contains(out, "RESTARTUJ") {
			t.Errorf("-hostname %q: the machine is now %q, changes %v", hostname, w.name, w.changes)
		}
		// Displays are told the address first (phones do not always resolve .local), then the real name.
		if !strings.Contains(out, "http://<adresa počítače>:8080") || !strings.Contains(out, "http://desktop-abc123.local:8080") {
			t.Errorf("-hostname %q: output does not tell where the displays are:\n%s", hostname, out)
		}
	}
}

// After the first real installation the voice helper was patched by hand on the machine. The next
// installation has to notice that the file differs, put the shipped one back and restart the server.
func TestWindowsReplacesEditedHelper(t *testing.T) {
	const helper = `C:\Predavka\piperd.py`
	w := newWinbox()
	if out, err := winInstall(t, w, options{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	shipped := string(w.files[helper])
	if !strings.Contains(shipped, `reconfigure(encoding="utf-8"`) {
		t.Fatal("the shipped piperd.py does not switch its pipes to UTF-8")
	}
	w.files[helper] = []byte(strings.Replace(shipped, "def main() -> None:", "import io  # edited by hand\n\n\ndef main() -> None:", 1))
	out, err := winInstall(t, w, options{})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if string(w.files[helper]) != shipped || !strings.Contains(out, "piperd.py: jiná verze") {
		t.Errorf("the edited helper was not replaced:\n%s", out)
	}
	if !w.did("sc stop") || !w.did("sc start") || !w.svc.running {
		t.Errorf("the server has to be restarted to load the new helper: %v", w.changes)
	}
	if out, err := winInstall(t, w, options{}); err != nil || len(w.changes) != 0 {
		t.Errorf("run after the replacement: err %v, changes %v\n%s", err, w.changes, out)
	}
}

// The edition is not known yet: Home gets the active hours of the Settings app, Pro also a policy.
func TestWindowsUpdateRestartsByEdition(t *testing.T) {
	for _, tc := range []struct {
		editionID, flag string
		policy          bool
	}{
		{"Core", "auto", false}, {"CoreSingleLanguage", "auto", false}, {"Professional", "auto", true},
		{"Core", "pro", true}, {"Professional", "home", false},
	} {
		w := newWinbox()
		w.edition = tc.editionID
		if out, err := winInstall(t, w, options{Edition: tc.flag}); err != nil {
			t.Fatalf("%+v: %v\n%s", tc, err, out)
		}
		ux := w.reg[regUpdateUX]
		if ux["ActiveHoursStart"] != 9 || ux["ActiveHoursEnd"] != 3 {
			t.Errorf("%+v: active hours = %v, want 9–3", tc, ux)
		}
		pol, has := w.reg[regUpdatePolicy]
		if has != tc.policy || (tc.policy && (pol["SetActiveHours"] != 1 || pol["ActiveHoursStart"] != 9 || pol["ActiveHoursEnd"] != 3)) {
			t.Errorf("%+v: policy = %v (present %v), want present %v", tc, pol, has, tc.policy)
		}
		if _, err := winInstall(t, w, options{Edition: tc.flag}); err != nil || len(w.changes) != 0 {
			t.Errorf("%+v: second run: err %v, changes %v", tc, err, w.changes)
		}
	}
}

func TestParseActiveHours(t *testing.T) {
	for in, want := range map[string][2]int{"9-3": {9, 3}, "8-23": {8, 23}, "0-18": {0, 18}} {
		s, e, err := parseActiveHours(in)
		if err != nil || s != want[0] || e != want[1] {
			t.Errorf("%s: %d-%d %v", in, s, e, err)
		}
	}
	for _, in := range []string{"", "9", "9-9", "8-3", "24-3", "a-b", "0-19"} { // 8-3 is 19 hours
		if _, _, err := parseActiveHours(in); err == nil {
			t.Errorf("%q should be refused", in)
		}
	}
}

// -start task: the server runs in the session of the logged-on user (sound is certain there).
func TestWindowsLogonTask(t *testing.T) {
	w := newWinbox()
	out, err := winInstall(t, w, options{Start: "task"})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !w.task || !w.proc || w.svc != nil {
		t.Fatalf("task=%v running=%v service=%v, want a running task and no service", w.task, w.proc, w.svc)
	}
	if !slices.Contains(w.changes, `schtasks /Create /TN Predavka /XML C:\Predavka\predavka-task.xml /F`) ||
		!slices.Contains(w.changes, `icacls C:\Predavka /grant *S-1-5-32-545:(OI)(CI)M /T /Q`) {
		t.Errorf("changes: %v", w.changes)
	}
	raw := w.files[`C:\Predavka\predavka-task.xml`]
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatal("the task definition must be UTF-16 with a byte order mark")
	}
	units := make([]uint16, 0, len(raw)/2)
	for i := 2; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	doc := string(utf16.Decode(units))
	for _, want := range []string{
		"<LogonTrigger>",
		"<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>", // the default would stop the server after three days
		"<RestartOnFailure>",
		`<Command>C:\Predavka\predavka-server.exe</Command>`,
		`<Arguments>-config &#34;C:\Predavka\config.yaml&#34; -log &#34;C:\Predavka\predavka.log&#34;</Arguments>`,
		`<WorkingDirectory>C:\Predavka</WorkingDirectory>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("task definition lacks %s:\n%s", want, doc)
		}
	}
	if !strings.Contains(out, "automatické přihlášení") {
		t.Errorf("the output must mention automatic logon:\n%s", out)
	}
	if _, err := winInstall(t, w, options{Start: "task"}); err != nil || len(w.changes) != 0 {
		t.Errorf("second run: err %v, changes %v", err, w.changes)
	}
}

// Switching the start mode must not leave two servers fighting for the same ports.
func TestWindowsSwitchStartMode(t *testing.T) {
	w := newWinbox()
	if out, err := winInstall(t, w, options{Start: "service"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := winInstall(t, w, options{Start: "task"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if w.svc != nil || !w.task || !w.proc {
		t.Errorf("after switching to task: service=%v task=%v running=%v", w.svc, w.task, w.proc)
	}
	if out, err := winInstall(t, w, options{Start: "service"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if w.svc == nil || !w.svc.running || w.task || w.proc {
		t.Errorf("after switching back: service=%+v task=%v stray process=%v", w.svc, w.task, w.proc)
	}
}

// Windows refuses to overwrite a running program: the server is stopped first, then started again.
func TestWindowsUpgradeStopsServerFirst(t *testing.T) {
	for _, start := range []string{"service", "task"} {
		w := newWinbox()
		if out, err := winInstall(t, w, options{Start: start}); err != nil {
			t.Fatalf("%s: %v\n%s", start, err, out)
		}
		w.files[winSrc] = []byte("server v2")
		out, err := winInstall(t, w, options{Start: start})
		if err != nil {
			t.Fatalf("%s: upgrade: %v\n%s", start, err, out)
		}
		if got := string(w.files[`C:\Predavka\predavka-server.exe`]); got != "server v2" {
			t.Errorf("%s: installed %q", start, got)
		}
		if !w.Healthy("") {
			t.Errorf("%s: the server does not run after the upgrade: %v", start, w.changes)
		}
	}
}

func TestWindowsBrokenConfigDoesNotRestart(t *testing.T) {
	const exe = `C:\Predavka\predavka-server.exe`
	w := newWinbox()
	if out, err := winInstall(t, w, options{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// After editing config.yaml: -restart restarts a healthy server even though no file changed.
	if _, err := winInstall(t, w, options{Restart: true}); err != nil || !w.did("sc stop") || !w.did("sc start") || !w.svc.running {
		t.Errorf("-restart: err %v, changes %v", err, w.changes)
	}

	w.checkFail = true
	alone := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "kontrola konfigurace neprošla") {
			t.Errorf("%s: err = %v", what, err)
		}
		if w.did("sc stop") || w.did("sc start") || !w.svc.running || string(w.files[exe]) != "server v1" {
			t.Errorf("%s: a refused config must leave the running server alone: %v", what, w.changes)
		}
	}
	_, err := winInstall(t, w, options{Restart: true})
	alone("-restart", err)
	w.files[`C:\Predavka\piperd.py`] = []byte("old") // a changed file asks for a restart
	_, err = winInstall(t, w, options{})
	alone("changed file", err)
	// Upgrade: the new server refuses the config, so the old one is neither stopped nor replaced.
	w.files[winSrc] = []byte("server v2")
	_, err = winInstall(t, w, options{})
	alone("upgrade", err)
}

func TestWindowsRefusals(t *testing.T) {
	w := newWinbox()
	w.admin = false
	if _, err := winInstall(t, w, options{}); err == nil || !strings.Contains(err.Error(), "jako správce") {
		t.Errorf("without administrator rights: %v", err)
	}
	if out, err := winInstall(t, w, options{DryRun: true}); err != nil || len(w.changes) != 0 || !strings.Contains(out, "ZMĚNIL BYCH") {
		t.Errorf("dry run: err %v, changes %v\n%s", err, w.changes, out)
	}
	w = newWinbox()
	if _, err := winInstall(t, w, options{Audio: "snapcast"}); err == nil || !strings.Contains(err.Error(), "snapcast") {
		t.Errorf("snapcast on Windows: %v", err)
	}
	// The system tools print paths in the console code page, so the installer could not compare them.
	if _, err := winInstall(t, w, options{Prefix: `C:\Předávka`}); err == nil || !strings.Contains(err.Error(), "bez diakritiky") || len(w.changes) != 0 {
		t.Errorf("directory with diacritics: err %v, changes %v", err, w.changes)
	}
	w = newWinbox()
	w.python = false
	if _, err := winInstall(t, w, options{}); err == nil || !strings.Contains(err.Error(), "chybí Python 3") {
		t.Errorf("without Python: %v", err)
	}
	if w.svc != nil {
		t.Error("the service must not be created when a step before it fails")
	}
}

func TestWindowsRenderedConfigLoads(t *testing.T) {
	for audio, wantOut := range map[string]string{"play": "play", "none": "none"} {
		o := options{Windows: true, Prefix: `C:\Predavka`, Audio: audio, Voice: "cs_CZ-jirka-medium", Printer: "printer.example:9100"}
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, renderWinConfig(docs.ConfigExample, o), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatalf("%s: %v", audio, err)
		}
		tts := cfg.TTS
		if tts.Output != wantOut || len(tts.PlayCmd) != 0 {
			t.Errorf("%s: output=%q play_cmd=%v, want %q and the built-in player", audio, tts.Output, tts.PlayCmd, wantOut)
		}
		if tts.PiperPython != "C:/Predavka/venv/Scripts/python.exe" || tts.PiperdScript != "C:/Predavka/piperd.py" ||
			tts.PiperModel != "C:/Predavka/voices/cs_CZ-jirka-medium.onnx" {
			t.Errorf("%s: python=%q script=%q model=%q", audio, tts.PiperPython, tts.PiperdScript, tts.PiperModel)
		}
		if cfg.DataFile != "C:/Predavka/predavka.db" || cfg.EscPOS.Forward != "printer.example:9100" {
			t.Errorf("%s: data_file=%q forward=%q", audio, cfg.DataFile, cfg.EscPOS.Forward)
		}
	}
}
