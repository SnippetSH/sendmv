package codec

import (
	"path/filepath"
	"testing"
)

func TestTargetPath(t *testing.T) {
	root := filepath.Join("home", "me")

	got, err := targetPath(root, "Desktop/a.png", false)
	if err != nil || got != filepath.Join(root, "Desktop", "a.png") {
		t.Errorf("relative: got %q, %v", got, err)
	}

	for _, name := range []string{"../a.png", "/etc/passwd", "Desktop/../../a.png", ""} {
		if got, err := targetPath(root, name, true); err == nil {
			t.Errorf("targetPath(%q) = %q, want error", name, got)
		}
	}

	if got, err := targetPath(root, "D:/Projects/a.png", false); err == nil {
		t.Errorf("drive path without allowDrive = %q, want error", got)
	}
	got, err = targetPath(root, "d:/Projects/a.png", true)
	if want := filepath.Join("D:"+string(filepath.Separator), "Projects", "a.png"); err != nil || got != want {
		t.Errorf("drive: got %q, %v; want %q", got, err, want)
	}
	if got, err := targetPath(root, "D:/../a.png", true); err == nil {
		t.Errorf("drive path escaping root = %q, want error", got)
	}
}
