package autostart

import (
	"encoding/binary"
	"os"
	"testing"
)

func TestSetGUISubsystem(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	sub := int(binary.LittleEndian.Uint32(data[0x3C:])) + 4 + 20 + 68
	if got := binary.LittleEndian.Uint16(data[sub:]); got != subsystemConsole {
		t.Fatalf("test binary subsystem = %d, want %d", got, subsystemConsole)
	}

	orig := append([]byte(nil), data...)
	if err := setGUISubsystem(data); err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint16(data[sub:]); got != subsystemGUI {
		t.Fatalf("patched subsystem = %d, want %d", got, subsystemGUI)
	}
	for i := range data {
		if i != sub && i != sub+1 && data[i] != orig[i] {
			t.Fatalf("byte %d changed; only the subsystem field should change", i)
		}
	}

	if err := setGUISubsystem(data); err != nil {
		t.Fatal(err)
	}
}

func TestWriteGUICopy(t *testing.T) {
	t.Setenv("SENDMV_HOME", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		gui, err := writeGUICopy(exe)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(gui)
		if err != nil {
			t.Fatal(err)
		}
		sub := int(binary.LittleEndian.Uint32(data[0x3C:])) + 4 + 20 + 68
		if got := binary.LittleEndian.Uint16(data[sub:]); got != subsystemGUI {
			t.Fatalf("copy subsystem = %d, want %d", got, subsystemGUI)
		}
	}
}

func TestSetGUISubsystemRejectsNonPE(t *testing.T) {
	if err := setGUISubsystem([]byte("not an exe")); err == nil {
		t.Fatal("expected error for non-PE data")
	}
}
