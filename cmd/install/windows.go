package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/lioilsources/Kitchen/docs"
)

// Windows 11 target. Everything is done with tools that ship with Windows (sc, schtasks, reg,
// powercfg, netsh, tzutil), so the steps are plain commands and the tests run on any system.
// Nothing here has been run on a real Windows machine yet: see docs/install-windows.md.

const (
	winService = "predavka"
	winTask    = "Predavka"
	winExe     = "predavka-server.exe"
	// Built-in Users group: the logon task runs as whoever logs on (auto-logon account).
	winUsersSID = "S-1-5-32-545"

	regComputerName = `HKLM\SYSTEM\CurrentControlSet\Control\ComputerName\ComputerName`
	regEdition      = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	regUpdateUX     = `HKLM\SOFTWARE\Microsoft\WindowsUpdate\UX\Settings`
	regUpdatePolicy = `HKLM\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate`
)

// wp joins a Windows path (the installer logic also runs in tests on other systems).
func wp(elem ...string) string { return strings.Join(elem, `\`) }

// unquote drops quote characters around the values. PowerShell has no plain way to hand an empty
// value to a program: depending on its version, -hostname '""' arrives as an empty value or as the
// two quote characters themselves.
func (o *options) unquote() {
	for _, v := range []*string{&o.Bin, &o.Prefix, &o.Hostname, &o.Timezone, &o.Audio, &o.Voice, &o.Printer,
		&o.Start, &o.Edition, &o.ActiveHours} {
		*v = strings.Trim(*v, `"'`)
	}
}

func (in *installer) winValidate() error {
	o := in.o
	// The system tools print paths in the console code page; the installer compares them with what
	// it wants (sc qc). A directory with diacritics would look different on every run.
	if strings.ContainsFunc(o.Prefix, func(r rune) bool { return r > unicode.MaxASCII }) {
		return fmt.Errorf("-prefix %q: složka instalace smí mít v cestě jen písmena bez diakritiky (např. C:\\Predavka)", o.Prefix)
	}
	switch o.Audio {
	case "play", "none":
	case "snapcast":
		return errors.New("-audio snapcast na Windows není (snapserver pro Windows neexistuje); použij -audio play: zvuk hraje přímo tento počítač")
	default:
		return fmt.Errorf("-audio %q neznám (play, none)", o.Audio)
	}
	switch o.Start {
	case "service", "task":
	default:
		return fmt.Errorf("-start %q neznám (service, task)", o.Start)
	}
	switch o.Edition {
	case "auto", "home", "pro":
	default:
		return fmt.Errorf("-edition %q neznám (auto, home, pro)", o.Edition)
	}
	if o.ActiveHours != "" {
		if _, _, err := parseActiveHours(o.ActiveHours); err != nil {
			return err
		}
	}
	return nil
}

func (in *installer) winSteps() []step {
	var s []step
	if in.o.Hostname != "" {
		s = append(s, in.winHostname())
	}
	if in.o.Timezone != "" {
		s = append(s, in.winTimezone())
	}
	s = append(s, in.winDirs(), in.winBinary())
	if st, ok := in.winReportTool(); ok {
		s = append(s, st)
	}
	s = append(s, in.piperd(), in.winVenv(), in.voice(), in.winConfig(), in.winNoSleep())
	if in.o.ActiveHours != "" {
		s = append(s, in.winUpdates())
	}
	return append(s, in.winFirewall(), in.winStart())
}

