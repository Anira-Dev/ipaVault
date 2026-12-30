package main

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blacktop/go-macho/pkg/xar"
	"github.com/majd/ipatool/v2/pkg/appstore"
	"howett.net/plist"
)

type LocalPackageDTO struct {
	FileName   string `json:"fileName"`
	Path       string `json:"path"`
	Ext        string `json:"ext"` // .ipa or .pkg
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt string `json:"modifiedAt"`
	AppName    string `json:"appName"`
	BundleID   string `json:"bundleID,omitempty"`
	Version    string `json:"version,omitempty"`
	AppID            int64  `json:"appId,omitempty"`
	ArtworkURL       string `json:"artworkUrl,omitempty"`
	Platform         string `json:"platform,omitempty"`
	HasStoreMetadata bool   `json:"hasStoreMetadata"`
}

type savedPackageMeta struct {
	AppName    string `json:"appName,omitempty"`
	BundleID   string `json:"bundleID,omitempty"`
	Version    string `json:"version,omitempty"`
	AppID      int64  `json:"appId,omitempty"`
	ArtworkURL string `json:"artworkUrl,omitempty"`
	Platform   string `json:"platform,omitempty"`
}

type cachedLocalPackage struct {
	sizeBytes   int64
	modTimeNano int64
	dto         LocalPackageDTO
}

type ipaMetadataPlist struct {
	ItemName                 string `plist:"itemName"`
	PlaylistName             string `plist:"playlistName"`
	SoftwareVersionBundleID  string `plist:"softwareVersionBundleId"`
	BundleShortVersionString string `plist:"bundleShortVersionString"`
	ItemID                   int64  `plist:"itemId"`
}

func packageMetaIndexPath() string {
	return filepath.Join(appConfigDir(), "package-meta.json")
}

func loadPackageMetaIndex() map[string]savedPackageMeta {
	data, err := os.ReadFile(packageMetaIndexPath())
	if err != nil {
		return make(map[string]savedPackageMeta)
	}
	var idx map[string]savedPackageMeta
	if err := json.Unmarshal(data, &idx); err != nil || idx == nil {
		return make(map[string]savedPackageMeta)
	}
	return idx
}

func (a *App) recordDownloadedPackageMeta(destPath string, app AppInfoDTO, version string, platform string) {
	if destPath == "" {
		return
	}
	key := strings.ToLower(filepath.Base(destPath))
	a.pkgMetaMu.Lock()
	if a.pkgMeta == nil {
		a.pkgMeta = loadPackageMetaIndex()
	}
	a.pkgMeta[key] = savedPackageMeta{
		AppName:    app.Name,
		BundleID:   app.BundleID,
		Version:    version,
		AppID:      app.ID,
		ArtworkURL: app.ArtworkURL,
		Platform:   platform,
	}
	data, err := json.MarshalIndent(a.pkgMeta, "", "  ")
	a.pkgMetaMu.Unlock()
	if err == nil {
		path := packageMetaIndexPath()
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, data, 0o600)
	}

	// Invalidate cached scan entry so next ListLocalPackages reflects freshly recorded metadata.
	a.localPkgMu.Lock()
	delete(a.localPkgCache, strings.ToLower(filepath.Clean(destPath)))
	a.localPkgMu.Unlock()
}

func (a *App) getSavedPackageMeta(fileName string) (savedPackageMeta, bool) {
	key := strings.ToLower(fileName)
	a.pkgMetaMu.RLock()
	defer a.pkgMetaMu.RUnlock()
	if a.pkgMeta == nil {
		return savedPackageMeta{}, false
	}
	m, ok := a.pkgMeta[key]
	return m, ok
}

