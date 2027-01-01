package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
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

func TestIconProxyCacheByteBudgetEviction(t *testing.T) {
	bigPayload := bytes.Repeat([]byte{0x42}, 512*1024) // 512 KiB non-PNG bytes (passed through untouched)
	var evictionLogs atomic.Int32
	handler := &iconProxyHandler{
		cache: make(map[string]cachedIcon),
		onLog: func(level, category, msg, detail string) {
			if level == "info" && category == "system" && strings.Contains(msg, "Icon proxy cache reset") && strings.Contains(detail, "entries=") {
				evictionLogs.Add(1)
			}
		},
		client: &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
					Body:       io.NopCloser(bytes.NewReader(bigPayload)),
				}, nil
			}),
		},
	}

	// Request 40 distinct icons (~20 MiB > 16 MiB cap) and ensure memory stays bounded
	for i := 0; i < 40; i++ {
		u := "https://is1-ssl.mzstatic.com/image/icon_" + url.QueryEscape(string(rune('a'+(i%26)))) + "_" + string(rune('0'+(i/26))) + ".jpg"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/_icon?u="+url.QueryEscape(u), nil))
		if w.Code != http.StatusOK {
			t.Fatalf("icon %d: expected 200, got %d", i, w.Code)
		}
	}

	totalEntries, totalBytes := handler.Stats()
	if totalBytes > iconCacheMaxBytes {
		t.Fatalf("icon cache exceeded byte cap: got %d > %d", totalBytes, iconCacheMaxBytes)
	}
	if totalEntries == 0 || totalEntries > iconCacheMaxEntries {
		t.Fatalf("unexpected icon cache entry count: %d", totalEntries)
	}
	if evictionLogs.Load() == 0 {
		t.Fatal("expected icon cache eviction to emit diagnostic log")
	}

	clearedEntries, clearedBytes := handler.Clear()
	if clearedEntries != totalEntries || clearedBytes != totalBytes {
		t.Fatalf("Clear returned (%d, %d), expected (%d, %d)", clearedEntries, clearedBytes, totalEntries, totalBytes)
	}
	afterEntries, afterBytes := handler.Stats()
	if afterEntries != 0 || afterBytes != 0 {
		t.Fatalf("expected empty cache after Clear, got (%d, %d)", afterEntries, afterBytes)
	}
}

type fakeDiagnosticStore struct {
	appstore.AppStore
	closed      atomic.Int32
	idleRelease atomic.Int32
	hook        func(reason string)
}

func (f *fakeDiagnosticStore) AccountInfo() (appstore.AccountInfoOutput, error) {
	return appstore.AccountInfoOutput{}, errors.New("not signed in")
}

func (f *fakeDiagnosticStore) Close() error {
	f.closed.Add(1)
	if f.hook != nil {
		f.hook("close")
	}
	return nil
}

func (f *fakeDiagnosticStore) SetAMDCloseHook(fn func(reason string)) {
	f.hook = fn
}

func (f *fakeDiagnosticStore) ReleaseIdleAMDSession() bool {
	if f.idleRelease.Add(1) == 1 {
		if f.hook != nil {
			f.hook("background-trim")
		}
		return true
	}
	return false
}