func (in *installer) winDone() {
	o := in.o
	host := o.Hostname
	if host == "" {
		host, _ = in.sys.Probe("hostname")
	}
	cfg := in.p("config.yaml")
	fmt.Fprintf(in.out, "\nHotovo (změněno kroků: %d).\n", in.changed)
	// Phones and tablets do not always resolve .local names; the address always works.
	fmt.Fprintf(in.out, "  Displeje:      http://<adresa počítače>%s (adresu ukáže ipconfig, řádek IPv4)\n", in.ports().web)
	fmt.Fprintf(in.out, "                 nebo http://%s.local%s\n", strings.ToLower(host), in.ports().web)
	fmt.Fprintf(in.out, "  Konfigurace:   %s (menu, stanice, tiskárna); po úpravě spusť instalátor s -restart\n", cfg)
	fmt.Fprintf(in.out, "  Kontrola:      %s -check -speak -config %s\n", in.p(winExe), cfg)
	fmt.Fprintf(in.out, "  Log:           %s\n", in.p("predavka.log"))
	if o.Start == "task" {
		fmt.Fprintln(in.out, "  Start:         server se spouští po přihlášení uživatele; nastav automatické přihlášení (docs/install-windows.md).")
	}
	if in.reboot {
		fmt.Fprintln(in.out, "  RESTARTUJ počítač: nové jméno stroje platí až po restartu.")
	}
}

// --- steps ---

var regValue = regexp.MustCompile(`(?m)^\s*(\S+)\s+REG_(?:SZ|DWORD)\s+(\S.*?)\s*$`)

// regRead returns the values printed by `reg query` (its output is not translated).
func (in *installer) regRead(key string, args ...string) map[string]string {
	out, err := in.sys.Probe("reg", append([]string{"query", key}, args...)...)
	vals := map[string]string{}
	if err != nil {
		return vals
	}
	for _, m := range regValue.FindAllStringSubmatch(out, -1) {
		vals[m[1]] = m[2]
	}
	return vals
}

func regDword(v string) (int, bool) {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(v), "0x"), 16, 32)
	return int(n), err == nil && v != ""
}

// winHostname renames the machine; Windows 11 answers <name>.local over mDNS by itself.
func (in *installer) winHostname() step {
	want := in.o.Hostname
	return step{name: "jméno stroje (" + want + ".local)",
		need: func() (bool, string, error) {
			// This key already holds a new name that waits for a reboot.
			cur := in.regRead(regComputerName, "/v", "ComputerName")["ComputerName"]
			return !strings.EqualFold(cur, want), fmt.Sprintf("teď %q", cur), nil
		},
		apply: func() error {
			in.reboot = true
			return in.sys.Do(nil, "powershell", "-NoProfile", "-NonInteractive", "-Command",
				"Rename-Computer -NewName '"+want+"' -Force")
		}}
}

func (in *installer) winTimezone() step {
	want := in.o.Timezone
	return step{name: "časové pásmo (" + want + ")",
		need: func() (bool, string, error) {
			cur, _ := in.sys.Probe("tzutil", "/g")
			return cur != want, fmt.Sprintf("teď %q", cur), nil
		},
		apply: func() error { return in.sys.Do(nil, "tzutil", "/s", want) }}
}

func (in *installer) winDirs() step {
	dirs := []string{in.o.Prefix, in.p("voices")}
	return step{name: "adresář " + in.o.Prefix,
		need: func() (bool, string, error) {
			for _, d := range dirs {
				if !in.sys.Exists(d) {
					return true, d + " neexistuje", nil
				}
			}
			return false, "", nil
		},
		apply: func() error {
			for _, d := range dirs {
				if err := in.sys.MkdirAll(d, 0o755); err != nil {
					return err
				}
			}
			return nil
		}}
}

// winBinary replaces the server; Windows does not let a running program be overwritten.
func (in *installer) winBinary() step {
	s := in.file("server ("+winExe+")", in.p(winExe), 0o755, func() ([]byte, error) { return in.sys.ReadFile(in.o.Bin) }, true)
	write := s.apply
	s.apply = func() error {
		// Upgrade: ask the new server about the existing config before the old one is stopped.
		if in.sys.Exists(in.p("config.yaml")) {
			if err := in.winCheck(in.o.Bin); err != nil {
				return err
			}
		}
		if err := in.winStop(); err != nil {
			return err
		}
		return write()
	}
	return s
}

