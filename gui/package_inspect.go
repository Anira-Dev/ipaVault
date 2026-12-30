package main

import (
	"archive/zip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/blacktop/go-macho/pkg/xar"
	"github.com/majd/ipatool/v2/pkg/appstore"
	"howett.net/plist"
)

type PackageEntryDTO struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	IsDir     bool   `json:"isDir,omitempty"`
}

type PackageDetailDTO struct {
	FileName          string            `json:"fileName"`
	Path              string            `json:"path"`
	Ext               string            `json:"ext"`
	SizeBytes         int64             `json:"sizeBytes"`
	ModifiedAt        string            `json:"modifiedAt"`
	AppName           string            `json:"appName"`
	BundleID          string            `json:"bundleID,omitempty"`
	AppID             int64             `json:"appId,omitempty"`
	ArtworkURL        string            `json:"artworkUrl,omitempty"`
	Platform          string            `json:"platform,omitempty"`
	ClientLabel       string            `json:"clientLabel,omitempty"`
	StoreVersion      string            `json:"storeVersion,omitempty"`
	BundleVersion     string            `json:"bundleVersion,omitempty"`
	BuildNumber       string            `json:"buildNumber,omitempty"`
	ExternalVersionID string            `json:"externalVersionID,omitempty"`
	AppleID           string            `json:"appleId,omitempty"`
	AppleIDMasked     string            `json:"appleIdMasked,omitempty"`
	PurchaseDate      string            `json:"purchaseDate,omitempty"`
	ArtistName        string            `json:"artistName,omitempty"`
	Genre             string            `json:"genre,omitempty"`
	SupportedDevices  []string          `json:"supportedDevices,omitempty"`
	MinimumOSVersion  string            `json:"minimumOSVersion,omitempty"`
	SDKName           string            `json:"sdkName,omitempty"`
	XcodeVersion      string            `json:"xcodeVersion,omitempty"`
	HasFairPlaySinf   bool              `json:"hasFairPlaySinf"`
	HasStoreMetadata  bool              `json:"hasStoreMetadata"`
	EntryCount        int               `json:"entryCount"`
	Entries           []PackageEntryDTO `json:"entries,omitempty"`
}

func maskEmailAddress(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		if len(email) <= 2 {
			return "***"
		}
		return email[:2] + "***"
	}
	local, domain := parts[0], parts[1]
	if len(local) <= 2 {
		return "***@" + domain
	}
	return local[:2] + "***@" + domain
}

func formatDTSDK(sdkName string, sdkBuild string) string {
	raw := strings.TrimSpace(sdkName)
	build := strings.TrimSpace(sdkBuild)
	if raw == "" && build == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	label := raw
	prefixes := []struct {
		prefix string
		name   string
	}{
		{"iphoneos", "iOS"},
		{"iphonesimulator", "iOS Simulator"},
		{"macosx", "macOS"},
		{"appletvos", "tvOS"},
		{"watchos", "watchOS"},
		{"xros", "visionOS"},
		{"visionos", "visionOS"},
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p.prefix) {
			ver := strings.TrimSpace(raw[len(p.prefix):])
			if ver != "" {
				label = p.name + " " + ver
			} else {
				label = p.name
			}
			break
		}
	}
	if build != "" {
		if label != "" {
			return fmt.Sprintf("%s (%s)", label, build)
		}
		return build
	}
	return label
}

func formatDTXcode(dtXcode string, dtXcodeBuild string) string {
	raw := strings.TrimSpace(dtXcode)
	build := strings.TrimSpace(dtXcodeBuild)
	if raw == "" && build == "" {
		return ""
	}
	label := ""
	if raw != "" {
		digits := true
		for _, r := range raw {
			if r < '0' || r > '9' {
				digits = false
				break
			}
		}
		if digits && len(raw) == 4 {
			major := strings.TrimLeft(raw[:2], "0")
			if major == "" {
				major = "0"
			}
			minor := raw[2:3]
			patch := raw[3:4]
			if patch == "0" {
				label = fmt.Sprintf("Xcode %s.%s", major, minor)
			} else {
				label = fmt.Sprintf("Xcode %s.%s.%s", major, minor, patch)
			}
		} else if digits && len(raw) == 3 {
			major := raw[0:1]
			minor := raw[1:2]
			patch := raw[2:3]
			if patch == "0" {
				label = fmt.Sprintf("Xcode %s.%s", major, minor)
			} else {
				label = fmt.Sprintf("Xcode %s.%s.%s", major, minor, patch)
			}
		} else {
			label = "Xcode " + raw
		}
	}
	if build != "" {
		if label != "" {
			return fmt.Sprintf("%s (%s)", label, build)
		}
		return build
	}
	return label
}