func TestBackgroundMemoryReleaseAndStoreDiagnostics(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("HOME", cfgDir)

	s1 := &fakeDiagnosticStore{}
	s2 := &fakeDiagnosticStore{}
	iconHandler := &iconProxyHandler{
		cache: map[string]cachedIcon{
			"https://is1-ssl.mzstatic.com/a.png": {data: bytes.Repeat([]byte{1}, 128*1024), contentType: "image/png"},
		},
		cacheBytes: 128 * 1024,
	}

	app := &App{
		iconHandler: iconHandler,
		logs:        make([]LogEntryDTO, 0, 16),
	}

	app.attachStoreDiagnostics(s1)
	app.replaceStore(s1)
	app.releaseMemoryForBackground("tray-hide")

	if s1.idleRelease.Load() != 1 {
		t.Fatalf("expected ReleaseIdleAMDSession called once, got %d", s1.idleRelease.Load())
	}
	if entries, bytesLeft := iconHandler.Stats(); entries != 0 || bytesLeft != 0 {
		t.Fatalf("expected icon cache cleared on background trim, got (%d, %d)", entries, bytesLeft)
	}

	// Replacing store closes the old store cleanly
	app.attachStoreDiagnostics(s2)
	app.replaceStore(s2)
	if s1.closed.Load() != 1 {
		t.Fatalf("expected replaced store s1 closed once, got %d", s1.closed.Load())
	}

	// releaseStoreAMDIfIdle respects active downloads / queue
	app.activeDownloads = 1
	app.releaseStoreAMDIfIdle(s2)
	if s2.idleRelease.Load() != 0 {
		t.Fatalf("expected releaseStoreAMDIfIdle to skip while downloads active, got %d", s2.idleRelease.Load())
	}
	app.activeDownloads = 0
	app.releaseStoreAMDIfIdle(s2)
	if s2.idleRelease.Load() != 1 {
		t.Fatalf("expected releaseStoreAMDIfIdle to release when idle, got %d", s2.idleRelease.Load())
	}

	logs := app.ListLogs()
	var sawAMDRelease, sawBgTrim bool
	for _, entry := range logs {
		if entry.Message == "Released Unicorn Store AMD runtime" && strings.Contains(entry.Detail, "reason=background-trim") {
			sawAMDRelease = true
		}
		if entry.Message == "Released background memory" &&
			strings.Contains(entry.Detail, "reason=tray-hide") &&
			strings.Contains(entry.Detail, "amdReleased=true") &&
			strings.Contains(entry.Detail, "iconsCleared=1(") {
			sawBgTrim = true
		}
	}
	if !sawAMDRelease {
		t.Fatalf("expected AMD release diagnostic log, got logs: %+v", logs)
	}
	if !sawBgTrim {
		t.Fatalf("expected background memory trim diagnostic log, got logs: %+v", logs)
	}
}

