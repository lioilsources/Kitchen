//go:build !windows

package main

import "context"

// runAsService is the Windows service entry; elsewhere systemd just runs the process.
func runAsService(func(context.Context) error) (handled bool, err error) { return false, nil }
