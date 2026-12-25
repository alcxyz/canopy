// Package platform contains small host OS integrations used by the TUI.
package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// OpenURL opens url with the operating system's default browser and reports
// whether the opener (xdg-open, open, …) failed. It waits for the opener,
// which may run until the browser exits, so callers should run it off the UI
// goroutine. The opener's output is discarded rather than piped so that a
// browser inheriting it cannot keep the call waiting.
func OpenURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}

// clipboardCommands lists the clipboard writers tried on Linux and BSD, in order.
var clipboardCommands = [][]string{
	{"wl-copy"},
	{"xclip", "-selection", "clipboard"},
	{"xsel", "--clipboard", "--input"},
}

// CopyToClipboard writes s to the operating system clipboard.
func CopyToClipboard(s string) error {
	switch runtime.GOOS {
	case "darwin":
		return copyWith([][]string{{"pbcopy"}}, s)
	case "windows":
		return copyWith([][]string{{"clip"}}, s)
	default:
		return copyWith(clipboardCommands, s)
	}
}

// copyWith pipes s to the first command that accepts it. An installed writer
// can still fail (wl-copy does in an X11 session), so the rest are tried
// before giving up. The error names every writer that failed.
func copyWith(commands [][]string, s string) error {
	var failures []string
	for _, args := range commands {
		if _, err := exec.LookPath(args[0]); err != nil {
			continue
		}
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Stdin = strings.NewReader(s)
		err := cmd.Run()
		if err == nil {
			return nil
		}
		failures = append(failures, fmt.Sprintf("%s: %v", args[0], err))
	}
	if len(failures) == 0 {
		return errors.New("no clipboard tool found (install wl-clipboard, xclip or xsel)")
	}
	return errors.New(strings.Join(failures, "; "))
}
