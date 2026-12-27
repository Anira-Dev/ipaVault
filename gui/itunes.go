package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type itunesItem struct {
	TrackID           int64   `json:"trackId"`
	ArtworkUrl512     string  `json:"artworkUrl512"`
	ArtworkUrl100     string  `json:"artworkUrl100"`
	ArtworkUrl60      string  `json:"artworkUrl60"`
	ArtistName        string  `json:"artistName"`
	PrimaryGenreName  string  `json:"primaryGenreName"`
	AverageUserRating float64 `json:"averageUserRating"`
	UserRatingCount   int64   `json:"userRatingCount"`
	FileSizeBytes     string  `json:"fileSizeBytes"`
	Description       string  `json:"description"`
	FormattedPrice    string  `json:"formattedPrice"`
}

type itunesResponse struct {
	Results []itunesItem `json:"results"`
}

type itunesCache struct {
	mu       sync.RWMutex
	items    map[int64]itunesItem
	byBundle map[string]itunesItem
}

func newItunesCache() *itunesCache {
	return &itunesCache{
		items:    make(map[int64]itunesItem),
		byBundle: make(map[string]itunesItem),
	}
}

func (c *itunesCache) fetchBatch(ctx context.Context, ids []string, country string) {
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	url := fmt.Sprintf("https://itunes.apple.com/lookup?id=%s", strings.Join(ids, ","))
	if country != "" {
		url += "&country=" + country
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var parsed itunesResponse
	if json.NewDecoder(resp.Body).Decode(&parsed) == nil {
		c.mu.Lock()
		for _, item := range parsed.Results {
			if item.TrackID > 0 {
				c.items[item.TrackID] = item
			}
		}
		c.mu.Unlock()
	}
}

func (c *itunesCache) enrich(ctx context.Context, apps []AppInfoDTO) []AppInfoDTO {
	var missing []string
	seen := make(map[int64]bool)

	c.mu.RLock()
	for _, a := range apps {
		if a.ID > 0 && !seen[a.ID] {
			if _, ok := c.items[a.ID]; !ok {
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
		c.fetchBatch(ctx, missing, "")

		// Fallback to CN storefront for region-exclusive apps not returned by default lookup.
		var stillMissing []string
		c.mu.RLock()
		for _, idStr := range missing {
			if id, err := strconv.ParseInt(idStr, 10, 64); err == nil {
				if _, ok := c.items[id]; !ok {
					stillMissing = append(stillMissing, idStr)
				}
			}
		}
		c.mu.RUnlock()
		if len(stillMissing) > 0 {
			c.fetchBatch(ctx, stillMissing, "cn")
		}
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	out := make([]AppInfoDTO, len(apps))
	for i, a := range apps {
		out[i] = a
		if meta, ok := c.items[a.ID]; ok {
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
			out[i].FormattedPrice = meta.FormattedPrice
			if sz, err := strconv.ParseInt(meta.FileSizeBytes, 10, 64); err == nil {
				out[i].FileSizeBytes = sz
			}
		}
	}
	return out
}
