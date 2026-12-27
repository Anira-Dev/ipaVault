package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
)

type itunesItem struct {
	TrackID           int64    `json:"trackId"`
	TrackName         string   `json:"trackName"`
	BundleID          string   `json:"bundleId"`
	Version           string   `json:"version"`
	Kind              string   `json:"kind"`
	SupportedDevices  []string `json:"supportedDevices"`
	ArtworkUrl512     string   `json:"artworkUrl512"`
	ArtworkUrl100     string   `json:"artworkUrl100"`
	ArtworkUrl60      string   `json:"artworkUrl60"`
	ArtistName        string   `json:"artistName"`
	PrimaryGenreName  string   `json:"primaryGenreName"`
	AverageUserRating float64  `json:"averageUserRating"`
	UserRatingCount   int64    `json:"userRatingCount"`
	FileSizeBytes     string   `json:"fileSizeBytes"`
	Description       string   `json:"description"`
	FormattedPrice    string   `json:"formattedPrice"`
	Price             float64  `json:"price"`
	Currency          string   `json:"currency"`
}

// searchCatalog queries Apple's public iTunes Search API directly with a clean browser User-Agent.
// Sending Apple Configurator's User-Agent causes Apple's catalog search to filter out certain
// consumer apps (such as Mi Home / 米家) from exact-name queries.
func (c *itunesCache) searchCatalog(
	ctx context.Context,
	term string,
	country string,
	limit int64,
	platform appstore.Platform,
) ([]AppInfoDTO, error) {
	cc := normalizeCountryCode(country)
	if cc == "" {
		cc = "us"
	}

	searchKey := fmt.Sprintf("%s|%s|%d|%s", cc, strings.ToLower(string(platform)), limit, strings.ToLower(strings.TrimSpace(term)))
	if cached, ok := c.getCachedSearch(searchKey); ok {
		return cached, nil
	}

	var entity string
	switch platform {
	case "", appstore.PlatformIPhone:
		entity = "software"
	case appstore.PlatformIPad:
		entity = "iPadSoftware"
	case appstore.PlatformMacOS:
		entity = "macSoftware"
	case appstore.PlatformAppleTV:
		entity = "software,tvSoftware"
	case appstore.PlatformWatchOS:
		entity = "software,watchSoftware"
	default:
		return nil, fmt.Errorf("platform %q uses storefront search", platform)
	}

	params := url.Values{}
	params.Set("term", term)
	params.Set("country", cc)
	params.Set("media", "software")
	params.Set("entity", entity)
	params.Set("limit", strconv.FormatInt(limit, 10))

	endpoint := "https://itunes.apple.com/search?" + params.Encode()
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("iTunes search returned HTTP %d", resp.StatusCode)
	}

	var parsed itunesResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	out := make([]AppInfoDTO, 0, len(parsed.Results))
	for _, item := range parsed.Results {
		if item.TrackID <= 0 {
			continue
		}
		if platform == appstore.PlatformWatchOS {
			hasWatch := false
			for _, dev := range item.SupportedDevices {
				if strings.HasPrefix(dev, "Watch") {
					hasWatch = true
					break
				}
			}
			if !hasWatch {
				continue
			}
		}

		artwork := item.ArtworkUrl512
		if artwork == "" {
			artwork = item.ArtworkUrl100
		}
		if artwork == "" {
			artwork = item.ArtworkUrl60
		}
		dto := AppInfoDTO{
			ID:             item.TrackID,
			BundleID:       item.BundleID,
			Name:           item.TrackName,
			Version:        item.Version,
			Price:          item.Price,
			ArtworkURL:     artwork,
			Developer:      item.ArtistName,
			Genre:          item.PrimaryGenreName,
			Rating:         item.AverageUserRating,
			RatingCount:    item.UserRatingCount,
			Description:    item.Description,
			FormattedPrice: item.FormattedPrice,
		}
		if dto.FormattedPrice == "" && item.Price > 0 {
			dto.FormattedPrice = formatStorefrontPrice(item.Price, item.Currency, cc)
		}
		if sz, sErr := strconv.ParseInt(item.FileSizeBytes, 10, 64); sErr == nil {
			dto.FileSizeBytes = sz
		}
		out = append(out, dto)
	}

	c.seedFromDTOs(cc, out)
	c.putCachedSearch(searchKey, out)
	return out, nil
}

type itunesResponse struct {
	Results []itunesItem `json:"results"`
}

type itunesCacheKey struct {
	country string
	id      int64
}

type cachedSearchEntry struct {
	expiresAt time.Time
	apps      []AppInfoDTO
}

type itunesCache struct {
	mu          sync.RWMutex
	items       map[itunesCacheKey]itunesItem
	notFound    map[itunesCacheKey]bool
	byBundle    map[string]itunesItem
	searchCache map[string]cachedSearchEntry
}

func newItunesCache() *itunesCache {
	return &itunesCache{
		items:       make(map[itunesCacheKey]itunesItem),
		notFound:    make(map[itunesCacheKey]bool),
		byBundle:    make(map[string]itunesItem),
		searchCache: make(map[string]cachedSearchEntry),
	}
}

