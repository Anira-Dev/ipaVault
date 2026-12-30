package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const currentSettingsSchemaVersion = 2

const (
	GlassModeLiquid  = "liquid"
	GlassModeFrosted = "frosted"
	GlassModeSolid   = "solid"
)

func normalizeGlassMode(mode string) string {
	switch mode {
	case GlassModeLiquid, GlassModeFrosted, GlassModeSolid:
		return mode
	default:
		return GlassModeSolid
	}
}

type AppSettings struct {
	SchemaVersion            int                   `json:"schemaVersion,omitempty"`
	DownloadDir              string `json:"downloadDir"`
	DefaultPlatform          string `json:"defaultPlatform"`
	AutoPurchase             bool   `json:"autoPurchase"`
	DemoMode                 bool   `json:"demoMode"`
	Language                 string `json:"language"`
	IncludeAccountInFilename bool                  `json:"includeAccountInFilename"`
	AutoLoadVersionMetadata  bool                  `json:"autoLoadVersionMetadata"`
	MaxConcurrentDownloads   int                   `json:"maxConcurrentDownloads"`
	PrivacyMode              bool                  `json:"privacyMode"`
	StripMetadataOnDownload  bool                  `json:"stripMetadataOnDownload"`
	AutoCheckUpdates         bool                  `json:"autoCheckUpdates"`
	CloseToTray              bool                  `json:"closeToTray"`
	ShowLogs                 bool                  `json:"showLogs"`
	GlassMode                string                `json:"glassMode,omitempty"`
	ProxyMode                string                `json:"proxyMode,omitempty"`
	ProxyURL                 string                `json:"proxyUrl,omitempty"`
	VersionSources           []VersionSourceConfig `json:"versionSources,omitempty"`
}

func defaultSettings() AppSettings {
	return AppSettings{
		SchemaVersion:            currentSettingsSchemaVersion,
		DownloadDir:              defaultDownloadsDir(),
		DefaultPlatform:          "iphone",
		AutoPurchase:             true,
		DemoMode:                 false,
		Language:                 "auto",
		IncludeAccountInFilename: false,
		AutoLoadVersionMetadata:  true,
		MaxConcurrentDownloads:   2,
		PrivacyMode:              false,
		StripMetadataOnDownload:  false,
		AutoCheckUpdates:         true,
		CloseToTray:              false,
		ShowLogs:                 false,
		GlassMode:                GlassModeSolid,
		ProxyMode:                ProxyModeDirect,
		ProxyURL:                 "",
		VersionSources:           defaultVersionSources(),
	}
}

func settingsFilePath() string {
	return filepath.Join(appConfigDir(), "settings.json")
}

func loadSettings() AppSettings {
	cfg := defaultSettings()
	cfg.SchemaVersion = 0 // detect older settings files that lack schemaVersion
	data, err := os.ReadFile(settingsFilePath())
	if err != nil {
		cfg.SchemaVersion = currentSettingsSchemaVersion
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.DownloadDir == "" {
		cfg.DownloadDir = defaultSettings().DownloadDir
	}
	cfg.GlassMode = normalizeGlassMode(cfg.GlassMode)
	cfg.ProxyMode = normalizeProxyMode(cfg.ProxyMode, cfg.ProxyURL)
	cfg.VersionSources = normalizeVersionSources(cfg.VersionSources)
	if cfg.SchemaVersion < currentSettingsSchemaVersion {
		cfg.VersionSources = seedMissingBuiltInSources(cfg.VersionSources, "agzy")
		cfg.SchemaVersion = currentSettingsSchemaVersion
		_ = saveSettings(cfg)
	}
	return cfg
}

func saveSettings(cfg AppSettings) error {
	if cfg.SchemaVersion < currentSettingsSchemaVersion {
		cfg.SchemaVersion = currentSettingsSchemaVersion
	}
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
