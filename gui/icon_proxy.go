package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// allowedIconURLRe is a strict allowlist for Apple's artwork CDN. It is
// intentionally anchored so userinfo, ports, look-alike hosts and whitespace
// cannot be smuggled in before the validated hostname is checked below.
var allowedIconURLRe = regexp.MustCompile(`(?i)^https://(?:[a-z0-9-]+\.)*mzstatic\.com(?:/[^\s]*)?$`)

const (
	iconCacheMaxBytes   = 16 * 1024 * 1024
	iconCacheMaxEntries = 256
	iconCacheMaxSingle  = 2 * 1024 * 1024
)

type cachedIcon struct {
	data        []byte
	contentType string
}

type iconProxyHandler struct {
	mu         sync.RWMutex
	cache      map[string]cachedIcon
	cacheBytes int64
	client     *http.Client
	onLog      func(level, category, msg, detail string)
}

func newIconHandler() *iconProxyHandler {
	return &iconProxyHandler{
		cache:  make(map[string]cachedIcon),
		client: newIconHTTPClient(),
	}
}

func (h *iconProxyHandler) Clear() (int, int64) {
	if h == nil {
		return 0, 0
	}
	h.mu.Lock()
	entries := len(h.cache)
	bytesCleared := h.cacheBytes
	if entries > 0 {
		h.cache = make(map[string]cachedIcon)
		h.cacheBytes = 0
	}
	h.mu.Unlock()
	return entries, bytesCleared
}

func (h *iconProxyHandler) Stats() (int, int64) {
	if h == nil {
		return 0, 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.cache), h.cacheBytes
}

func newIconHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" || !isAllowedIconHost(req.URL.Hostname()) {
				return errors.New("redirect to untrusted host")
			}
			return nil
		},
	}
}

func (h *iconProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/_icon" {
		http.NotFound(w, r)
		return
	}

	rawURL := strings.TrimSpace(r.URL.Query().Get("u"))
	if !allowedIconURLRe.MatchString(rawURL) {
		http.Error(w, "invalid icon url", http.StatusBadRequest)
		return
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || !isAllowedIconHost(parsed.Hostname()) {
		http.Error(w, "invalid icon url", http.StatusBadRequest)
		return
	}

	h.mu.RLock()
	if item, ok := h.cache[rawURL]; ok {
		h.mu.RUnlock()
		writeCachedIcon(w, item)
		return
	}
	h.mu.RUnlock()

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	resp, err := h.client.Do(req)
	if err != nil {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		http.Error(w, "upstream status", resp.StatusCode)
		return
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil || len(body) == 0 {
		http.Error(w, "empty image", http.StatusBadGateway)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(body)
	}

	trimmed, trimmedCT := trimTransparentIcon(body, ct)
	item := cachedIcon{data: trimmed, contentType: trimmedCT}

	if len(trimmed) <= iconCacheMaxSingle {
		var evictedEntries int
		var evictedBytes int64
		h.mu.Lock()
		if prev, exists := h.cache[rawURL]; exists {
			h.cacheBytes -= int64(len(prev.data))
		}
		if len(h.cache) >= iconCacheMaxEntries || h.cacheBytes+int64(len(trimmed)) > iconCacheMaxBytes {
			evictedEntries = len(h.cache)
			evictedBytes = h.cacheBytes
			h.cache = make(map[string]cachedIcon)
			h.cacheBytes = 0
		}
		h.cache[rawURL] = item
		h.cacheBytes += int64(len(trimmed))
		logFn := h.onLog
		h.mu.Unlock()
		if evictedEntries > 0 && logFn != nil {
			logFn("info", "system", "Icon proxy cache reset (memory cap reached)", fmt.Sprintf("entries=%d bytes=%.1fMB", evictedEntries, float64(evictedBytes)/(1024*1024)))
		}
	}

	writeCachedIcon(w, item)
}

func writeCachedIcon(w http.ResponseWriter, item cachedIcon) {
	w.Header().Set("Content-Type", item.contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(item.data)
}

func isAllowedIconHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "mzstatic.com" || strings.HasSuffix(h, ".mzstatic.com")
}

// trimTransparentIcon detects macOS-style PNG icons that carry a transparent outer gutter
// (and optional soft drop shadow) and crops them to the exact solid icon body bounding box,
// while leaving full-bleed icons 100% untouched.
func trimTransparentIcon(raw []byte, contentType string) ([]byte, string) {
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || format != "png" {
		return raw, contentType
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 24 || h < 24 {
		return raw, contentType
	}

	// Quick corner check: full-bleed icons have opaque corners; return untouched immediately.
	corners := [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	}
	transparentCorners := 0
	for _, pt := range corners {
		_, _, _, a := img.At(pt[0], pt[1]).RGBA()
		if (a >> 8) < 64 {
			transparentCorners++
		}
	}
	if transparentCorners < 4 {
		return raw, contentType
	}

	// Locate tight bounding box of the solid icon body (alpha >= 210 ignores faint drop shadows).
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X-1, b.Min.Y-1

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if (a >> 8) >= 210 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}

	if maxX <= minX || maxY <= minY {
		return raw, contentType
	}

	cropW := maxX - minX + 1
	cropH := maxY - minY + 1

	// Only trim when there is a meaningful outer gutter (not already full-bleed, and not a tiny dot).
	side := cropW
	if cropH > side {
		side = cropH
	}
	ratio := float64(side) / float64(w)
	if ratio >= 0.96 || ratio < 0.50 {
		return raw, contentType
	}

	// Center a square crop around the detected solid icon body so aspect ratio stays 1:1.
	cx := (minX + maxX + 1) / 2
	cy := (minY + maxY + 1) / 2
	sx := cx - side/2
	sy := cy - side/2
	if sx < b.Min.X {
		sx = b.Min.X
	}
	if sy < b.Min.Y {
		sy = b.Min.Y
	}
	if sx+side > b.Max.X {
		sx = b.Max.X - side
	}
	if sy+side > b.Max.Y {
		sy = b.Max.Y - side
	}

	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(sx, sy), draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return raw, contentType
	}
	return buf.Bytes(), "image/png"
}
