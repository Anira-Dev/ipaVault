package appstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/byteness/keyring"
	"github.com/majd/ipatool/v2/internal/storeauth"
)

const defaultAMDIdleTTL = 30 * time.Second

type amdSession interface {
	Headers(endpoint string, hardwareID []byte) (map[string]string, []byte, error)
	Close() error
}

type amdWarmupState struct {
	done    chan struct{}
	session *storeauth.StoreAMDSession
	err     error
}

// A warmup or cached session may have been started before another process
// advanced the persisted state. Only reuse it for the same snapshot.
func (t *appstore) loadAnisetteStateLocked() error {
	if t.keychain == nil {
		return errors.New("keychain is not configured")
	}

	state, err := t.keychain.Get(anisetteKeychainKey)
	if errors.Is(err, keyring.ErrKeyNotFound) || errors.Is(err, fs.ErrNotExist) {
		state = nil
	} else if err != nil {
		return fmt.Errorf("load Apple authentication state: %w", err)
	}

	if !bytes.Equal(state, t.anisetteState) {
		t.resetStoreAMDSessionLocked()
		t.anisetteState = state
	}

	return nil
}

// prewarmStoreAMD asynchronously loads Store AMD assets and boots the emulated
// ADI and AppleMediaServices runtimes so they overlap with network lookups.
func (t *appstore) prewarmStoreAMD(ctx context.Context) {
	if t.authBackend == nil || t.keychain == nil {
		return
	}

	if ctx == nil {
		ctx = context.Background()
	}

	if ctx.Err() != nil {
		return
	}

	// A speculative read should never delay a catalog lookup.
	unlock, err := t.tryLockAuthState()
	if err != nil || unlock == nil {
		return
	}
	defer unlock()

	if t.amdSession != nil || t.amdWarmup != nil {
		return
	}

	if t.loadAnisetteStateLocked() != nil || len(t.anisetteState) == 0 {
		return
	}

	stateCopy := bytes.Clone(t.anisetteState)
	warmup := &amdWarmupState{done: make(chan struct{})}
	t.amdWarmup = warmup

	go func() {
		defer close(warmup.done)

		session, err := storeauth.OpenStoreAMDSession(ctx, stateCopy)
		warmup.session = session
		warmup.err = err

		if err == nil && session != nil {
			t.authStateMu.Lock()
			if t.amdWarmup == warmup {
				t.scheduleAMDIdleCloseLocked()
			}
			t.authStateMu.Unlock()
		}
	}()
}

// SetAMDCloseHook registers an optional callback invoked whenever a cached
// Store AMD (Unicorn) session is released (e.g. "idle-timeout", "background-trim",
// "close", or "state-changed").
func (t *appstore) SetAMDCloseHook(fn func(reason string)) {
	t.authStateMu.Lock()
	t.amdCloseHook = fn
	t.authStateMu.Unlock()
}

// ReleaseIdleAMDSession immediately closes any cached Store AMD session when
// the authentication state lock is not currently contended. Returns true if a
// resident session or warmup was actually released.
func (t *appstore) ReleaseIdleAMDSession() bool {
	if !t.authStateMu.TryLock() {
		return false
	}
	hadSession := t.amdSession != nil || t.amdWarmup != nil
	hook := t.amdCloseHook
	if hadSession {
		t.resetStoreAMDSessionLocked()
	}
	t.authStateMu.Unlock()
	if hadSession {
		debug.FreeOSMemory()
		if hook != nil {
			hook("background-trim")
		}
	}
	return hadSession
}

// Close releases any resident native Unicorn Store AMD session and returns
// freed pages to the OS. Safe to call multiple times.
func (t *appstore) Close() error {
	t.authStateMu.Lock()
	hadSession := t.amdSession != nil || t.amdWarmup != nil
	hook := t.amdCloseHook
	t.resetStoreAMDSessionLocked()
	t.authStateMu.Unlock()
	debug.FreeOSMemory()
	if hadSession && hook != nil {
		hook("close")
	}
	return nil
}

func (t *appstore) scheduleAMDIdleCloseLocked() {
	ttl := t.amdIdleTTL
	if ttl <= 0 {
		ttl = defaultAMDIdleTTL
	}
	t.amdLastUsed = time.Now()
	if t.amdIdleTimer != nil {
		t.amdIdleTimer.Stop()
	}
	t.amdIdleTimer = time.AfterFunc(ttl, func() {
		t.authStateMu.Lock()
		shouldClose := (t.amdSession != nil || t.amdWarmup != nil) && time.Since(t.amdLastUsed) >= ttl
		hook := t.amdCloseHook
		if shouldClose {
			t.resetStoreAMDSessionLocked()
		}
		t.authStateMu.Unlock()
		if shouldClose {
			debug.FreeOSMemory()
			if hook != nil {
				hook("idle-timeout")
			}
		}
	})
}

