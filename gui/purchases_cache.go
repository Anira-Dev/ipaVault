package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

const (
	purchasesCacheKeyIterations = 100_000
	purchasesCacheKeyLength     = 16
	purchasesCacheSaltLength    = 32
)

var (
	purchasesDiskMu   sync.Mutex
	purchasesSaltOnce sync.Once
	purchasesSalt     []byte
)

func purchasesCacheFilePath() string {
	return filepath.Join(appConfigDir(), "purchases-cache.json")
}

func purchasesCacheSaltFilePath() string {
	return filepath.Join(appConfigDir(), "purchases-cache.salt")
}

// loadOrCreatePurchasesSalt returns a persistent random per-installation salt.
// A local secret makes the cache key resistant to precomputed dictionary
// attacks, unlike an unsalted hash of an email address.
func loadOrCreatePurchasesSalt() []byte {
	purchasesSaltOnce.Do(func() {
		path := purchasesCacheSaltFilePath()
		if raw, err := os.ReadFile(path); err == nil {
			if decoded, err := hex.DecodeString(strings.TrimSpace(string(raw))); err == nil && len(decoded) == purchasesCacheSaltLength {
				purchasesSalt = decoded
				return
			}
		}

		salt := make([]byte, purchasesCacheSaltLength)
		if _, err := rand.Read(salt); err != nil {
			// crypto/rand failure is extremely rare; fall back to a process-local value.
			digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", time.Now().UnixNano(), os.Getpid(), path)))
			copy(salt, digest[:])
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			_ = os.WriteFile(path, []byte(hex.EncodeToString(salt)), 0o600)
		}
		purchasesSalt = salt
	})
	return purchasesSalt
}

// hashAccountKey derives a cache key for an account email using PBKDF2-HMAC-SHA256
// with a per-installation random salt so plaintext emails never touch disk.
func hashAccountKey(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	key, err := pbkdf2.Key(sha256.New, normalized, loadOrCreatePurchasesSalt(), purchasesCacheKeyIterations, purchasesCacheKeyLength)
	if err != nil || len(key) == 0 {
		return ""
	}
	return hex.EncodeToString(key)
}

func loadPurchasesDiskCache(email string) ([]AppInfoDTO, time.Time, bool) {
	if strings.TrimSpace(email) == "" {
		return nil, time.Time{}, false
	}
	entryKey := hashAccountKey(email)
	if entryKey == "" {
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
	entry, ok := store[entryKey]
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
	entryKey := hashAccountKey(email)
	if entryKey == "" {
		return
	}
	purchasesDiskMu.Lock()
	defer purchasesDiskMu.Unlock()

	path := purchasesCacheFilePath()
	store := make(map[string]cachedPurchasesDiskEntry)
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &store)
	}
	store[entryKey] = cachedPurchasesDiskEntry{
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
					a.releaseStoreAMDIfIdle(store)
				}()
			}
			return diskApps, nil
		}
	}

	return a.fetchPurchasesSingleflight(store, acc)
}

func (a *App) releaseStoreAMDIfIdle(store appstore.AppStore) {
	a.downloadsMu.RLock()
	busy := a.activeDownloads > 0 || len(a.downloadQueue) > 0
	a.downloadsMu.RUnlock()
	if busy {
		return
	}
	if releaser, ok := store.(amdIdleReleaser); ok {
		releaser.ReleaseIdleAMDSession()
	}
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
		a.releaseStoreAMDIfIdle(store)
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
