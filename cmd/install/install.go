package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/lioilsources/Kitchen/deploy"
	"github.com/lioilsources/Kitchen/docs"
	"gopkg.in/yaml.v3"
)

type options struct {
	Bin      string
	Prefix   string
	Hostname string
	Timezone string
	Audio    string
	Voice    string
	Printer  string
	DryRun   bool

	// Windows only (see windows.go).
	Windows     bool
	Start       string // service | task
	Edition     string // auto | home | pro
	ActiveHours string // "9-3"; empty = leave Windows Update alone
	Restart     bool   // restart the server even when no file changed (after editing the config)
}

const (
	user     = "predavka"
	unitPath = "/etc/systemd/system/predavka.service"
	// The Snapcast pipe lives under /run so it does not depend on /tmp cleaning or PrivateTmp.
	snapFIFO      = "/run/predavka/snapfifo"
	tmpfilesPath  = "/etc/tmpfiles.d/predavka.conf"
	snapConfPath  = "/etc/snapserver.conf"
	snapClientDef = "/etc/default/snapclient"
)

// system is the machine the installer works on; tests swap in a fake that records every change.
type system interface {
	Euid() int
	// Probe runs a read-only command and returns its trimmed output.
	Probe(name string, args ...string) (string, error)
	// Do runs a command that changes the machine.
	Do(env []string, name string, args ...string) error
	Exists(path string) bool
	ReadFile(path string) ([]byte, error)
	// WriteFile replaces the file atomically (a running binary can be replaced this way).
	WriteFile(path string, data []byte, perm os.FileMode) error
	MkdirAll(path string, perm os.FileMode) error
	Download(url, path string) error
	// Healthy reports whether GET url answers 200.
	Healthy(url string) bool
	Sleep(d time.Duration)
}

// step is one idempotent piece of the installation.
type step struct {
	name string
	// need reports whether the machine differs from the wanted state, and why.
	need func() (bool, string, error)
	// apply brings the machine to the wanted state.
	apply func() error
	// restarts marks steps whose change the running server only picks up after a restart.
	restarts bool
}

type installer struct {
	o       options
	sys     system
	out     io.Writer
	restart bool // something the running server uses has changed
	reboot  bool // Windows: the machine must be restarted (new name)
	changed int
}

func (in *installer) p(elem ...string) string {
	if in.o.Windows {
		return wp(append([]string{in.o.Prefix}, elem...)...)
	}
	return path.Join(append([]string{in.o.Prefix}, elem...)...)
}

func (in *installer) run() error {
	if in.o.Windows {
		in.o.unquote()
	}
	o := in.o
	steps := in.steps
	if o.Windows {
		if err := in.winValidate(); err != nil {
			return err
		}
		// "net session" succeeds only in an elevated (administrator) console.
		if _, err := in.sys.Probe("net", "session"); err != nil && !o.DryRun {
			return errors.New("instalace mění systém: spusť ji v příkazovém řádku otevřeném „jako správce“ (nebo s -dry-run jen pro náhled)")
		}
		steps, in.restart = in.winSteps, o.Restart
	} else {
		switch o.Audio {
		case "play", "snapcast", "none":
		default:
			return fmt.Errorf("-audio %q neznám (play, snapcast, none)", o.Audio)
		}
		if !o.DryRun && in.sys.Euid() != 0 {
			return errors.New("instalace mění systém, spusť ji přes sudo (nebo s -dry-run jen pro náhled)")
		}
	}
	if _, err := in.sys.ReadFile(o.Bin); err != nil {
		return fmt.Errorf("nenašel jsem predavka-server (%s): zkopíruj ho vedle instalátoru nebo zadej -bin", o.Bin)
	}
	if o.DryRun {
		fmt.Fprintln(in.out, "Náhled (-dry-run): nic se nemění.")
	}
	for _, s := range steps() {
		need, why, err := s.need()
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		if need && s.restarts {
			in.restart = true
		}
		switch {
		case !need:
			fmt.Fprintf(in.out, "  v pořádku  %s\n", s.name)
		case o.DryRun:
			in.changed++
			fmt.Fprintf(in.out, "  ZMĚNIL BYCH %s: %s\n", s.name, why)
		default:
			fmt.Fprintf(in.out, "  měním      %s: %s\n", s.name, why)
			if err := s.apply(); err != nil {
				return fmt.Errorf("%s: %w", s.name, err)
			}
			in.changed++
		}
	}
	if o.DryRun {
		fmt.Fprintf(in.out, "Kroků ke změně: %d.\n", in.changed)
		return nil
	}
	if err := in.verify(); err != nil {
		return err
	}
	if o.Windows {
		in.winDone()
		return nil
	}
	host := o.Hostname
	if host == "" {
		host, _ = in.sys.Probe("hostname")
	}
	fmt.Fprintf(in.out, "\nHotovo (změněno kroků: %d).\n", in.changed)
	fmt.Fprintf(in.out, "  Displeje:      http://%s.local%s\n", host, in.ports().web)
	fmt.Fprintf(in.out, "  Konfigurace:   %s (menu, stanice, tiskárna), po úpravě: sudo systemctl restart predavka\n", in.p("config.yaml"))
	fmt.Fprintf(in.out, "  Kontrola:      cd %s && sudo -u %s ./predavka-server -check -config config.yaml\n", in.o.Prefix, user)
	fmt.Fprintln(in.out, "  Log:           journalctl -u predavka -f")
	return nil
}

