package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/avast/retry-go"
	"github.com/majd/ipatool/v2/pkg/appstore"
)

type cachedPurchasesDiskEntry struct {
	UpdatedAt string       `json:"updatedAt"`
	Apps      []AppInfoDTO `json:"apps"`
}

// purchasesFlight is an immutable singleflight result holder so waiters never
// race with a subsequent refresh started after done is closed.
type purchasesFlight struct {
	email string
	done  chan struct{}
	apps  []AppInfoDTO
	err   error
}

var purchasesDiskMu sync.Mutex

func purchasesCacheFilePath() string {
	return filepath.Join(appConfigDir(), "purchases-cache.json")
}

func hashAccountKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:12])
}

func loadPurchasesDiskCache(email string) ([]AppInfoDTO, time.Time, bool) {
	if strings.TrimSpace(email) == "" {
		return nil, time.Time{}, false
	}
	purchasesDiskMu.Lock()
	data, err := os.ReadFile(purchasesCacheFilePath())
	purchasesDiskMu.Unlock()
	if err != nil {
		return nil, time.Time{}, false
	}
	var store map[string]cachedPurchasesDiskEntry
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, time.Time{}, false
	}
	entry, ok := store[hashAccountKey(email)]
	if !ok || len(entry.Apps) == 0 {
		return nil, time.Time{}, false
	}
	ts, _ := time.Parse(time.RFC3339, entry.UpdatedAt)
	return entry.Apps, ts, true
}

func savePurchasesDiskCache(email string, apps []AppInfoDTO) {
	if strings.TrimSpace(email) == "" || len(apps) == 0 {
		return
	}
	purchasesDiskMu.Lock()
	defer purchasesDiskMu.Unlock()

	path := purchasesCacheFilePath()
	store := make(map[string]cachedPurchasesDiskEntry)
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &store)
	}
	store[hashAccountKey(email)] = cachedPurchasesDiskEntry{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Apps:      apps,
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	out, err := json.Marshal(store)
	if err != nil {
		return
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, out, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.WriteFile(path, out, 0o600)
		_ = os.Remove(tmpPath)
	}
}

// fetchPurchasesSingleflight fetches all owned apps from Apple with race-free
// singleflight coalescing so concurrent callers share one upstream request.
func (a *App) fetchPurchasesSingleflight(store appstore.AppStore, acc appstore.Account) ([]AppInfoDTO, error) {
	emailKey := strings.ToLower(strings.TrimSpace(acc.Email))

	a.purchasesMu.Lock()
	if f := a.purchasesFlight; f != nil && f.email == emailKey {
		a.purchasesMu.Unlock()
		<-f.done
		return f.apps, f.err
	}
	flight := &purchasesFlight{
		email: emailKey,
		done:  make(chan struct{}),
	}
	a.purchasesFlight = flight
	a.purchasesMu.Unlock()

	var (
		lastErr error
		out     appstore.OwnedAppsOutput
	)
	err := retry.Do(func() error {
		if errors.Is(lastErr, appstore.ErrPasswordTokenExpired) {
			loginRes, lErr := store.Login(appstore.LoginInput{Email: acc.Email, Password: acc.Password})
			if lErr != nil {
				return lErr
			}
			acc = loginRes.Account
		}
		var oErr error
		if fetcher, ok := store.(allOwnedAppsFetcher); ok {
			out, oErr = fetcher.OwnedAppsAll(appstore.OwnedAppsInput{
				Account: acc,
			})
		} else {
			out, oErr = store.OwnedApps(appstore.OwnedAppsInput{
				Account: acc,
				Page:    1,
				Limit:   appstore.MaxOwnedAppsLimit,
			})
		}
		return oErr
	}, retry.Attempts(2), retry.Delay(time.Millisecond), retry.LastErrorOnly(true), retry.RetryIf(func(err error) bool {
		lastErr = err
		return errors.Is(err, appstore.ErrPasswordTokenExpired)
	}))

	var allApps []AppInfoDTO
	if err == nil {
		allApps = make([]AppInfoDTO, len(out.Results))
		for i, item := range out.Results {
			allApps[i] = toAppDTO(item)
		}
	}

	flight.apps = allApps
	flight.err = err

	a.purchasesMu.Lock()
	if err == nil {
		a.purchasesCacheEmail = acc.Email
		a.purchasesCache = allApps
		a.purchasesCacheTime = time.Now()
	}
	if a.purchasesFlight == flight {
		a.purchasesFlight = nil
	}
	a.purchasesMu.Unlock()
	close(flight.done)

	if err != nil {
		return nil, err
	}
	go savePurchasesDiskCache(acc.Email, allApps)
	return allApps, nil
}

// loadOrFetchPurchases returns purchases from memory immediately, or hydrates from disk
// cache (triggering a silent background refresh if stale), or fetches live from Apple.
func (a *App) loadOrFetchPurchases(store appstore.AppStore, acc appstore.Account, forceRefresh bool) ([]AppInfoDTO, error) {
	if !forceRefresh {
		a.purchasesMu.RLock()
		if len(a.purchasesCache) > 0 && strings.EqualFold(a.purchasesCacheEmail, acc.Email) {
			cached := a.purchasesCache
			a.purchasesMu.RUnlock()
			return cached, nil
		}
		a.purchasesMu.RUnlock()

		if diskApps, updatedAt, ok := loadPurchasesDiskCache(acc.Email); ok {
			a.purchasesMu.Lock()
			a.purchasesCacheEmail = acc.Email
			a.purchasesCache = diskApps
			a.purchasesCacheTime = updatedAt
			a.purchasesMu.Unlock()

			// Stale-while-revalidate: quietly refresh in background if cache is older than 10 min
			if time.Since(updatedAt) > 10*time.Minute {
				go func() {
					_, _ = a.fetchPurchasesSingleflight(store, acc)
				}()
			}
			return diskApps, nil
		}
	}

	return a.fetchPurchasesSingleflight(store, acc)
}

// prefetchPurchasesAsync warms the active account's Purchases library and first page
// artwork in the background right after startup or account sign-in/switch.
func (a *App) prefetchPurchasesAsync() {
	go func() {
		if a.GetSettings().DemoMode {
			return
		}
		store, err := a.ensureStore()
		if err != nil {
			return
		}
		info, err := store.AccountInfo()
		if err != nil || strings.TrimSpace(info.Account.Email) == "" {
			return
		}
		apps, err := a.loadOrFetchPurchases(store, info.Account, false)
		if err != nil || len(apps) == 0 {
			return
		}
		country := countryFromStorefront(info.Account.StoreFront)
		limit := 25
		if len(apps) < limit {
			limit = len(apps)
		}
		if a.ctx != nil {
			_ = a.itunes.enrich(a.ctx, apps[:limit], country)
		}
	}()
}
