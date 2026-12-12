// Package autostart registers smv to start at login (a LaunchAgent on macOS, the Run key on Windows).
package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Enable registers the running smv to start with args at login, replacing any existing entry.
func Enable(args ...string) error {
	exe, err := executable()
	if err != nil {
		return err
	}
	return enable(exe, args)
}

// Disable removes the login entry; it is not an error if none exists.
func Disable() error { return disable() }

func Enabled() (bool, error) { return enabled() }

func Location() string { return location() }

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	if strings.Contains(filepath.ToSlash(exe), "/go-build") {
		return "", errors.New("running from a temporary go run binary; install it first (go install ./cmd/smv)")
	}
	return exe, nil
}