func (a *App) ListLocalPackages() ([]LocalPackageDTO, error) {
	dir := a.GetSettings().DownloadDir
	if strings.TrimSpace(dir) == "" {
		return []LocalPackageDTO{}, nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []LocalPackageDTO{}, nil
		}
		return nil, err
	}

	type scanJob struct {
		idx         int
		name        string
		ext         string
		fullPath    string
		cacheKey    string
		sizeBytes   int64
		modTime     time.Time
		modTimeNano int64
	}

	var jobs []scanJob
	presentKeys := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".ipa" && ext != ".pkg" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(dir, name)
		cacheKey := strings.ToLower(filepath.Clean(fullPath))
		presentKeys[cacheKey] = true
		jobs = append(jobs, scanJob{
			idx:         len(jobs),
			name:        name,
			ext:         ext,
			fullPath:    fullPath,
			cacheKey:    cacheKey,
			sizeBytes:   info.Size(),
			modTime:     info.ModTime(),
			modTimeNano: info.ModTime().UnixNano(),
		})
	}

	if len(jobs) == 0 {
		a.localPkgMu.Lock()
		a.localPkgCache = make(map[string]cachedLocalPackage)
		a.localPkgMu.Unlock()
		return []LocalPackageDTO{}, nil
	}

	packages := make([]LocalPackageDTO, len(jobs))
	var uncached []scanJob

	a.localPkgMu.RLock()
	for _, job := range jobs {
		if cached, ok := a.localPkgCache[job.cacheKey]; ok &&
			cached.sizeBytes == job.sizeBytes &&
			cached.modTimeNano == job.modTimeNano {
			packages[job.idx] = cached.dto
			continue
		}
		uncached = append(uncached, job)
	}
	a.localPkgMu.RUnlock()

	// Parse uncached .ipa / .pkg archives in parallel using a bounded Go worker pool
	if len(uncached) > 0 {
		workers := 6
		if len(uncached) < workers {
			workers = len(uncached)
		}
		jobCh := make(chan scanJob, len(uncached))
		for _, j := range uncached {
			jobCh <- j
		}
		close(jobCh)

		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for job := range jobCh {
					dto := LocalPackageDTO{
						FileName:   job.name,
						Path:       job.fullPath,
						Ext:        job.ext,
						SizeBytes:  job.sizeBytes,
						ModifiedAt: job.modTime.Format(time.RFC3339),
						AppName:    strings.TrimSuffix(job.name, filepath.Ext(job.name)),
					}
					if job.ext == ".pkg" {
						dto.Platform = "macos"
					}

					// 1. Apply cached download metadata if available (covers .pkg and .ipa)
					if saved, ok := a.getSavedPackageMeta(job.name); ok {
						if saved.AppName != "" {
							dto.AppName = saved.AppName
						}
						if saved.BundleID != "" {
							dto.BundleID = saved.BundleID
						}
						if saved.Version != "" {
							dto.Version = saved.Version
						}
						if saved.AppID > 0 {
							dto.AppID = saved.AppID
						}
						if saved.ArtworkURL != "" {
							dto.ArtworkURL = saved.ArtworkURL
						}
						if saved.Platform != "" {
							dto.Platform = saved.Platform
						}
					}

					// 2. Inspect archive directly for metadata / embedded artwork
					if job.ext == ".ipa" {
						meta, artworkDataURI, hasMeta := readIPAMetadataAndArtwork(job.fullPath)
						dto.HasStoreMetadata = hasMeta
						if meta.ItemName != "" {
							dto.AppName = meta.ItemName
						} else if meta.PlaylistName != "" {
							dto.AppName = meta.PlaylistName
						}
						if meta.SoftwareVersionBundleID != "" {
							dto.BundleID = meta.SoftwareVersionBundleID
						}
						if meta.BundleShortVersionString != "" {
							dto.Version = meta.BundleShortVersionString
						}
						if meta.ItemID > 0 {
							dto.AppID = meta.ItemID
						}
						if artworkDataURI != "" {
							dto.ArtworkURL = artworkDataURI
						}
					} else if job.ext == ".pkg" {
						if pkgBundle, pkgVer, pkgTitle := readMacPkgMetadata(job.fullPath); pkgBundle != "" || pkgVer != "" || pkgTitle != "" {
							if dto.BundleID == "" && pkgBundle != "" {
								dto.BundleID = pkgBundle
							}
							if dto.Version == "" && pkgVer != "" {
								dto.Version = pkgVer
							}
							if pkgTitle != "" && dto.AppName == strings.TrimSuffix(job.name, filepath.Ext(job.name)) {
								dto.AppName = pkgTitle
							}
						}
					}

					packages[job.idx] = dto
				}
			}()
		}
		wg.Wait()
	}

	// 3. Fallback: enrich missing artwork via iTunes Lookup (by AppID batch, then parallel BundleID lookup)
	if a.ctx != nil && a.itunes != nil {
		var needIDLookup []AppInfoDTO
		for _, p := range packages {
			if p.ArtworkURL == "" && p.AppID > 0 {
				needIDLookup = append(needIDLookup, AppInfoDTO{ID: p.AppID})
			}
		}
		if len(needIDLookup) > 0 {
			activeCountry := ""
			if store, sErr := a.ensureStore(); sErr == nil {
				if info, aErr := store.AccountInfo(); aErr == nil {
					activeCountry = countryFromStorefront(info.Account.StoreFront)
				}
			}
			enriched := a.itunes.enrich(a.ctx, needIDLookup, activeCountry)
			byID := make(map[int64]string, len(enriched))
			for _, item := range enriched {
				if item.ArtworkURL != "" {
					byID[item.ID] = item.ArtworkURL
				}
			}
			for i := range packages {
				if packages[i].ArtworkURL == "" && packages[i].AppID > 0 {
					if u, ok := byID[packages[i].AppID]; ok {
						packages[i].ArtworkURL = u
					}
				}
			}
		}

		var bundleMissing []int
		for i := range packages {
			if packages[i].ArtworkURL == "" && packages[i].BundleID != "" {
				bundleMissing = append(bundleMissing, i)
			}
		}
		if len(bundleMissing) > 0 {
			var wg sync.WaitGroup
			sem := make(chan struct{}, 6)
			for _, idx := range bundleMissing {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					if item, ok := a.itunes.lookupByBundleID(a.ctx, packages[i].BundleID); ok {
						art := item.ArtworkUrl512
						if art == "" {
							art = item.ArtworkUrl100
						}
						if art != "" {
							packages[i].ArtworkURL = art
						}
						if packages[i].AppID == 0 && item.TrackID > 0 {
							packages[i].AppID = item.TrackID
						}
					}
				}(idx)
			}
			wg.Wait()
		}
	}

	// Update cache with freshly parsed & enriched entries and prune deleted files
	a.localPkgMu.Lock()
	if a.localPkgCache == nil {
		a.localPkgCache = make(map[string]cachedLocalPackage, len(jobs))
	}
	for _, job := range jobs {
		a.localPkgCache[job.cacheKey] = cachedLocalPackage{
			sizeBytes:   job.sizeBytes,
			modTimeNano: job.modTimeNano,
			dto:         packages[job.idx],
		}
	}
	for k := range a.localPkgCache {
		if !presentKeys[k] {
			delete(a.localPkgCache, k)
		}
	}
	a.localPkgMu.Unlock()

	sort.Slice(packages, func(i, j int) bool {
		return packages[i].ModifiedAt > packages[j].ModifiedAt
	})

	return packages, nil
}

