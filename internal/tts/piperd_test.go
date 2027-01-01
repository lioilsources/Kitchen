package tts

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// A sentence with every kind of Czech diacritic, as the announcer would say it.
const czechLine = "Stůl sedm: jeden řízek, dvakrát svíčková. Příliš žluťoučký kůň úpěl ďábelské ódy."

// fakePiper stands in for the piper-tts package: its "speech" is the UTF-8 bytes of the sentence it
// was given, so a test can read back exactly what reached the voice.
const fakePiper = `class PiperVoice:
    @classmethod
    def load(cls, model):
        return cls()

    def synthesize_wav(self, text, wav_file):
        data = text.encode("utf-8")
        wav_file.setnchannels(1)
        wav_file.setsampwidth(2)
        wav_file.setframerate(22050)
        wav_file.writeframes(data + b"\x00" * (len(data) % 2))
`

// czechWindows makes a Python environment behave like Python 3.12 on a Czech Windows: pipes are read
// and written in the ANSI code page unless UTF-8 mode is asked for. With -I the PYTHONUTF8 variable
// does not count, exactly as on the real thing. (sys.flags.utf8_mode cannot be used: newer Pythons
// turn it on by themselves, and the point is to behave like the Python the installer meets.)
const czechWindows = `import os
import sys

asked = "utf8" in sys._xoptions or (not sys.flags.ignore_environment and os.environ.get("PYTHONUTF8") == "1")
if not asked:
    sys.stdin.reconfigure(encoding="cp1250")
    sys.stdout.reconfigure(encoding="cp1250")
`

// piperdBefore is deploy/piperd.py as it was when the voice on Windows could not be understood.
const piperdBefore = `import sys
import wave

from piper import PiperVoice

voice = PiperVoice.load(sys.argv[1])
print("READY", flush=True)
for line in sys.stdin:
    path, _, text = line.rstrip("\n").partition("\t")
    try:
        with wave.open(path, "wb") as w:
            voice.synthesize_wav(text, w)
        print(path, flush=True)
    except Exception as e:
        print("ERR " + str(e).replace("\n", " "), flush=True)
`

// piperCLI is a stand-in for the Python entry point of piper-tts (engine: piper): text on stdin.
const piperCLI = `import sys
import wave

from piper import PiperVoice

out = sys.argv[sys.argv.index("--output_file") + 1]
with wave.open(out, "wb") as w:
    PiperVoice.load("").synthesize_wav(sys.stdin.read(), w)
`

// windowsLikePython returns the interpreter of a fresh virtual environment that has the fake piper
// package and the Czech Windows behaviour built in.
func windowsLikePython(t *testing.T) string {
	t.Helper()
	base := ""
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			base = p
			break
		}
	}
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("python3 is missing: CI has to run the voice helper tests")
		}
		t.Skip("python3 is not installed")
	}
	dir := filepath.Join(t.TempDir(), "venv")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, base, "-m", "venv", "--without-pip", dir).CombinedOutput(); err != nil {
		t.Fatalf("python -m venv: %v\n%s", err, out)
	}
	python := filepath.Join(dir, "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(dir, "Scripts", "python.exe")
	}
	out, err := exec.CommandContext(ctx, python, "-I", "-c", "import sysconfig; print(sysconfig.get_path('purelib'))").Output()
	if err != nil {
		t.Fatalf("site-packages of the test environment: %v", err)
	}
	site := strings.TrimSpace(string(out))
	write(t, filepath.Join(site, "piper", "__init__.py"), fakePiper)
	// A .pth file runs at interpreter start. (sitecustomize would be the obvious hook, but some Python
	// distributions ship their own and it wins.)
	write(t, filepath.Join(site, "czech_windows.py"), czechWindows)
	write(t, filepath.Join(site, "czech_windows.pth"), "import czech_windows\n")
	return python
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// heard returns the sentence the fake voice was given.
func heard(t *testing.T, wav []byte) string {
	t.Helper()
	pcm, _, _, err := PCM(wav)
	if err != nil {
		t.Fatalf("the voice produced no sound: %v", err)
	}
	return string(bytes.TrimRight(pcm, "\x00"))
}

func TestPiperdCommandAsksForUTF8(t *testing.T) {
	cmd := piperdCommand("python", "piperd.py", "voice.onnx")
	i, x, script := slices.Index(cmd, "-I"), slices.Index(cmd, "-X"), slices.Index(cmd, "piperd.py")
	if i < 0 || x < 0 || x+1 >= len(cmd) || cmd[x+1] != "utf8" || x > script || i > script {
		t.Errorf("command %q: -I makes Python ignore PYTHONUTF8, so -X utf8 has to be on the command line before the script", cmd)
	}
}

