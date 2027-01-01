package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

var backupURLUserinfoRe = regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`)

// BackupSettingsDTO is an explicit allowlist of non-account preferences safe to export.
// Apple Account IDs, emails, profiles, cookies, and keychain passphrases are NEVER included.
type BackupSettingsDTO struct {
	DownloadDir              string                `json:"downloadDir,omitempty"`
	DefaultPlatform          string                `json:"defaultPlatform"`
	AutoPurchase             bool                  `json:"autoPurchase"`
	DemoMode                 bool                  `json:"demoMode"`
	Language                 string                `json:"language"`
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

type BackupFile struct {
	SchemaVersion       int                  `json:"schemaVersion"`
	App                 string               `json:"app"`
	ExportedAt          string               `json:"exportedAt"`
	ContainsAccountData bool                 `json:"containsAccountData"`
	Settings            BackupSettingsDTO    `json:"settings"`
	Bookmarks           []VersionBookmarkDTO `json:"bookmarks"`
}

type BackupImportResultDTO struct {
	Settings       AppSettings          `json:"settings"`
	Bookmarks      []VersionBookmarkDTO `json:"bookmarks"`
	AddedBookmarks int                  `json:"addedBookmarks"`
	Restored       bool                 `json:"restored"`
}

func sanitizeVersionSourcesForBackup(list []VersionSourceConfig) []VersionSourceConfig {
	normalized := normalizeVersionSources(list)
	out := make([]VersionSourceConfig, 0, len(normalized))
	for _, src := range normalized {
		item := src
		if item.URLTemplate != "" {
			item.URLTemplate = backupURLUserinfoRe.ReplaceAllString(item.URLTemplate, "$1")
		}
		out = append(out, item)
	}
	return out
}

func buildBackupPayload(cfg AppSettings, bookmarks []VersionBookmarkDTO) BackupFile {
	bms := make([]VersionBookmarkDTO, 0, len(bookmarks))
	for _, b := range bookmarks {
		bms = append(bms, VersionBookmarkDTO{
			ID:                b.ID,
			AppID:             b.AppID,
			BundleID:          b.BundleID,
			AppName:           b.AppName,
			Developer:         b.Developer,
			ArtworkURL:        b.ArtworkURL,
			Platform:          b.Platform,
			ExternalVersionID: b.ExternalVersionID,
			DisplayVersion:    b.DisplayVersion,
			SizeBytes:         b.SizeBytes,
			Tag:               b.Tag,
			Note:              b.Note,
			CreatedAt:         b.CreatedAt,
		})
	}

	return BackupFile{
		SchemaVersion:       2,
		App:                 "ipaVault",
		ExportedAt:          time.Now().Format(time.RFC3339),
		ContainsAccountData: false,
		Settings: BackupSettingsDTO{
			DownloadDir:              cfg.DownloadDir,
			DefaultPlatform:          cfg.DefaultPlatform,
			AutoPurchase:             cfg.AutoPurchase,
			DemoMode:                 cfg.DemoMode,
			Language:                 cfg.Language,
			IncludeAccountInFilename: cfg.IncludeAccountInFilename,
			AutoLoadVersionMetadata:  cfg.AutoLoadVersionMetadata,
			MaxConcurrentDownloads:   cfg.MaxConcurrentDownloads,
			PrivacyMode:              cfg.PrivacyMode,
			StripMetadataOnDownload:  cfg.StripMetadataOnDownload,
			AutoCheckUpdates:         cfg.AutoCheckUpdates,
			CloseToTray:              cfg.CloseToTray,
			ShowLogs:                 cfg.ShowLogs,
			GlassMode:                normalizeGlassMode(cfg.GlassMode),
			ProxyMode:                normalizeProxyMode(cfg.ProxyMode, cfg.ProxyURL),
			ProxyURL:                 backupURLUserinfoRe.ReplaceAllString(strings.TrimSpace(cfg.ProxyURL), "$1"),
			VersionSources:           sanitizeVersionSourcesForBackup(cfg.VersionSources),
		},
		Bookmarks: bms,
	}
}

func parseBackupPayload(raw []byte, current AppSettings) (AppSettings, []VersionBookmarkDTO, error) {
	type parsedBackupSettings struct {
		DownloadDir              string                `json:"downloadDir,omitempty"`
		DefaultPlatform          string                `json:"defaultPlatform"`
		AutoPurchase             *bool                 `json:"autoPurchase,omitempty"`
		DemoMode                 *bool                 `json:"demoMode,omitempty"`
		Language                 string                `json:"language"`
		IncludeAccountInFilename *bool                 `json:"includeAccountInFilename,omitempty"`
		AutoLoadVersionMetadata  *bool                 `json:"autoLoadVersionMetadata,omitempty"`
		MaxConcurrentDownloads   int                   `json:"maxConcurrentDownloads"`
		PrivacyMode              *bool                 `json:"privacyMode,omitempty"`
		StripMetadataOnDownload  *bool                 `json:"stripMetadataOnDownload,omitempty"`
		AutoCheckUpdates         *bool                 `json:"autoCheckUpdates,omitempty"`
		CloseToTray              *bool                 `json:"closeToTray,omitempty"`
		ShowLogs                 *bool                 `json:"showLogs,omitempty"`
		GlassMode                string                `json:"glassMode,omitempty"`
		ProxyMode                string                `json:"proxyMode,omitempty"`
		ProxyURL                 string                `json:"proxyUrl,omitempty"`
		VersionSources           []VersionSourceConfig `json:"versionSources,omitempty"`
	}
	var parsed struct {
		SchemaVersion int                   `json:"schemaVersion"`
		Settings      *parsedBackupSettings `json:"settings"`
		Bookmarks     []VersionBookmarkDTO  `json:"bookmarks"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return current, nil, errors.New("invalid backup JSON format")
	}
	if parsed.Settings == nil && parsed.Bookmarks == nil {
		return current, nil, errors.New("backup file contains neither settings nor bookmarks")
	}

	next := current
	if parsed.Settings != nil {
		s := parsed.Settings
		if isUsableDownloadDir(s.DownloadDir) {
			next.DownloadDir = strings.TrimSpace(s.DownloadDir)
		} else if strings.TrimSpace(next.DownloadDir) == "" {
			next.DownloadDir = defaultDownloadsDir()
		}
		if strings.TrimSpace(s.DefaultPlatform) != "" {
			next.DefaultPlatform = strings.TrimSpace(s.DefaultPlatform)
		}
		if s.Language == "auto" || s.Language == "zh-CN" || s.Language == "en" {
			next.Language = s.Language
		}
		if s.AutoPurchase != nil {
			next.AutoPurchase = *s.AutoPurchase
		}
		if s.DemoMode != nil {
			next.DemoMode = *s.DemoMode
		}
		if s.IncludeAccountInFilename != nil {
			next.IncludeAccountInFilename = *s.IncludeAccountInFilename
		}
		if s.AutoLoadVersionMetadata != nil {
			next.AutoLoadVersionMetadata = *s.AutoLoadVersionMetadata
		}
		if s.PrivacyMode != nil {
			next.PrivacyMode = *s.PrivacyMode
		}
		if s.StripMetadataOnDownload != nil {
			next.StripMetadataOnDownload = *s.StripMetadataOnDownload
		}
		if s.AutoCheckUpdates != nil {
			next.AutoCheckUpdates = *s.AutoCheckUpdates
		}
		if s.CloseToTray != nil {
			next.CloseToTray = *s.CloseToTray
		}
		if s.ShowLogs != nil {
			next.ShowLogs = *s.ShowLogs
		}
		if strings.TrimSpace(s.GlassMode) != "" {
			next.GlassMode = normalizeGlassMode(s.GlassMode)
		}
		if strings.TrimSpace(s.ProxyURL) == "" {
			next.ProxyURL = ""
		} else if _, pErr := validateProxyURL(s.ProxyURL); pErr == nil {
			next.ProxyURL = backupURLUserinfoRe.ReplaceAllString(strings.TrimSpace(s.ProxyURL), "$1")
		}
		next.ProxyMode = normalizeProxyMode(s.ProxyMode, next.ProxyURL)
		if s.MaxConcurrentDownloads >= 1 && s.MaxConcurrentDownloads <= 5 {
			next.MaxConcurrentDownloads = s.MaxConcurrentDownloads
		} else if s.MaxConcurrentDownloads > 5 {
			next.MaxConcurrentDownloads = 5
		} else if next.MaxConcurrentDownloads < 1 {
			next.MaxConcurrentDownloads = 2
		}
		if len(s.VersionSources) > 0 {
			next.VersionSources = sanitizeVersionSourcesForBackup(s.VersionSources)
		}
	}
	next.VersionSources = normalizeVersionSources(next.VersionSources)
	if parsed.SchemaVersion < 2 {
		next.VersionSources = seedMissingBuiltInSources(next.VersionSources, "agzy")
	}

	return next, parsed.Bookmarks, nil
}

