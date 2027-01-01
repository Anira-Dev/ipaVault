package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func makeSolidTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	c := color.RGBA{R: 0, G: 122, B: 255, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestIconProxySSRFAndRedirectGuard(t *testing.T) {
	pngBytes := makeSolidTestPNG(t, 32, 32)
	var upstreamHits atomic.Int32

	handler := &iconProxyHandler{
		cache: make(map[string]cachedIcon),
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				upstreamHits.Add(1)
				if req.URL.Path == "/fail" {
					return nil, errors.New("dial tcp timeout")
				}
				if req.URL.Path == "/empty" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"image/png"}},
						Body:       io.NopCloser(bytes.NewReader(nil)),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(pngBytes)),
				}, nil
			}),
		},
	}

	// Non-/_icon path must return 404
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/other", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown path, got %d", rec.Code)
	}

	// SSRF & URL smuggling attempts must all be rejected with 400
	blockedURLs := []string{
		"",
		"http://is1-ssl.mzstatic.com/image/thumb/a.png",
		"https://evil.com/icon.png",
		"https://mzstatic.com.evil.com/icon.png",
		"https://evilmzstatic.com/icon.png",
		"https://mzstatic.com@evil.com/icon.png",
		"https://is1-ssl.mzstatic.com:8443/icon.png",
		"https://127.0.0.1/icon.png",
		"https://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
		"https://is1-ssl.mzstatic.com/a b.png",
	}
	for _, raw := range blockedURLs {
		req := httptest.NewRequest(http.MethodGet, "/_icon?u="+url.QueryEscape(raw), nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for blocked URL %q, got %d", raw, w.Code)
		}
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("blocked URLs must never reach upstream, got %d hits", upstreamHits.Load())
	}

	// Valid Apple CDN URL succeeds and caches subsequent requests
	validURL := "https://is1-ssl.mzstatic.com/image/thumb/Purple211/v4/test/AppIcon.png"
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/_icon?u="+url.QueryEscape(validURL), nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("attempt %d: expected 200 for valid icon URL, got %d", i+1, w.Code)
		}
		if w.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("expected image/png, got %q", w.Header().Get("Content-Type"))
		}
		if len(w.Body.Bytes()) == 0 {
			t.Fatalf("expected non-empty PNG body")
		}
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("expected 1 upstream hit due to caching, got %d", upstreamHits.Load())
	}

	// Upstream network failure & empty body return 502
	for _, path := range []string{"/fail", "/empty"} {
		u := "https://is1-ssl.mzstatic.com" + path
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/_icon?u="+url.QueryEscape(u), nil))
		if w.Code != http.StatusBadGateway {
			t.Errorf("expected 502 for %s, got %d", path, w.Code)
		}
	}

	// Redirect policy guard on production HTTP client
	client := newIconHTTPClient()
	mustRejectRedirect := func(target string, hops int) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		via := make([]*http.Request, hops)
		if err := client.CheckRedirect(req, via); err == nil {
			t.Errorf("expected CheckRedirect to reject %q (hops=%d)", target, hops)
		}
	}
	mustRejectRedirect("https://evil.com/p.png", 1)
	mustRejectRedirect("http://is1-ssl.mzstatic.com/p.png", 1)
	mustRejectRedirect("https://is1-ssl.mzstatic.com/p.png", 5)

	okReq, _ := http.NewRequest(http.MethodGet, "https://is2-ssl.mzstatic.com/p.png", nil)
	if err := client.CheckRedirect(okReq, make([]*http.Request, 2)); err != nil {
		t.Fatalf("expected valid mzstatic HTTPS redirect to succeed, got %v", err)
	}
}

func TestBookmarksCRUDAndDiskPersistence(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("HOME", cfgDir)

	app := &App{}

	// Reject empty bookmark
	if _, err := app.SaveBookmark(VersionBookmarkDTO{}); err == nil {
		t.Fatal("expected error when saving empty bookmark")
	}

	// Create bookmark with defaults
	list, err := app.SaveBookmark(VersionBookmarkDTO{
		AppID:             444934666,
		BundleID:          "com.tencent.mqq",
		AppName:           "QQ",
		DisplayVersion:    "9.0.0",
		ExternalVersionID: "865000000",
		Tag:               "养老版",
	})
	if err != nil {
		t.Fatalf("SaveBookmark create failed: %v", err)
	}
	if len(list) != 1 || list[0].ID == "" || list[0].Platform != "iphone" || list[0].CreatedAt == "" {
		t.Fatalf("unexpected created bookmark: %+v", list)
	}
	createdID := list[0].ID
	createdAt := list[0].CreatedAt

	// Update in place preserves CreatedAt
	updated, err := app.SaveBookmark(VersionBookmarkDTO{
		ID:                createdID,
		AppID:             444934666,
		BundleID:          "com.tencent.mqq",
		AppName:           "QQ",
		DisplayVersion:    "9.0.0",
		ExternalVersionID: "865000000",
		Tag:               "养老版, 经典",
		Note:              "流畅不卡顿",
	})
	if err != nil {
		t.Fatalf("SaveBookmark update failed: %v", err)
	}
	if len(updated) != 1 || updated[0].CreatedAt != createdAt || updated[0].Note != "流畅不卡顿" {
		t.Fatalf("unexpected updated bookmark: %+v", updated)
	}

	// Verify disk persistence round-trip
	reloaded := loadBookmarksFromDisk()
	if len(reloaded) != 1 || reloaded[0].ID != createdID || reloaded[0].Note != "流畅不卡顿" {
		t.Fatalf("disk reload mismatch: %+v", reloaded)
	}

	// Delete bookmark
	afterDel, err := app.DeleteBookmark(createdID)
	if err != nil {
		t.Fatalf("DeleteBookmark failed: %v", err)
	}
	if len(afterDel) != 0 || len(loadBookmarksFromDisk()) != 0 {
		t.Fatalf("expected bookmarks to be empty after delete")
	}
}

