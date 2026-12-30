package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
)

func TestPlanAppleMetadataJobsPerPageScoping(t *testing.T) {
	// Page 1 (newest 20): #1 missing (Tier 1), #2..#20 complete third-party (Tier 2).
	page1 := make([]string, 20)
	known := make(map[string]VersionMetadataDTO, 40)
	for i := 0; i < 20; i++ {
		vid := fmt.Sprintf("900%02d", 20-i)
		page1[i] = vid
		if i > 0 {
			known[vid] = VersionMetadataDTO{
				ExternalVersionID: vid,
				DisplayVersion:    fmt.Sprintf("9.5.%d", 20-i),
				ReleaseDate:       "2026-12-01T00:00:00Z",
				SizeBytes:         900_000_000,
			}
		}
	}

	jobs1, probed1, loose1 := planAppleMetadataJobs(page1, known)
	if probed1 != 0 || loose1 != 0 {
		t.Fatalf("page1 initial telemetry = (%d,%d), want (0,0)", probed1, loose1)
	}
	if len(jobs1) != 20 || jobs1[0].vid != page1[0] || jobs1[0].iconOnly {
		t.Fatalf("expected missing latest version %s as Tier 1 first, got %+v", page1[0], jobs1[0])
	}
	if !jobs1[1].iconOnly {
		t.Fatalf("expected third-party complete version %s as Tier 2 iconOnly", jobs1[1].vid)
	}

	// Simulate Page 1 after 2 Assets.car Apple probes (no loose data: PNG):
	// Reopening Page 1 must report seededProbed=2, seededLoose=0 -> all Tier 2 skipped (0 Apple calls).
	known[page1[0]] = VersionMetadataDTO{ExternalVersionID: page1[0], DisplayVersion: "9.5.20", SizeBytes: 910_000_000, ArtworkURL: "https://is1-ssl.mzstatic.com/latest.png", FromApple: true}
	known[page1[1]] = VersionMetadataDTO{ExternalVersionID: page1[1], DisplayVersion: "9.5.19", SizeBytes: 905_000_000, ArtworkURL: "https://is1-ssl.mzstatic.com/latest.png", FromApple: true}

	jobs1Reopen, probed1Reopen, loose1Reopen := planAppleMetadataJobs(page1, known)
	if probed1Reopen != 2 || loose1Reopen != 0 {
		t.Fatalf("page1 reopen telemetry = (%d,%d), want (2,0)", probed1Reopen, loose1Reopen)
	}
	for _, j := range jobs1Reopen {
		if !shouldSkipIconOnlyProbe(appstore.PlatformIPhone, j.iconOnly, probed1Reopen, loose1Reopen) {
			t.Fatalf("expected cached Assets.car page1 item %s to skip probe on reopen", j.vid)
		}
	}

	// Page 2 (older era #21..#40): even though Page 1 had 2 Assets.car probes,
	// Page 2 MUST start fresh with probed=0, loose=0 so older loose PNG icons are discovered!
	page2 := make([]string, 20)
	for i := 0; i < 20; i++ {
		vid := fmt.Sprintf("800%02d", 20-i)
		page2[i] = vid
		known[vid] = VersionMetadataDTO{
			ExternalVersionID: vid,
			DisplayVersion:    fmt.Sprintf("7.0.%d", 20-i),
			ReleaseDate:       "2021-06-01T00:00:00Z",
			SizeBytes:         250_000_000,
		}
	}

	jobs2, probed2, loose2 := planAppleMetadataJobs(page2, known)
	if probed2 != 0 || loose2 != 0 {
		t.Fatalf("page2 telemetry leaked from page1: got (%d,%d), want (0,0)", probed2, loose2)
	}
	if len(jobs2) != 20 {
		t.Fatalf("page2 jobs len = %d, want 20", len(jobs2))
	}

	// If Page 2 probe #1 discovers a loose PNG data: URI, remaining 19 items MUST NOT be skipped.
	if shouldSkipIconOnlyProbe(appstore.PlatformIPhone, true, 2, 1) {
		t.Fatal("page with loose PNG icon discovered must NOT skip remaining icon probes")
	}

	// Pure Apple mode (Tier 1: iconOnly=false) must NEVER be skipped regardless of probed count.
	if shouldSkipIconOnlyProbe(appstore.PlatformIPhone, false, 10, 0) {
		t.Fatal("Tier 1 (missing version/size) must never be skipped")
	}

	// macOS platform must not be skipped by iOS Assets.car heuristic.
	if shouldSkipIconOnlyProbe(appstore.PlatformMacOS, true, 5, 0) {
		t.Fatal("macOS platform must not trigger iOS Assets.car skip")
	}
}

