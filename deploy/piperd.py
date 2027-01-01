#!/usr/bin/env python3
"""piperd — Piper TTS with the voice kept in memory (spouští ho predavka-server, engine: piperd).

Protocol (stdin/stdout, one line each, always UTF-8): request = output WAV path, TAB, text;
response = path or "ERR <msg>".
Loading the model takes ~1 s; a short sentence then synthesizes in ~0.1–0.4 s (vs ~1.1 s per piper call).
"""
import sys
import wave

from piper import PiperVoice


def utf8_stdio() -> None:
    """Talk UTF-8 with the server whatever the system says.

    Python on Windows reads and writes a pipe in the ANSI code page (cp1250 on a Czech system), which
    turns every letter with a diacritic into two wrong characters before the voice sees it. The server
    also starts this script with -X utf8; this is the second lock on the same door.
    """
    for stream, errors in ((sys.stdin, "replace"), (sys.stdout, "backslashreplace"), (sys.stderr, "backslashreplace")):
        # A service without a console can have no stderr at all.
        if stream is not None and hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors=errors)


def main() -> None:
    utf8_stdio()
    if len(sys.argv) != 2:
        sys.exit("usage: piperd.py MODEL.onnx")
    voice = PiperVoice.load(sys.argv[1])
    print("READY", flush=True)
    for line in sys.stdin:
        path, _, text = line.rstrip("\r\n").partition("\t")
        try:
            with wave.open(path, "wb") as w:
                voice.synthesize_wav(text, w)
            print(path, flush=True)
        except Exception as e:  # noqa: BLE001 — server jen zaloguje a pokračuje
            print("ERR " + str(e).replace("\n", " "), flush=True)


if __name__ == "__main__":
    main()
