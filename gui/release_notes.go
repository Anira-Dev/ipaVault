package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	appStoreWebUserAgent       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"
	releaseNotesHitTTL         = 6 * time.Hour
	releaseNotesMissTTL        = 2 * time.Minute
	releaseNotesPerCountryWait = 6 * time.Second
	releaseNotesDiskCacheMax   = 200
	maxReleaseNotesBytes       = 8 * 1024 * 1024
)

type VersionReleaseNoteDTO struct {
	Version     string `json:"version"`
	ReleaseDate string `json:"releaseDate,omitempty"`
	Notes       string `json:"notes"`
}

type cachedReleaseNotes struct {
	FetchedAt time.Time                        `json:"fetchedAt"`
	Notes     map[string]VersionReleaseNoteDTO `json:"notes"`
}

var (
	releaseNotesCacheMu   sync.RWMutex
	releaseNotesCache     = make(map[string]cachedReleaseNotes)
	releaseNotesLoadOnce  sync.Once
	releaseNotesSaveTimer *time.Timer
)

// GetVersionReleaseNotes fetches version history release notes for an App Store app
// from Apple's public App Store web product page (`serialized-server-data`) with an
// iTunes Lookup fallback for the latest version. Results are keyed by display version.
func (a *App) GetVersionReleaseNotes(appID int64, country string, language string) (map[string]VersionReleaseNoteDTO, error) {
	if appID <= 0 {
		return map[string]VersionReleaseNoteDTO{}, nil
	}

	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}

	countries := resolveReleaseNoteCountries(country, a.activeAccountCountry())
	lang := normalizeReleaseNoteLanguage(language)

	for _, cc := range countries {
		cacheKey := fmt.Sprintf("%d|%s|%s", appID, cc, lang)
		if cached, ok := getCachedReleaseNotes(cacheKey); ok {
			if len(cached) > 0 {
				return cached, nil
			}
			continue
		}

		ctx, cancel := context.WithTimeout(parent, releaseNotesPerCountryWait)
		notes, err := fetchAppStorePageReleaseNotes(ctx, appID, cc, lang)
		cancel()

		if err == nil && len(notes) > 0 {
			putCachedReleaseNotes(cacheKey, notes)
			return notes, nil
		}
		putCachedReleaseNotes(cacheKey, map[string]VersionReleaseNoteDTO{})
	}

	// Fallback: fetch latest version releaseNotes from iTunes Lookup API.
	for _, cc := range countries {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		note, ok := fetchLookupLatestReleaseNote(ctx, appID, cc)
		cancel()
		if ok {
			out := map[string]VersionReleaseNoteDTO{note.Version: note}
			if len(countries) > 0 {
				putCachedReleaseNotes(fmt.Sprintf("%d|%s|%s", appID, countries[0], lang), out)
			}
			return out, nil
		}
	}

	return map[string]VersionReleaseNoteDTO{}, nil
}

func (a *App) activeAccountCountry() string {
	store, err := a.ensureStore()
	if err != nil {
		return ""
	}
	info, err := store.AccountInfo()
	if err != nil {
		return ""
	}
	return countryFromStorefront(info.Account.StoreFront)
}

func resolveReleaseNoteCountries(primary string, accountCountry string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(cc string) {
		cc = normalizeCountryCode(cc)
		if len(cc) != 2 || seen[cc] {
			return
		}
		seen[cc] = true
		out = append(out, cc)
	}
	add(primary)
	add(accountCountry)
	add("us")
	add("cn")
	return out
}

func normalizeReleaseNoteLanguage(language string) string {
	l := strings.ToLower(strings.TrimSpace(language))
	switch {
	case strings.HasPrefix(l, "zh"):
		return "zh-CN"
	case strings.HasPrefix(l, "en"):
		return "en-US"
	case l != "":
		return strings.TrimSpace(language)
	default:
		return "zh-CN"
	}
}

func releaseNotesCachePath() string {
	return filepath.Join(appConfigDir(), "release-notes-cache.json")
}

func ensureReleaseNotesDiskLoaded() {
	releaseNotesLoadOnce.Do(func() {
		data, err := os.ReadFile(releaseNotesCachePath())
		if err != nil || len(data) == 0 {
			return
		}
		var disk map[string]cachedReleaseNotes
		if err := json.Unmarshal(data, &disk); err != nil {
			return
		}
		now := time.Now()
		releaseNotesCacheMu.Lock()
		for k, v := range disk {
			if len(v.Notes) > 0 && now.Sub(v.FetchedAt) <= releaseNotesHitTTL {
				releaseNotesCache[k] = v
			}
		}
		releaseNotesCacheMu.Unlock()
	})
}

