package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, menuStation string) string {
	t.Helper()
	dir := t.TempDir()
	text := `
data_file: "` + dir + `/p.db"
stations: [{id: gril, name: Gril}]
menu: [{sku: rizek, name: Řízek, station: ` + menuStation + `, prep: 9m}]
tts: {engine: none, output: none}
`
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Acceptance: a broken config ends with status 1 and a message a person can act on.
func TestCheckExitStatus(t *testing.T) {
	var out bytes.Buffer
	if code := runCheck(writeConfig(t, "gril"), false, &out); code != 0 {
		t.Fatalf("good config: status %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "OK") {
		t.Errorf("good config output:\n%s", out.String())
	}

	out.Reset()
	if code := runCheck(writeConfig(t, "grill"), false, &out); code != 1 {
		t.Fatalf("broken config: status %d, want 1\n%s", code, out.String())
	}
	for _, want := range []string{"CHYBA", `unknown station "grill"`, "Konfigurace má chyby"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("broken config output lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if code := runCheck(filepath.Join(t.TempDir(), "missing.yaml"), false, &out); code != 1 {
		t.Fatalf("missing config: status %d, want 1", code)
	}
}
