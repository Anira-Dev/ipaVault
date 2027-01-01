package appstore

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeAMDSession struct {
	closed atomic.Int32
}

func (f *fakeAMDSession) Headers(_ string, _ []byte) (map[string]string, []byte, error) {
	return map[string]string{"X-Apple-ActionSignature": "ok"}, nil, nil
}

func (f *fakeAMDSession) Close() error {
	f.closed.Add(1)
	return nil
}

func TestAppstoreCloseReleasesAMDSessionIdempotently(t *testing.T) {
	fake := &fakeAMDSession{}
	store := &appstore{amdSession: fake}

	var reasons []string
	var mu sync.Mutex
	store.SetAMDCloseHook(func(reason string) {
		mu.Lock()
		reasons = append(reasons, reason)
		mu.Unlock()
	})

	if err := store.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	if got := fake.closed.Load(); got != 1 {
		t.Fatalf("expected amdSession.Close called once, got %d", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reasons) != 1 || reasons[0] != "close" {
		t.Fatalf("expected hook reason [close], got %v", reasons)
	}
}

func TestAppstoreAMDIdleTimerAutoClosesSession(t *testing.T) {
	fake := &fakeAMDSession{}
	store := &appstore{
		amdSession: fake,
		amdIdleTTL: 35 * time.Millisecond,
	}

	hookDone := make(chan string, 1)
	store.SetAMDCloseHook(func(reason string) {
		hookDone <- reason
	})

	store.authStateMu.Lock()
	store.scheduleAMDIdleCloseLocked()
	store.authStateMu.Unlock()

	select {
	case reason := <-hookDone:
		if reason != "idle-timeout" {
			t.Fatalf("expected idle-timeout reason, got %q", reason)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("timed out waiting for idle close hook, closed=%d", fake.closed.Load())
	}

	if fake.closed.Load() != 1 {
		t.Fatalf("expected idle timer to close amdSession, closed=%d", fake.closed.Load())
	}

	store.authStateMu.Lock()
	stillHeld := store.amdSession != nil
	store.authStateMu.Unlock()
	if stillHeld {
		t.Fatal("expected amdSession to be cleared after idle close")
	}
}

func TestAppstoreReleaseIdleAMDSession(t *testing.T) {
	fake := &fakeAMDSession{}
	store := &appstore{amdSession: fake}

	var hookReason string
	store.SetAMDCloseHook(func(reason string) {
		hookReason = reason
	})

	// When authStateMu is contended, ReleaseIdleAMDSession must not block and returns false.
	store.authStateMu.Lock()
	releasedWhileLocked := store.ReleaseIdleAMDSession()
	store.authStateMu.Unlock()
	if releasedWhileLocked {
		t.Fatal("expected ReleaseIdleAMDSession to return false when lock is held")
	}
	if fake.closed.Load() != 0 {
		t.Fatalf("expected amdSession to stay open while lock is held, closed=%d", fake.closed.Load())
	}

	// Once unlocked, ReleaseIdleAMDSession closes session and invokes hook with background-trim.
	if !store.ReleaseIdleAMDSession() {
		t.Fatal("expected ReleaseIdleAMDSession to return true when idle session exists")
	}
	if fake.closed.Load() != 1 {
		t.Fatalf("expected amdSession closed once, got %d", fake.closed.Load())
	}
	if hookReason != "background-trim" {
		t.Fatalf("expected hook reason background-trim, got %q", hookReason)
	}

	// Subsequent call with no resident session returns false.
	if store.ReleaseIdleAMDSession() {
		t.Fatal("expected second ReleaseIdleAMDSession to return false")
	}
}