func (in *installer) steps() []step {
	s := []step{in.packages()}
	if in.o.Hostname != "" {
		s = append(s, in.hostname())
	}
	if in.o.Timezone != "" {
		s = append(s, in.timezone())
	}
	s = append(s, in.account(), in.dirs(), in.binary())
	if st, ok := in.reportTool(); ok {
		s = append(s, st)
	}
	s = append(s, in.piperd(), in.venv(), in.voice(), in.config())
	if in.o.Audio == "snapcast" {
		s = append(s, in.snapcast())
	}
	return append(s, in.unit(), in.noSleep(), in.firewall(), in.service())
}

// --- steps ---

func (in *installer) packages() step {
	want := []string{"avahi-daemon", "python3-venv", "alsa-utils", "ca-certificates"}
	if in.o.Audio == "snapcast" {
		want = append(want, "snapserver", "snapclient")
	}
	var missing []string
	return step{name: "balíčky systému",
		need: func() (bool, string, error) {
			missing = nil
			for _, pkg := range want {
				if out, _ := in.sys.Probe("dpkg-query", "-W", "-f=${db:Status-Status}", pkg); out != "installed" {
					missing = append(missing, pkg)
				}
			}
			return len(missing) > 0, "chybí " + strings.Join(missing, ", "), nil
		},
		apply: func() error {
			env := []string{"DEBIAN_FRONTEND=noninteractive"}
			if err := in.sys.Do(env, "apt-get", "update", "-q"); err != nil {
				return err
			}
			return in.sys.Do(env, "apt-get", append([]string{"install", "-y", "-q", "--no-install-recommends"}, missing...)...)
		}}
}

var hostsLine = regexp.MustCompile(`(?m)^127\.0\.1\.1\s.*$`)

// hostname makes the machine answer to <name>.local (avahi publishes the host name over mDNS).
func (in *installer) hostname() step {
	want := in.o.Hostname
	entry := "127.0.1.1 " + want
	return step{name: "jméno stroje (" + want + ".local)",
		need: func() (bool, string, error) {
			if want == "" {
				return false, "", nil
			}
			cur, _ := in.sys.Probe("hostname")
			hosts, _ := in.sys.ReadFile("/etc/hosts")
			if cur == want && bytes.Contains(hosts, []byte(entry)) {
				return false, "", nil
			}
			return true, fmt.Sprintf("teď %q", cur), nil
		},
		apply: func() error {
			if cur, _ := in.sys.Probe("hostname"); cur != want {
				if err := in.sys.Do(nil, "hostnamectl", "set-hostname", want); err != nil {
					return err
				}
			}
			hosts, _ := in.sys.ReadFile("/etc/hosts")
			if bytes.Contains(hosts, []byte(entry)) {
				return nil
			}
			if hostsLine.Match(hosts) {
				hosts = hostsLine.ReplaceAll(hosts, []byte(entry))
			} else {
				hosts = append(bytes.TrimRight(hosts, "\n"), []byte("\n"+entry+"\n")...)
			}
			return in.sys.WriteFile("/etc/hosts", hosts, 0o644)
		}}
}