func (c *itunesCache) getCachedSearch(key string) ([]AppInfoDTO, bool) {
	c.mu.RLock()
	entry, ok := c.searchCache[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	out := make([]AppInfoDTO, len(entry.apps))
	copy(out, entry.apps)
	return out, true
}

func (c *itunesCache) putCachedSearch(key string, apps []AppInfoDTO) {
	cp := make([]AppInfoDTO, len(apps))
	copy(cp, apps)
	c.mu.Lock()
	if c.searchCache == nil {
		c.searchCache = make(map[string]cachedSearchEntry)
	}
	// Keep cache bounded
	if len(c.searchCache) > 64 {
		now := time.Now()
		for k, v := range c.searchCache {
			if now.After(v.expiresAt) {
				delete(c.searchCache, k)
			}
		}
	}
	c.searchCache[key] = cachedSearchEntry{
		expiresAt: time.Now().Add(5 * time.Minute),
		apps:      cp,
	}
	c.mu.Unlock()
}

func normalizeCountryCode(country string) string {
	return strings.ToLower(strings.TrimSpace(country))
}

func (c *itunesCache) get(country string, id int64) (itunesItem, bool) {
	cc := normalizeCountryCode(country)
	c.mu.RLock()
	defer c.mu.RUnlock()
	if item, ok := c.items[itunesCacheKey{country: cc, id: id}]; ok {
		return item, true
	}
	for _, fallback := range []string{"us", "cn", ""} {
		if fallback == cc {
			continue
		}
		if item, ok := c.items[itunesCacheKey{country: fallback, id: id}]; ok {
			return item, true
		}
	}
	return itunesItem{}, false
}

func (c *itunesCache) fetchBatch(ctx context.Context, ids []string, country string) bool {
	cc := normalizeCountryCode(country)
	url := fmt.Sprintf("https://itunes.apple.com/lookup?id=%s", strings.Join(ids, ","))
	if cc != "" {
		url += "&country=" + cc
	}

	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(350 * time.Millisecond):
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
		if err != nil {
			cancel()
			return false
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
		req.Header.Set("Accept", "application/json")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			continue
		}
		var parsed itunesResponse
		decErr := json.NewDecoder(resp.Body).Decode(&parsed)
		resp.Body.Close()
		cancel()
		if decErr != nil {
			continue
		}

		foundIDs := make(map[int64]bool, len(parsed.Results))
		c.mu.Lock()
		for _, item := range parsed.Results {
			if item.TrackID > 0 {
				key := itunesCacheKey{country: cc, id: item.TrackID}
				c.items[key] = item
				delete(c.notFound, key)
				foundIDs[item.TrackID] = true
			}
		}
		if c.notFound == nil {
			c.notFound = make(map[itunesCacheKey]bool)
		}
		for _, idStr := range ids {
			if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && id > 0 && !foundIDs[id] {
				c.notFound[itunesCacheKey{country: cc, id: id}] = true
			}
		}
		c.mu.Unlock()
		return true
	}
	return false
}

// seedFromDTOs warms the storefront-scoped cache using metadata already returned by iTunes Search
// so follow-up Lookup/Purchases calls avoid redundant API requests.
func (c *itunesCache) seedFromDTOs(country string, apps []AppInfoDTO) {
	cc := normalizeCountryCode(country)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range apps {
		if a.ID <= 0 || a.ArtworkURL == "" {
			continue
		}
		c.items[itunesCacheKey{country: cc, id: a.ID}] = itunesItem{
			TrackID:           a.ID,
			TrackName:         a.Name,
			BundleID:          a.BundleID,
			ArtworkUrl512:     a.ArtworkURL,
			ArtistName:        a.Developer,
			PrimaryGenreName:  a.Genre,
			AverageUserRating: a.Rating,
			UserRatingCount:   a.RatingCount,
			FileSizeBytes:     strconv.FormatInt(a.FileSizeBytes, 10),
			Description:       a.Description,
			FormattedPrice:    a.FormattedPrice,
			Price:             a.Price,
		}
	}
}

func formatStorefrontPrice(price float64, currency string, country string) string {
	if price <= 0 {
		return ""
	}
	cur := strings.ToUpper(strings.TrimSpace(currency))
	cc := normalizeCountryCode(country)
	if cur == "" {
		switch cc {
		case "cn":
			cur = "CNY"
		case "jp":
			cur = "JPY"
		case "hk":
			cur = "HKD"
		case "tw":
			cur = "TWD"
		case "gb":
			cur = "GBP"
		case "de", "fr", "it", "es", "nl":
			cur = "EUR"
		case "kr":
			cur = "KRW"
		case "ca":
			cur = "CAD"
		case "au":
			cur = "AUD"
		case "sg":
			cur = "SGD"
		case "us":
			cur = "USD"
		}
	}
	switch cur {
	case "CNY":
		return fmt.Sprintf("¥%.2f", price)
	case "JPY":
		return fmt.Sprintf("¥%.0f", price)
	case "KRW":
		return fmt.Sprintf("₩%.0f", price)
	case "TWD":
		return fmt.Sprintf("NT$%.0f", price)
	case "HKD":
		return fmt.Sprintf("HK$%.2f", price)
	case "GBP":
		return fmt.Sprintf("£%.2f", price)
	case "EUR":
		return fmt.Sprintf("€%.2f", price)
	case "CAD":
		return fmt.Sprintf("CA$%.2f", price)
	case "AUD":
		return fmt.Sprintf("A$%.2f", price)
	case "SGD":
		return fmt.Sprintf("S$%.2f", price)
	case "USD":
		return fmt.Sprintf("$%.2f", price)
	default:
		if cur != "" {
			return fmt.Sprintf("%s %.2f", cur, price)
		}
		return fmt.Sprintf("%.2f", price)
	}
}

