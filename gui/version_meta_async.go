package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
)

// Keep Apple metadata concurrency conservative and gently paced so background
// resolution never bursts Apple's ent/download endpoint or triggers HTTP 503.
const (
	versionMetaWorkerCount        = 3
	versionMetaDiskCacheMax       = 4000
	versionMetaMaxIconURIBytes    = 64 * 1024
	thirdPartyRaceCacheTTL        = 15 * time.Minute
	thirdPartyPerSourceTimeout    = 6 * time.Second
	thirdPartyInitialWaitDuration = 500 * time.Millisecond
)

// Tunable pacing & transient-retry delays (zeroed in unit tests for speed).
var (
	appleDispatchPace        = 160 * time.Millisecond
	appleTransientRetryDelay = 900 * time.Millisecond
)

type VersionMetadataEventDTO struct {
	RequestID         string             `json:"requestId"`
	ExternalVersionID string             `json:"externalVersionID"`
	Metadata          VersionMetadataDTO `json:"metadata"`
	Error             string             `json:"error,omitempty"`
}

type VersionMetadataBatchEventDTO struct {
	RequestID string                        `json:"requestId"`
	Items     map[string]VersionMetadataDTO `json:"items"`
}

type VersionMetadataDoneEventDTO struct {
	RequestID         string `json:"requestId"`
	PausedByRateLimit bool   `json:"pausedByRateLimit,omitempty"`
	SkippedAssetsCar  bool   `json:"skippedAssetsCar,omitempty"`
}

type diskVersionMetaEntry struct {
	Key      string             `json:"key"`
	Meta     VersionMetadataDTO `json:"meta"`
	CachedAt int64              `json:"cachedAt"`
}

type thirdPartyRaceSession struct {
	mu         sync.Mutex
	merged     map[string]VersionMetadataDTO
	winnerID   string
	winnerName string
	firstCh    chan struct{}
	doneCh     chan struct{}
	subs       map[int]chan map[string]VersionMetadataDTO
	nextSub    int
	started    time.Time
	done       bool
}

var (
	thirdPartyRaceMu    sync.Mutex
	thirdPartyRaceCache = make(map[string]*thirdPartyRaceSession)
)

// tuneDefaultHTTPTransport raises idle Keep-Alive connection limits per host so
// concurrent Go goroutines reuse warm TLS sockets to Apple's storefront and CDN.
func tuneDefaultHTTPTransport() {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		if tr.MaxIdleConns < 64 {
			tr.MaxIdleConns = 64
		}
		if tr.MaxIdleConnsPerHost < 16 {
			tr.MaxIdleConnsPerHost = 16
		}
		tr.IdleConnTimeout = 90 * time.Second
	}
}

func versionMetaCachePath() string {
	return filepath.Join(appConfigDir(), "version-meta-cache.json")
}

func loadVersionMetaCacheFromDisk() (map[string]VersionMetadataDTO, map[string]int64) {
	out := make(map[string]VersionMetadataDTO, 128)
	seenAt := make(map[string]int64, 128)
	data, err := os.ReadFile(versionMetaCachePath())
	if err != nil || len(data) == 0 {
		return out, seenAt
	}
	var entries []diskVersionMetaEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return out, seenAt
	}
	for _, e := range entries {
		if e.Key != "" && e.Meta.DisplayVersion != "" {
			out[e.Key] = e.Meta
			if e.CachedAt > 0 {
				seenAt[e.Key] = e.CachedAt
			}
		}
	}
	return out, seenAt
}

func (a *App) scheduleVersionMetaCacheSave() {
	if !a.verMetaPersist {
		return
	}
	a.verMetaMu.Lock()
	if a.verMetaSaveTimer != nil {
		a.verMetaSaveTimer.Stop()
	}
	a.verMetaSaveTimer = time.AfterFunc(800*time.Millisecond, func() {
		a.flushVersionMetaCache()
	})
	a.verMetaMu.Unlock()
}

