package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type AppSettings struct {
	DownloadDir              string `json:"downloadDir"`
	DefaultPlatform          string `json:"defaultPlatform"`
	AutoPurchase             bool   `json:"autoPurchase"`
	DemoMode                 bool   `json:"demoMode"`
	Language                 string `json:"language"`
	IncludeAccountInFilename bool   `json:"includeAccountInFilename"`
	AutoLoadVersionMetadata  bool   `json:"autoLoadVersionMetadata"`
	MaxConcurrentDownloads   int                   `json:"maxConcurrentDownloads"`
	PrivacyMode              bool                  `json:"privacyMode"`
	VersionSources           []VersionSourceConfig `json:"versionSources,omitempty"`
}

func defaultSettings() AppSettings {
	home, _ := os.UserHomeDir()
	return AppSettings{
		DownloadDir:              filepath.Join(home, "Downloads", "ipatool"),
		DefaultPlatform:          "iphone",
		AutoPurchase:             true,
		DemoMode:                 false,
		Language:                 "auto",
		IncludeAccountInFilename: false,
		AutoLoadVersionMetadata:  true,
		MaxConcurrentDownloads:   2,
		PrivacyMode:              false,
		VersionSources:           defaultVersionSources(),
	}
}

func settingsFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".ipatool")
	} else {
		dir = filepath.Join(dir, "ipatool-gui")
	}
	return filepath.Join(dir, "settings.json")
}

func loadSettings() AppSettings {
	cfg := defaultSettings()
	data, err := os.ReadFile(settingsFilePath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.DownloadDir == "" {
		cfg.DownloadDir = defaultSettings().DownloadDir
	}
	cfg.VersionSources = normalizeVersionSources(cfg.VersionSources)
	return cfg
}

func saveSettings(cfg AppSettings) error {
	path := settingsFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