// resetStoreAMDSessionLocked closes any cached or in-flight AMD session when the
// underlying anisette provisioning state changes. Caller must hold authStateMu.
func (t *appstore) resetStoreAMDSessionLocked() {
	if t.amdIdleTimer != nil {
		t.amdIdleTimer.Stop()
		t.amdIdleTimer = nil
	}

	if t.amdSession != nil {
		_ = t.amdSession.Close()
		t.amdSession = nil
	}

	if warmup := t.amdWarmup; warmup != nil {
		t.amdWarmup = nil

		go func() {
			<-warmup.done

			if warmup.session != nil {
				_ = warmup.session.Close()
			}
		}()
	}
}

func (t *appstore) storeAMDProof(ctx context.Context, endpoint string, hardwareID []byte) (map[string]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	if len(hardwareID) != 6 {
		return nil, errors.New("store AMD proof requires a six-byte device GUID")
	}

	if !isStoreAMDCommerceURL(endpoint) {
		return nil, errors.New("store AMD proof endpoint is not allowlisted")
	}

	unlock, err := t.lockAuthState(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()

	if err := t.loadAnisetteStateLocked(); err != nil {
		return nil, err
	}

	if t.amdSession == nil && t.amdWarmup != nil {
		warmup := t.amdWarmup
		t.amdWarmup = nil

		select {
		case <-warmup.done:
			if warmup.err == nil && warmup.session != nil {
				t.amdSession = warmup.session
			}
		case <-ctx.Done():
			go func() {
				<-warmup.done

				if warmup.session != nil {
					_ = warmup.session.Close()
				}
			}()

			return nil, fmt.Errorf("generate Store AMD proof: %w", ctx.Err())
		}
	}

	var (
		proof map[string]string
		state []byte
	)

	if t.amdSession != nil {
		proof, state, err = t.amdSession.Headers(endpoint, hardwareID)
		if err != nil {
			_ = t.amdSession.Close()
			t.amdSession = nil
		}
	}

	if proof == nil {
		session, openErr := storeauth.OpenStoreAMDSession(ctx, t.anisetteState)
		if openErr != nil {
			return nil, fmt.Errorf("generate Store AMD proof: %w", openErr)
		}

		proof, state, err = session.Headers(endpoint, hardwareID)
		if err != nil {
			_ = session.Close()

			return nil, fmt.Errorf("generate Store AMD proof: %w", err)
		}

		t.amdSession = session
	}

	if bytes.Equal(state, t.anisetteState) {
		if t.amdSession != nil {
			t.scheduleAMDIdleCloseLocked()
		}
		return proof, nil
	}

	if err = t.keychain.Set(anisetteKeychainKey, state); err != nil {
		t.resetStoreAMDSessionLocked()

		return nil, fmt.Errorf("save Store AMD state: %w", err)
	}

	t.anisetteState = state
	if t.amdSession != nil {
		t.scheduleAMDIdleCloseLocked()
	}

	return proof, nil
}

func isStoreAMDCommerceURL(endpoint string) bool {
	if strings.Contains(endpoint, "#") {
		return false
	}

	parsed, err := url.ParseRequestURI(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" ||
		parsed.RawPath != "" || parsed.Opaque != "" || (parsed.Port() != "" && parsed.Port() != "443") {
		return false
	}

	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || parsed.ForceQuery || len(query) != 1 {
		return false
	}

	values, ok := query["guid"]
	if !ok || len(values) != 1 || values[0] == "" {
		return false
	}

	host := strings.ToLower(parsed.Hostname())
	switch host {
	case downloadDispatchDomain:
		switch parsed.Path {
		case entDownloadPath, redownloadProductPath, updateProductPath:
			return true
		}
	default:
		if !isStoreBuyHost(host) {
			return false
		}

		switch parsed.Path {
		case PrivateAppStoreAPIPathDownload:
			return true
		}
	}

	return false
}

func isStoreBuyHost(host string) bool {
	if host == PrivateAppStoreAPIDomain {
		return true
	}

	const suffix = "-" + PrivateAppStoreAPIDomain

	pod := strings.TrimSuffix(host, suffix)
	if pod == host || len(pod) < 2 || pod[0] != 'p' {
		return false
	}

	for _, digit := range pod[1:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}