func (a *App) flushVersionMetaCache() {
	if !a.verMetaPersist {
		return
	}
	a.verMetaMu.Lock()
	if a.verMetaSaveTimer != nil {
		a.verMetaSaveTimer.Stop()
		a.verMetaSaveTimer = nil
	}
	if len(a.verMetaCache) == 0 {
		a.verMetaMu.Unlock()
		return
	}
	now := time.Now().Unix()
	entries := make([]diskVersionMetaEntry, 0, len(a.verMetaCache))
	for k, v := range a.verMetaCache {
		if v.DisplayVersion == "" {
			continue
		}
		ts := a.verMetaSeenAt[k]
		// Skip in-memory bundleID alias keys (sentinel -1) so each version is stored once on disk.
		if ts < 0 {
			continue
		}
		// Keep disk cache lean: skip oversized inline icons if any.
		if len(v.ArtworkURL) > versionMetaMaxIconURIBytes {
			v.ArtworkURL = ""
		}
		if ts == 0 {
			ts = now
		}
		entries = append(entries, diskVersionMetaEntry{Key: k, Meta: v, CachedAt: ts})
	}
	a.verMetaMu.Unlock()

	if len(entries) > versionMetaDiskCacheMax {
		// Always preserve Apple-verified metadata (with real icons/sizes) ahead of
		// bulk third-party preview rows, then sort newest-first within each tier.
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Meta.FromApple != entries[j].Meta.FromApple {
				return entries[i].Meta.FromApple
			}
			return entries[i].CachedAt > entries[j].CachedAt
		})
		entries = entries[:versionMetaDiskCacheMax]
	}

	raw, err := json.Marshal(entries)
	if err != nil {
		return
	}
	target := versionMetaCachePath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, target)
}

func versionMetaCacheKey(appID int64, bundleID, platform, versionID string) string {
	if appID > 0 {
		return fmt.Sprintf("id:%d|%s|%s", appID, strings.ToLower(platform), versionID)
	}
	return fmt.Sprintf("bid:%s|%s|%s", strings.ToLower(strings.TrimSpace(bundleID)), strings.ToLower(platform), versionID)
}

func mergeVersionMeta(base, incoming VersionMetadataDTO) VersionMetadataDTO {
	if base.ExternalVersionID == "" {
		base.ExternalVersionID = incoming.ExternalVersionID
	}
	if incoming.FromApple {
		// Apple official IPA metadata is authoritative; preserve any date/size fallback if empty.
		if incoming.ReleaseDate == "" {
			incoming.ReleaseDate = base.ReleaseDate
		}
		if incoming.SizeBytes <= 0 {
			incoming.SizeBytes = base.SizeBytes
		}
		if incoming.ArtworkURL == "" {
			incoming.ArtworkURL = base.ArtworkURL
		}
		return incoming
	}
	if base.FromApple {
		if base.ReleaseDate == "" && incoming.ReleaseDate != "" {
			base.ReleaseDate = incoming.ReleaseDate
		}
		if base.SizeBytes <= 0 && incoming.SizeBytes > 0 {
			base.SizeBytes = incoming.SizeBytes
		}
		return base
	}
	// Merge two third-party records: prefer more informative values.
	if incoming.DisplayVersion != "" && (base.DisplayVersion == "" || base.DisplayVersion == base.ExternalVersionID) {
		base.DisplayVersion = incoming.DisplayVersion
	}
	if base.SizeBytes <= 0 && incoming.SizeBytes > 0 {
		base.SizeBytes = incoming.SizeBytes
	}
	if base.ReleaseDate == "" && incoming.ReleaseDate != "" {
		base.ReleaseDate = incoming.ReleaseDate
	}
	if base.ArtworkURL == "" && incoming.ArtworkURL != "" {
		base.ArtworkURL = incoming.ArtworkURL
	}
	return base
}

func isCompleteThirdPartyMeta(m VersionMetadataDTO) bool {
	return m.DisplayVersion != "" &&
		m.DisplayVersion != m.ExternalVersionID &&
		m.SizeBytes > 0
}

func (a *App) getCachedVersionMeta(appID int64, bundleID, platform, versionID string) (VersionMetadataDTO, bool) {
	a.verMetaMu.RLock()
	defer a.verMetaMu.RUnlock()
	if a.verMetaCache == nil {
		return VersionMetadataDTO{}, false
	}
	if appID > 0 {
		if v, ok := a.verMetaCache[versionMetaCacheKey(appID, "", platform, versionID)]; ok {
			return v, true
		}
	}
	if strings.TrimSpace(bundleID) != "" {
		if v, ok := a.verMetaCache[versionMetaCacheKey(0, bundleID, platform, versionID)]; ok {
			return v, true
		}
	}
	return VersionMetadataDTO{}, false
}