func scheduleReleaseNotesCacheSave() {
	releaseNotesCacheMu.Lock()
	if releaseNotesSaveTimer != nil {
		releaseNotesSaveTimer.Stop()
	}
	releaseNotesSaveTimer = time.AfterFunc(800*time.Millisecond, func() {
		saveReleaseNotesCacheToDisk()
	})
	releaseNotesCacheMu.Unlock()
}

func saveReleaseNotesCacheToDisk() {
	now := time.Now()
	type item struct {
		key   string
		entry cachedReleaseNotes
	}
	releaseNotesCacheMu.RLock()
	items := make([]item, 0, len(releaseNotesCache))
	for k, v := range releaseNotesCache {
		if len(v.Notes) > 0 && now.Sub(v.FetchedAt) <= releaseNotesHitTTL {
			items = append(items, item{key: k, entry: v})
		}
	}
	releaseNotesCacheMu.RUnlock()

	if len(items) == 0 {
		return
	}
	if len(items) > releaseNotesDiskCacheMax {
		sort.Slice(items, func(i, j int) bool {
			return items[i].entry.FetchedAt.After(items[j].entry.FetchedAt)
		})
		items = items[:releaseNotesDiskCacheMax]
	}

	out := make(map[string]cachedReleaseNotes, len(items))
	for _, it := range items {
		out[it.key] = it.entry
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return
	}
	target := releaseNotesCachePath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, target)
}

func getCachedReleaseNotes(key string) (map[string]VersionReleaseNoteDTO, bool) {
	ensureReleaseNotesDiskLoaded()
	releaseNotesCacheMu.RLock()
	entry, ok := releaseNotesCache[key]
	releaseNotesCacheMu.RUnlock()
	if !ok {
		return nil, false
	}
	ttl := releaseNotesHitTTL
	if len(entry.Notes) == 0 {
		ttl = releaseNotesMissTTL
	}
	if time.Since(entry.FetchedAt) > ttl {
		return nil, false
	}
	out := make(map[string]VersionReleaseNoteDTO, len(entry.Notes))
	for k, v := range entry.Notes {
		out[k] = v
	}
	return out, true
}

func putCachedReleaseNotes(key string, notes map[string]VersionReleaseNoteDTO) {
	ensureReleaseNotesDiskLoaded()
	cp := make(map[string]VersionReleaseNoteDTO, len(notes))
	for k, v := range notes {
		cp[k] = v
	}
	releaseNotesCacheMu.Lock()
	if len(releaseNotesCache) > releaseNotesDiskCacheMax {
		now := time.Now()
		for k, v := range releaseNotesCache {
			ttl := releaseNotesHitTTL
			if len(v.Notes) == 0 {
				ttl = releaseNotesMissTTL
			}
			if now.Sub(v.FetchedAt) > ttl {
				delete(releaseNotesCache, k)
			}
		}
	}
	releaseNotesCache[key] = cachedReleaseNotes{
		FetchedAt: time.Now(),
		Notes:     cp,
	}
	releaseNotesCacheMu.Unlock()
	if len(cp) > 0 {
		scheduleReleaseNotesCacheSave()
	}
}

func fetchAppStorePageReleaseNotes(ctx context.Context, appID int64, country string, language string) (map[string]VersionReleaseNoteDTO, error) {
	endpoint := fmt.Sprintf("https://apps.apple.com/%s/app/id%d?l=%s", country, appID, language)
	return fetchAppStorePageReleaseNotesFromURL(ctx, endpoint, country, language)
}

func fetchAppStorePageReleaseNotesFromURL(ctx context.Context, endpoint string, country string, language string) (map[string]VersionReleaseNoteDTO, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", appStoreWebUserAgent)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", language+",en;q=0.5")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("apps.apple.com returned HTTP %d", resp.StatusCode)
	}
	if resp.Request != nil && resp.Request.URL != nil {
		landedPath := strings.ToLower(resp.Request.URL.Path)
		if !strings.HasPrefix(landedPath, "/"+country+"/") || !strings.Contains(landedPath, "/app/") {
			return nil, fmt.Errorf("apps.apple.com redirected to %s", resp.Request.URL.Path)
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseNotesBytes))
	if err != nil {
		return nil, err
	}
	return parseReleaseNotesFromAppStoreHTML(string(body)), nil
}