func (in *installer) winReportTool() (step, bool) {
	dir := in.o.Bin[:strings.LastIndexAny(in.o.Bin, `\/`)+1]
	for _, name := range []string{"predavka-report-windows-amd64.exe", "predavka-report.exe"} {
		src := dir + name
		if !in.sys.Exists(src) {
			continue
		}
		return in.file("měření pilotu (predavka-report.exe)", in.p("predavka-report.exe"), 0o755,
			func() ([]byte, error) { return in.sys.ReadFile(src) }, false), true
	}
	return step{}, false
}

// winPython finds an installed Python 3. The bare "python" of a fresh Windows 11 is only a link
// to the Store and fails, so the py launcher is tried first.
func (in *installer) winPython() ([]string, error) {
	for _, c := range [][]string{{"py", "-3"}, {"python"}} {
		if out, err := in.sys.Probe(c[0], append(c[1:], "--version")...); err == nil && strings.HasPrefix(out, "Python 3") {
			return c, nil
		}
	}
	return nil, errors.New("chybí Python 3; nainstaluj ho (winget install -e --id Python.Python.3.12, nebo z python.org se zaškrtnutým „py launcher“) a spusť instalaci znovu")
}

func (in *installer) winVenv() step {
	python := in.p("venv", "Scripts", "python.exe")
	return step{name: "hlas: Python prostředí s piper-tts", restarts: true,
		need: func() (bool, string, error) {
			if !in.sys.Exists(python) {
				return true, "chybí " + in.p("venv"), nil
			}
			if _, err := in.sys.Probe(python, "-c", "import piper"); err != nil {
				return true, "piper-tts není nainstalovaný", nil
			}
			return false, "", nil
		},
		apply: func() error {
			if !in.sys.Exists(python) {
				py, err := in.winPython()
				if err != nil {
					return err
				}
				if err := in.sys.Do(nil, py[0], append(py[1:], "-m", "venv", in.p("venv"))...); err != nil {
					return err
				}
			}
			return in.sys.Do(nil, python, "-m", "pip", "install", "--quiet", "piper-tts")
		}}
}

func (in *installer) winConfig() step {
	dst := in.p("config.yaml")
	return step{name: "konfigurace (jen když chybí)", restarts: true,
		need: func() (bool, string, error) {
			return !in.sys.Exists(dst), "vytvořím " + dst + " ze vzoru", nil
		},
		apply: func() error {
			return in.sys.WriteFile(dst, renderWinConfig(docs.ConfigExample, in.o), 0o644)
		}}
}