func (a *App) putCachedVersionMeta(appID int64, bundleID, platform, versionID string, meta VersionMetadataDTO) {
	now := time.Now().Unix()
	a.verMetaMu.Lock()
	if a.verMetaCache == nil {
		a.verMetaCache = make(map[string]VersionMetadataDTO, 128)
	}
	if a.verMetaSeenAt == nil {
		a.verMetaSeenAt = make(map[string]int64, 128)
	}
	if appID > 0 {
		k := versionMetaCacheKey(appID, "", platform, versionID)
		a.verMetaCache[k] = mergeVersionMeta(a.verMetaCache[k], meta)
		a.verMetaSeenAt[k] = now
	}
	if strings.TrimSpace(bundleID) != "" {
		k := versionMetaCacheKey(0, bundleID, platform, versionID)
		a.verMetaCache[k] = mergeVersionMeta(a.verMetaCache[k], meta)
		if appID > 0 {
			// Keep bundleID alias in memory for lookup, but do not duplicate on disk.
			a.verMetaSeenAt[k] = -1
		} else {
			a.verMetaSeenAt[k] = now
		}
	}
	a.verMetaMu.Unlock()
	a.scheduleVersionMetaCacheSave()
}

func (a *App) CancelVersionMetadataResolution() {
	a.verMetaCancelMu.Lock()
	if a.verMetaCancel != nil {
		a.verMetaCancel()
		a.verMetaCancel = nil
	}
	a.verMetaCancelMu.Unlock()
}

func enabledCustomSources(sources []VersionSourceConfig) []VersionSourceConfig {
	out := make([]VersionSourceConfig, 0, len(sources))
	for _, s := range sources {
		if s.Enabled && s.Type != "apple" && strings.TrimSpace(s.URLTemplate) != "" {
			out = append(out, s)
		}
	}
	return out
}

func thirdPartyRaceKey(appID int64, sources []VersionSourceConfig) string {
	ids := make([]string, 0, len(sources))
	for _, s := range sources {
		ids = append(ids, s.ID)
	}
	sort.Strings(ids)
	return fmt.Sprintf("%d|%s", appID, strings.Join(ids, ","))
}

// startThirdPartyRace concurrently queries ALL enabled third-party version sources
// (only sending the public numeric App ID, never Apple credentials) and streams
// merged version numbers, dates, and sizes as each source finishes.
func startThirdPartyRace(parent context.Context, sources []VersionSourceConfig, appID int64) *thirdPartyRaceSession {
	custom := enabledCustomSources(sources)
	if appID <= 0 || len(custom) == 0 {
		return nil
	}
	key := thirdPartyRaceKey(appID, custom)

	thirdPartyRaceMu.Lock()
	if existing, ok := thirdPartyRaceCache[key]; ok {
		if time.Since(existing.started) < thirdPartyRaceCacheTTL {
			thirdPartyRaceMu.Unlock()
			return existing
		}
	}
	sess := &thirdPartyRaceSession{
		merged:  make(map[string]VersionMetadataDTO, 128),
		firstCh: make(chan struct{}),
		doneCh:  make(chan struct{}),
		subs:    make(map[int]chan map[string]VersionMetadataDTO),
		started: time.Now(),
	}
	thirdPartyRaceCache[key] = sess
	// Keep cache bounded
	if len(thirdPartyRaceCache) > 64 {
		for k, v := range thirdPartyRaceCache {
			if time.Since(v.started) > thirdPartyRaceCacheTTL {
				delete(thirdPartyRaceCache, k)
			}
		}
	}
	thirdPartyRaceMu.Unlock()

	if parent == nil {
		parent = context.Background()
	}

	go func() {
		var wg sync.WaitGroup
		var firstOnce sync.Once
		for _, src := range custom {
			wg.Add(1)
			go func(s VersionSourceConfig) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(parent, thirdPartyPerSourceTimeout)
				defer cancel()

				_, meta, err := fetchThirdPartyVersions(ctx, s, appID)
				if err != nil || len(meta) == 0 {
					return
				}

				sess.mu.Lock()
				if sess.winnerID == "" {
					sess.winnerID = s.ID
					sess.winnerName = s.Name
				}
				delta := make(map[string]VersionMetadataDTO, len(meta))
				for vid, m := range meta {
					prev, existed := sess.merged[vid]
					next := mergeVersionMeta(prev, m)
					if !existed || next != prev {
						sess.merged[vid] = next
						delta[vid] = next
					}
				}
				if len(delta) > 0 {
					for _, ch := range sess.subs {
						select {
						case ch <- delta:
						default:
						}
					}
				}
				sess.mu.Unlock()

				if len(delta) > 0 {
					firstOnce.Do(func() { close(sess.firstCh) })
				}
			}(src)
		}
		wg.Wait()
		firstOnce.Do(func() { close(sess.firstCh) })
		sess.mu.Lock()
		sess.done = true
		for id, ch := range sess.subs {
			close(ch)
			delete(sess.subs, id)
		}
		sess.mu.Unlock()
		close(sess.doneCh)
	}()

	return sess
}