func TestThirdPartyParallelRaceStreamsFastestFirstAndMergesSizes(t *testing.T) {
	// Reset shared race cache for clean test isolation.
	thirdPartyRaceMu.Lock()
	thirdPartyRaceCache = make(map[string]*thirdPartyRaceSession)
	thirdPartyRaceMu.Unlock()

	var fastHits, slowHits atomic.Int32

	// Fast source (returns version + date immediately, no size — like Timbrd).
	fastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fastHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"bundle_version":"9.5.0","external_identifier":898025351,"size":null,"created_at":"2026-12-19 01:40:30"}]`))
	}))
	defer fastSrv.Close()

	// Slower source (returns human-readable size string like Agzy after 120ms).
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowHits.Add(1)
		time.Sleep(120 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"data":[{"version":"9.5.0","versionId":898025351,"size":"925.9 MB","createTime":"2026-12-18"}]}`))
	}))
	defer slowSrv.Close()

	sources := []VersionSourceConfig{
		{ID: "apple", Name: "Apple", Type: "apple", Enabled: true},
		{ID: "slow", Name: "SlowAgzy", Type: "custom", URLTemplate: slowSrv.URL + "/?id={id}", Enabled: true},
		{ID: "fast", Name: "FastTimbrd", Type: "custom", URLTemplate: fastSrv.URL + "/?id={id}", Enabled: true},
		{ID: "disabled", Name: "Disabled", Type: "custom", URLTemplate: "http://127.0.0.1:1/{id}", Enabled: false},
	}

	sess := startThirdPartyRace(t.Context(), sources, 444934666)
	if sess == nil {
		t.Fatal("expected non-nil race session")
	}

	// First signal must arrive promptly from fast source without waiting for slow source.
	select {
	case <-sess.firstCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fast source")
	}

	firstSnap := sess.snapshot()
	m, ok := firstSnap["898025351"]
	if !ok || m.DisplayVersion != "9.5.0" {
		t.Fatalf("expected fast version 9.5.0, got %+v", firstSnap)
	}

	// Wait for all sources to finish and confirm slow source's human-readable size merged in!
	select {
	case <-sess.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for race completion")
	}

	finalSnap := sess.snapshot()
	finalMeta := finalSnap["898025351"]
	if finalMeta.SizeBytes < 970_000_000 || finalMeta.SizeBytes > 971_500_000 {
		t.Fatalf("expected merged Agzy size ~925.9 MB, got %d", finalMeta.SizeBytes)
	}
	if finalMeta.ReleaseDate != "2026-12-19T01:40:30Z" {
		t.Fatalf("expected earlier detailed timestamp preserved, got %q", finalMeta.ReleaseDate)
	}

	// Calling startThirdPartyRace again must reuse the 15-minute cache with 0 extra HTTP requests!
	sess2 := startThirdPartyRace(t.Context(), sources, 444934666)
	if sess2 != sess {
		t.Fatal("expected cached race session to be reused")
	}
	if fastHits.Load() != 1 || slowHits.Load() != 1 {
		t.Fatalf("expected 1 hit per enabled source, got fast=%d slow=%d", fastHits.Load(), slowHits.Load())
	}
}

func TestThirdPartyRaceRespectsAllDisabledSources(t *testing.T) {
	sources := []VersionSourceConfig{
		{ID: "apple", Name: "Apple", Type: "apple", Enabled: true},
		{ID: "bilin", Name: "Bilin", Type: "custom", URLTemplate: "http://127.0.0.1:1/{id}", Enabled: false},
		{ID: "timbrd", Name: "Timbrd", Type: "custom", URLTemplate: "http://127.0.0.1:1/{id}", Enabled: false},
	}
	if sess := startThirdPartyRace(t.Context(), sources, 444934666); sess != nil {
		t.Fatal("expected nil session when all third-party sources are disabled")
	}
}