// timezone sets the local time zone: reports split days by local time and a fresh server install runs in UTC.
func (in *installer) timezone() step {
	want := in.o.Timezone
	return step{name: "časové pásmo (" + want + ")",
		need: func() (bool, string, error) {
			if want == "" {
				return false, "", nil
			}
			cur, _ := in.sys.Probe("timedatectl", "show", "-p", "Timezone", "--value")
			return cur != want, fmt.Sprintf("teď %q", cur), nil
		},
		apply: func() error { return in.sys.Do(nil, "timedatectl", "set-timezone", want) }}
}

func (in *installer) account() step {
	return step{name: "účet služby (" + user + ")",
		need: func() (bool, string, error) {
			if _, err := in.sys.Probe("id", "-u", user); err != nil {
				return true, "účet neexistuje", nil
			}
			groups, _ := in.sys.Probe("id", "-nG", user)
			if !hasWord(groups, "audio") {
				return true, "účet není ve skupině audio", nil
			}
			return false, "", nil
		},
		apply: func() error {
			if _, err := in.sys.Probe("id", "-u", user); err != nil {
				return in.sys.Do(nil, "useradd", "--system", "--user-group", "--groups", "audio",
					"--home-dir", in.o.Prefix, "--no-create-home", "--shell", "/usr/sbin/nologin", user)
			}
			return in.sys.Do(nil, "usermod", "-aG", "audio", user)
		}}
}

func (in *installer) dirs() step {
	dirs := []string{in.o.Prefix, in.p("voices")}
	return step{name: "adresář " + in.o.Prefix,
		need: func() (bool, string, error) {
			for _, d := range dirs {
				if !in.sys.Exists(d) {
					return true, d + " neexistuje", nil
				}
			}
			// The event log is written next to the config, so the service account owns the directory.
			if owner, _ := in.sys.Probe("stat", "-c", "%U", in.o.Prefix); owner != user {
				return true, "vlastníkem má být " + user, nil
			}
			return false, "", nil
		},
		apply: func() error {
			for _, d := range dirs {
				if err := in.sys.MkdirAll(d, 0o755); err != nil {
					return err
				}
			}
			return in.sys.Do(nil, "chown", user+":"+user, in.o.Prefix)
		}}
}

func (in *installer) binary() step {
	dst := in.p("predavka-server")
	return in.file("server (predavka-server)", dst, 0o755, func() ([]byte, error) { return in.sys.ReadFile(in.o.Bin) }, true)
}

// reportTool installs the pilot report tool (tools/report) when it was copied next to the server binary.
// It is optional: the service does not need it.
func (in *installer) reportTool() (step, bool) {
	dir := path.Dir(in.o.Bin)
	for _, name := range []string{"predavka-report-linux-amd64", "predavka-report"} {
		src := path.Join(dir, name)
		if !in.sys.Exists(src) {
			continue
		}
		return in.file("měření pilotu (predavka-report)", in.p("predavka-report"), 0o755,
			func() ([]byte, error) { return in.sys.ReadFile(src) }, false), true
	}
	return step{}, false
}

func (in *installer) piperd() step {
	return in.file("piperd.py", in.p("piperd.py"), 0o644, func() ([]byte, error) { return deploy.FS.ReadFile("piperd.py") }, true)
}

// file installs content at dst when it differs.
func (in *installer) file(name, dst string, perm os.FileMode, content func() ([]byte, error), restarts bool) step {
	var want []byte
	return step{name: name, restarts: restarts,
		need: func() (bool, string, error) {
			var err error
			if want, err = content(); err != nil {
				return false, "", err
			}
			have, err := in.sys.ReadFile(dst)
			if err != nil {
				return true, "chybí " + dst, nil
			}
			if sha256.Sum256(have) != sha256.Sum256(want) {
				return true, "jiná verze v " + dst, nil
			}
			return false, "", nil
		},
		apply: func() error { return in.sys.WriteFile(dst, want, perm) }}
}

