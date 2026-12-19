//go:build windows

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
)

// stopGrace is how long a stop request waits for the server to shut down cleanly.
const stopGrace = 20 * time.Second

// runAsService runs the server under the Windows service manager when the process was started by
// it. handled is false when the process was started any other way (console, scheduled task).
func runAsService(run func(context.Context) error) (handled bool, err error) {
	is, err := svc.IsWindowsService()
	if err != nil || !is {
		return false, nil
	}
	// A service starts in System32; relative paths of the config belong next to the binary.
	if exe, err := os.Executable(); err == nil {
		if err := os.Chdir(filepath.Dir(exe)); err != nil {
			slog.Warn("service: cannot change to the installation directory", "err", err)
		}
	}
	h := &service{run: run}
	if err := svc.Run("predavka", h); err != nil {
		return true, err
	}
	return true, h.err
}

type service struct {
	run func(context.Context) error
	err error
}

func (h *service) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case h.err = <-done:
			// The server ended by itself: report a failure so that the recovery actions restart it.
			status <- svc.Status{State: svc.StopPending}
			if h.err != nil {
				return true, 1
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case h.err = <-done:
				case <-time.After(stopGrace):
					slog.Warn("service: the server did not stop in time")
				}
				return false, 0
			}
		}
	}
}