func isPathWithinDir(baseDir, targetPath string) bool {
	absBase, err1 := filepath.Abs(filepath.Clean(baseDir))
	absTarget, err2 := filepath.Abs(filepath.Clean(targetPath))
	if err1 != nil || err2 != nil {
		return false
	}
	// On Windows paths are case-insensitive; normalize casing before Rel comparison.
	rel, err := filepath.Rel(strings.ToLower(absBase), strings.ToLower(absTarget))
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func (a *App) DeleteLocalPackage(filePath string) error {
	dir := a.GetSettings().DownloadDir
	if !isPathWithinDir(dir, filePath) {
		return errors.New("refusing to delete file outside the configured download directory")
	}
	target := filepath.Clean(filePath)
	ext := strings.ToLower(filepath.Ext(target))
	if ext != ".ipa" && ext != ".pkg" {
		return errors.New("only .ipa and .pkg files can be deleted")
	}
	if err := os.Remove(target); err != nil {
		return err
	}
	a.localPkgMu.Lock()
	delete(a.localPkgCache, strings.ToLower(target))
	a.localPkgMu.Unlock()
	a.addLog("info", "download", "Deleted local package", filepath.Base(target))
	return nil
}

// StripLocalPackageMetadata removes iTunesMetadata.plist from an existing local .ipa in-place
// while preserving the official App Store signature and FairPlay SINF, then returns the refreshed
// package details so the UI updates immediately.
func (a *App) StripLocalPackageMetadata(filePath string) (PackageDetailDTO, error) {
	target := filepath.Clean(strings.TrimSpace(filePath))
	if target == "" {
		return PackageDetailDTO{}, errors.New("file path is required")
	}
	if !strings.EqualFold(filepath.Ext(target), ".ipa") {
		return PackageDetailDTO{}, errors.New("only .ipa packages support removing App Store update metadata")
	}
	info, err := os.Stat(target)
	if err != nil {
		return PackageDetailDTO{}, err
	}
	if info.IsDir() {
		return PackageDetailDTO{}, errors.New("path is a directory")
	}

	before, err := a.InspectLocalPackage(target)
	if err != nil {
		return PackageDetailDTO{}, err
	}
	if !before.HasStoreMetadata {
		return before, nil
	}

	// Preserve App Store ID, localized name, and artwork in package-meta.json before stripping
	// so the local Downloads list and Package Inspector keep full store links afterward.
	ver := before.BundleVersion
	if ver == "" {
		ver = before.StoreVersion
	}
	a.recordDownloadedPackageMeta(target, AppInfoDTO{
		ID:         before.AppID,
		BundleID:   before.BundleID,
		Name:       before.AppName,
		ArtworkURL: before.ArtworkURL,
	}, ver, before.Platform)

	patchedPath, err := blockUpdatesInIPA(target)
	if err != nil {
		return PackageDetailDTO{}, err
	}
	if err := replaceFileAcrossVolumes(patchedPath, target); err != nil {
		_ = os.Remove(patchedPath)
		return PackageDetailDTO{}, err
	}

	a.localPkgMu.Lock()
	delete(a.localPkgCache, strings.ToLower(target))
	a.localPkgMu.Unlock()

	a.addLog("success", "download", "Blocked App Store updates in IPA (purchase record preserved)", filepath.Base(target))
	return a.InspectLocalPackage(target)
}

func readIPAMetadataAndArtwork(ipaPath string) (ipaMetadataPlist, string, bool) {
	r, err := zip.OpenReader(ipaPath)
	if err != nil {
		return ipaMetadataPlist{}, "", false
	}
	defer r.Close()

	var meta ipaMetadataPlist
	var hasMeta bool
	var hasInfo bool
	var infoPlistPath string
	var infoMap map[string]any
	var infoShortVer, infoBuildVer, infoBundleID, infoAppName string
	var itunesArtworkURI string

	for _, f := range r.File {
		normalized := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if !hasMeta && strings.EqualFold(normalized, "iTunesMetadata.plist") {
			rc, err := f.Open()
			if err == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 512*1024))
				rc.Close()
				if rErr == nil {
					if _, uErr := plist.Unmarshal(data, &meta); uErr == nil {
						hasMeta = true
					}
				}
			}
		} else if !hasInfo && isMainAppInfoPlistPath(normalized) {
			rc, err := f.Open()
			if err == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 512*1024))
				rc.Close()
				if rErr == nil {
					var info map[string]any
					if _, uErr := plist.Unmarshal(data, &info); uErr == nil {
						hasInfo = true
						infoPlistPath = f.Name
						infoMap = info
						infoShortVer = plistString(info, "CFBundleShortVersionString")
						infoBuildVer = plistString(info, "CFBundleVersion")
						infoBundleID = plistString(info, "CFBundleIdentifier")
						infoAppName = plistString(info, "CFBundleDisplayName", "CFBundleName")
					}
				}
			}
		} else if itunesArtworkURI == "" && (strings.EqualFold(normalized, "iTunesArtwork") || strings.EqualFold(normalized, "iTunesArtwork@2x")) {
			rc, err := f.Open()
			if err == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				rc.Close()
				if rErr == nil && len(data) > 0 {
					mime := http.DetectContentType(data)
					if strings.HasPrefix(mime, "image/") {
						itunesArtworkURI = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
					}
				}
			}
		}
		if hasMeta && hasInfo && itunesArtworkURI != "" {
			break
		}
	}

	// Prefer the real AppIcon PNG baked inside Payload/<App>.app/ (matches the exact Home Screen icon
	// of this IPA version rather than the latest App Store promotional artwork).
	artworkDataURI := ""
	if hasInfo && infoPlistPath != "" {
		artworkDataURI = appstore.ExtractIPAIconDataURI(&r.Reader, infoPlistPath, infoMap)
	}
	if artworkDataURI == "" {
		artworkDataURI = itunesArtworkURI
	}

	// Fill missing fields from Info.plist (also handles stripped no-update IPAs!)
	if meta.ItemName == "" && meta.PlaylistName == "" && infoAppName != "" {
		meta.ItemName = infoAppName
	}
	if meta.SoftwareVersionBundleID == "" && infoBundleID != "" {
		meta.SoftwareVersionBundleID = infoBundleID
	}
	shortCandidate := meta.BundleShortVersionString
	if shortCandidate == "" {
		shortCandidate = infoShortVer
	}
	meta.BundleShortVersionString = appstore.PreferReadableVersion(shortCandidate, infoBuildVer)

	return meta, artworkDataURI, hasMeta
}