func (in *installer) venv() step {
	python := in.p("venv", "bin", "python")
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
				if err := in.sys.Do(nil, "python3", "-m", "venv", in.p("venv")); err != nil {
					return err
				}
			}
			return in.sys.Do(nil, in.p("venv", "bin", "pip"), "install", "--quiet", "piper-tts")
		}}
}

// voiceURL maps a Piper voice id (cs_CZ-jirka-medium) to its download address.
func voiceURL(voice, file string) (string, error) {
	parts := strings.Split(voice, "-")
	if len(parts) != 3 || !strings.Contains(parts[0], "_") {
		return "", fmt.Errorf("hlas %q nemá tvar jazyk_ZEMĚ-jméno-kvalita (např. cs_CZ-jirka-medium)", voice)
	}
	lang := strings.SplitN(parts[0], "_", 2)[0]
	return fmt.Sprintf("https://huggingface.co/rhasspy/piper-voices/resolve/main/%s/%s/%s/%s/%s", lang, parts[0], parts[1], parts[2], file), nil
}

func (in *installer) voice() step {
	files := []string{in.o.Voice + ".onnx", in.o.Voice + ".onnx.json"}
	return step{name: "hlas: model " + in.o.Voice, restarts: true,
		need: func() (bool, string, error) {
			if _, err := voiceURL(in.o.Voice, files[0]); err != nil {
				return false, "", err
			}
			for _, f := range files {
				if !in.sys.Exists(in.p("voices", f)) {
					return true, "chybí " + f + " (stáhne se, 63 MB)", nil
				}
			}
			return false, "", nil
		},
		apply: func() error {
			for _, f := range files {
				if in.sys.Exists(in.p("voices", f)) {
					continue
				}
				u, _ := voiceURL(in.o.Voice, f)
				if err := in.sys.Download(u, in.p("voices", f)); err != nil {
					return fmt.Errorf("stažení %s: %w (bez internetu zkopíruj soubor do %s ručně)", f, err, in.p("voices"))
				}
			}
			return nil
		}}
}

func (in *installer) config() step {
	dst := in.p("config.yaml")
	return step{name: "konfigurace (jen když chybí)", restarts: true,
		need: func() (bool, string, error) {
			return !in.sys.Exists(dst), "vytvořím " + dst + " ze vzoru", nil
		},
		apply: func() error {
			return in.sys.WriteFile(dst, renderConfig(docs.ConfigExample, in.o), 0o644)
		}}
}

var (
	forwardLine = regexp.MustCompile(`(?m)^(\s*forward:\s*)"[^"]*"`)
	outputLine  = regexp.MustCompile(`(?m)^(\s*output:\s*)snapfifo\b`)
	fifoLine    = regexp.MustCompile(`(?m)^(\s*snap_fifo:\s*)\S+`)
	dataLine    = regexp.MustCompile(`(?m)^(data_file:\s*)"[^"]*"`)
	voiceLine   = regexp.MustCompile(`(?m)^(\s*piper_model:\s*)\S+`)
)

// renderConfig turns docs/config.example.yaml into the first config of this machine.
func renderConfig(example []byte, o options) []byte {
	c := forwardLine.ReplaceAll(example, []byte(`${1}"`+o.Printer+`"`))
	c = fifoLine.ReplaceAll(c, []byte("${1}"+snapFIFO))
	c = dataLine.ReplaceAll(c, []byte(`${1}"/opt/predavka/predavka.db"`))
	c = voiceLine.ReplaceAll(c, []byte("${1}/opt/predavka/voices/"+o.Voice+".onnx"))
	switch o.Audio {
	case "play":
		c = outputLine.ReplaceAll(c, []byte("${1}play"))
	case "none":
		c = outputLine.ReplaceAll(c, []byte("${1}none"))
	}
	if o.Prefix != "/opt/predavka" {
		c = bytes.ReplaceAll(c, []byte("/opt/predavka"), []byte(o.Prefix))
	}
	return c
}