func (a *App) ExportBackup() (string, error) {
	defaultName := fmt.Sprintf("ipavault-backup-%s.json", time.Now().Format("20060102"))
	dest, err := a.saveFileDialog(
		a.tr("导出设置与书签备份", "Export Settings & Bookmarks Backup"),
		defaultName,
		[][2]string{{a.tr("JSON 文件 (*.json)", "JSON Files (*.json)"), "*.json"}},
	)
	if err != nil || dest == "" {
		return "", err
	}

	payload := buildBackupPayload(a.GetSettings(), a.ListBookmarks())
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	a.addLog("success", "system", "Exported settings & bookmarks backup (no account data)", dest)
	return dest, nil
}

func (a *App) ImportBackup() (*BackupImportResultDTO, error) {
	src, err := a.openFileDialog(
		a.tr("导入设置与书签备份", "Import Settings & Bookmarks Backup"),
		"",
		a.tr("JSON 文件 (*.json)", "JSON Files (*.json)"),
		"*.json",
	)
	if err != nil || src == "" {
		return &BackupImportResultDTO{
			Settings:  a.GetSettings(),
			Bookmarks: a.ListBookmarks(),
			Restored:  false,
		}, err
	}

	raw, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}

	nextSettings, importedBookmarks, err := parseBackupPayload(raw, a.GetSettings())
	if err != nil {
		return nil, err
	}

	updatedSettings, err := a.UpdateSettings(nextSettings)
	if err != nil {
		return nil, err
	}

	a.bookmarksMu.Lock()
	existing := make(map[string]bool, len(a.bookmarks))
	for _, b := range a.bookmarks {
		key := strings.ToLower(b.BundleID) + "|" + b.ExternalVersionID + "|" + b.DisplayVersion
		existing[key] = true
	}

	added := 0
	for _, item := range importedBookmarks {
		if strings.TrimSpace(item.AppName) == "" && strings.TrimSpace(item.BundleID) == "" && item.AppID == 0 {
			continue
		}
		key := strings.ToLower(item.BundleID) + "|" + item.ExternalVersionID + "|" + item.DisplayVersion
		if existing[key] {
			continue
		}
		if item.ID == "" {
			item.ID = uuid.NewString()
		}
		if item.CreatedAt == "" {
			item.CreatedAt = time.Now().Format(time.RFC3339)
		}
		if item.Platform == "" {
			item.Platform = "iphone"
		}
		a.bookmarks = append(a.bookmarks, item)
		existing[key] = true
		added++
	}
	err = saveBookmarksToDisk(a.bookmarks)
	outBookmarks := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(outBookmarks, a.bookmarks)
	a.bookmarksMu.Unlock()
	if err != nil {
		return nil, err
	}

	a.addLog("success", "system", "Imported settings & bookmarks backup", fmt.Sprintf("%s (+%d bookmarks)", src, added))
	return &BackupImportResultDTO{
		Settings:       updatedSettings,
		Bookmarks:      outBookmarks,
		AddedBookmarks: added,
		Restored:       true,
	}, nil
}
