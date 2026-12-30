package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
)

type VersionSourceConfig struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"` // "apple" or "custom"
	URLTemplate string `json:"urlTemplate,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type VersionSourceCheckDTO struct {
	ID         string `json:"id"`
	OK         bool   `json:"ok"`
	Count      int    `json:"count"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

func defaultVersionSources() []VersionSourceConfig {
	return []VersionSourceConfig{
		{
			ID:      "apple",
			Name:    "Apple App Store",
			Type:    "apple",
			Enabled: true,
		},
		{
			ID:          "bilin",
			Name:        "Bilin",
			Type:        "custom",
			URLTemplate: "https://apis.bilin.eu.org/history/{id}",
			Enabled:     true,
		},
		{
			ID:          "timbrd",
			Name:        "Timbrd",
			Type:        "custom",
			URLTemplate: "https://api.timbrd.com/apple/app-version/index.php?id={id}",
			Enabled:     true,
		},
		{
			ID:          "agzy",
			Name:        "Agzy",
			Type:        "custom",
			URLTemplate: "https://app.agzy.cn/searchVersion?appid={id}",
			Enabled:     true,
		},
		{
			ID:          "iosdump",
			Name:        "iosdump",
			Type:        "custom",
			URLTemplate: "https://iosdump.apdoilaan.work/history/{appId}",
			Enabled:     true,
		},
	}
}

func normalizeVersionSources(sources []VersionSourceConfig) []VersionSourceConfig {
	if len(sources) == 0 {
		return defaultVersionSources()
	}
	out := make([]VersionSourceConfig, 0, len(sources))
	seen := make(map[string]bool)
	hasApple := false
	for _, s := range sources {
		id := strings.TrimSpace(s.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if s.Type == "" {
			if id == "apple" {
				s.Type = "apple"
			} else {
				s.Type = "custom"
			}
		}
		if s.Type == "apple" {
			hasApple = true
		}
		if strings.TrimSpace(s.Name) == "" {
			s.Name = id
		}
		out = append(out, s)
	}
	if !hasApple {
		out = append([]VersionSourceConfig{{
			ID:      "apple",
			Name:    "Apple App Store",
			Type:    "apple",
			Enabled: true,
		}}, out...)
	}
	return out
}

// seedMissingBuiltInSources appends newly introduced built-in sources (such as Agzy in v1.1.0)
// once during settings schema upgrades without overwriting user ordering or custom sources.
func seedMissingBuiltInSources(sources []VersionSourceConfig, ids ...string) []VersionSourceConfig {
	existing := make(map[string]bool, len(sources))
	for _, s := range sources {
		existing[strings.ToLower(strings.TrimSpace(s.ID))] = true
	}
	defaultsByID := make(map[string]VersionSourceConfig)
	for _, d := range defaultVersionSources() {
		defaultsByID[strings.ToLower(d.ID)] = d
	}

	out := append([]VersionSourceConfig(nil), sources...)
	for _, id := range ids {
		key := strings.ToLower(strings.TrimSpace(id))
		if existing[key] {
			continue
		}
		if def, ok := defaultsByID[key]; ok {
			out = append(out, def)
			existing[key] = true
		}
	}
	return out
}

func buildVersionSourceURL(tpl string, appID int64) (string, error) {
	tpl = strings.TrimSpace(tpl)
	if tpl == "" {
		return "", errors.New("empty version source URL template")
	}
	idStr := strconv.FormatInt(appID, 10)
	replaced := tpl
	for _, ph := range []string{"{id}", "{appId}", "{appid}", "{APPID}"} {
		replaced = strings.ReplaceAll(replaced, ph, idStr)
	}
	parsed, err := url.Parse(replaced)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", fmt.Errorf("invalid version source URL: %s", tpl)
	}
	return replaced, nil
}

type rawThirdPartyVersionItem struct {
	BundleVersion            any `json:"bundle_version"`
	BundleShortVersionString any `json:"bundleShortVersionString"`
	ExternalIdentifier       any `json:"external_identifier"`
	VersionID                any `json:"version_id"`
	VersionIDCamel           any `json:"versionId"`
	ExternalVersionID        any `json:"externalVersionId"`
	ID                       any `json:"id"`
	DisplayVersion           any `json:"display_version"`
	Version                  any `json:"version"`
	Size                     any `json:"size"`
	SizeBytes                any `json:"size_bytes"`
	FileSize                 any `json:"fileSize"`
	FileSizeBytes            any `json:"fileSizeBytes"`
	CreatedAt                any `json:"created_at"`
	CreateTime               any `json:"createTime"`
	UpdateTime               any `json:"updateTime"`
	ReleaseDate              any `json:"release_date"`
	Date                     any `json:"date"`
	Time                     any `json:"time"`
}

