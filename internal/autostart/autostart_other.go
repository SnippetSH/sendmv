//go:build !darwin && !windows

package autostart

import (
	"errors"
	"runtime"
)

var errUnsupported = errors.New("autostart is not supported on " + runtime.GOOS)

func location() string                       { return "" }
func enable(exe string, args []string) error { return errUnsupported }
func disable() error                         { return errUnsupported }
func enabled() (bool, error)                 { return false, errUnsupported }