func (s *thirdPartyRaceSession) snapshot() map[string]VersionMetadataDTO {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.merged) == 0 {
		return nil
	}
	cp := make(map[string]VersionMetadataDTO, len(s.merged))
	for k, v := range s.merged {
		cp[k] = v
	}
	return cp
}

// waitAndSnapshotList waits for the fastest responding third-party source (and briefly
// up to 450ms more if the fast winner has no file sizes yet, e.g. Timbrd, so fast
// size-bearing mirrors like iosdump/Agzy can merge in cleanly) and returns oldest-first
// sorted version IDs plus merged metadata.
func (s *thirdPartyRaceSession) waitAndSnapshotList(ctx context.Context) (ids []string, meta map[string]VersionMetadataDTO, sourceID string, sourceName string) {
	if s == nil {
		return nil, nil, "", ""
	}
	if ctx == nil {
		ctx = context.Background()
	}

	select {
	case <-s.firstCh:
	case <-ctx.Done():
		return nil, nil, "", ""
	case <-time.After(thirdPartyPerSourceTimeout):
		return nil, nil, "", ""
	}

	// If the fastest winner (such as Timbrd) lacks file sizes, give other racing
	// sources a brief 450ms window to merge sizes before returning the initial list.
	s.mu.Lock()
	hasAnySize := false
	for _, m := range s.merged {
		if m.SizeBytes > 0 {
			hasAnySize = true
			break
		}
	}
	alreadyDone := s.done
	s.mu.Unlock()

	if !hasAnySize && !alreadyDone {
		select {
		case <-s.doneCh:
		case <-time.After(450 * time.Millisecond):
		case <-ctx.Done():
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.merged) == 0 {
		return nil, nil, "", ""
	}

	type row struct {
		idNum int64
		vid   string
	}
	rows := make([]row, 0, len(s.merged))
	meta = make(map[string]VersionMetadataDTO, len(s.merged))
	for vid, m := range s.merged {
		meta[vid] = m
		num, _ := strconv.ParseInt(vid, 10, 64)
		rows = append(rows, row{idNum: num, vid: vid})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].idNum > 0 && rows[j].idNum > 0 && rows[i].idNum != rows[j].idNum {
			return rows[i].idNum < rows[j].idNum
		}
		return rows[i].vid < rows[j].vid
	})
	ids = make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.vid
	}
	return ids, meta, s.winnerID, s.winnerName
}

// streamRemainingToFallback forwards any slower third-party race updates (such as
// Agzy/Bilin file sizes arriving after Timbrd) to the frontend without calling Apple.
func (a *App) streamRemainingToFallback(appID int64, bundleID string, platform string, sess *thirdPartyRaceSession) {
	if sess == nil || appID <= 0 {
		return
	}
	_, subCh, unsub := sess.subscribe()
	if subCh == nil {
		return
	}
	reqID := fmt.Sprintf("fallback-%d", appID)
	go func() {
		defer unsub()
		parent := a.ctx
		if parent == nil {
			parent = context.Background()
		}
		for {
			select {
			case <-parent.Done():
				return
			case delta, ok := <-subCh:
				if !ok {
					return
				}
				if len(delta) == 0 {
					continue
				}
				for vid, m := range delta {
					a.putCachedVersionMeta(appID, bundleID, platform, vid, m)
				}
				a.emitEvent("version:meta:batch", VersionMetadataBatchEventDTO{
					RequestID: reqID,
					Items:     delta,
				})
			}
		}
	}()
}

func (s *thirdPartyRaceSession) subscribe() (initial map[string]VersionMetadataDTO, ch <-chan map[string]VersionMetadataDTO, unsubscribe func()) {
	if s == nil {
		return nil, nil, func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.merged) > 0 {
		initial = make(map[string]VersionMetadataDTO, len(s.merged))
		for k, v := range s.merged {
			initial[k] = v
		}
	}
	if s.done {
		return initial, nil, func() {}
	}
	id := s.nextSub
	s.nextSub++
	c := make(chan map[string]VersionMetadataDTO, 8)
	s.subs[id] = c
	unsub := func() {
		s.mu.Lock()
		if existing, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(existing)
		}
		s.mu.Unlock()
	}
	return initial, c, unsub
}

