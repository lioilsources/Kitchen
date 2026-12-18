// Package docs embeds the example configuration; the installer renders the first config.yaml from it.
package docs

import _ "embed"

//go:embed config.example.yaml
var ConfigExample []byte