func parseDeviceFamilies(raw any) []string {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, item := range list {
		var code int64
		switch v := item.(type) {
		case uint64:
			code = int64(v)
		case int64:
			code = v
		case int:
			code = int64(v)
		case float64:
			code = int64(v)
		case string:
			code, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
		var name string
		switch code {
		case 1:
			name = "iPhone"
		case 2:
			name = "iPad"
		case 3:
			name = "Apple TV"
		case 4:
			name = "Apple Watch"
		case 6:
			name = "Mac"
		case 7:
			name = "Apple Vision Pro"
		}
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func plistString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		val, ok := m[k]
		if !ok || val == nil {
			continue
		}
		switch v := val.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case uint64:
			return strconv.FormatUint(v, 10)
		case int64:
			return strconv.FormatInt(v, 10)
		case int:
			return strconv.Itoa(v)
		case time.Time:
			if !v.IsZero() {
				return v.Format(time.RFC3339)
			}
		}
	}
	return ""
}

func plistInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		val, ok := m[k]
		if !ok || val == nil {
			continue
		}
		switch v := val.(type) {
		case uint64:
			return int64(v)
		case int64:
			return v
		case int:
			return int64(v)
		case float64:
			return int64(v)
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return n
			}
		}
	}
	return 0
}

func isMainAppInfoPlistPath(name string) bool {
	normalized := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "/")
	parts := strings.Split(normalized, "/")
	return len(parts) == 3 &&
		strings.EqualFold(parts[0], "Payload") &&
		strings.HasSuffix(strings.ToLower(parts[1]), ".app") &&
		strings.EqualFold(parts[2], "Info.plist")
}

func isAppSinfPath(name string) bool {
	normalized := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "/")
	lower := strings.ToLower(normalized)
	return strings.HasPrefix(lower, "payload/") &&
		strings.Contains(lower, ".app/sc_info/") &&
		strings.HasSuffix(lower, ".sinf")
}

func inspectPackageFile(filePath string) (PackageDetailDTO, error) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return PackageDetailDTO{}, err
	}
	if stat.IsDir() {
		return PackageDetailDTO{}, errors.New("path is a directory, not an installer package")
	}

	name := filepath.Base(filePath)
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".ipa" && ext != ".pkg" {
		return PackageDetailDTO{}, errors.New("only .ipa and .pkg packages can be inspected")
	}

	dto := PackageDetailDTO{
		FileName:   name,
		Path:       filePath,
		Ext:        ext,
		SizeBytes:  stat.Size(),
		ModifiedAt: stat.ModTime().Format(time.RFC3339),
		AppName:    strings.TrimSuffix(name, filepath.Ext(name)),
	}

	if ext == ".ipa" {
		if err := populateIPADetail(&dto, filePath); err != nil {
			return PackageDetailDTO{}, err
		}
	} else {
		populatePkgDetail(&dto, filePath)
	}

	return dto, nil
}