func snapserverConf() []byte {
	return []byte("# Předávka: jeden stream s hlasem pro všechny reproduktory (viz deploy/snapcast.md).\n" +
		"[stream]\n" +
		"source = pipe://" + snapFIFO + "?name=predavka&sampleformat=22050:16:1&mode=read\n" +
		"buffer = 400\n\n" +
		"[http]\nenabled = true\n")
}

// snapcast prepares the pipe, the server stream and a client on this machine.
func (in *installer) snapcast() step {
	tmpfiles := []byte("d /run/predavka 0755 " + user + " " + user + " -\np " + snapFIFO + " 0660 " + user + " audio -\n")
	client := []byte("# Předávka: reproduktor připojený přímo k tomuto stroji.\nSNAPCLIENT_OPTS=\"--host 127.0.0.1\"\n")
	files := []struct {
		path string
		data []byte
	}{{tmpfilesPath, tmpfiles}, {snapConfPath, snapserverConf()}, {snapClientDef, client}}
	return step{name: "Snapcast (roura, stream, místní reproduktor)", restarts: true,
		need: func() (bool, string, error) {
			for _, f := range files {
				if have, err := in.sys.ReadFile(f.path); err != nil || !bytes.Equal(have, f.data) {
					return true, "nastavím " + f.path, nil
				}
			}
			if !in.sys.Exists(snapFIFO) {
				return true, "chybí roura " + snapFIFO, nil
			}
			return false, "", nil
		},
		apply: func() error {
			// Keep the distribution's snapserver.conf once, so the change can be undone.
			if orig, err := in.sys.ReadFile(snapConfPath); err == nil && !bytes.Equal(orig, snapserverConf()) && !in.sys.Exists(snapConfPath+".orig") {
				if err := in.sys.WriteFile(snapConfPath+".orig", orig, 0o644); err != nil {
					return err
				}
			}
			for _, f := range files {
				if err := in.sys.WriteFile(f.path, f.data, 0o644); err != nil {
					return err
				}
			}
			// snapserver reads the pipe through the audio group; its account name depends on the package version.
			for _, account := range []string{"snapserver", "_snapserver"} {
				if _, err := in.sys.Probe("id", "-u", account); err == nil {
					if err := in.sys.Do(nil, "usermod", "-aG", "audio", account); err != nil {
						return err
					}
				}
			}
			if err := in.sys.Do(nil, "systemd-tmpfiles", "--create", tmpfilesPath); err != nil {
				return err
			}
			for _, svc := range []string{"snapserver", "snapclient"} {
				if err := in.sys.Do(nil, "systemctl", "enable", svc); err != nil {
					return err
				}
				if err := in.sys.Do(nil, "systemctl", "restart", svc); err != nil {
					return err
				}
			}
			return nil
		}}
}

func (in *installer) unit() step {
	content := func() ([]byte, error) {
		u, err := deploy.FS.ReadFile("predavka.service")
		if err != nil {
			return nil, err
		}
		if in.o.Prefix != "/opt/predavka" {
			u = bytes.ReplaceAll(u, []byte("/opt/predavka"), []byte(in.o.Prefix))
		}
		return u, nil
	}
	s := in.file("služba systemd", unitPath, 0o644, content, true)
	write := s.apply
	s.apply = func() error {
		if err := write(); err != nil {
			return err
		}
		return in.sys.Do(nil, "systemctl", "daemon-reload")
	}
	return s
}

// noSleep keeps the box awake: a suspended mini PC prints nothing.
func (in *installer) noSleep() step {
	targets := []string{"sleep.target", "suspend.target", "hibernate.target", "hybrid-sleep.target"}
	return step{name: "zákaz uspávání",
		need: func() (bool, string, error) {
			for _, t := range targets {
				if out, _ := in.sys.Probe("systemctl", "is-enabled", t); out != "masked" {
					return true, t + " není zakázaný", nil
				}
			}
			return false, "", nil
		},
		apply: func() error { return in.sys.Do(nil, "systemctl", append([]string{"mask"}, targets...)...) }}
}

type ports struct{ web, printer string } // ":8080", ":9100"