func anyToCleanString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return strings.TrimSpace(t.String())
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	default:
		s := strings.TrimSpace(fmt.Sprint(t))
		if s == "<nil>" {
			return ""
		}
		return s
	}
}

func anyToInt64(v any) int64 {
	if v == nil {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

func parseFlexibleSizeBytes(v any) int64 {
	if n := anyToInt64(v); n > 0 {
		return n
	}
	s, ok := v.(string)
	if !ok {
		return 0
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0
	}
	upper := strings.ToUpper(s)
	multipliers := []struct {
		suffix string
		factor float64
	}{
		{"GIB", 1024 * 1024 * 1024},
		{"GB", 1024 * 1024 * 1024},
		{"MIB", 1024 * 1024},
		{"MB", 1024 * 1024},
		{"KIB", 1024},
		{"KB", 1024},
		{"B", 1},
	}
	for _, m := range multipliers {
		if strings.HasSuffix(upper, m.suffix) {
			numStr := strings.TrimSpace(upper[:len(upper)-len(m.suffix)])
			if f, err := strconv.ParseFloat(numStr, 64); err == nil && f > 0 {
				return int64(f * m.factor)
			}
			return 0
		}
	}
	if f, err := strconv.ParseFloat(upper, 64); err == nil && f > 0 {
		return int64(f)
	}
	return 0
}
func parseFlexibleDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return raw
}

// parseThirdPartyVersionResponse decodes Timbrd (top-level array), Bilin / iosdump
// ({data: [...]}), and similar JSON endpoints into oldest-first external version IDs
// plus preloaded display metadata (matching Apple ListVersions ordering).
func parseThirdPartyVersionResponse(body []byte) ([]string, map[string]VersionMetadataDTO, error) {
	trimmed := bytesTrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, errors.New("empty response")
	}

	var rawItems []rawThirdPartyVersionItem
	dec := json.NewDecoder(strings.NewReader(string(trimmed)))
	dec.UseNumber()

	if trimmed[0] == '[' {
		if err := dec.Decode(&rawItems); err != nil {
			return nil, nil, fmt.Errorf("failed to parse version array: %w", err)
		}
	} else if trimmed[0] == '{' {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return nil, nil, fmt.Errorf("failed to parse version envelope: %w", err)
		}
		var arrBytes json.RawMessage
		for _, key := range []string{"data", "results", "versions", "items"} {
			if candidate, ok := envelope[key]; ok && len(bytesTrimSpace(candidate)) > 0 && bytesTrimSpace(candidate)[0] == '[' {
				arrBytes = candidate
				break
			}
		}
		if len(arrBytes) == 0 {
			return nil, nil, errors.New("no version array found in response")
		}
		d2 := json.NewDecoder(strings.NewReader(string(arrBytes)))
		d2.UseNumber()
		if err := d2.Decode(&rawItems); err != nil {
			return nil, nil, fmt.Errorf("failed to parse nested version array: %w", err)
		}
	} else {
		return nil, nil, errors.New("unexpected non-JSON response")
	}

	type parsedRow struct {
		idNum int64
		vid   string
		meta  VersionMetadataDTO
	}
	rows := make([]parsedRow, 0, len(rawItems))
	seen := make(map[string]bool, len(rawItems))

	for _, item := range rawItems {
		vid := anyToCleanString(item.ExternalIdentifier)
		if vid == "" {
			vid = anyToCleanString(item.ExternalVersionID)
		}
		if vid == "" {
			vid = anyToCleanString(item.VersionIDCamel)
		}
		if vid == "" {
			vid = anyToCleanString(item.VersionID)
		}
		if vid == "" {
			vid = anyToCleanString(item.ID)
		}
		if vid == "" || seen[vid] {
			continue
		}
		seen[vid] = true

		ver := anyToCleanString(item.BundleVersion)
		if ver == "" {
			ver = anyToCleanString(item.BundleShortVersionString)
		}
		if ver == "" {
			ver = anyToCleanString(item.DisplayVersion)
		}
		if ver == "" {
			ver = anyToCleanString(item.Version)
		}
		if ver == "" {
			ver = vid
		}

		sz := parseFlexibleSizeBytes(item.Size)
		if sz <= 0 {
			sz = parseFlexibleSizeBytes(item.SizeBytes)
		}
		if sz <= 0 {
			sz = parseFlexibleSizeBytes(item.FileSize)
		}
		if sz <= 0 {
			sz = parseFlexibleSizeBytes(item.FileSizeBytes)
		}

		dateStr := parseFlexibleDate(anyToCleanString(item.CreatedAt))
		if dateStr == "" {
			dateStr = parseFlexibleDate(anyToCleanString(item.CreateTime))
		}
		if dateStr == "" {
			dateStr = parseFlexibleDate(anyToCleanString(item.UpdateTime))
		}
		if dateStr == "" {
			dateStr = parseFlexibleDate(anyToCleanString(item.ReleaseDate))
		}
		if dateStr == "" {
			dateStr = parseFlexibleDate(anyToCleanString(item.Date))
		}
		if dateStr == "" {
			dateStr = parseFlexibleDate(anyToCleanString(item.Time))
		}

		idNum, _ := strconv.ParseInt(vid, 10, 64)
		rows = append(rows, parsedRow{
			idNum: idNum,
			vid:   vid,
			meta: VersionMetadataDTO{
				ExternalVersionID: vid,
				DisplayVersion:    ver,
				ReleaseDate:       dateStr,
				SizeBytes:         sz,
			},
		})
	}

	if len(rows) == 0 {
		return nil, nil, errors.New("source returned 0 historical versions")
	}

	// Normalize to oldest-first (ascending external version ID, matching Apple ListVersions)
	// so the frontend's reverse() always presents newest versions at the top.
	if len(rows) > 1 && rows[0].idNum > 0 && rows[len(rows)-1].idNum > 0 && rows[0].idNum > rows[len(rows)-1].idNum {
		slices.Reverse(rows)
	}

	ids := make([]string, 0, len(rows))
	metaMap := make(map[string]VersionMetadataDTO, len(rows))
	for _, r := range rows {
		ids = append(ids, r.vid)
		metaMap[r.vid] = r.meta
	}
	return ids, metaMap, nil
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func fetchThirdPartyVersions(ctx context.Context, src VersionSourceConfig, appID int64) ([]string, map[string]VersionMetadataDTO, error) {
	if appID <= 0 {
		return nil, nil, errors.New("numeric App ID is required for third-party version sources")
	}
	endpoint, err := buildVersionSourceURL(src.URLTemplate, appID)
	if err != nil {
		return nil, nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, nil, err
	}
	return parseThirdPartyVersionResponse(body)
}

