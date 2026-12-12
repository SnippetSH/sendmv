package autostart

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sendmv/internal/identity"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "sendmv"
	guiName   = "smvw.exe"
)

func location() string {
	loc := `HKCU\` + runKey + `\` + valueName
	if p, err := guiPath(); err == nil {
		loc += " -> " + p
	}
	return loc
}

func guiPath() (string, error) {
	dir, err := identity.AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, guiName), nil
}

func enable(exe string, args []string) error {
	gui, err := writeGUICopy(exe)
	if err != nil {
		return err
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	parts := []string{syscall.EscapeArg(gui)}
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return k.SetStringValue(valueName, strings.Join(parts, " "))
}

// writeGUICopy copies exe to smvw.exe in the app folder, marked as a GUI program so it opens no console.
func writeGUICopy(exe string) (string, error) {
	gui, err := guiPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(gui), 0o700); err != nil {
		return "", err
	}

	data, err := os.ReadFile(exe)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", exe, err)
	}
	if err := setGUISubsystem(data); err != nil {
		return "", fmt.Errorf("%s: %w", exe, err)
	}

	tmp := gui + ".tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, gui); err != nil {
		os.Remove(tmp)
		if errors.Is(err, fs.ErrPermission) {
			return "", fmt.Errorf("cannot replace %s; it may be running, stop it first (e.g. Task Manager)", gui)
		}
		return "", err
	}
	return gui, nil
}

const (
	subsystemGUI     = 2
	subsystemConsole = 3
)

// setGUISubsystem changes a PE file's subsystem from console to GUI, as -ldflags=-H=windowsgui does.
func setGUISubsystem(data []byte) error {
	if len(data) < 0x40 || string(data[:2]) != "MZ" {
		return errors.New("not a windows executable (no MZ header)")
	}
	pe := int(binary.LittleEndian.Uint32(data[0x3C:]))
	opt := pe + 4 + 20
	sub := opt + 68
	if pe < 0 || sub+2 > len(data) || string(data[pe:pe+4]) != "PE\x00\x00" {
		return errors.New("not a windows executable (no PE header)")
	}
	if magic := binary.LittleEndian.Uint16(data[opt:]); magic != 0x10b && magic != 0x20b {
		return fmt.Errorf("unknown optional header magic 0x%x", magic)
	}

	switch v := binary.LittleEndian.Uint16(data[sub:]); v {
	case subsystemGUI:
		return nil
	case subsystemConsole:
		binary.LittleEndian.PutUint16(data[sub:], subsystemGUI)
		return nil
	default:
		return fmt.Errorf("unexpected subsystem %d", v)
	}
}

func disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if err == nil {
		defer k.Close()
		if err := k.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}

	if gui, err := guiPath(); err == nil {
		if err := os.Remove(gui); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("autostart removed, but cannot delete %s (it may be running): %w", gui, err)
		}
	}
	return nil
}

func enabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()

	_, _, err = k.GetStringValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
