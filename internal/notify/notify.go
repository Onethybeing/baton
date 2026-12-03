// Package notify shows desktop notifications (off by default; `baton notify on`). Text is passed as
// separate arguments or environment variables, never pasted into a script, so titles from a plan or
// a chat can't run commands. BATON_NOTIFY_LOG=<file> writes notifications to a file instead (tests).
package notify

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/Onethybeing/baton/internal/paths"
)

func flag(p paths.Paths) string { return filepath.Join(p.BatonHome, "notify.on") }

// Enabled reports whether notifications are on.
func Enabled(p paths.Paths) bool { _, err := os.Stat(flag(p)); return err == nil }

// SetEnabled turns notifications on or off.
func SetEnabled(p paths.Paths, on bool) error {
	if !on {
		if err := os.Remove(flag(p)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(p.BatonHome, 0o755); err != nil {
		return err
	}
	return os.WriteFile(flag(p), []byte("on\n"), 0o644)
}

const toastScript = `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$x = $t.GetElementsByTagName('text')
$x.Item(0).AppendChild($t.CreateTextNode($env:BATON_NOTE_TITLE)) > $null
$x.Item(1).AppendChild($t.CreateTextNode($env:BATON_NOTE_BODY)) > $null
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show([Windows.UI.Notifications.ToastNotification]::new($t))`

// Command returns how to show a notification on goos: program, arguments, extra environment.
func Command(goos, title, body string) (string, []string, []string) {
	switch goos {
	case "windows": // Windows PowerShell 5.1 has the WinRT toast API; the text comes from the environment
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", toastScript},
			[]string{"BATON_NOTE_TITLE=" + title, "BATON_NOTE_BODY=" + body}
	case "darwin":
		return "osascript", []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, body}, nil
	default:
		return "notify-send", []string{title, body}, nil
	}
}

// Send shows a notification when they are on (never blocks, never fails the caller).
func Send(p paths.Paths, title, body string) {
	if !Enabled(p) {
		return
	}
	if log := os.Getenv("BATON_NOTIFY_LOG"); log != "" {
		if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.WriteString(title + ": " + body + "\n")
			f.Close()
		}
		return
	}
	name, args, env := Command(runtime.GOOS, title, body)
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	hide(cmd)
	if cmd.Start() == nil {
		go cmd.Wait() // reap; the caller doesn't wait for the notification
	}
}
