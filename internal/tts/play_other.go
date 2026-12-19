//go:build !windows

package tts

func defaultPlayer() output { return player{cmd: []string{"aplay", "-q"}} }

// NativePlayback reports whether output "play" works without an external player program.
func NativePlayback() bool { return false }
