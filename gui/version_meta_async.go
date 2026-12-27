package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const versionMetaWorkerCount = 8

type VersionMetadataEventDTO struct {
	RequestID         string             `json:"requestId"`
	ExternalVersionID string             `json:"externalVersionID"`
	Metadata          VersionMetadataDTO `json:"metadata"`
	Error             string             `json:"error,omitempty"`
}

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

func versionMetaCacheKey(appID int64, bundleID, platform, versionID string) string {
	if appID > 0 {
		return fmt.Sprintf("id:%d|%s|%s", appID, strings.ToLower(platform), versionID)
	}
	return fmt.Sprintf("bid:%s|%s|%s", strings.ToLower(strings.TrimSpace(bundleID)), strings.ToLower(platform), versionID)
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
	a.verMetaMu.Lock()
	if a.verMetaCache == nil {
		a.verMetaCache = make(map[string]VersionMetadataDTO, 128)
	}
	if appID > 0 {
		a.verMetaCache[versionMetaCacheKey(appID, "", platform, versionID)] = meta
	}
	if strings.TrimSpace(bundleID) != "" {
		a.verMetaCache[versionMetaCacheKey(0, bundleID, platform, versionID)] = meta
	}
	a.verMetaMu.Unlock()
}

func (a *App) CancelVersionMetadataResolution() {
	a.verMetaCancelMu.Lock()
	if a.verMetaCancel != nil {
		a.verMetaCancel()
		a.verMetaCancel = nil
	}
	a.verMetaCancelMu.Unlock()
}

// ResolveVersionMetadataBatch resolves a list of historical version IDs asynchronously
// using a bounded Go goroutine worker pool. Cached versions are returned immediately
// in the return map; uncached versions stream to the frontend via "version:meta" events
// as soon as each goroutine finishes, and are cancelled cleanly if the sheet closes.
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

	cached := make(map[string]VersionMetadataDTO)
	pending := make([]string, 0, len(versionIDs))
	seen := make(map[string]bool, len(versionIDs))
	for _, vid := range versionIDs {
		vid = strings.TrimSpace(vid)
		if vid == "" || seen[vid] {
			continue
		}
		seen[vid] = true
		if m, ok := a.getCachedVersionMeta(appID, bundleID, string(platform), vid); ok {
			cached[vid] = m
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

	workers := versionMetaWorkerCount
	if len(pending) < workers {
		workers = len(pending)
	}

	go func(ctx context.Context, cancelFn context.CancelFunc, reqID string, acc appstore.Account, appTarget appstore.App, plat appstore.Platform, jobs []string) {
		defer cancelFn()
		ch := make(chan string, len(jobs))
		for _, id := range jobs {
			ch <- id
		}
		close(ch)

		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for vid := range ch {
					if ctx.Err() != nil {
						return
					}
					itemCtx, itemCancel := context.WithTimeout(ctx, 18*time.Second)
					out, gErr := store.GetVersionMetadata(appstore.GetVersionMetadataInput{
						Context:   itemCtx,
						Account:   acc,
						App:       appTarget,
						VersionID: vid,
						Platform:  plat,
					})
					itemCancel()

					if ctx.Err() != nil {
						return
					}
					if gErr != nil {
						if a.ctx != nil {
							wailsRuntime.EventsEmit(a.ctx, "version:meta", VersionMetadataEventDTO{
								RequestID:         reqID,
								ExternalVersionID: vid,
								Error:             gErr.Error(),
							})
						}
						continue
					}

					dto := VersionMetadataDTO{
						ExternalVersionID: vid,
						DisplayVersion:    out.DisplayVersion,
						ReleaseDate:       out.ReleaseDate.Format(time.RFC3339),
						SizeBytes:         out.SizeBytes,
						ArtworkURL:        out.ArtworkURL,
						FromApple:         true,
					}
					a.putCachedVersionMeta(appTarget.ID, appTarget.BundleID, string(plat), vid, dto)

					if a.ctx != nil {
						wailsRuntime.EventsEmit(a.ctx, "version:meta", VersionMetadataEventDTO{
							RequestID:         reqID,
							ExternalVersionID: vid,
							Metadata:          dto,
						})
					}
				}
			}()
		}
		wg.Wait()
	}(batchCtx, cancel, requestID, info.Account, target, platform, pending)

	return cached, nil
}

// prefetchFastThirdPartyMetadata queries the first enabled third-party source with a short
// timeout so Apple's official version ID list can immediately show version numbers, dates,
// and sizes while the Go worker pool streams real per-version IPA icons asynchronously.
func prefetchFastThirdPartyMetadata(
	parent context.Context,
	sources []VersionSourceConfig,
	appID int64,
) map[string]VersionMetadataDTO {
	if appID <= 0 {
		return nil
	}
	var chosen *VersionSourceConfig
	for i := range sources {
		if sources[i].Enabled && sources[i].Type != "apple" && strings.TrimSpace(sources[i].URLTemplate) != "" {
			chosen = &sources[i]
			break
		}
	}
	if chosen == nil {
		return nil
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 1800*time.Millisecond)
	defer cancel()

	_, meta, err := fetchThirdPartyVersions(ctx, *chosen, appID)
	if err != nil || len(meta) == 0 {
		return nil
	}
	return meta
}
