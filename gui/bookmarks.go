package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/majd/ipatool/v2/pkg/appstore"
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
	SizeBytes         int64  `json:"sizeBytes,omitempty"`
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
	return filepath.Join(appConfigDir(), "bookmarks.json")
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
	dest, err := a.saveFileDialog(
		a.tr("导出版本书签", "Export Version Bookmarks"),
		"ipavault-bookmarks.json",
		[][2]string{{a.tr("JSON 文件 (*.json)", "JSON Files (*.json)"), "*.json"}},
	)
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
	src, err := a.openFileDialog(
		a.tr("导入版本书签", "Import Version Bookmarks"),
		"",
		a.tr("JSON 文件 (*.json)", "JSON Files (*.json)"),
		"*.json",
	)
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

// HydrateBookmarkSizes concurrently backfills missing SizeBytes for existing saved bookmarks
// using (1) in-memory version metadata cache, (2) fast third-party version archives, or
// (3) Apple App Store metadata if signed in, persisting resolved sizes to bookmarks.json.
func (a *App) HydrateBookmarkSizes() []VersionBookmarkDTO {
	a.bookmarksMu.RLock()
	var missing []VersionBookmarkDTO
	for _, b := range a.bookmarks {
		if b.SizeBytes <= 0 && strings.TrimSpace(b.ExternalVersionID) != "" && (b.AppID > 0 || strings.TrimSpace(b.BundleID) != "") {
			missing = append(missing, b)
		}
	}
	a.bookmarksMu.RUnlock()

	if len(missing) == 0 {
		return a.ListBookmarks()
	}

	sources := normalizeVersionSources(a.GetSettings().VersionSources)
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}

	var (
		store   appstore.AppStore
		acc     appstore.Account
		hasAuth bool
	)
	if s, err := a.ensureStore(); err == nil {
		if info, aErr := s.AccountInfo(); aErr == nil {
			store = s
			acc = info.Account
			hasAuth = true
		}
	}

	type sizeResult struct {
		id        string
		sizeBytes int64
	}
	resCh := make(chan sizeResult, len(missing))
	jobCh := make(chan VersionBookmarkDTO, len(missing))
	for _, item := range missing {
		jobCh <- item
	}
	close(jobCh)

	workers := 6
	if len(missing) < workers {
		workers = len(missing)
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for bm := range jobCh {
				plat := bm.Platform
				if plat == "" {
					plat = "iphone"
				}
				// 1. Check in-memory version metadata cache first (instant)
				if cached, ok := a.getCachedVersionMeta(bm.AppID, bm.BundleID, plat, bm.ExternalVersionID); ok && cached.SizeBytes > 0 {
					resCh <- sizeResult{id: bm.ID, sizeBytes: cached.SizeBytes}
					continue
				}

				// 2. Try fast third-party archive metadata for non-macOS apps with AppID
				if bm.AppID > 0 && plat != "macos" {
					if fast := prefetchFastThirdPartyMetadata(parent, sources, bm.AppID); len(fast) > 0 {
						if m, ok := fast[bm.ExternalVersionID]; ok && m.SizeBytes > 0 {
							resCh <- sizeResult{id: bm.ID, sizeBytes: m.SizeBytes}
							continue
						}
					}
				}

				// 3. Fall back to Apple official GetVersionMetadata when signed in
				if hasAuth {
					parsedPlat, pErr := appstore.ParsePlatform(plat)
					if pErr != nil {
						continue
					}
					itemCtx, cancel := context.WithTimeout(parent, 10*time.Second)
					out, gErr := store.GetVersionMetadata(appstore.GetVersionMetadataInput{
						Context:   itemCtx,
						Account:   acc,
						App:       appstore.App{ID: bm.AppID, BundleID: bm.BundleID},
						VersionID: bm.ExternalVersionID,
						Platform:  parsedPlat,
					})
					cancel()
					if gErr == nil && out.SizeBytes > 0 {
						resCh <- sizeResult{id: bm.ID, sizeBytes: out.SizeBytes}
					}
				}
			}
		}()
	}
	wg.Wait()
	close(resCh)

	resolved := make(map[string]int64)
	for r := range resCh {
		if r.sizeBytes > 0 {
			resolved[r.id] = r.sizeBytes
		}
	}
	if len(resolved) == 0 {
		return a.ListBookmarks()
	}

	a.bookmarksMu.Lock()
	changed := false
	for i := range a.bookmarks {
		if sz, ok := resolved[a.bookmarks[i].ID]; ok && a.bookmarks[i].SizeBytes <= 0 {
			a.bookmarks[i].SizeBytes = sz
			changed = true
		}
	}
	if changed {
		_ = saveBookmarksToDisk(a.bookmarks)
	}
	out := make([]VersionBookmarkDTO, len(a.bookmarks))
	copy(out, a.bookmarks)
	a.bookmarksMu.Unlock()
	return out
}