type metaJob struct {
	vid      string
	iconOnly bool
}

// planAppleMetadataJobs partitions a single page's version IDs into Priority Tier 1
// (missing displayVersion or sizeBytes) followed by Priority Tier 2 (complete
// third-party metadata, Apple probe only needed for loose PNG icons), and counts
// already-probed Apple entries strictly within this page so older pages probe
// independently when the user loads more historical versions.
func planAppleMetadataJobs(ids []string, known map[string]VersionMetadataDTO) (jobs []metaJob, seededProbed int32, seededLoose int32) {
	var tier1, tier2 []string
	for _, vid := range ids {
		m, has := known[vid]
		if has && m.FromApple {
			seededProbed++
			if strings.HasPrefix(m.ArtworkURL, "data:") {
				seededLoose++
			}
			continue
		}
		if has && isCompleteThirdPartyMeta(m) {
			tier2 = append(tier2, vid)
		} else {
			tier1 = append(tier1, vid)
		}
	}
	jobs = make([]metaJob, 0, len(tier1)+len(tier2))
	for _, vid := range tier1 {
		jobs = append(jobs, metaJob{vid: vid, iconOnly: false})
	}
	for _, vid := range tier2 {
		jobs = append(jobs, metaJob{vid: vid, iconOnly: true})
	}
	return jobs, seededProbed, seededLoose
}

func shouldSkipIconOnlyProbe(platform appstore.Platform, iconOnly bool, probedInPage int32, looseIconsInPage int32) bool {
	return iconOnly && platform != appstore.PlatformMacOS && probedInPage >= 2 && looseIconsInPage == 0
}

func isAppleRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 503") ||
		strings.Contains(msg, "status 503") ||
		strings.Contains(msg, "http 429") ||
		strings.Contains(msg, "status 429") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "service unavailable") ||
		strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "temporarily unavailable") ||
		strings.Contains(msg, "暂时无法使用") ||
		(strings.Contains(msg, "received error:") && strings.Contains(msg, appstore.FailureTypeTemporarilyUnavailable))
}

func isRetryableTransientMetaError(err error) bool {
	if err == nil || isAppleRateLimitError(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "canceled") ||
		strings.Contains(msg, "cancelled") ||
		strings.Contains(msg, "license") ||
		strings.Contains(msg, "password token") ||
		strings.Contains(msg, "sign in") ||
		strings.Contains(msg, "invalid platform") ||
		strings.Contains(msg, "could not find info.plist") {
		return false
	}
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "tls") ||
		strings.Contains(msg, "connection") ||
		strings.Contains(msg, "partial content") ||
		strings.Contains(msg, "http 500") ||
		strings.Contains(msg, "http 502") ||
		strings.Contains(msg, "http 504") ||
		strings.Contains(msg, "status 500") ||
		strings.Contains(msg, "status 502") ||
		strings.Contains(msg, "status 504") ||
		strings.Contains(msg, "invalid response")
}