func disableAppleTestDelays(t *testing.T) {
	t.Helper()
	origPace := appleDispatchPace
	origRetry := appleTransientRetryDelay
	appleDispatchPace = 0
	appleTransientRetryDelay = 0
	t.Cleanup(func() {
		appleDispatchPace = origPace
		appleTransientRetryDelay = origRetry
	})
}

func TestVersionMetaDiskCacheRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	app := &App{
		verMetaCache:   make(map[string]VersionMetadataDTO),
		verMetaSeenAt:  make(map[string]int64),
		verMetaPersist: true,
	}
	app.putCachedVersionMeta(444934666, "com.tencent.mqq", "iphone", "898025351", VersionMetadataDTO{
		ExternalVersionID: "898025351",
		DisplayVersion:    "9.5.0",
		ReleaseDate:       "2026-12-19T01:40:30Z",
		SizeBytes:         970831872,
		ArtworkURL:        "data:image/png;base64,iVBORw0KGgo=",
		FromApple:         true,
	})
	app.flushVersionMetaCache()

	reloaded, seenAt := loadVersionMetaCacheFromDisk()
	key := versionMetaCacheKey(444934666, "", "iphone", "898025351")
	got, ok := reloaded[key]
	if !ok {
		t.Fatalf("expected key %q in reloaded disk cache, got %#v", key, reloaded)
	}
	if got.DisplayVersion != "9.5.0" || got.SizeBytes != 970831872 || !got.FromApple || got.ArtworkURL != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("unexpected reloaded disk cache entry: %+v", got)
	}
	if seenAt[key] <= 0 {
		t.Fatalf("expected positive CachedAt timestamp preserved on reload, got %d", seenAt[key])
	}
	// Bundle ID alias must not be duplicated on disk when numeric App ID is present.
	if len(reloaded) != 1 {
		t.Fatalf("expected 1 canonical disk entry (no bid duplicate), got %d: %#v", len(reloaded), reloaded)
	}
}

func TestExecuteAppleMetadataStagesAssetsCarExactTwoProbes(t *testing.T) {
	disableAppleTestDelays(t)
	app := &App{
		verMetaCache:  make(map[string]VersionMetadataDTO),
		verMetaSeenAt: make(map[string]int64),
	}
	target := appstore.App{ID: 444934666, BundleID: "com.tencent.mqq"}
	ids := make([]string, 20)
	known := make(map[string]VersionMetadataDTO, 20)
	for i := 0; i < 20; i++ {
		vid := fmt.Sprintf("900%02d", 20-i)
		ids[i] = vid
		if i > 0 { // #0 is unindexed latest (Tier 1), #1..#19 are complete third-party (Tier 2)
			known[vid] = VersionMetadataDTO{
				ExternalVersionID: vid,
				DisplayVersion:    fmt.Sprintf("9.5.%d", 20-i),
				ReleaseDate:       "2026-12-01T00:00:00Z",
				SizeBytes:         900_000_000,
			}
		}
	}

	var mu sync.RWMutex
	var calls atomic.Int32
	fetchFn := func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
		calls.Add(1)
		return appstore.GetVersionMetadataOutput{
			DisplayVersion: "9.5.x",
			ReleaseDate:    time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			SizeBytes:      910_000_000,
			ArtworkURL:     "https://is1-ssl.mzstatic.com/latest.png", // non-data URL => Assets.car
		}, nil
	}

	app.executeAppleMetadataStages(t.Context(), "req-1", target, appstore.PlatformIPhone, ids, &mu, known, fetchFn)
	if got := calls.Load(); got != 2 {
		t.Fatalf("Assets.car page 1 calls = %d, want exactly 2 (1 Tier 1 + 1 Stage 2 gate)", got)
	}

	// Second open of the exact same page (simulating disk cache hit): MUST make 0 Apple calls!
	calls.Store(0)
	app.executeAppleMetadataStages(t.Context(), "req-2", target, appstore.PlatformIPhone, ids, &mu, known, fetchFn)
	if got := calls.Load(); got != 0 {
		t.Fatalf("cached Assets.car page reopen calls = %d, want 0", got)
	}
}

