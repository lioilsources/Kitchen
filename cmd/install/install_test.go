package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lioilsources/Kitchen/docs"
	"github.com/lioilsources/Kitchen/internal/config"
)

// machine is a fake Ubuntu box: it remembers what the installer did to it and records every change.
type machine struct {
	euid      int
	files     map[string][]byte
	dirs      map[string]bool
	owner     map[string]string
	pkgs      map[string]bool
	users     map[string]string // account → groups
	host      string
	tz        string
	units     map[string]string // unit → "enabled" | "masked"
	active    map[string]bool
	piper     bool   // piper-tts importable in the venv
	ufw       string // `ufw status` output; "" = ufw is not installed
	checkFail bool
	changes   []string
}

func newMachine() *machine {
	return &machine{
		files: map[string][]byte{
			"/mnt/usb/predavka-server-linux-amd64": []byte("server v1"),
			"/etc/hosts":                           []byte("127.0.0.1 localhost\n127.0.1.1 ubuntu\n"),
			snapConfPath:                           []byte("[stream]\nsource = pipe:///tmp/snapfifo?name=default\n"),
		},
		dirs: map[string]bool{}, owner: map[string]string{}, pkgs: map[string]bool{"ca-certificates": true},
		users: map[string]string{}, host: "ubuntu", tz: "Etc/UTC", units: map[string]string{}, active: map[string]bool{},
	}
}

func (m *machine) note(format string, a ...string) {
	m.changes = append(m.changes, strings.TrimSpace(format+" "+strings.Join(a, " ")))
}

func (m *machine) Euid() int { return m.euid }

func (m *machine) Probe(name string, args ...string) (string, error) {
	fail := errors.New("exit status 1")
	switch {
	case name == "dpkg-query":
		if m.pkgs[args[len(args)-1]] {
			return "installed", nil
		}
		return "", fail
	case name == "hostname":
		return m.host, nil
	case name == "timedatectl":
		return m.tz, nil
	case name == "id" && args[0] == "-u":
		if _, ok := m.users[args[1]]; ok {
			return "999", nil
		}
		return "no such user", fail
	case name == "id" && args[0] == "-nG":
		return m.users[args[1]], nil
	case name == "stat":
		return m.owner[args[len(args)-1]], nil
	case name == "systemctl" && args[0] == "is-enabled":
		if s := m.units[args[1]]; s != "" {
			return s, nil
		}
		return "disabled", fail
	case name == "systemctl" && args[0] == "is-active":
		if m.active[args[1]] {
			return "active", nil
		}
		return "inactive", fail
	case name == "ufw":
		if m.ufw == "" {
			return "", errors.New("executable file not found")
		}
		return m.ufw, nil
	case strings.HasSuffix(name, "/venv/bin/python"):
		if m.piper {
			return "", nil
		}
		return "ModuleNotFoundError", fail
	case name == "runuser" && args[1] == user && strings.Contains(strings.Join(args, " "), "predavka-server -check"):
		if m.checkFail {
			return "CHYBA tiskárna     neodpovídá", fail
		}
		return "Konfigurace je v pořádku.", nil
	}
	return "", errors.New("unexpected probe: " + name + " " + strings.Join(args, " "))
}

func (m *machine) Do(_ []string, name string, args ...string) error {
	m.note(name, args...)
	switch {
	case name == "apt-get" && args[0] == "install":
		for _, a := range args[1:] {
			if !strings.HasPrefix(a, "-") {
				m.pkgs[a] = true
				if a == "snapserver" {
					m.users["snapserver"] = "snapserver"
				}
			}
		}
	case name == "hostnamectl":
		m.host = args[1]
	case name == "timedatectl":
		m.tz = args[1]
	case name == "useradd":
		m.users[args[len(args)-1]] = "predavka audio"
	case name == "usermod":
		m.users[args[2]] += " " + args[1]
	case name == "chown":
		m.owner[args[1]] = strings.SplitN(args[0], ":", 2)[0]
	case name == "python3":
		m.files[args[2]+"/bin/python"] = []byte("python")
	case strings.HasSuffix(name, "/venv/bin/pip"):
		m.piper = true
	case name == "systemd-tmpfiles":
		m.files[snapFIFO] = nil
	case name == "systemctl" && args[0] == "mask":
		for _, u := range args[1:] {
			m.units[u] = "masked"
		}
	case name == "systemctl" && args[0] == "enable":
		m.units[args[1]] = "enabled"
	case name == "systemctl" && args[0] == "restart":
		m.active[args[1]] = true
	case name == "ufw":
		m.ufw += "\n" + args[1] + " ALLOW Anywhere"
	}
	return nil
}