func TestUpdateSettingsDiagnosticLogSanitizesProxyCredentials(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("HOME", cfgDir)
	t.Cleanup(func() {
		_ = applyProxySetting(ProxyModeDirect, "")
	})

	app := &App{
		settings: AppSettings{
			GlassMode:              "solid",
			ProxyMode:              "system",
			MaxConcurrentDownloads: 2,
		},
		logs: make([]LogEntryDTO, 0, 8),
	}

	secretProxy := "http://alice:super-secret-pass@127.0.0.1:19"
	updated, err := app.UpdateSettings(AppSettings{
		GlassMode:              "liquid",
		ProxyMode:              "custom",
		ProxyURL:               secretProxy,
		CloseToTray:            true,
		MaxConcurrentDownloads: 3,
		PrivacyMode:            true,
		ShowLogs:               true,
	})
	if err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	if updated.GlassMode != "liquid" || updated.ProxyMode != "custom" {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	logs := app.ListLogs()
	var found bool
	for _, entry := range logs {
		if strings.Contains(entry.Detail, "super-secret-pass") || strings.Contains(entry.Detail, "alice") {
			t.Fatalf("proxy credentials leaked in log: %+v", entry)
		}
		if entry.Message == "Updated application settings" {
			found = true
			for _, token := range []string{"glass=solid->liquid", "proxy=system->custom", "tray=true", "concurrency=3", "privacy=true", "showLogs=true"} {
				if !strings.Contains(entry.Detail, token) {
					t.Errorf("expected settings log detail to contain %q, got %q", token, entry.Detail)
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected Updated application settings log entry, got %+v", logs)
	}
}

func TestGetWindowBackdropMode(t *testing.T) {
	app := &App{windowBackdropMode: "solid"}
	if got := app.GetWindowBackdropMode(); got != "solid" {
		t.Fatalf("expected solid, got %q", got)
	}
	app.windowBackdropMode = "translucent"
	if got := app.GetWindowBackdropMode(); got != "translucent" {
		t.Fatalf("expected translucent, got %q", got)
	}
	// Fallback derives from settings when unset
	app.windowBackdropMode = ""
	app.settings.GlassMode = GlassModeSolid
	if got := app.GetWindowBackdropMode(); got != "solid" {
		t.Fatalf("expected fallback solid, got %q", got)
	}
	app.settings.GlassMode = GlassModeLiquid
	if got := app.GetWindowBackdropMode(); got != "translucent" {
		t.Fatalf("expected fallback translucent, got %q", got)
	}
}

func TestNativeLocalizationHelpers(t *testing.T) {
	app := &App{}
	app.uiLocale = "zh-CN"
	if got := app.tr("选择文件夹", "Choose Folder"); got != "选择文件夹" {
		t.Fatalf("expected Chinese string, got %q", got)
	}
	app.uiLocale = "en"
	if got := app.tr("选择文件夹", "Choose Folder"); got != "Choose Folder" {
		t.Fatalf("expected English string, got %q", got)
	}

	zhMenu := appMenuCopy(true)
	enMenu := appMenuCopy(false)
	if zhMenu.file != "文件" || zhMenu.view != "显示" || zhMenu.account != "账户" || zhMenu.settings != "设置…" {
		t.Fatalf("unexpected Chinese menu labels: %+v", zhMenu)
	}
	if enMenu.file != "File" || enMenu.view != "View" || enMenu.account != "Account" || enMenu.settings != "Settings…" {
		t.Fatalf("unexpected English menu labels: %+v", enMenu)
	}
}

func TestFormatDarwinDNSServiceError(t *testing.T) {
	for _, code := range []int{-65570, -65555} {
		msg := formatDarwinDNSServiceError(code).Error()
		if !strings.Contains(msg, "本地网络") || !strings.Contains(msg, "Bonjour error") {
			t.Fatalf("code %d: expected Local Network guidance, got %q", code, msg)
		}
	}
	if msg := formatDarwinDNSServiceError(-65563).Error(); !strings.Contains(msg, "mDNSResponder") {
		t.Fatalf("expected mDNSResponder message for -65563, got %q", msg)
	}
}

func TestAcceptFirstWirelessHandshakeSkipsIdleAndEOFLoserSockets(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	type result struct {
		conn net.Conn
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		conn, _, hErr := acceptFirstWirelessHandshake(ctx, ln, "ipaVault-TestMac", make([]byte, 16), nil)
		resCh <- result{conn: conn, err: hErr}
	}()

	addr := ln.Addr().String()

	// Socket 1: connects and immediately closes (EOF loser from Happy Eyeballs)
	s1, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial s1: %v", err)
	}
	_ = s1.Close()

	// Socket 2: connects and stays completely idle (stalled Happy Eyeballs path)
	s2, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial s2: %v", err)
	}
	defer s2.Close()

	// Socket 3: sends the real RPPairing handshake request
	s3, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial s3: %v", err)
	}
	defer s3.Close()

	reqBody, _ := json.Marshal(map[string]any{
		"message": map[string]any{
			"plain": map[string]any{
				"_0": map[string]any{
					"request": map[string]any{
						"_0": map[string]any{
							"handshake": map[string]any{
								"_0": map[string]any{
									"wireProtocolVersion": 26,
								},
							},
						},
					},
				},
			},
		},
	})
	frame := make([]byte, len(rpPairingMagic)+2+len(reqBody))
	copy(frame, rpPairingMagic)
	binary.BigEndian.PutUint16(frame[len(rpPairingMagic):len(rpPairingMagic)+2], uint16(len(reqBody)))
	copy(frame[len(rpPairingMagic)+2:], reqBody)
	if _, err := s3.Write(frame); err != nil {
		t.Fatalf("write handshake on s3: %v", err)
	}

	// Verify s3 wins and receives the RPPairing handshake response cleanly
	_ = s3.SetReadDeadline(time.Now().Add(2 * time.Second))
	magic := make([]byte, len(rpPairingMagic))
	if _, err := io.ReadFull(s3, magic); err != nil {
		t.Fatalf("read response magic on s3: %v", err)
	}
	if string(magic) != rpPairingMagic {
		t.Fatalf("unexpected response magic %q", string(magic))
	}

	res := <-resCh
	if res.err != nil {
		t.Fatalf("acceptFirstWirelessHandshake failed: %v", res.err)
	}
	if res.conn != nil {
		_ = res.conn.Close()
	}
}