func TestExecuteAppleMetadataStagesLoosePNGFetchesFullPage(t *testing.T) {
	disableAppleTestDelays(t)
	app := &App{
		verMetaCache:  make(map[string]VersionMetadataDTO),
		verMetaSeenAt: make(map[string]int64),
	}
	target := appstore.App{ID: 444934666, BundleID: "com.tencent.mqq"}
	ids := make([]string, 20)
	known := make(map[string]VersionMetadataDTO, 20)
	for i := 0; i < 20; i++ {
		vid := fmt.Sprintf("700%02d", 20-i)
		ids[i] = vid
		known[vid] = VersionMetadataDTO{
			ExternalVersionID: vid,
			DisplayVersion:    fmt.Sprintf("7.0.%d", 20-i),
			ReleaseDate:       "2021-01-01T00:00:00Z",
			SizeBytes:         220_000_000,
		}
	}

	var mu sync.RWMutex
	var calls atomic.Int32
	fetchFn := func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
		calls.Add(1)
		mu.RLock()
		ver := known[vid].DisplayVersion
		mu.RUnlock()
		return appstore.GetVersionMetadataOutput{
			DisplayVersion: ver,
			ReleaseDate:    time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
			SizeBytes:      220_000_000,
			ArtworkURL:     "data:image/png;base64,oldIcon", // loose PNG discovered!
		}, nil
	}

	app.executeAppleMetadataStages(t.Context(), "req-old", target, appstore.PlatformIPhone, ids, &mu, known, fetchFn)
	if got := calls.Load(); got != 20 {
		t.Fatalf("loose-PNG page calls = %d, want all 20", got)
	}
}

func TestExecuteAppleMetadataStagesRateLimitCircuitBreaker(t *testing.T) {
	disableAppleTestDelays(t)
	app := &App{
		verMetaCache:  make(map[string]VersionMetadataDTO),
		verMetaSeenAt: make(map[string]int64),
	}
	target := appstore.App{ID: 444934666, BundleID: "com.tencent.mqq"}
	ids := make([]string, 20)
	for i := 0; i < 20; i++ {
		ids[i] = fmt.Sprintf("600%02d", i)
	}
	known := make(map[string]VersionMetadataDTO)

	var mu sync.RWMutex
	var calls atomic.Int32
	fetchFn := func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
		calls.Add(1)
		time.Sleep(15 * time.Millisecond)
		return appstore.GetVersionMetadataOutput{}, errString("unexpected response from Apple (HTTP 503): Service Unavailable")
	}

	app.executeAppleMetadataStages(t.Context(), "req-503", target, appstore.PlatformIPhone, ids, &mu, known, fetchFn)
	if got := calls.Load(); got > int32(versionMetaWorkerCount) {
		t.Fatalf("HTTP 503 circuit breaker failed to halt queue: calls=%d (max expected <= %d)", got, versionMetaWorkerCount)
	}
}

func TestExecuteAppleMetadataStagesContextCancellation(t *testing.T) {
	disableAppleTestDelays(t)
	app := &App{
		verMetaCache:  make(map[string]VersionMetadataDTO),
		verMetaSeenAt: make(map[string]int64),
	}
	target := appstore.App{ID: 444934666, BundleID: "com.tencent.mqq"}
	ids := make([]string, 20)
	for i := 0; i < 20; i++ {
		ids[i] = fmt.Sprintf("500%02d", i)
	}
	known := make(map[string]VersionMetadataDTO)

	ctx, cancel := context.WithCancel(t.Context())
	var mu sync.RWMutex
	var started atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.executeAppleMetadataStages(ctx, "req-cancel", target, appstore.PlatformIPhone, ids, &mu, known, func(itemCtx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
			if started.Add(1) == 1 {
				cancel()
			}
			<-itemCtx.Done()
			return appstore.GetVersionMetadataOutput{}, itemCtx.Err()
		})
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("executeAppleMetadataStages hung after context cancellation")
	}
}

