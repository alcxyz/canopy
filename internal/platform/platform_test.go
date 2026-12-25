//go:build unix

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeWriters puts shell scripts with the given bodies on an otherwise empty PATH.
func fakeWriters(t *testing.T, scripts map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestCopyFallsBackToNextWriter(t *testing.T) {
	out := filepath.Join(t.TempDir(), "clipboard")
	t.Setenv("OUT", out)
	fakeWriters(t, map[string]string{
		"wl-copy": "exit 1",
		"xclip":   `read -r line; printf '%s %s' "$*" "$line" > "$OUT"`,
		"xsel":    `echo unexpected > "$OUT"`,
	})
	if err := copyWith(clipboardCommands, "https://example/1\n"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := "-selection clipboard https://example/1"; string(got) != want {
		t.Errorf("xclip received %q, want %q", got, want)
	}
}

func TestCopyReportsEveryFailedWriter(t *testing.T) {
	fakeWriters(t, map[string]string{"wl-copy": "exit 1", "xsel": "exit 3"})
	err := copyWith(clipboardCommands, "x")
	if err == nil || err.Error() != "wl-copy: exit status 1; xsel: exit status 3" {
		t.Errorf("error = %v", err)
	}
}

func TestCopyWithoutWriters(t *testing.T) {
	fakeWriters(t, nil)
	if err := copyWith(clipboardCommands, "x"); err == nil || !strings.Contains(err.Error(), "no clipboard tool found") {
		t.Errorf("error = %v", err)
	}
}
