package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const maxInMemoryLogs = 1000

type LogEntryDTO struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`    // info, success, warn, error
	Category  string `json:"category"` // auth, download, install, bookmark, system
	Message   string `json:"message"`
	Detail    string `json:"detail,omitempty"`
}

var (
	reEmail       = regexp.MustCompile(`(?i)\b([a-z0-9._%+\-]{1,64})@([a-z0-9.\-]+\.[a-z]{2,})\b`)
	reWinUserPath = regexp.MustCompile(`(?i)([a-z]:\\Users\\)([^\\/\s]+)`)
	reMacUserPath = regexp.MustCompile(`(/Users/|/home/)([^/\s]+)`)
	reUDIDDash    = regexp.MustCompile(`\b([0-9A-Fa-f]{8}-[0-9A-Fa-f]{16})\b`)
	reUDIDHex40   = regexp.MustCompile(`\b([0-9A-Fa-f]{40})\b`)
	reSecretKV    = regexp.MustCompile(`(?i)((?:password|passwd|passwordToken|authCode|auth-code|token|cookie|set-cookie|authorization|x-apple-actionsignature|kbsync|dsid|sinf|keychain-passphrase)\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;&|]+)`)
)

// sanitizeLogText redacts personally identifiable information (emails, OS usernames in paths,
// device UDIDs, account names, and auth tokens/passwords) before writing or exporting logs.
func sanitizeLogText(input string, knownAccountNames ...string) string {
	if input == "" {
		return ""
	}
	out := input

	for _, name := range knownAccountNames {
		if trimmed := strings.TrimSpace(name); trimmed != "" && len([]rune(trimmed)) >= 2 {
			out = strings.ReplaceAll(out, trimmed, "[USER]")
		}
	}

	out = reSecretKV.ReplaceAllString(out, `${1}[REDACTED]`)

	out = reEmail.ReplaceAllStringFunc(out, func(match string) string {
		parts := strings.SplitN(match, "@", 2)
		if len(parts) != 2 {
			return "[EMAIL]"
		}
		local, domain := parts[0], parts[1]
		if len(local) <= 2 {
			return "***@" + domain
		}
		return local[:2] + "***@" + domain
	})

	out = reWinUserPath.ReplaceAllString(out, `${1}[USER]`)
	out = reMacUserPath.ReplaceAllString(out, `${1}[USER]`)

	out = reUDIDDash.ReplaceAllStringFunc(out, func(udid string) string {
		if len(udid) < 10 {
			return "[UDID]"
		}
		return udid[:4] + "****-************" + udid[len(udid)-4:]
	})
	out = reUDIDHex40.ReplaceAllStringFunc(out, func(udid string) string {
		return udid[:4] + "********************************" + udid[len(udid)-4:]
	})

	return out
}

func logFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".ipatool")
	} else {
		dir = filepath.Join(dir, "ipatool-gui")
	}
	return filepath.Join(dir, "ipatool-gui.log")
}

func (a *App) knownAccountNames() []string {
	seen := make(map[string]bool)
	var names []string
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if a.store != nil {
		if info, err := a.store.AccountInfo(); err == nil {
			add(info.Account.Name)
		}
	}
	a.profilesMu.RLock()
	for _, p := range a.profiles {
		add(p.Name)
	}
	a.profilesMu.RUnlock()
	return names
}

func (a *App) addLog(level, category, message, detail string) {
	acctNames := a.knownAccountNames()
	entry := LogEntryDTO{
		ID:        uuid.NewString(),
		Timestamp: time.Now().Format(time.RFC3339),
		Level:     level,
		Category:  category,
		Message:   sanitizeLogText(message, acctNames...),
		Detail:    sanitizeLogText(detail, acctNames...),
	}

	a.logsMu.Lock()
	a.logs = append([]LogEntryDTO{entry}, a.logs...)
	if len(a.logs) > maxInMemoryLogs {
		a.logs = a.logs[:maxInMemoryLogs]
	}
	a.logsMu.Unlock()

	// Append redacted entry to persistent diagnostic log file
	path := logFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			line := fmt.Sprintf("[%s] [%s] [%s] %s", entry.Timestamp, strings.ToUpper(entry.Level), entry.Category, entry.Message)
			if entry.Detail != "" {
				line += " | " + entry.Detail
			}
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "log:entry", entry)
	}
}

func (a *App) ListLogs() []LogEntryDTO {
	a.logsMu.RLock()
	defer a.logsMu.RUnlock()

	out := make([]LogEntryDTO, len(a.logs))
	copy(out, a.logs)
	return out
}

func (a *App) ClearLogs() []LogEntryDTO {
	a.logsMu.Lock()
	a.logs = nil
	a.logsMu.Unlock()
	return []LogEntryDTO{}
}

func (a *App) ExportLogs() (string, error) {
	if a.ctx == nil {
		return "", errors.New("application not initialized")
	}
	dest, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Export Redacted Activity Logs",
		DefaultFilename: fmt.Sprintf("ipatool-logs-%s.log", time.Now().Format("20060102-150405")),
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Log Files (*.log)", Pattern: "*.log"},
			{DisplayName: "Text Files (*.txt)", Pattern: "*.txt"},
		},
	})
	if err != nil || dest == "" {
		return "", err
	}

	acctNames := a.knownAccountNames()
	entries := a.ListLogs()
	var b strings.Builder
	b.WriteString("# ipatool-gui diagnostic log (PII & credentials automatically redacted)\n")
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		msg := sanitizeLogText(e.Message, acctNames...)
		detail := sanitizeLogText(e.Detail, acctNames...)
		b.WriteString(fmt.Sprintf("[%s] [%s] [%s] %s", e.Timestamp, strings.ToUpper(e.Level), e.Category, msg))
		if detail != "" {
			b.WriteString(" | " + detail)
		}
		b.WriteByte('\n')
	}

	if err := os.WriteFile(dest, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

func (a *App) RevealLogFile() error {
	path := logFilePath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, []byte(""), 0o600)
	}
	return openPathInOS(path, true)
}