func populateIPADetail(dto *PackageDetailDTO, ipaPath string) error {
	r, err := zip.OpenReader(ipaPath)
	if err != nil {
		return fmt.Errorf("failed to open .ipa archive: %w", err)
	}
	defer r.Close()

	dto.Platform = "iphone"
	dto.ClientLabel = "iOS"

	var mainInfoPath string
	var mainInfoMap map[string]any

	entries := make([]PackageEntryDTO, 0, min(len(r.File), 600))
	for _, f := range r.File {
		normalized := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if normalized == "" || strings.HasPrefix(normalized, "__MACOSX/") {
			continue
		}

		dto.EntryCount++
		if len(entries) < 600 {
			entries = append(entries, PackageEntryDTO{
				Path:      normalized,
				SizeBytes: int64(f.UncompressedSize64),
				IsDir:     f.FileInfo().IsDir() || strings.HasSuffix(normalized, "/"),
			})
		}

		if isAppSinfPath(normalized) {
			dto.HasFairPlaySinf = true
		}

		if strings.EqualFold(normalized, "iTunesMetadata.plist") {
			dto.HasStoreMetadata = true
			if rc, oErr := f.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				rc.Close()
				if rErr == nil {
					var meta map[string]any
					if _, uErr := plist.Unmarshal(data, &meta); uErr == nil {
						if v := plistString(meta, "itemName", "playlistName"); v != "" {
							dto.AppName = v
						}
						if v := plistString(meta, "softwareVersionBundleId"); v != "" {
							dto.BundleID = v
						}
						if v := plistString(meta, "bundleShortVersionString"); v != "" {
							dto.StoreVersion = v
						}
						if v := plistString(meta, "softwareVersionExternalIdentifier"); v != "" {
							dto.ExternalVersionID = v
						}
						if v := plistInt64(meta, "itemId"); v > 0 {
							dto.AppID = v
						}
						if v := plistString(meta, "appleId", "apple-id", "userName"); v != "" {
							dto.AppleID = v
							dto.AppleIDMasked = maskEmailAddress(v)
						} else if dlInfo, ok := meta["com.apple.iTunesStore.downloadInfo"].(map[string]any); ok {
							if accInfo, ok := dlInfo["accountInfo"].(map[string]any); ok {
								if v := plistString(accInfo, "AppleID", "UserName"); v != "" {
									dto.AppleID = v
									dto.AppleIDMasked = maskEmailAddress(v)
								}
							}
						}
						if v := plistString(meta, "purchaseDate"); v != "" {
							dto.PurchaseDate = v
						}
						if v := plistString(meta, "artistName"); v != "" {
							dto.ArtistName = v
						}
						if v := plistString(meta, "genre"); v != "" {
							dto.Genre = v
						}
					}
				}
			}
		} else if isMainAppInfoPlistPath(normalized) {
			if rc, oErr := f.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				rc.Close()
				if rErr == nil {
					var info map[string]any
					if _, uErr := plist.Unmarshal(data, &info); uErr == nil {
						mainInfoPath = f.Name
						mainInfoMap = info
						if dto.AppName == strings.TrimSuffix(dto.FileName, filepath.Ext(dto.FileName)) {
							if v := plistString(info, "CFBundleDisplayName", "CFBundleName"); v != "" {
								dto.AppName = v
							}
						}
						if dto.BundleID == "" {
							dto.BundleID = plistString(info, "CFBundleIdentifier")
						}
						if v := plistString(info, "CFBundleShortVersionString"); v != "" {
							dto.BundleVersion = v
						}
						if v := plistString(info, "CFBundleVersion"); v != "" {
							dto.BuildNumber = v
						}
						if families := parseDeviceFamilies(info["UIDeviceFamily"]); len(families) > 0 {
							dto.SupportedDevices = families
							if len(families) == 1 && families[0] == "iPad" {
								dto.Platform = "ipad"
								dto.ClientLabel = "iPadOS"
							} else if len(families) == 1 && families[0] == "Apple TV" {
								dto.Platform = "appletv"
								dto.ClientLabel = "tvOS"
							} else if len(families) == 1 && families[0] == "Apple Watch" {
								dto.Platform = "watchos"
								dto.ClientLabel = "watchOS"
							} else if len(families) == 1 && families[0] == "Apple Vision Pro" {
								dto.Platform = "visionos"
								dto.ClientLabel = "visionOS"
							}
						}
						if minOS := plistString(info, "MinimumOSVersion"); minOS != "" {
							dto.MinimumOSVersion = dto.ClientLabel + " " + minOS
						} else if minMac := plistString(info, "LSMinimumSystemVersion"); minMac != "" {
							dto.MinimumOSVersion = "macOS " + minMac
						}
						dto.SDKName = formatDTSDK(
							plistString(info, "DTSDKName"),
							plistString(info, "DTSDKBuild"),
						)
						dto.XcodeVersion = formatDTXcode(
							plistString(info, "DTXcode"),
							plistString(info, "DTXcodeBuild"),
						)
					}
				}
			}
		} else if dto.ArtworkURL == "" && (strings.EqualFold(normalized, "iTunesArtwork") || strings.EqualFold(normalized, "iTunesArtwork@2x")) {
			if rc, oErr := f.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				rc.Close()
				if rErr == nil && len(data) > 0 {
					mime := http.DetectContentType(data)
					if strings.HasPrefix(mime, "image/") {
						dto.ArtworkURL = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
					}
				}
			}
		}
	}

	if mainInfoPath != "" {
		if bundleIcon := appstore.ExtractIPAIconDataURI(&r.Reader, mainInfoPath, mainInfoMap); bundleIcon != "" {
			dto.ArtworkURL = bundleIcon
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Path < entries[j].Path
	})
	dto.Entries = entries
	return nil
}

