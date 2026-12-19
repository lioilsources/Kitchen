//go:build windows

package tts

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Windows has no aplay. PlaySound from winmm.dll plays a WAV straight from memory on the default
// output device, without starting a process for every sentence.
var playSound = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")

const (
	sndSync      = 0x0000 // return when the sound has finished
	sndNoDefault = 0x0002 // no system beep when the data cannot be played
	sndMemory    = 0x0004 // first argument points to a WAV image in memory
)

type nativePlayer struct{}

func (nativePlayer) Play(ctx context.Context, wav []byte, started func()) error {
	if len(wav) == 0 {
		return errors.New("empty audio")
	}
	// PlaySound(NULL) from another thread stops the sound that is playing.
	stop := context.AfterFunc(ctx, func() { playSound.Call(0, 0, 0) })
	defer stop()
	started()
	ok, _, err := playSound.Call(uintptr(unsafe.Pointer(&wav[0])), 0, sndMemory|sndSync|sndNoDefault)
	runtime.KeepAlive(wav)
	if ok == 0 {
		return fmt.Errorf("PlaySound: %v", err)
	}
	return nil
}

func defaultPlayer() output { return nativePlayer{} }

// NativePlayback reports whether output "play" works without an external player program.
func NativePlayback() bool { return true }
