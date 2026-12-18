// predavka-install sets up Předávka on an Ubuntu or Debian mini PC with one command that is safe
// to repeat:
//
//	sudo ./predavka-install-linux-amd64                                   # server binary next to it
//	sudo ./predavka-install-linux-amd64 -printer <printer-ip>:9100 -audio snapcast
//	./predavka-install-linux-amd64 -dry-run                               # only show what would change
//
// Every step first looks at the machine and changes it only when needed, so the same command
// installs, repairs and upgrades. An existing config.yaml is never touched. See docs/install-linux.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func main() {
	var o options
	flag.StringVar(&o.Bin, "bin", "", "predavka-server binary to install (default: next to this installer)")
	flag.StringVar(&o.Prefix, "prefix", "/opt/predavka", "installation directory")
	flag.StringVar(&o.Hostname, "hostname", "predavka", "machine name; displays then open http://<name>.local:8080 (empty = keep the current name)")
	flag.StringVar(&o.Timezone, "timezone", "Europe/Prague", "time zone of the venue (empty = keep the current one)")
	flag.StringVar(&o.Audio, "audio", "play", "voice output: play (sound card of this machine) | snapcast (synchronised network speakers) | none")
	flag.StringVar(&o.Voice, "voice", "cs_CZ-jirka-medium", "Piper voice to download")
	flag.StringVar(&o.Printer, "printer", "", "kitchen printer host:9100 written into a new config.yaml (empty = read bons without printing)")
	flag.BoolVar(&o.DryRun, "dry-run", false, "show what would change and change nothing")
	flag.Parse()

	if runtime.GOOS != "linux" {
		fmt.Fprintln(os.Stderr, "predavka-install běží jen na Linuxu (Ubuntu Server, Debian). Na Windows viz docs/spikes/04-windows.md.")
		os.Exit(2)
	}
	if o.Bin == "" {
		o.Bin = findServer()
	}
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
	for _, name := range []string{"predavka-server-linux-amd64", "predavka-server"} {
		if p := filepath.Join(dir, name); fileExists(p) {
			return p
		}
	}
	return filepath.Join(dir, "predavka-server-linux-amd64")
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