// readMacPkgMetadata extracts bundle identifier, version, and title from a macOS .pkg XAR archive.
func readMacPkgMetadata(pkgPath string) (bundleID, version, title string) {
	r, err := xar.Open(pkgPath)
	if err != nil {
		return "", "", ""
	}
	defer r.Close()

	type pkgBundle struct {
		ID      string `xml:"id,attr"`
		Version string `xml:"CFBundleShortVersionString,attr"`
	}
	type pkgInfoXML struct {
		Identifier string      `xml:"identifier,attr"`
		Version    string      `xml:"version,attr"`
		Bundles    []pkgBundle `xml:"bundle"`
	}
	type distPkgRef struct {
		ID      string `xml:"id,attr"`
		Version string `xml:"version,attr"`
	}
	type distXML struct {
		Title   string       `xml:"title"`
		PkgRefs []distPkgRef `xml:"pkg-ref"`
	}

	for _, f := range r.Files {
		base := filepath.Base(f.Name)
		if base != "PackageInfo" && base != "Distribution" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 256*1024))
		rc.Close()

		if base == "PackageInfo" {
			var info pkgInfoXML
			if xml.Unmarshal(data, &info) == nil {
				if len(info.Bundles) > 0 {
					if bundleID == "" {
						bundleID = info.Bundles[0].ID
					}
					if version == "" {
						version = info.Bundles[0].Version
					}
				}
				if bundleID == "" {
					bundleID = info.Identifier
				}
				if version == "" {
					version = info.Version
				}
			}
		} else if base == "Distribution" {
			var dist distXML
			if xml.Unmarshal(data, &dist) == nil {
				if title == "" {
					title = strings.TrimSpace(dist.Title)
				}
				for _, ref := range dist.PkgRefs {
					if bundleID == "" && ref.ID != "" {
						bundleID = ref.ID
					}
					if version == "" && ref.Version != "" {
						version = ref.Version
					}
				}
			}
		}
	}
	return bundleID, version, title
}

// lookupByBundleID queries Apple's iTunes Lookup API by bundle identifier (default + CN fallback).
func (c *itunesCache) lookupByBundleID(ctx context.Context, bundleID string) (itunesItem, bool) {
	if bundleID == "" {
		return itunesItem{}, false
	}
	c.mu.RLock()
	if item, ok := c.byBundle[bundleID]; ok {
		c.mu.RUnlock()
		return item, true
	}
	c.mu.RUnlock()

	for _, country := range []string{"", "cn"} {
		endpoint := "https://itunes.apple.com/lookup?bundleId=" + url.QueryEscape(bundleID)
		if country != "" {
			endpoint += "&country=" + country
		}
		reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		var parsed itunesResponse
		ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&parsed) == nil
		resp.Body.Close()
		cancel()

		if ok && len(parsed.Results) > 0 {
			item := parsed.Results[0]
			c.mu.Lock()
			if c.byBundle == nil {
				c.byBundle = make(map[string]itunesItem)
			}
			c.byBundle[bundleID] = item
			if item.TrackID > 0 {
				c.items[itunesCacheKey{country: normalizeCountryCode(country), id: item.TrackID}] = item
			}
			c.mu.Unlock()
			return item, true
		}
	}
	return itunesItem{}, false
}