// ports reads the listen addresses from the installed config (defaults when it cannot be read).
func (in *installer) ports() ports {
	p := ports{":8080", ":9100"}
	b, err := in.sys.ReadFile(in.p("config.yaml"))
	if err != nil {
		b = renderConfig(docs.ConfigExample, in.o)
	}
	var c struct {
		Listen string `yaml:"listen"`
		EscPOS struct {
			Enabled bool   `yaml:"enabled"`
			Listen  string `yaml:"listen"`
		} `yaml:"escpos"`
	}
	if yaml.Unmarshal(b, &c) != nil {
		return p
	}
	if _, port, err := net.SplitHostPort(c.Listen); err == nil {
		p.web = ":" + port
	}
	if _, port, err := net.SplitHostPort(c.EscPOS.Listen); err == nil {
		p.printer = ":" + port
	}
	if !c.EscPOS.Enabled {
		p.printer = ""
	}
	return p
}

// firewall opens the display and printer ports when ufw is switched on (Ubuntu ships it off).
func (in *installer) firewall() step {
	var closed []string
	return step{name: "firewall (ufw)",
		need: func() (bool, string, error) {
			closed = nil
			status, err := in.sys.Probe("ufw", "status")
			if err != nil || !strings.Contains(status, "Status: active") {
				return false, "", nil
			}
			p := in.ports()
			for _, port := range []string{p.web, p.printer} {
				if port == "" {
					continue
				}
				if rule := strings.TrimPrefix(port, ":") + "/tcp"; !strings.Contains(status, rule) {
					closed = append(closed, rule)
				}
			}
			return len(closed) > 0, "povolím " + strings.Join(closed, ", "), nil
		},
		apply: func() error {
			for _, rule := range closed {
				if err := in.sys.Do(nil, "ufw", "allow", rule); err != nil {
					return err
				}
			}
			return nil
		}}
}

func (in *installer) service() step {
	return step{name: "spuštění služby",
		need: func() (bool, string, error) {
			if in.restart {
				return true, "restart po změně", nil
			}
			if out, _ := in.sys.Probe("systemctl", "is-enabled", "predavka"); out != "enabled" {
				return true, "služba se nespouští po startu", nil
			}
			if out, _ := in.sys.Probe("systemctl", "is-active", "predavka"); out != "active" {
				return true, "služba neběží", nil
			}
			return false, "", nil
		},
		apply: func() error {
			// A config the server would refuse must not replace a running service with a crash loop.
			// The check runs like the service does: as its account and from its directory.
			out, err := in.sys.Probe("runuser", "-u", user, "--", "sh", "-c",
				`cd "$1" && exec ./predavka-server -check -config config.yaml`, "sh", in.o.Prefix)
			fmt.Fprintln(in.out, indent(out))
			if err != nil {
				return fmt.Errorf("kontrola konfigurace neprošla, služba zůstává, jak byla; oprav %s (nebo zapni tiskárnu) a spusť instalaci znovu", in.p("config.yaml"))
			}
			if err := in.sys.Do(nil, "systemctl", "enable", "predavka"); err != nil {
				return err
			}
			return in.sys.Do(nil, "systemctl", "restart", "predavka")
		}}
}

// verify waits for the server to answer on its health endpoint.
func (in *installer) verify() error {
	url := "http://127.0.0.1" + in.ports().web + "/healthz"
	for range 60 { // the voice model loads for a few seconds on a small machine
		if in.sys.Healthy(url) {
			fmt.Fprintf(in.out, "  v pořádku  server odpovídá na %s\n", url)
			return nil
		}
		in.sys.Sleep(500 * time.Millisecond)
	}
	if in.o.Windows {
		return fmt.Errorf("server neodpovídá na %s; podívej se do logu: %s", url, in.p("predavka.log"))
	}
	return fmt.Errorf("server neodpovídá na %s; podívej se do logu: journalctl -u predavka -n 50", url)
}

func hasWord(s, w string) bool {
	for _, f := range strings.Fields(s) {
		if f == w {
			return true
		}
	}
	return false
}

func indent(s string) string {
	return "      " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n      ")
}
