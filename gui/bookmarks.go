package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type VersionBookmarkDTO struct {
	ID                string `json:"id"`
	AppID             int64  `json:"appId"`
	BundleID          string `json:"bundleID"`
	AppName           string `json:"appName"`
	Developer         string `json:"developer,omitempty"`
	ArtworkURL        string `json:"artworkUrl,omitempty"`
	Platform          string `json:"platform"`
	ExternalVersionID string `json:"externalVersionID,omitempty"`
	DisplayVersion    string `json:"displayVersion"`
	Tag               string `json:"tag,omitempty"`
	Note              string `json:"note,omitempty"`
	CreatedAt         string `json:"createdAt"`
}

type BookmarkExportFile struct {
	SchemaVersion int                  `json:"schemaVersion"`
	ExportedAt    string               `json:"exportedAt"`
	Bookmarks     []VersionBookmarkDTO `json:"bookmarks"`
}

func bookmarksFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".ipatool")
	} else {
		dir = filepath.Join(dir, "ipatool-gui")
	}
	return filepath.Join(dir, "bookmarks.json")
}

func loadBookmarksFromDisk() []VersionBookmarkDTO {
	data, err := os.ReadFile(bookmarksFilePath())
	if err != nil {
		return []VersionBookmarkDTO{}
	}
	var list []VersionBookmarkDTO
	if err := json.Unmarshal(data, &list); err != nil {
		return []VersionBookmarkDTO{}
	}
	return list
}

func saveBookmarksToDisk(list []VersionBookmarkDTO) error {
	path := bookmarksFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (a *App) ListBookmarks() []VersionBookmarkDTO {
	a.bookmarksMu.RLock()
	defer a.bookmarksMu.RUnlock()

	out := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(out, a.bookmarks)
	return out
}

func (a *App) SaveBookmark(item VersionBookmarkDTO) ([]VersionBookmarkDTO, error) {
	if strings.TrimSpace(item.AppName) == "" && strings.TrimSpace(item.BundleID) == "" && item.AppID == 0 {
		return nil, errors.New("app name, bundle ID, or app ID is required")
	}
	if item.AppName == "" {
		item.AppName = item.BundleID
	}
	if item.Platform == "" {
		item.Platform = "iphone"
	}

	a.bookmarksMu.Lock()
	if item.ID == "" {
		item.ID = uuid.NewString()
		item.CreatedAt = time.Now().Format(time.RFC3339)
		a.bookmarks = append([]VersionBookmarkDTO{item}, a.bookmarks...)
	} else {
		updated := false
		for i := range a.bookmarks {
			if a.bookmarks[i].ID == item.ID {
				if item.CreatedAt == "" {
					item.CreatedAt = a.bookmarks[i].CreatedAt
				}
				a.bookmarks[i] = item
				updated = true
				break
			}
		}
		if !updated {
			if item.CreatedAt == "" {
				item.CreatedAt = time.Now().Format(time.RFC3339)
			}
			a.bookmarks = append([]VersionBookmarkDTO{item}, a.bookmarks...)
		}
	}
	err := saveBookmarksToDisk(a.bookmarks)
	out := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(out, a.bookmarks)
	a.bookmarksMu.Unlock()

	if err != nil {
		return nil, err
	}
	a.addLog("info", "bookmark", "Saved version bookmark", item.AppName+" "+item.DisplayVersion)
	return out, nil
}

func (a *App) DeleteBookmark(id string) ([]VersionBookmarkDTO, error) {
	a.bookmarksMu.Lock()
	next := make([]VersionBookmarkDTO, 0, len(a.bookmarks))
	for _, b := range a.bookmarks {
		if b.ID != id {
			next = append(next, b)
		}
	}
	a.bookmarks = next
	err := saveBookmarksToDisk(a.bookmarks)
	out := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(out, a.bookmarks)
	a.bookmarksMu.Unlock()

	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) ExportBookmarks() (string, error) {
	if a.ctx == nil {
		return "", errors.New("application not initialized")
	}
	dest, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Export Version Bookmarks",
		DefaultFilename: "ipatool-bookmarks.json",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "JSON Files (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || dest == "" {
		return "", err
	}

	payload := BookmarkExportFile{
		SchemaVersion: 1,
		ExportedAt:    time.Now().Format(time.RFC3339),
		Bookmarks:     a.ListBookmarks(),
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	a.addLog("success", "bookmark", "Exported version bookmarks", dest)
	return dest, nil
}

func (a *App) ImportBookmarks() ([]VersionBookmarkDTO, error) {
	if a.ctx == nil {
		return nil, errors.New("application not initialized")
	}
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Import Version Bookmarks",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "JSON Files (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || src == "" {
		return a.ListBookmarks(), err
	}

	raw, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}

	var imported []VersionBookmarkDTO
	var wrapped BookmarkExportFile
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Bookmarks) > 0 {
		imported = wrapped.Bookmarks
	} else if err := json.Unmarshal(raw, &imported); err != nil {
		return nil, errors.New("invalid bookmarks JSON format")
	}

	a.bookmarksMu.Lock()
	existing := make(map[string]bool)
	for _, b := range a.bookmarks {
		key := strings.ToLower(b.BundleID) + "|" + b.ExternalVersionID + "|" + b.DisplayVersion
		existing[key] = true
	}

	added := 0
	for _, item := range imported {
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
	out := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(out, a.bookmarks)
	a.bookmarksMu.Unlock()

	if err != nil {
		return nil, err
	}
	a.addLog("success", "bookmark", "Imported version bookmarks", src)
	return out, nil
}