func parseReleaseNotesFromAppStoreHTML(html string) map[string]VersionReleaseNoteDTO {
	rawJSON := extractSerializedServerData(html)
	if rawJSON == "" {
		return map[string]VersionReleaseNoteDTO{}
	}

	var decoded any
	if err := json.Unmarshal([]byte(rawJSON), &decoded); err != nil {
		return map[string]VersionReleaseNoteDTO{}
	}

	notes := make(map[string]VersionReleaseNoteDTO)
	var visit func(v any, depth int)
	visit = func(v any, depth int) {
		if depth >= 40 || v == nil {
			return
		}
		switch node := v.(type) {
		case map[string]any:
			if kind, _ := node["$kind"].(string); kind == "TitledParagraph" {
				text, _ := node["text"].(string)
				subtitle, _ := node["primarySubtitle"].(string)
				ver := extractReleaseNoteVersion(subtitle)
				cleanText := strings.TrimSpace(text)
				if ver != "" && cleanText != "" {
					secSub, _ := node["secondarySubtitle"].(string)
					released := parseAppleWebDate(secSub)
					if existing, exists := notes[ver]; exists {
						if existing.ReleaseDate == "" && released != "" {
							existing.ReleaseDate = released
						}
						if len(cleanText) > len(existing.Notes) {
							existing.Notes = cleanText
						}
						notes[ver] = existing
					} else {
						notes[ver] = VersionReleaseNoteDTO{
							Version:     ver,
							ReleaseDate: released,
							Notes:       cleanText,
						}
					}
				}
			}
			for _, child := range node {
				visit(child, depth+1)
			}
		case []any:
			for _, child := range node {
				visit(child, depth+1)
			}
		}
	}
	visit(decoded, 0)
	return notes
}

func extractSerializedServerData(html string) string {
	markerIdx := strings.Index(html, `id="serialized-server-data"`)
	if markerIdx < 0 {
		return ""
	}
	afterMarker := html[markerIdx:]
	openIdx := strings.IndexByte(afterMarker, '>')
	if openIdx < 0 {
		return ""
	}
	content := afterMarker[openIdx+1:]
	closeIdx := strings.Index(content, "</script>")
	if closeIdx < 0 {
		return ""
	}
	return strings.TrimSpace(content[:closeIdx])
}

// extractReleaseNoteVersion extracts the version string from subtitles like
// "版本 9.5.5", "Version 1.2.3", or "9.5.0".
func extractReleaseNoteVersion(subtitle string) string {
	subtitle = strings.TrimSpace(subtitle)
	if subtitle == "" {
		return ""
	}
	fields := strings.Fields(subtitle)
	token := subtitle
	if len(fields) > 0 {
		token = fields[len(fields)-1]
	}
	trimmed := strings.TrimFunc(token, func(r rune) bool {
		return (r < '0' || r > '9') && r != '.'
	})
	if trimmed == "" || trimmed[0] < '0' || trimmed[0] > '9' {
		return ""
	}
	return trimmed
}

// parseAppleWebDate parses Apple's web serialized timestamps such as
// "Wed Dec 30 2026 03:04:48 GMT+0000 (Coordinated Universal Time)".
func parseAppleWebDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.Index(raw, " ("); idx > 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	for _, layout := range []string{
		"Mon Jan 02 2006 15:04:05 GMT-0700",
		"Mon Jan 2 2006 15:04:05 GMT-0700",
		time.RFC3339,
		time.RFC3339Nano,
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func fetchLookupLatestReleaseNote(ctx context.Context, appID int64, country string) (VersionReleaseNoteDTO, bool) {
	endpoint := fmt.Sprintf("https://itunes.apple.com/lookup?id=%d&country=%s", appID, country)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return VersionReleaseNoteDTO{}, false
	}
	req.Header.Set("User-Agent", appStoreWebUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return VersionReleaseNoteDTO{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return VersionReleaseNoteDTO{}, false
	}

	var parsed struct {
		Results []struct {
			Version                   string `json:"version"`
			ReleaseNotes              string `json:"releaseNotes"`
			CurrentVersionReleaseDate string `json:"currentVersionReleaseDate"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Results) == 0 {
		return VersionReleaseNoteDTO{}, false
	}
	r := parsed.Results[0]
	ver := strings.TrimSpace(r.Version)
	notes := strings.TrimSpace(r.ReleaseNotes)
	if ver == "" || notes == "" {
		return VersionReleaseNoteDTO{}, false
	}
	return VersionReleaseNoteDTO{
		Version:     ver,
		ReleaseDate: parseFlexibleDate(r.CurrentVersionReleaseDate),
		Notes:       notes,
	}, true
}