// CheckVersionSource tests connectivity and latency of one configured version source using WeChat (414478124).
func (a *App) CheckVersionSource(src VersionSourceConfig) VersionSourceCheckDTO {
	start := time.Now()
	const sampleAppID int64 = 414478124

	if src.Type == "apple" {
		store, err := a.ensureStore()
		if err != nil {
			return VersionSourceCheckDTO{ID: src.ID, OK: false, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}
		}
		info, err := store.AccountInfo()
		if err != nil {
			return VersionSourceCheckDTO{ID: src.ID, OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "sign in required"}
		}
		out, err := store.ListVersions(appstore.ListVersionsInput{
			Context:  a.ctx,
			Account:  info.Account,
			App:      appstore.App{ID: sampleAppID, BundleID: "com.tencent.xin"},
			Platform: appstore.PlatformIPhone,
		})
		if err != nil {
			return VersionSourceCheckDTO{ID: src.ID, OK: false, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}
		}
		return VersionSourceCheckDTO{
			ID:         src.ID,
			OK:         len(out.ExternalVersionIdentifiers) > 0,
			Count:      len(out.ExternalVersionIdentifiers),
			DurationMs: time.Since(start).Milliseconds(),
		}
	}

	ids, _, err := fetchThirdPartyVersions(a.ctx, src, sampleAppID)
	if err != nil {
		return VersionSourceCheckDTO{
			ID:         src.ID,
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}
	}
	return VersionSourceCheckDTO{
		ID:         src.ID,
		OK:         true,
		Count:      len(ids),
		DurationMs: time.Since(start).Milliseconds(),
	}
}