func populatePkgDetail(dto *PackageDetailDTO, pkgPath string) {
	dto.Platform = "macos"
	dto.ClientLabel = "macOS"
	dto.SupportedDevices = []string{"Mac"}

	if bundleID, ver, title := readMacPkgMetadata(pkgPath); bundleID != "" || ver != "" || title != "" {
		if bundleID != "" {
			dto.BundleID = bundleID
		}
		if ver != "" {
			dto.BundleVersion = ver
			dto.StoreVersion = ver
		}
		if title != "" {
			dto.AppName = title
		}
	}

	r, err := xar.Open(pkgPath)
	if err != nil {
		return
	}
	defer r.Close()

	entries := make([]PackageEntryDTO, 0, min(len(r.Files), 600))
	for _, f := range r.Files {
		dto.EntryCount++
		if len(entries) < 600 {
			entries = append(entries, PackageEntryDTO{
				Path:      f.Name,
				SizeBytes: int64(f.Size),
			})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Path < entries[j].Path
	})
	dto.Entries = entries
}

// InspectLocalPackage parses detailed metadata and archive entries from a local .ipa or .pkg file.
func (a *App) InspectLocalPackage(filePath string) (PackageDetailDTO, error) {
	dto, err := inspectPackageFile(filePath)
	if err != nil {
		return PackageDetailDTO{}, err
	}

	// Merge any saved metadata from download history (e.g. AppID / ArtworkURL for .pkg)
	if saved, ok := a.getSavedPackageMeta(dto.FileName); ok {
		if dto.AppName == strings.TrimSuffix(dto.FileName, filepath.Ext(dto.FileName)) && saved.AppName != "" {
			dto.AppName = saved.AppName
		}
		if dto.BundleID == "" && saved.BundleID != "" {
			dto.BundleID = saved.BundleID
		}
		if dto.StoreVersion == "" && saved.Version != "" {
			dto.StoreVersion = saved.Version
		}
		if dto.AppID == 0 && saved.AppID > 0 {
			dto.AppID = saved.AppID
		}
		if dto.ArtworkURL == "" && saved.ArtworkURL != "" {
			dto.ArtworkURL = saved.ArtworkURL
		}
	}

	// Fallback artwork/artist lookup if missing
	if a.ctx != nil && dto.ArtworkURL == "" {
		activeCountry := ""
		if store, sErr := a.ensureStore(); sErr == nil {
			if info, aErr := store.AccountInfo(); aErr == nil {
				activeCountry = countryFromStorefront(info.Account.StoreFront)
			}
		}
		if dto.AppID > 0 {
			enriched := a.itunes.enrich(a.ctx, []AppInfoDTO{{ID: dto.AppID}}, activeCountry)
			if len(enriched) > 0 {
				if dto.ArtworkURL == "" {
					dto.ArtworkURL = enriched[0].ArtworkURL
				}
				if dto.ArtistName == "" {
					dto.ArtistName = enriched[0].Developer
				}
				if dto.Genre == "" {
					dto.Genre = enriched[0].Genre
				}
			}
		} else if dto.BundleID != "" {
			if item, ok := a.itunes.lookupByBundleID(a.ctx, dto.BundleID); ok {
				art := item.ArtworkUrl512
				if art == "" {
					art = item.ArtworkUrl100
				}
				if dto.ArtworkURL == "" {
					dto.ArtworkURL = art
				}
				if dto.AppID == 0 && item.TrackID > 0 {
					dto.AppID = item.TrackID
				}
				if dto.ArtistName == "" {
					dto.ArtistName = item.ArtistName
				}
			}
		}
	}

	return dto, nil
}