func (m *machine) Exists(p string) bool {
	_, ok := m.files[p]
	return ok || m.dirs[p]
}

func (m *machine) ReadFile(p string) ([]byte, error) {
	if b, ok := m.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}

func (m *machine) WriteFile(p string, data []byte, _ os.FileMode) error {
	m.note("write", p)
	m.files[p] = append([]byte(nil), data...)
	return nil
}

func (m *machine) MkdirAll(p string, _ os.FileMode) error {
	if !m.dirs[p] {
		m.note("mkdir", p)
		m.dirs[p] = true
	}
	return nil
}

func (m *machine) Download(url, p string) error {
	m.note("download", url)
	m.files[p] = []byte("voice")
	return nil
}

func (m *machine) Healthy(string) bool { return m.active["predavka"] }
func (m *machine) Sleep(time.Duration) {}

func install(t *testing.T, m *machine, o options) (string, error) {
	t.Helper()
	if o.Bin == "" {
		o.Bin = "/mnt/usb/predavka-server-linux-amd64"
	}
	if o.Prefix == "" {
		o.Prefix = "/opt/predavka"
	}
	if o.Audio == "" {
		o.Audio = "play"
	}
	if o.Voice == "" {
		o.Voice = "cs_CZ-jirka-medium"
	}
	var out bytes.Buffer
	m.changes = nil
	err := (&installer{o: o, sys: m, out: &out}).run()
	return out.String(), err
}

func TestInstallIsIdempotent(t *testing.T) {
	for _, audio := range []string{"play", "snapcast"} {
		t.Run(audio, func(t *testing.T) {
			m := newMachine()
			o := options{Hostname: "predavka", Timezone: "Europe/Prague", Audio: audio}
			out, err := install(t, m, o)
			if err != nil {
				t.Fatalf("first run: %v\n%s", err, out)
			}
			if len(m.changes) == 0 || !m.active["predavka"] || m.units["predavka"] != "enabled" {
				t.Fatalf("first run did not install the service: %v", m.changes)
			}
			if m.host != "predavka" || !bytes.Contains(m.files["/etc/hosts"], []byte("127.0.1.1 predavka")) {
				t.Errorf("host name not set: %q, hosts:\n%s", m.host, m.files["/etc/hosts"])
			}
			if m.tz != "Europe/Prague" {
				t.Errorf("time zone = %q", m.tz)
			}
			if !m.pkgs["avahi-daemon"] {
				t.Error("avahi-daemon (predavka.local) not installed")
			}
			if string(m.files["/opt/predavka/predavka-server"]) != "server v1" {
				t.Error("server binary not installed")
			}
			if audio == "snapcast" {
				if !bytes.Contains(m.files[snapConfPath], []byte("pipe://"+snapFIFO)) {
					t.Errorf("snapserver.conf:\n%s", m.files[snapConfPath])
				}
				if !bytes.Contains(m.files[snapConfPath+".orig"], []byte("name=default")) {
					t.Error("original snapserver.conf was not kept")
				}
			}
			out, err = install(t, m, o)
			if err != nil {
				t.Fatalf("second run: %v\n%s", err, out)
			}
			if len(m.changes) != 0 {
				t.Errorf("second run changed the machine: %v\n%s", m.changes, out)
			}
		})
	}
}

func TestExistingConfigIsKept(t *testing.T) {
	m := newMachine()
	mine := []byte("listen: \":8088\"\n# moje menu\n")
	m.files["/opt/predavka/config.yaml"] = mine
	if out, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !bytes.Equal(m.files["/opt/predavka/config.yaml"], mine) {
		t.Errorf("config.yaml was overwritten:\n%s", m.files["/opt/predavka/config.yaml"])
	}
}

func TestUpgradeReplacesBinaryAndRestarts(t *testing.T) {
	m := newMachine()
	if _, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatal(err)
	}
	m.files["/mnt/usb/predavka-server-linux-amd64"] = []byte("server v2")
	if out, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := []string{"write /opt/predavka/predavka-server", "systemctl enable predavka", "systemctl restart predavka"}
	if strings.Join(m.changes, "|") != strings.Join(want, "|") {
		t.Errorf("upgrade changes = %v, want %v", m.changes, want)
	}
	if string(m.files["/opt/predavka/predavka-server"]) != "server v2" {
		t.Error("binary not replaced")
	}
}