// renderWinConfig turns docs/config.example.yaml into the first config of a Windows machine.
// Paths use forward slashes: Windows, Go and Python accept them and YAML needs no escaping.
func renderWinConfig(example []byte, o options) []byte {
	prefix := strings.ReplaceAll(o.Prefix, `\`, "/")
	c := forwardLine.ReplaceAll(example, []byte(`${1}"`+o.Printer+`"`))
	c = dataLine.ReplaceAll(c, []byte(`${1}"/opt/predavka/predavka.db"`))
	c = voiceLine.ReplaceAll(c, []byte("${1}/opt/predavka/voices/"+o.Voice+".onnx"))
	// Without play_cmd the server plays through Windows itself (winmm), no player program needed.
	output := "play"
	if o.Audio == "none" {
		output = "none"
	}
	c = outputLine.ReplaceAll(c, []byte("${1}"+output))
	c = bytes.ReplaceAll(c, []byte("/opt/predavka/venv/bin/python"), []byte("/opt/predavka/venv/Scripts/python.exe"))
	return bytes.ReplaceAll(c, []byte("/opt/predavka"), []byte(prefix))
}

var hexValue = regexp.MustCompile(`0x[0-9a-fA-F]{8}`)

// winNoSleep keeps the box awake on mains power: a sleeping mini PC prints nothing.
func (in *installer) winNoSleep() step {
	// powercfg aliases; the texts of its output are translated, the numbers are not: the last two
	// hex values of a setting are the current AC and DC index.
	settings := []struct{ alias, change string }{{"STANDBYIDLE", "standby-timeout-ac"}, {"HIBERNATEIDLE", "hibernate-timeout-ac"}}
	var todo []string
	return step{name: "zákaz uspávání",
		need: func() (bool, string, error) {
			todo = nil
			for _, s := range settings {
				out, err := in.sys.Probe("powercfg", "/query", "SCHEME_CURRENT", "SUB_SLEEP", s.alias)
				hex := hexValue.FindAllString(out, -1)
				if err == nil && len(hex) >= 2 && strings.Trim(hex[len(hex)-2], "0x") == "" {
					continue
				}
				todo = append(todo, s.change)
			}
			return len(todo) > 0, "vypnu " + strings.Join(todo, ", "), nil
		},
		apply: func() error {
			for _, change := range todo {
				if err := in.sys.Do(nil, "powercfg", "/change", change, "0"); err != nil {
					return err
				}
			}
			return nil
		}}
}

// parseActiveHours reads "9-3" (from 9:00 to 3:00 next day). Windows allows at most 18 hours.
func parseActiveHours(s string) (start, end int, err error) {
	bad := fmt.Errorf("-active-hours %q: čekám OD-DO v celých hodinách, nejvýš 18 hodin (např. 9-3)", s)
	a, b, ok := strings.Cut(s, "-")
	if !ok {
		return 0, 0, bad
	}
	start, err1 := strconv.Atoi(a)
	end, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || start < 0 || start > 23 || end < 0 || end > 23 {
		return 0, 0, bad
	}
	if span := (end - start + 24) % 24; span == 0 || span > 18 {
		return 0, 0, bad
	}
	return start, end, nil
}

// winEdition tells Home from Pro. Home ignores update policies, Pro honours them.
func (in *installer) winEdition() string {
	if in.o.Edition != "auto" {
		return in.o.Edition
	}
	id := in.regRead(regEdition, "/v", "EditionID")["EditionID"]
	if id == "" || strings.HasPrefix(id, "Core") { // Core, CoreSingleLanguage, CoreN = Home
		return "home"
	}
	return "pro"
}

// winUpdates keeps Windows Update from restarting the machine during service. Both editions get
// the active hours of the Settings app; Pro also gets them as a policy, which the user cannot
// change by accident and which Windows does not adjust by itself.
func (in *installer) winUpdates() step {
	start, end, _ := parseActiveHours(in.o.ActiveHours)
	type value struct {
		key, name string
		want      int
	}
	var todo []value
	return step{name: fmt.Sprintf("aktualizace: bez restartu %d:00–%d:00", start, end),
		need: func() (bool, string, error) {
			want := []value{{regUpdateUX, "ActiveHoursStart", start}, {regUpdateUX, "ActiveHoursEnd", end}}
			edition := in.winEdition()
			if edition == "pro" {
				want = append(want, value{regUpdatePolicy, "SetActiveHours", 1},
					value{regUpdatePolicy, "ActiveHoursStart", start}, value{regUpdatePolicy, "ActiveHoursEnd", end})
			}
			todo = nil
			have := map[string]map[string]string{}
			for _, v := range want {
				if have[v.key] == nil {
					have[v.key] = in.regRead(v.key)
				}
				if n, ok := regDword(have[v.key][v.name]); !ok || n != v.want {
					todo = append(todo, v)
				}
			}
			return len(todo) > 0, "nastavím aktivní hodiny (edice " + edition + ")", nil
		},
		apply: func() error {
			for _, v := range todo {
				if err := in.sys.Do(nil, "reg", "add", v.key, "/v", v.name, "/t", "REG_DWORD", "/d", strconv.Itoa(v.want), "/f"); err != nil {
					return err
				}
			}
			return nil
		}}
}

// winFirewall lets the displays and the POS reach the server. Windows Firewall is on by default
// and a new network is "public", so the rules cover every profile.
func (in *installer) winFirewall() step {
	var closed []string
	rule := func(port string) string { return "Predavka " + port }
	return step{name: "firewall",
		need: func() (bool, string, error) {
			closed = nil
			p := in.ports()
			for _, port := range []string{p.web, p.printer} {
				port = strings.TrimPrefix(port, ":")
				if port == "" {
					continue
				}
				if _, err := in.sys.Probe("netsh", "advfirewall", "firewall", "show", "rule", "name="+rule(port)); err != nil {
					closed = append(closed, port)
				}
			}
			return len(closed) > 0, "povolím příchozí TCP " + strings.Join(closed, ", "), nil
		},
		apply: func() error {
			for _, port := range closed {
				if err := in.sys.Do(nil, "netsh", "advfirewall", "firewall", "add", "rule", "name="+rule(port),
					"dir=in", "action=allow", "protocol=TCP", "localport="+port, "profile=any"); err != nil {
					return err
				}
			}
			return nil
		}}
}

// --- starting the server ---

// winCommand is the server command line of the service.
func (in *installer) winCommand() string {
	return fmt.Sprintf(`"%s" %s`, in.p(winExe), in.winArgs())
}

func (in *installer) winArgs() string {
	return fmt.Sprintf(`-config "%s" -log "%s"`, in.p("config.yaml"), in.p("predavka.log"))
}

var scState = regexp.MustCompile(`(?m):\s+([1-7])\s+[A-Z_]+`)

// winServiceState returns the numeric state of the service (1 stopped, 4 running), 0 = no such service.
func (in *installer) winServiceState() int {
	out, err := in.sys.Probe("sc", "query", winService)
	if err != nil {
		return 0
	}
	if m := scState.FindStringSubmatch(out); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func (in *installer) winProcessRuns() bool {
	out, _ := in.sys.Probe("tasklist", "/FI", "IMAGENAME eq "+winExe, "/NH", "/FO", "CSV")
	return strings.Contains(strings.ToLower(out), winExe)
}

func (in *installer) winTaskExists() bool {
	_, err := in.sys.Probe("schtasks", "/Query", "/TN", winTask)
	return err == nil
}

// winStop stops the running server, however it was started.
func (in *installer) winStop() error {
	if st := in.winServiceState(); st != 0 && st != 1 {
		if err := in.sys.Do(nil, "sc", "stop", winService); err != nil {
			return err
		}
		for range 30 {
			if in.winServiceState() == 1 {
				break
			}
			in.sys.Sleep(time.Second)
		}
	}
	if in.winProcessRuns() {
		if err := in.sys.Do(nil, "taskkill", "/F", "/IM", winExe); err != nil {
			return err
		}
		in.sys.Sleep(time.Second)
	}
	return nil
}

// winCheck refuses a config the server would not start with, before anything is restarted.
func (in *installer) winCheck(server string) error {
	out, err := in.sys.Probe(server, "-check", "-config", in.p("config.yaml"))
	fmt.Fprintln(in.out, indent(out))
	if err != nil {
		return fmt.Errorf("kontrola konfigurace neprošla, server zůstává, jak byl; oprav %s (nebo zapni tiskárnu) a spusť instalaci znovu", in.p("config.yaml"))
	}
	return nil
}

func (in *installer) winStart() step {
	if in.o.Start == "task" {
		return in.winStartTask()
	}
	return in.winStartService()
}

// winStartService registers the server as a Windows service: it starts with the machine, without
// anybody logging on, and Windows restarts it when it fails.
func (in *installer) winStartService() step {
	return step{name: "služba Windows (" + winService + ")",
		need: func() (bool, string, error) {
			if in.restart {
				return true, "restart po změně", nil
			}
			qc, err := in.sys.Probe("sc", "qc", winService)
			switch {
			case err != nil:
				return true, "služba není založená", nil
			case !strings.Contains(qc, in.winCommand()) || !strings.Contains(qc, "AUTO_START"):
				return true, "služba má jiné nastavení", nil
			case in.winTaskExists():
				return true, "zruším úlohu po přihlášení (server teď běží jako služba)", nil
			case in.winServiceState() != 4:
				return true, "služba neběží", nil
			}
			return false, "", nil
		},
		apply: func() error {
			if err := in.winCheck(in.p(winExe)); err != nil {
				return err
			}
			if err := in.winStop(); err != nil {
				return err
			}
			if in.winTaskExists() {
				if err := in.sys.Do(nil, "schtasks", "/Delete", "/TN", winTask, "/F"); err != nil {
					return err
				}
			}
			verb := "config"
			if _, err := in.sys.Probe("sc", "qc", winService); err != nil {
				verb = "create"
			}
			for _, args := range [][]string{
				{verb, winService, "binPath=", in.winCommand(), "start=", "auto", "DisplayName=", "Predavka"},
				// Restart after a crash: twice at once, then every minute. The counter resets after a day.
				{"failure", winService, "reset=", "86400", "actions=", "restart/5000/restart/5000/restart/60000"},
				{"failureflag", winService, "1"},
				{"start", winService},
			} {
				if err := in.sys.Do(nil, "sc", args...); err != nil {
					return err
				}
			}
			return nil
		}}
}

// winStartTask starts the server when a user logs on (Task Scheduler). It then runs in that
// user's session, where sound output is certain; the machine needs automatic logon.
func (in *installer) winStartTask() step {
	xmlPath := in.p("predavka-task.xml")
	want := in.winTaskXML()
	return step{name: "úloha po přihlášení (" + winTask + ")",
		need: func() (bool, string, error) {
			if in.restart {
				return true, "restart po změně", nil
			}
			have, _ := in.sys.ReadFile(xmlPath)
			switch {
			case !in.winTaskExists():
				return true, "úloha není založená", nil
			case !bytes.Equal(have, want):
				return true, "úloha má jiné nastavení", nil
			case in.winServiceState() != 0:
				return true, "zruším službu (server se teď spouští po přihlášení)", nil
			case !in.winProcessRuns():
				return true, "server neběží", nil
			}
			return false, "", nil
		},
		apply: func() error {
			if err := in.winCheck(in.p(winExe)); err != nil {
				return err
			}
			if err := in.winStop(); err != nil {
				return err
			}
			if in.winServiceState() != 0 {
				if err := in.sys.Do(nil, "sc", "delete", winService); err != nil {
					return err
				}
			}
			// The logged-on user writes the database, the log and the backups here.
			if err := in.sys.Do(nil, "icacls", in.o.Prefix, "/grant", "*"+winUsersSID+":(OI)(CI)M", "/T", "/Q"); err != nil {
				return err
			}
			if err := in.sys.WriteFile(xmlPath, want, 0o644); err != nil {
				return err
			}
			if err := in.sys.Do(nil, "schtasks", "/Create", "/TN", winTask, "/XML", xmlPath, "/F"); err != nil {
				return err
			}
			return in.sys.Do(nil, "schtasks", "/Run", "/TN", winTask)
		}}
}

// winTaskXML is the Task Scheduler definition. schtasks /Create cannot set "restart on failure" or
// lift the default three-day run limit from the command line, so the task is imported as XML.
func (in *installer) winTaskXML() []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	doc := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Predavka: kitchen display server</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <GroupId>` + winUsersSID + `</GroupId>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(in.p(winExe)) + `</Command>
      <Arguments>` + esc(in.winArgs()) + `</Arguments>
      <WorkingDirectory>` + esc(in.o.Prefix) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
	// Task Scheduler reads UTF-16 with a byte order mark.
	units := utf16.Encode([]rune(strings.ReplaceAll(doc, "\n", "\r\n")))
	out := make([]byte, 2, 2+2*len(units))
	out[0], out[1] = 0xFF, 0xFE
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}