func TestVersionMetaDiskCacheEvictionAndIconSizeCap(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	app := &App{
		verMetaCache:   make(map[string]VersionMetadataDTO, versionMetaDiskCacheMax+20),
		verMetaSeenAt:  make(map[string]int64, versionMetaDiskCacheMax+20),
		verMetaPersist: true,
	}

	baseTS := time.Now().Unix() - 10000
	total := versionMetaDiskCacheMax + 25
	for i := 0; i < total; i++ {
		vid := fmt.Sprintf("%d", 100000+i)
		k := versionMetaCacheKey(444934666, "", "iphone", vid)
		art := ""
		if i == total-1 {
			// Oversized icon (> 64 KiB) must be stripped on disk save to keep cache lean.
			art = "data:image/png;base64," + strings.Repeat("A", versionMetaMaxIconURIBytes+1024)
		}
		app.verMetaCache[k] = VersionMetadataDTO{
			ExternalVersionID: vid,
			DisplayVersion:    fmt.Sprintf("1.0.%d", i),
			SizeBytes:         1024,
			ArtworkURL:        art,
		}
		app.verMetaSeenAt[k] = baseTS + int64(i)
	}

	app.flushVersionMetaCache()
	reloaded, seenAt := loadVersionMetaCacheFromDisk()

	if len(reloaded) != versionMetaDiskCacheMax {
		t.Fatalf("reloaded cache len = %d, want %d", len(reloaded), versionMetaDiskCacheMax)
	}
	oldestKey := versionMetaCacheKey(444934666, "", "iphone", "100000")
	if _, stillThere := reloaded[oldestKey]; stillThere {
		t.Fatalf("expected oldest entry %q to be evicted", oldestKey)
	}
	newestKey := versionMetaCacheKey(444934666, "", "iphone", fmt.Sprintf("%d", 100000+total-1))
	newest, ok := reloaded[newestKey]
	if !ok {
		t.Fatalf("expected newest entry %q to be retained", newestKey)
	}
	if newest.ArtworkURL != "" {
		t.Fatalf("expected oversized artwork URI (>64KiB) to be stripped, got len=%d", len(newest.ArtworkURL))
	}
	if seenAt[newestKey] != baseTS+int64(total-1) {
		t.Fatalf("expected preserved CachedAt=%d, got %d", baseTS+int64(total-1), seenAt[newestKey])
	}

	// Verify Apple-verified entries outrank newer bulk third-party entries across restarts!
	appleKey := versionMetaCacheKey(387682726, "", "iphone", "98395323")
	reloaded[appleKey] = VersionMetadataDTO{
		ExternalVersionID: "98395323",
		DisplayVersion:    "10.70.30",
		SizeBytes:         223_000_000,
		ArtworkURL:        "data:image/png;base64,taobaoIcon",
		FromApple:         true,
	}
	seenAt[appleKey] = baseTS - 5000 // older timestamp than all third-party rows
	app2 := &App{
		verMetaCache:   reloaded,
		verMetaSeenAt:  seenAt,
		verMetaPersist: true,
	}
	app2.flushVersionMetaCache()
	reloaded2, _ := loadVersionMetaCacheFromDisk()
	if _, kept := reloaded2[appleKey]; !kept {
		t.Fatal("Apple-verified entry must NOT be evicted by bulk third-party preview rows")
	}
}