// ResolveVersionMetadataBatch resolves a list of historical version IDs asynchronously:
//  1. Returns cached entries (from persistent disk + memory cache) immediately.
//  2. Races all enabled third-party sources in parallel and streams merged version numbers,
//     dates, and sizes as soon as each source responds (~250ms–700ms).
//  3. Runs a conservative Apple official worker pool (5 workers, with automatic 503 circuit
//     breaker) prioritizing versions missing displayVersion/sizeBytes first, and automatically
//     short-circuiting redundant icon-only probes when the app packs icons in Assets.car.
func (a *App) ResolveVersionMetadataBatch(
	requestID string,
	appID int64,
	bundleID string,
	versionIDs []string,
	platformValue string,
) (map[string]VersionMetadataDTO, error) {
	if len(versionIDs) == 0 {
		return map[string]VersionMetadataDTO{}, nil
	}
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return nil, err
	}

	requestedSet := make(map[string]bool, len(versionIDs))
	orderedIDs := make([]string, 0, len(versionIDs))
	cached := make(map[string]VersionMetadataDTO)
	pending := make([]string, 0, len(versionIDs))

	for _, vid := range versionIDs {
		vid = strings.TrimSpace(vid)
		if vid == "" || requestedSet[vid] {
			continue
		}
		requestedSet[vid] = true
		orderedIDs = append(orderedIDs, vid)
		if m, ok := a.getCachedVersionMeta(appID, bundleID, string(platform), vid); ok {
			cached[vid] = m
			if !m.FromApple {
				pending = append(pending, vid)
			}
		} else {
			pending = append(pending, vid)
		}
	}

	if len(pending) == 0 {
		return cached, nil
	}

	store, err := a.ensureStore()
	if err != nil {
		return cached, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return cached, err
	}

	target := appstore.App{ID: appID, BundleID: bundleID}
	if target.ID <= 0 && bundleID != "" {
		if lookup, lErr := store.Lookup(appstore.LookupInput{Account: info.Account, BundleID: bundleID, Platform: platform}); lErr == nil {
			target = lookup.App
		}
	}

	// Cancel any superseded batch for the previous app/page.
	a.CancelVersionMetadataResolution()

	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	batchCtx, cancel := context.WithCancel(parent)
	a.verMetaCancelMu.Lock()
	a.verMetaCancel = cancel
	a.verMetaCancelMu.Unlock()

	sources := normalizeVersionSources(a.GetSettings().VersionSources)
	var race *thirdPartyRaceSession
	if platform != appstore.PlatformMacOS && target.ID > 0 {
		race = startThirdPartyRace(parent, sources, target.ID)
	}

	// Immediately overlay any already-finished third-party results into the sync return map.
	if snap := race.snapshot(); len(snap) > 0 {
		for _, vid := range orderedIDs {
			if m, ok := snap[vid]; ok {
				merged := mergeVersionMeta(cached[vid], m)
				cached[vid] = merged
				a.putCachedVersionMeta(target.ID, target.BundleID, string(platform), vid, merged)
			}
		}
	}

	go func(ctx context.Context, cancelFn context.CancelFunc, reqID string, acc appstore.Account, appTarget appstore.App, plat appstore.Platform, ids []string, raceSess *thirdPartyRaceSession) {
		defer cancelFn()

		// Stream third-party race deltas to the frontend as each source finishes.
		var thirdPartyMu sync.RWMutex
		knownMeta := make(map[string]VersionMetadataDTO, len(ids))
		for _, vid := range ids {
			if m, ok := a.getCachedVersionMeta(appTarget.ID, appTarget.BundleID, string(plat), vid); ok {
				knownMeta[vid] = m
			}
		}

		applyBatch := func(delta map[string]VersionMetadataDTO) {
			if ctx.Err() != nil || len(delta) == 0 {
				return
			}
			emitted := make(map[string]VersionMetadataDTO)
			thirdPartyMu.Lock()
			for _, vid := range ids {
				inc, ok := delta[vid]
				if !ok {
					continue
				}
				prev := knownMeta[vid]
				if prev.FromApple {
					continue
				}
				next := mergeVersionMeta(prev, inc)
				if next != prev {
					knownMeta[vid] = next
					emitted[vid] = next
					a.putCachedVersionMeta(appTarget.ID, appTarget.BundleID, string(plat), vid, next)
				}
			}
			thirdPartyMu.Unlock()
			if len(emitted) > 0 && ctx.Err() == nil {
				a.emitEvent("version:meta:batch", VersionMetadataBatchEventDTO{
					RequestID: reqID,
					Items:     emitted,
				})
			}
		}

		if raceSess != nil {
			initial, subCh, unsub := raceSess.subscribe()
			if len(initial) > 0 {
				applyBatch(initial)
			}
			if subCh != nil {
				go func() {
					defer unsub()
					for {
						select {
						case <-ctx.Done():
							return
						case delta, ok := <-subCh:
							if !ok {
								return
							}
							applyBatch(delta)
						}
					}
				}()

				// Briefly wait (<= 500ms) for the fastest third-party source so we avoid
				// firing unnecessary Apple ent/download requests for already-complete rows.
				if len(initial) == 0 {
					select {
					case <-raceSess.firstCh:
						applyBatch(raceSess.snapshot())
					case <-time.After(thirdPartyInitialWaitDuration):
					case <-ctx.Done():
						return
					}
				}
			}
		}

		a.executeAppleMetadataStages(
			ctx,
			reqID,
			appTarget,
			plat,
			ids,
			&thirdPartyMu,
			knownMeta,
			func(itemCtx context.Context, vid string) (appstore.GetVersionMetadataOutput, error) {
				return store.GetVersionMetadata(appstore.GetVersionMetadataInput{
					Context:   itemCtx,
					Account:   acc,
					App:       appTarget,
					VersionID: vid,
					Platform:  plat,
				})
			},
		)
	}(batchCtx, cancel, requestID, info.Account, target, platform, orderedIDs, race)

	return cached, nil
}