func (c *itunesCache) enrich(ctx context.Context, apps []AppInfoDTO, country string) []AppInfoDTO {
	cc := normalizeCountryCode(country)

	var missing []string
	seen := make(map[int64]bool)

	c.mu.RLock()
	for _, a := range apps {
		if a.ID > 0 && !seen[a.ID] {
			key := itunesCacheKey{country: cc, id: a.ID}
			_, ok := c.items[key]
			_, neg := c.notFound[key]
			if !ok && !neg {
				missing = append(missing, strconv.FormatInt(a.ID, 10))
				seen[a.ID] = true
			}
		}
	}
	c.mu.RUnlock()

	if len(missing) > 0 {
		if len(missing) > 50 {
			missing = missing[:50]
		}
		// Always query the active account's storefront first so prices, currencies,
		// and localized metadata match the signed-in region.
		c.fetchBatch(ctx, missing, cc)

		// Fallback to alternate storefronts in parallel ONLY for artwork/metadata of apps
		// not listed in the active region (e.g. delisted or cross-region purchases).
		var wg sync.WaitGroup
		for _, fb := range []string{"us", "cn"} {
			if fb == cc || (fb == "us" && cc == "") {
				continue
			}
			var stillMissing []string
			c.mu.RLock()
			for _, idStr := range missing {
				if id, err := strconv.ParseInt(idStr, 10, 64); err == nil {
					_, inPrimary := c.items[itunesCacheKey{country: cc, id: id}]
					_, inFallback := c.items[itunesCacheKey{country: fb, id: id}]
					_, negFallback := c.notFound[itunesCacheKey{country: fb, id: id}]
					if !inPrimary && !inFallback && !negFallback {
						stillMissing = append(stillMissing, idStr)
					}
				}
			}
			c.mu.RUnlock()
			if len(stillMissing) > 0 {
				wg.Add(1)
				go func(region string, ids []string) {
					defer wg.Done()
					c.fetchBatch(ctx, ids, region)
				}(fb, stillMissing)
			}
		}
		wg.Wait()
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	out := make([]AppInfoDTO, len(apps))
	for i, a := range apps {
		out[i] = a

		meta, exactMatch := c.items[itunesCacheKey{country: cc, id: a.ID}]
		hasMeta := exactMatch
		if !hasMeta {
			for _, fb := range []string{"us", "cn", ""} {
				if fb == cc {
					continue
				}
				if candidate, ok := c.items[itunesCacheKey{country: fb, id: a.ID}]; ok {
					meta = candidate
					hasMeta = true
					break
				}
			}
		}

		if hasMeta {
			if meta.TrackName != "" && (out[i].Name == "" || out[i].Name == out[i].BundleID || strings.HasPrefix(out[i].Name, "App #")) {
				out[i].Name = meta.TrackName
			}
			if out[i].BundleID == "" && meta.BundleID != "" {
				out[i].BundleID = meta.BundleID
			}
			artwork := meta.ArtworkUrl512
			if artwork == "" {
				artwork = meta.ArtworkUrl100
			}
			if artwork == "" {
				artwork = meta.ArtworkUrl60
			}
			out[i].ArtworkURL = artwork
			out[i].Developer = meta.ArtistName
			out[i].Genre = meta.PrimaryGenreName
			out[i].Rating = meta.AverageUserRating
			out[i].RatingCount = meta.UserRatingCount
			out[i].Description = meta.Description
			if sz, err := strconv.ParseInt(meta.FileSizeBytes, 10, 64); err == nil {
				out[i].FileSizeBytes = sz
			}
			if exactMatch {
				out[i].NotAvailableInStorefront = false
				if meta.FormattedPrice != "" {
					out[i].FormattedPrice = meta.FormattedPrice
				} else if meta.Price > 0 {
					out[i].FormattedPrice = formatStorefrontPrice(meta.Price, meta.Currency, cc)
				}
			} else if cc != "" {
				out[i].NotAvailableInStorefront = true
			}
		} else if cc != "" && a.ID > 0 {
			out[i].NotAvailableInStorefront = true
		}

		if out[i].FormattedPrice == "" && out[i].Price > 0 {
			out[i].FormattedPrice = formatStorefrontPrice(out[i].Price, "", cc)
		}
	}
	return out
}
