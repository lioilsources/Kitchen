// predavka-install sets up Předávka on an Ubuntu or Debian mini PC with one command that is safe
// to repeat:
//
//	sudo ./predavka-install-linux-amd64                                   # server binary next to it
//	sudo ./predavka-install-linux-amd64 -printer <printer-ip>:9100 -audio snapcast
//	./predavka-install-linux-amd64 -dry-run                               # only show what would change
//
// On Windows 11 the same program installs the server as a Windows service (or as a task started at
// logon), from a console opened "as administrator":
//
//	.\predavka-install-windows-amd64.exe -printer <printer-ip>:9100
//
// Every step first looks at the machine and changes it only when needed, so the same command
// installs, repairs and upgrades. An existing config.yaml is never touched. See docs/install-linux.md
// and docs/install-windows.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/lioilsources/Kitchen/internal/buildinfo"
)

func main() {
	o := options{Windows: runtime.GOOS == "windows"}
	prefix, timezone, hostname := "/opt/predavka", "Europe/Prague", "predavka"
	if o.Windows {
		// A Windows machine keeps its name unless asked: renaming needs a restart and the machine
		// is often somebody's own computer.
		prefix, timezone, hostname = `C:\Predavka`, "Central Europe Standard Time", ""
		flag.StringVar(&o.Start, "start", "service", "how the server starts: service (Windows service, runs without logon) | task (at user logon; needs automatic logon, sound is certain)")
		flag.BoolVar(&o.Restart, "restart", false, "restart the server even when nothing changed (after editing config.yaml); the config is checked first")
		flag.StringVar(&o.Edition, "edition", "auto", "Windows edition: auto | home | pro (Pro also gets the update policy)")
		flag.StringVar(&o.ActiveHours, "active-hours", "9-3", "hours FROM-TO when Windows Update must not restart the machine, at most 18 (empty = leave as is)")
	}
	flag.StringVar(&o.Bin, "bin", "", "predavka-server binary to install (default: next to this installer)")
	flag.StringVar(&o.Prefix, "prefix", prefix, "installation directory")
	flag.StringVar(&o.Hostname, "hostname", hostname, "rename the machine; displays then open http://<name>.local:8080 (empty = keep the current name)")
	flag.StringVar(&o.Timezone, "timezone", timezone, "time zone of the venue (empty = keep the current one); on Windows a tzutil name")
	flag.StringVar(&o.Audio, "audio", "play", "voice output: play (sound card of this machine) | snapcast (synchronised network speakers, Linux only) | none")
	flag.StringVar(&o.Voice, "voice", "cs_CZ-jirka-medium", "Piper voice to download")
	flag.StringVar(&o.Printer, "printer", "", "kitchen printer host:9100 written into a new config.yaml (empty = read bons without printing)")
	flag.BoolVar(&o.DryRun, "dry-run", false, "show what would change and change nothing")
	flag.Parse()

	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		fmt.Fprintln(os.Stderr, "predavka-install běží na Linuxu (Ubuntu Server, Debian) a na Windows 11.")
		os.Exit(2)
	}
	if o.Bin == "" {
		o.Bin = findServer()
	}
	fmt.Printf("Předávka, instalátor (sestavení %s)\n", buildinfo.String())
	in := &installer{o: o, sys: realSystem{}, out: os.Stdout}
	if err := in.run(); err != nil {
		fmt.Fprintf(os.Stderr, "\nCHYBA: %v\nPo opravě spusť stejný příkaz znovu; hotové kroky se přeskočí.\n", err)
		os.Exit(1)
	}
}

// findServer looks for the server binary next to the installer.
func findServer() string {
	self, err := os.Executable()
	if err != nil {
		return "predavka-server"
	}
	dir := filepath.Dir(self)
	names := []string{"predavka-server-linux-amd64", "predavka-server"}
	if runtime.GOOS == "windows" {
		names = []string{"predavka-server-windows-amd64.exe", "predavka-server.exe"}
	}
	for _, name := range names {
		if p := filepath.Join(dir, name); fileExists(p) {
			return p
		}
	}
	return filepath.Join(dir, names[0])
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