func TestWirelessTunnelRefcountCloseAndManager(t *testing.T) {
	var closedCount atomic.Int32
	tun := &activeWirelessTunnel{
		udid: "00008150-TEST-UDID",
		onClosed: func() {
			closedCount.Add(1)
		},
	}

	if !tun.acquire() {
		t.Fatal("expected initial acquire to succeed")
	}
	if !tun.acquire() {
		t.Fatal("expected nested acquire to succeed")
	}
	tun.release()
	if closedCount.Load() != 0 {
		t.Fatal("tunnel must not close while refCount > 0")
	}
	tun.release()
	if closedCount.Load() != 0 {
		t.Fatal("tunnel must wait for idle TTL rather than closing synchronously")
	}

	// Explicit Close is idempotent and prevents future acquire
	_ = tun.Close()
	_ = tun.Close()
	if closedCount.Load() != 1 {
		t.Fatalf("expected onClosed once, got %d", closedCount.Load())
	}
	if tun.acquire() {
		t.Fatal("expected acquire after Close to return false")
	}

	// Manager closeUDID and closeAll clean up tracked entries
	mgr := newWirelessTunnelManager()
	var c1, c2 atomic.Int32
	t1 := &activeWirelessTunnel{udid: "u1", onClosed: func() { c1.Add(1) }}
	t2 := &activeWirelessTunnel{udid: "u2", onClosed: func() { c2.Add(1) }}
	mgr.tunnels["u1"] = t1
	mgr.tunnels["u2"] = t2

	mgr.closeUDID("u1")
	if c1.Load() != 1 || c2.Load() != 0 {
		t.Fatalf("closeUDID unexpected counts: c1=%d c2=%d", c1.Load(), c2.Load())
	}
	mgr.closeAll()
	if c2.Load() != 1 || len(mgr.tunnels) != 0 {
		t.Fatalf("closeAll failed: c2=%d remaining=%d", c2.Load(), len(mgr.tunnels))
	}
}

func TestParseWirelessRSDHandshakeValidationAndPortTypes(t *testing.T) {
	// Missing UniqueDeviceID
	if _, _, err := parseWirelessRSDHandshake(map[string]any{
		"MessageType": "Handshake",
		"Properties":  map[string]any{},
		"Services":    map[string]any{},
	}); err == nil {
		t.Fatal("expected error for missing UniqueDeviceID")
	}

	// Wrong MessageType
	if _, _, err := parseWirelessRSDHandshake(map[string]any{
		"MessageType": "Other",
		"Properties":  map[string]any{"UniqueDeviceID": "UDID-1"},
		"Services":    map[string]any{},
	}); err == nil {
		t.Fatal("expected error for unexpected MessageType")
	}

	// Missing Services
	if _, _, err := parseWirelessRSDHandshake(map[string]any{
		"MessageType": "Handshake",
		"Properties":  map[string]any{"UniqueDeviceID": "UDID-1"},
	}); err == nil {
		t.Fatal("expected error for missing Services")
	}

	// Supports string/uint64/int64/float64 ports and infers DeviceClass from ProductType
	resp, info, err := parseWirelessRSDHandshake(map[string]any{
		"MessageType": "Handshake",
		"Properties": map[string]any{
			"UniqueDeviceID": "UDID-IPAD",
			"ProductVersion": "18.2",
			"ProductType":    "iPad16,3",
		},
		"Services": map[string]any{
			"svc.string": map[string]any{"Port": "5001"},
			"svc.uint64": map[string]any{"Port": uint64(5002)},
			"svc.int64":  map[string]any{"Port": int64(5003)},
			"svc.float":  map[string]any{"Port": float64(5004)},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.OSVersion != "18.2" || info.Model != "iPad16,3" || info.DeviceClass != "iPad" {
		t.Fatalf("unexpected parsed info: %+v", info)
	}
	if resp.GetPort("svc.string") != 5001 || resp.GetPort("svc.uint64") != 5002 ||
		resp.GetPort("svc.int64") != 5003 || resp.GetPort("svc.float") != 5004 {
		t.Fatalf("unexpected parsed ports: %+v", resp.Services)
	}
}
