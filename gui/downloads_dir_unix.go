//go:build !windows

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func defaultDownloadsDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "linux" {
		if dir := readXDGDownloadDir(home); dir != "" {
			return dir
		}
	}
	return filepath.Join(home, "Downloads")
}

func readXDGDownloadDir(home string) string {
	cfgRoot := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgRoot == "" && home != "" {
		cfgRoot = filepath.Join(home, ".config")
	}
	if cfgRoot == "" {
		return ""
	}
	f, err := os.Open(filepath.Join(cfgRoot, "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "XDG_DOWNLOAD_DIR=") {
			continue
		}
		val := strings.TrimPrefix(line, "XDG_DOWNLOAD_DIR=")
		val = strings.Trim(val, `"'`)
		if val == "" {
			return ""
		}
		if strings.HasPrefix(val, "$HOME/") && home != "" {
			return filepath.Join(home, strings.TrimPrefix(val, "$HOME/"))
		}
		if val == "$HOME" && home != "" {
			return home
		}
		if filepath.IsAbs(val) {
			return filepath.Clean(val)
		}
	}
	return ""
}

func isUsableDownloadDir(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	// Reject Windows drive paths (e.g. C:\... or D:\...) on Unix.
	if len(trimmed) >= 2 && trimmed[1] == ':' {
		return false
	}
	return filepath.IsAbs(trimmed)
}