func TestExecuteAppleMetadataStagesTransientRetryAnd2059CircuitBreaker(t *testing.T) {
	disableAppleTestDelays(t)

	// 1. Transient single-item network error (EOF) must retry once and succeed.
	app := &App{
		verMetaCache:  make(map[string]VersionMetadataDTO),
		verMetaSeenAt: make(map[string]int64),
	}
	target := appstore.App{ID: 387682726, BundleID: "com.taobao.taobao4iphone"}
	ids := []string{"97710760"}
	known := map[string]VersionMetadataDTO{}
	var mu sync.RWMutex
	var attempts atomic.Int32

	app.executeAppleMetadataStages(t.Context(), "req-retry", target, appstore.PlatformIPhone, ids, &mu, known, func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
		if attempts.Add(1) == 1 {
			return appstore.GetVersionMetadataOutput{}, errString("failed to read response body: unexpected EOF")
		}
		return appstore.GetVersionMetadataOutput{
			DisplayVersion: "10.70.20",
			ReleaseDate:    time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
			SizeBytes:      223_000_000,
			ArtworkURL:     "data:image/png;base64,cleanIcon",
		}, nil
	})
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 transient retry), got %d", attempts.Load())
	}
	if !known["97710760"].FromApple || known["97710760"].ArtworkURL != "data:image/png;base64,cleanIcon" {
		t.Fatalf("expected retried item to succeed with clean Apple icon, got %+v", known["97710760"])
	}

	// 2. Apple plist FailureType 2059 must trigger the rate-limit circuit breaker (no retry).
	if !isAppleRateLimitError(errString("received error: 2059")) {
		t.Fatal("expected Apple FailureType 2059 to be recognized as rate-limit / temporarily unavailable")
	}
	var calls2059 atomic.Int32
	ids2059 := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	app.executeAppleMetadataStages(t.Context(), "req-2059", target, appstore.PlatformIPhone, ids2059, &mu, map[string]VersionMetadataDTO{}, func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
		calls2059.Add(1)
		time.Sleep(15 * time.Millisecond)
		return appstore.GetVersionMetadataOutput{}, errString("received error: 2059")
	})
	if got := calls2059.Load(); got > int32(versionMetaWorkerCount) {
		t.Fatalf("2059 circuit breaker failed to halt queue: calls=%d (max %d)", got, versionMetaWorkerCount)
	}
}

func TestReleaseNotesDiskCacheExpiryEvictionAndRedirectGuard(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	// 1. Country resolution ordering & dedup
	countries := resolveReleaseNoteCountries("CN", "cn")
	if len(countries) != 2 || countries[0] != "cn" || countries[1] != "us" {
		t.Fatalf("resolveReleaseNoteCountries(CN, cn) = %v, want [cn us]", countries)
	}
	countriesJP := resolveReleaseNoteCountries("jp", "us")
	if len(countriesJP) != 3 || countriesJP[0] != "jp" || countriesJP[1] != "us" || countriesJP[2] != "cn" {
		t.Fatalf("resolveReleaseNoteCountries(jp, us) = %v, want [jp us cn]", countriesJP)
	}

	// 2. Disk cache save + reload (fresh retained, expired >6h dropped, >200 capped)
	releaseNotesCacheMu.Lock()
	releaseNotesCache = make(map[string]cachedReleaseNotes)
	now := time.Now()
	releaseNotesCache["expired|cn|zh-CN"] = cachedReleaseNotes{
		FetchedAt: now.Add(-(releaseNotesHitTTL + time.Minute)),
		Notes:     map[string]VersionReleaseNoteDTO{"1.0": {Version: "1.0", Notes: "old"}},
	}
	for i := 0; i < releaseNotesDiskCacheMax+10; i++ {
		releaseNotesCache[fmt.Sprintf("%d|cn|zh-CN", i)] = cachedReleaseNotes{
			FetchedAt: now.Add(-time.Duration(i) * time.Second),
			Notes:     map[string]VersionReleaseNoteDTO{"2.0": {Version: "2.0", Notes: "fresh"}},
		}
	}
	releaseNotesCacheMu.Unlock()

	saveReleaseNotesCacheToDisk()

	// Reset in-memory cache + loadOnce to simulate fresh restart
	releaseNotesCacheMu.Lock()
	releaseNotesCache = make(map[string]cachedReleaseNotes)
	releaseNotesLoadOnce = sync.Once{}
	releaseNotesCacheMu.Unlock()

	ensureReleaseNotesDiskLoaded()
	releaseNotesCacheMu.RLock()
	loadedLen := len(releaseNotesCache)
	_, hasExpired := releaseNotesCache["expired|cn|zh-CN"]
	_, hasNewest := releaseNotesCache["0|cn|zh-CN"]
	releaseNotesCacheMu.RUnlock()

	if hasExpired {
		t.Fatal("expired release notes entry must not be reloaded from disk")
	}
	if !hasNewest {
		t.Fatal("newest fresh release notes entry missing after disk reload")
	}
	if loadedLen != releaseNotesDiskCacheMax {
		t.Fatalf("reloaded release notes count = %d, want %d", loadedLen, releaseNotesDiskCacheMax)
	}

	// 3. Redirect guard: requesting /cn/ but landing on /us/ must be rejected.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/cn/") {
			http.Redirect(w, r, "/us/app/id444934666", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`<html><script id="serialized-server-data">{}</script></html>`))
	}))
	defer redirSrv.Close()

	if _, err := fetchAppStorePageReleaseNotesFromURL(t.Context(), redirSrv.URL+"/cn/app/id444934666?l=zh-CN", "cn", "zh-CN"); err == nil {
		t.Fatal("expected error when apps.apple.com redirects from /cn/ to /us/")
	}
}

