package main

import (
	"os"
	"path/filepath"
	"sync"
)

const (
	appConfigDirName    = "ipaVault"
	legacyConfigDirName = "ipatool-gui"
)

var migrateConfigOnce sync.Once

// appConfigDir returns the persistent configuration directory for ipaVault,
// automatically migrating legacy ipatool-gui files on first launch without
// overwriting existing ipaVault files or disturbing system keychain accounts.
func appConfigDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		newDir := filepath.Join(home, ".ipaVault")
		oldDir := filepath.Join(home, ".ipatool")
		migrateConfigOnce.Do(func() {
			migrateLegacyConfigFiles(oldDir, newDir)
		})
		return newDir
	}

	newDir := filepath.Join(base, appConfigDirName)
	oldDir := filepath.Join(base, legacyConfigDirName)
	migrateConfigOnce.Do(func() {
		migrateLegacyConfigFiles(oldDir, newDir)
	})
	return newDir
}

func migrateLegacyConfigFiles(oldDir, newDir string) {
	if oldDir == "" || newDir == "" || oldDir == newDir {
		return
	}
	info, err := os.Stat(oldDir)
	if err != nil || !info.IsDir() {
		return
	}

	filePairs := [][2]string{
		{"settings.json", "settings.json"},
		{"bookmarks.json", "bookmarks.json"},
		{"profiles.json", "profiles.json"},
		{"package-meta.json", "package-meta.json"},
		{"ipatool-gui.log", "ipavault.log"},
	}

	createdDir := false
	for _, pair := range filePairs {
		src := filepath.Join(oldDir, pair[0])
		dst := filepath.Join(newDir, pair[1])

		if _, err := os.Stat(dst); err == nil {
			continue // Never overwrite existing ipaVault data
		}
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		if !createdDir {
			if err := os.MkdirAll(newDir, 0o755); err != nil {
				return
			}
			createdDir = true
		}
		_ = os.WriteFile(dst, data, 0o600)
	}
}