// executeAppleMetadataStages runs the deterministic 3-stage Apple official enrichment
// for a single page of version IDs:
//   - Stage 1 (Tier 1): versions missing displayVersion or sizeBytes.
//   - Stage 2 (Probe gate): at most 2 probes on this page to detect loose PNG icons vs Assets.car.
//   - Stage 3 (Full icons): remaining Tier 2 items only when loose PNG icons were found (or macOS).
//
// Automatically halts all stages if Apple returns HTTP 503/429 (rate-limit circuit breaker).
func (a *App) executeAppleMetadataStages(
	ctx context.Context,
	reqID string,
	appTarget appstore.App,
	plat appstore.Platform,
	ids []string,
	thirdPartyMu *sync.RWMutex,
	knownMeta map[string]VersionMetadataDTO,
	fetchFn func(ctx context.Context, vid string) (appstore.GetVersionMetadataOutput, error),
) {
	var (
		rateLimited      atomic.Bool
		skippedAssetsCar atomic.Bool
		appleProbed      atomic.Int32
		looseIconsFound  atomic.Int32
		nonRateFailCount atomic.Int32
		lastFailMu       sync.Mutex
		lastFailMsg      string
		paceMu           sync.Mutex
		nextDispatchAt   time.Time
	)

	defer func() {
		if n := nonRateFailCount.Load(); n > 0 && ctx.Err() == nil {
			lastFailMu.Lock()
			msg := lastFailMsg
			lastFailMu.Unlock()
			a.addLog("warn", "system", "Some version metadata probes failed", fmt.Sprintf("%d failed (last: %s)", n, msg))
		}
		if ctx.Err() == nil {
			a.emitEvent("version:meta:done", VersionMetadataDoneEventDTO{
				RequestID:         reqID,
				PausedByRateLimit: rateLimited.Load(),
				SkippedAssetsCar:  skippedAssetsCar.Load(),
			})
		}
	}()

	thirdPartyMu.RLock()
	queue, seededProbed, seededLoose := planAppleMetadataJobs(ids, knownMeta)
	thirdPartyMu.RUnlock()
	if len(queue) == 0 {
		return
	}

	var tier1, tier2 []string
	for _, job := range queue {
		if job.iconOnly {
			tier2 = append(tier2, job.vid)
		} else {
			tier1 = append(tier1, job.vid)
		}
	}

	appleProbed.Store(seededProbed)
	looseIconsFound.Store(seededLoose)

	waitDispatchSlot := func() bool {
		if appleDispatchPace <= 0 {
			return ctx.Err() == nil && !rateLimited.Load()
		}
		paceMu.Lock()
		now := time.Now()
		var wait time.Duration
		if nextDispatchAt.After(now) {
			wait = nextDispatchAt.Sub(now)
			nextDispatchAt = nextDispatchAt.Add(appleDispatchPace)
		} else {
			nextDispatchAt = now.Add(appleDispatchPace)
		}
		paceMu.Unlock()
		if wait <= 0 {
			return ctx.Err() == nil && !rateLimited.Load()
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return !rateLimited.Load()
		}
	}

	fetchOne := func(vid string) {
		if !waitDispatchSlot() {
			return
		}
		var (
			out  appstore.GetVersionMetadataOutput
			gErr error
		)
		for attempt := 0; attempt < 2; attempt++ {
			if ctx.Err() != nil || rateLimited.Load() {
				return
			}
			itemCtx, itemCancel := context.WithTimeout(ctx, 20*time.Second)
			out, gErr = fetchFn(itemCtx, vid)
			itemCancel()

			if ctx.Err() != nil {
				return
			}
			if gErr == nil {
				break
			}
			if isAppleRateLimitError(gErr) {
				if rateLimited.CompareAndSwap(false, true) {
					a.addLog("warn", "system", "Paused background version resolution due to Apple rate limit", gErr.Error())
				}
				break
			}
			if attempt == 0 && isRetryableTransientMetaError(gErr) {
				if appleTransientRetryDelay > 0 {
					timer := time.NewTimer(appleTransientRetryDelay)
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case <-timer.C:
					}
				}
				continue
			}
			break
		}

		if gErr != nil {
			if !isAppleRateLimitError(gErr) {
				nonRateFailCount.Add(1)
				lastFailMu.Lock()
				lastFailMsg = gErr.Error()
				lastFailMu.Unlock()
			}
			a.emitEvent("version:meta", VersionMetadataEventDTO{
				RequestID:         reqID,
				ExternalVersionID: vid,
				Error:             gErr.Error(),
			})
			return
		}

		appleProbed.Add(1)
		if strings.HasPrefix(out.ArtworkURL, "data:") {
			looseIconsFound.Add(1)
		}

		dto := VersionMetadataDTO{
			ExternalVersionID: vid,
			DisplayVersion:    out.DisplayVersion,
			ReleaseDate:       out.ReleaseDate.Format(time.RFC3339),
			SizeBytes:         out.SizeBytes,
			ArtworkURL:        out.ArtworkURL,
			FromApple:         true,
		}
		thirdPartyMu.Lock()
		dto = mergeVersionMeta(knownMeta[vid], dto)
		knownMeta[vid] = dto
		thirdPartyMu.Unlock()
		a.putCachedVersionMeta(appTarget.ID, appTarget.BundleID, string(plat), vid, dto)

		a.emitEvent("version:meta", VersionMetadataEventDTO{
			RequestID:         reqID,
			ExternalVersionID: vid,
			Metadata:          dto,
		})
	}

	runPool := func(vids []string, maxWorkers int) {
		if len(vids) == 0 || ctx.Err() != nil || rateLimited.Load() {
			return
		}
		w := maxWorkers
		if len(vids) < w {
			w = len(vids)
		}
		ch := make(chan string, len(vids))
		for _, v := range vids {
			ch <- v
		}
		close(ch)

		var wg sync.WaitGroup
		wg.Add(w)
		for i := 0; i < w; i++ {
			go func() {
				defer wg.Done()
				for v := range ch {
					if ctx.Err() != nil || rateLimited.Load() {
						return
					}
					fetchOne(v)
				}
			}()
		}
		wg.Wait()
	}

	// Stage 1: Resolve Priority Tier 1 (versions missing displayVersion or sizeBytes).
	// If a parallel third-party source fills an item before Stage 1 reaches it,
	// demote it dynamically to Tier 2 so we don't waste Apple probes.
	var liveTier1 []string
	for _, vid := range tier1 {
		thirdPartyMu.RLock()
		m, ok := knownMeta[vid]
		thirdPartyMu.RUnlock()
		if ok && isCompleteThirdPartyMeta(m) {
			tier2 = append(tier2, vid)
		} else {
			liveTier1 = append(liveTier1, vid)
		}
	}
	runPool(liveTier1, versionMetaWorkerCount)
	if ctx.Err() != nil || rateLimited.Load() || len(tier2) == 0 {
		return
	}

	// Stage 2: Deterministic per-page Assets.car probe gate (at most 2 probes total
	// on this page before deciding whether to fetch icons for the rest of Tier 2).
	remainingTier2 := tier2
	if plat != appstore.PlatformMacOS && looseIconsFound.Load() == 0 {
		if need := int(2 - appleProbed.Load()); need > 0 {
			if need > len(remainingTier2) {
				need = len(remainingTier2)
			}
			probeSlice := remainingTier2[:need]
			remainingTier2 = remainingTier2[need:]
			runPool(probeSlice, need)
		}
		if ctx.Err() != nil || rateLimited.Load() {
			return
		}
		if shouldSkipIconOnlyProbe(plat, true, appleProbed.Load(), looseIconsFound.Load()) {
			skippedAssetsCar.Store(true)
			return
		}
	}

	// Stage 3: This page confirmed loose PNG icons (or macOS), so resolve remaining Tier 2.
	runPool(remainingTier2, versionMetaWorkerCount)
}

// prefetchFastThirdPartyMetadata races all enabled third-party sources in parallel
// (reusing the shared 15-minute race cache) and returns the merged snapshot.
func prefetchFastThirdPartyMetadata(
	parent context.Context,
	sources []VersionSourceConfig,
	appID int64,
) map[string]VersionMetadataDTO {
	sess := startThirdPartyRace(parent, sources, appID)
	if sess == nil {
		return nil
	}
	select {
	case <-sess.doneCh:
	case <-time.After(2500 * time.Millisecond):
	}
	return sess.snapshot()
}