// Regression for the first installation on a real Windows 11: the voice spoke, but nobody could
// understand it. The helper ran with -I, which made Python ignore PYTHONUTF8; it then read the
// UTF-8 sentences in the Windows code page and every Czech letter fell apart.
func TestPiperdKeepsCzechLettersOnWindows(t *testing.T) {
	python := windowsLikePython(t)
	current, err := filepath.Abs(filepath.Join("..", "..", "deploy", "piperd.py"))
	if err != nil {
		t.Fatal(err)
	}
	before := filepath.Join(t.TempDir(), "piperd_before.py")
	write(t, before, piperdBefore)
	// What the first Windows build relied on; under -I it has no effect.
	t.Setenv("PYTHONUTF8", "1")
	t.Setenv("PYTHONIOENCODING", "utf-8")

	say := func(t *testing.T, cmd []string, text string) (string, error) {
		t.Helper()
		p := &piperd{cmd: cmd}
		defer p.stop()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		wav, err := p.WAV(ctx, text)
		if err != nil {
			return "", err
		}
		return heard(t, wav), nil
	}
	asFirstInstalled := func(script string) []string { return []string{python, "-I", script, "voice.onnx"} }

	// The control: the helper and the command line of the first Windows build give the voice what
	// it was given on that machine. If this stops failing, the test can no longer catch the bug.
	t.Run("as first installed", func(t *testing.T) {
		got, err := say(t, asFirstInstalled(before), "Zkouška hlasu. Stůl sedm, kompletní.")
		if err != nil {
			t.Fatal(err)
		}
		if want := "ZkouĹˇka hlasu. StĹŻl sedm, kompletnĂ\u00ad."; got != want {
			t.Errorf("the simulated Czech Windows gave the voice %q, want the garbled %q", got, want)
		}
	})

	// The WAV path travels down the same pipe as the sentence: a temp directory with diacritics in
	// its name (a Windows user called Jiří) has to work too.
	tmp := filepath.Join(t.TempDir(), "Jiří Dvořák", "Temp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	for _, tc := range []struct {
		name string
		cmd  []string
	}{
		{"production", piperdCommand(python, current, "voice.onnx")},
		// Each of the two fixes is enough by itself.
		{"command line alone", piperdCommand(python, before, "voice.onnx")},
		{"helper alone", asFirstInstalled(current)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := say(t, tc.cmd, czechLine)
			if err != nil {
				t.Fatalf("%q: %v", tc.cmd, err)
			}
			if got != czechLine {
				t.Errorf("the voice was given %q, want %q", got, czechLine)
			}
		})
	}
}

// engine: piper with the Python entry point of piper-tts as piper_bin reads the sentence from stdin
// the same way; there the environment variables do count and the server has to set them.
func TestPiperEngineKeepsCzechLettersOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake piper entry point is a shell script")
	}
	python := windowsLikePython(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "piper_cli.py"), piperCLI)
	bin := filepath.Join(dir, "piper")
	write(t, bin, "#!/bin/sh\nexec '"+python+"' '"+filepath.Join(dir, "piper_cli.py")+"' \"$@\"\n")
	t.Setenv("PYTHONUTF8", "0") // the server must not depend on what it inherits

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	wav, err := piper{bin: bin, model: "voice.onnx"}.WAV(ctx, czechLine)
	if err != nil {
		t.Fatal(err)
	}
	if got := heard(t, wav); got != czechLine {
		t.Errorf("the voice was given %q, want %q", got, czechLine)
	}
}

// A helper that cannot start has to say why: in the error (what -check -speak prints) and in the log.
func TestPiperdStartErrorNamesTheCause(t *testing.T) {
	python := windowsLikePython(t)
	broken := filepath.Join(t.TempDir(), "piperd_broken.py")
	write(t, broken, "from piper import NoSuchVoice\n")
	p := &piperd{cmd: piperdCommand(python, broken, "voice.onnx")}
	defer p.stop()
	err := p.Warm()
	if err == nil || !strings.Contains(err.Error(), "ImportError") || !strings.Contains(err.Error(), "NoSuchVoice") {
		t.Errorf("err = %v, want the Python error of the helper", err)
	}
}

// What the helper prints on stderr (a Python traceback) has to end up in the server log: a Windows
// service has no console to show it.
func TestHelperStderrGoesToTheLog(t *testing.T) {
	var w helperLog
	var got []string
	record := func(line string) { got = append(got, line) }
	w.emit = record
	w.Write([]byte("Traceback (most recent call last):\r\n  File \"piperd.py\", line 1\nModuleNot"))
	w.Write([]byte("FoundError: No module named 'piper'\n\n"))
	want := []string{"Traceback (most recent call last):", `File "piperd.py", line 1`, "ModuleNotFoundError: No module named 'piper'"}
	if !slices.Equal(got, want) || w.last != want[2] {
		t.Errorf("logged %q (last %q), want %q", got, w.last, want)
	}
	got = nil
	w.Write(bytes.Repeat([]byte("x"), 5000)) // no line end: must not grow without bound
	if len(got) != 1 || len(w.buf) != 0 {
		t.Errorf("a very long line: %d lines logged, %d bytes kept", len(got), len(w.buf))
	}
}
