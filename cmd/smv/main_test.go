package main

import "testing"

func TestToRemoteFrom(t *testing.T) {
	cases := []struct {
		dst, home, want string
	}{
		{"~", "/Users/alice", "a.png"},
		{"~/Desktop", "/Users/alice", "Desktop/a.png"},
		{"Desktop/P/", "/Users/alice", "Desktop/P/a.png"},
		{"/Users/alice/Desktop", "/Users/alice", "Desktop/a.png"},
		{`C:\Users\alice\Desktop`, `C:\Users\alice`, "Desktop/a.png"},
		{`D:\Projects`, "/Users/alice", "D:/Projects/a.png"},
		{"D:/Projects/", "/Users/alice", "D:/Projects/a.png"},
		{"d:Projects", "/Users/alice", "D:/Projects/a.png"},
		{`D:\`, `C:\Users\alice`, "D:/a.png"},
	}
	for _, c := range cases {
		got, err := toRemoteFrom(c.dst, "./a.png", c.home)
		if err != nil {
			t.Errorf("toRemoteFrom(%q): %v", c.dst, err)
			continue
		}
		if got != c.want {
			t.Errorf("toRemoteFrom(%q) = %q, want %q", c.dst, got, c.want)
		}
	}

	for _, dst := range []string{"/etc", `\\server\share`} {
		if got, err := toRemoteFrom(dst, "./a.png", "/Users/alice"); err == nil {
			t.Errorf("toRemoteFrom(%q) = %q, want error", dst, got)
		}
	}
}
