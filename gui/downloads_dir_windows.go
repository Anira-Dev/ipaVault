//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func defaultDownloadsDir() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			return filepath.Clean(trimmed)
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

func isUsableDownloadDir(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	// Reject POSIX paths when restoring on Windows.
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~") {
		return false
	}
	vol := filepath.VolumeName(trimmed)
	if vol != "" {
		if _, err := os.Stat(vol + `\`); err != nil {
			return false
		}
	}
	return true
}
