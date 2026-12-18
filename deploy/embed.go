// Package deploy embeds the files the installer puts on the target machine.
package deploy

import "embed"

//go:embed predavka.service piperd.py
var FS embed.FS