func TestThirdPartyRaceWaitAndSnapshotListAndUnownedFastPath(t *testing.T) {
	thirdPartyRaceMu.Lock()
	thirdPartyRaceCache = make(map[string]*thirdPartyRaceSession)
	thirdPartyRaceMu.Unlock()

	// Dead/failing source (like Bilin 404) must NOT block Timbrd + Agzy parallel fallback.
	failingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer failingSrv.Close()

	fastNoSizeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"bundle_version":"1.60.0","external_identifier":879480288,"size":null,"created_at":"2026-12-23 10:00:00"},{"bundle_version":"1.53.0","external_identifier":78455638,"size":null,"created_at":"2025-10-29 10:00:00"}]`))
	}))
	defer fastNoSizeSrv.Close()

	sizeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"data":[{"version":"1.60.0","versionId":879480288,"size":"3.8 GB","createTime":"2026-12-23"},{"version":"1.53.0","versionId":78455638,"size":"3.2 GB","createTime":"2025-10-29"}]}`))
	}))
	defer sizeSrv.Close()

	sources := []VersionSourceConfig{
		{ID: "bilin", Name: "Bilin", Type: "custom", URLTemplate: failingSrv.URL + "/{id}", Enabled: true},
		{ID: "timbrd", Name: "Timbrd", Type: "custom", URLTemplate: fastNoSizeSrv.URL + "/{id}", Enabled: true},
		{ID: "agzy", Name: "Agzy", Type: "custom", URLTemplate: sizeSrv.URL + "/{id}", Enabled: true},
	}

	start := time.Now()
	sess := startThirdPartyRace(t.Context(), sources, 1259244709)
	ids, meta, winID, winName := sess.waitAndSnapshotList(t.Context())
	elapsed := time.Since(start)

	if len(ids) != 2 || ids[0] != "78455638" || ids[1] != "879480288" {
		t.Fatalf("expected oldest-first sorted IDs [78455638 879480288], got %v", ids)
	}
	if winID != "timbrd" || winName != "Timbrd" {
		t.Fatalf("expected fastest winner Timbrd, got %q/%q", winID, winName)
	}
	if meta["879480288"].SizeBytes <= 0 || meta["78455638"].SizeBytes <= 0 {
		t.Fatalf("expected merged sizes from Agzy, got %+v", meta)
	}
	if elapsed > time.Second {
		t.Fatalf("parallel fallback took too long: %v", elapsed)
	}

	// Verify isDefinitelyUnowned fast-path guard
	app := &App{
		purchasesCacheEmail: "user@example.com",
		purchasesCache: []AppInfoDTO{
			{ID: 1142110895, BundleID: "com.ss.iphone.ugc.Aweme"},
		},
	}
	if app.isDefinitelyUnowned("user@example.com", 1142110895, "com.ss.iphone.ugc.Aweme") {
		t.Fatal("owned app must NOT be treated as unowned")
	}
	if !app.isDefinitelyUnowned("user@example.com", 1259244709, "com.tencent.tmgp.speedmobile") {
		t.Fatal("unowned app when purchases cache is hydrated should be detected as unowned")
	}
	if app.isDefinitelyUnowned("other@example.com", 1259244709, "com.tencent.tmgp.speedmobile") {
		t.Fatal("mismatched account email must NOT assume unowned")
	}
}