// The report tool is optional: installed when it lies next to the server binary, and never a reason to restart.
func TestReportToolIsInstalledWhenPresent(t *testing.T) {
	m := newMachine()
	if _, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatal(err)
	}
	if m.Exists("/opt/predavka/predavka-report") {
		t.Fatal("report tool installed although it was not supplied")
	}
	m.files["/mnt/usb/predavka-report-linux-amd64"] = []byte("report v1")
	if out, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := []string{"write /opt/predavka/predavka-report"}; strings.Join(m.changes, "|") != strings.Join(want, "|") {
		t.Errorf("changes = %v, want %v", m.changes, want)
	}
	if string(m.files["/opt/predavka/predavka-report"]) != "report v1" {
		t.Error("report tool not installed")
	}
	if _, err := install(t, m, options{Hostname: "predavka"}); err != nil || len(m.changes) != 0 {
		t.Errorf("third run: err=%v changes=%v", err, m.changes)
	}
}

func TestBrokenConfigDoesNotRestart(t *testing.T) {
	m := newMachine()
	m.checkFail = true
	out, err := install(t, m, options{Hostname: "predavka"})
	if err == nil {
		t.Fatalf("expected an error\n%s", out)
	}
	for _, c := range m.changes {
		if c == "systemctl restart predavka" {
			t.Error("service restarted although the config check failed")
		}
	}
	if !strings.Contains(out, "CHYBA tiskárna") {
		t.Errorf("check output not shown:\n%s", out)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	m := newMachine()
	m.euid = 1000
	out, err := install(t, m, options{Hostname: "predavka", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.changes) != 0 {
		t.Errorf("dry run changed the machine: %v", m.changes)
	}
	if !strings.Contains(out, "ZMĚNIL BYCH") {
		t.Errorf("dry run shows no plan:\n%s", out)
	}
	t.Log("\n" + out)
}

func TestNeedsRoot(t *testing.T) {
	m := newMachine()
	m.euid = 1000
	if _, err := install(t, m, options{}); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("err = %v, want a hint to use sudo", err)
	}
}

func TestFirewallOpensPortsOnlyWhenActive(t *testing.T) {
	m := newMachine()
	m.ufw = "Status: active\n22/tcp ALLOW Anywhere"
	if out, err := install(t, m, options{Hostname: "predavka"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(m.ufw, "8080/tcp") || !strings.Contains(m.ufw, "9100/tcp") {
		t.Errorf("ufw rules:\n%s", m.ufw)
	}
}

// The first config must be one the server accepts, for every audio mode.
func TestRenderedConfigLoads(t *testing.T) {
	for _, audio := range []string{"play", "snapcast", "none"} {
		o := options{Prefix: "/opt/predavka", Audio: audio, Voice: "cs_CZ-jirka-medium", Printer: "printer.example:9100"}
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, renderConfig(docs.ConfigExample, o), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatalf("%s: %v", audio, err)
		}
		wantOut := map[string]string{"play": "play", "snapcast": "snapfifo", "none": "none"}[audio]
		if cfg.TTS.Output != wantOut || cfg.TTS.SnapFIFO != snapFIFO || cfg.EscPOS.Forward != "printer.example:9100" {
			t.Errorf("%s: output=%q fifo=%q forward=%q", audio, cfg.TTS.Output, cfg.TTS.SnapFIFO, cfg.EscPOS.Forward)
		}
		if cfg.TTS.PiperModel != "/opt/predavka/voices/cs_CZ-jirka-medium.onnx" || cfg.Listen != ":8080" {
			t.Errorf("%s: model=%q listen=%q", audio, cfg.TTS.PiperModel, cfg.Listen)
		}
		if cfg.DataFile != "/opt/predavka/predavka.db" {
			t.Errorf("%s: data_file=%q, want an absolute path (the check and the service must agree)", audio, cfg.DataFile)
		}
	}
	// Without -printer the box only reads bons; nothing may point at a placeholder address.
	c := renderConfig(docs.ConfigExample, options{Prefix: "/opt/predavka", Audio: "play", Voice: "cs_CZ-jirka-medium"})
	if bytes.Contains(c, []byte("<printer-ip>")) && !bytes.Contains(c, []byte(`forward: ""`)) {
		t.Error("placeholder printer address left in the config")
	}
}

func TestVoiceURL(t *testing.T) {
	u, err := voiceURL("cs_CZ-jirka-medium", "cs_CZ-jirka-medium.onnx")
	want := "https://huggingface.co/rhasspy/piper-voices/resolve/main/cs/cs_CZ/jirka/medium/cs_CZ-jirka-medium.onnx"
	if err != nil || u != want {
		t.Errorf("url = %q, %v", u, err)
	}
	if _, err := voiceURL("jirka", "x"); err == nil {
		t.Error("malformed voice id accepted")
	}
}
