package unicorn

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gz.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEnsureLibraryUsesBundledGzipOffline(t *testing.T) {
	payload := []byte("fake-verified-libunicorn-binary-payload-1234567890")
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	// Simulate an installed app directory: <tmp>/app/ipaVault.exe + <tmp>/app/libunicorn.dll.gz
	appDir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(appDir, "ipaVault.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "libunicorn.dll.gz"), gzipBytes(t, payload), 0o644); err != nil {
		t.Fatal(err)
	}

	prevExeFn := executablePathFn
	executablePathFn = func() (string, error) { return fakeExe, nil }
	t.Cleanup(func() { executablePathFn = prevExeFn })

	// Network server must NEVER be called when bundled library is valid.
	var netHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		netHits.Add(1)
		http.Error(w, "should not hit network", http.StatusInternalServerError)
	}))
	defer srv.Close()

	selected := artifact{
		url:           srv.URL + "/unicorn.7z",
		archiveSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
		librarySHA256: expectedSHA,
		member:        "bin/libunicorn.dll",
		filename:      "libunicorn.dll",
	}

	cacheRoot := filepath.Join(t.TempDir(), "cache")
	gotPath, err := ensureLibrary(context.Background(), cacheRoot, selected, srv.Client())
	if err != nil {
		t.Fatalf("ensureLibrary offline from bundled .gz failed: %v", err)
	}
	if netHits.Load() != 0 {
		t.Fatalf("expected 0 network requests when bundled library is present, got %d", netHits.Load())
	}
	gotBytes, err := os.ReadFile(gotPath)
	if err != nil {
		t.Fatalf("read installed library: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("installed library content mismatch")
	}
}

func TestEnsureLibraryUsesMacOSBundleResourcesOffline(t *testing.T) {
	payload := []byte("fake-macos-arm64-libunicorn-dylib-bytes")
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	// Simulate ipaVault.app/Contents/MacOS/ipaVault + Contents/Resources/unicorn/libunicorn.2.dylib.gz
	bundleRoot := filepath.Join(t.TempDir(), "ipaVault.app", "Contents")
	macosDir := filepath.Join(bundleRoot, "MacOS")
	resDir := filepath.Join(bundleRoot, "Resources", "unicorn")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(macosDir, "ipaVault")
	if err := os.WriteFile(fakeExe, []byte("macho"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "libunicorn.2.dylib.gz"), gzipBytes(t, payload), 0o644); err != nil {
		t.Fatal(err)
	}

	prevExeFn := executablePathFn
	executablePathFn = func() (string, error) { return fakeExe, nil }
	t.Cleanup(func() { executablePathFn = prevExeFn })

	selected := artifact{
		url:           "http://127.0.0.1:1/unreachable.whl",
		archiveSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
		librarySHA256: expectedSHA,
		member:        "unicorn/lib/libunicorn.2.dylib",
		filename:      "libunicorn.2.dylib",
	}

	gotPath, err := ensureLibrary(context.Background(), t.TempDir(), selected, http.DefaultClient)
	if err != nil {
		t.Fatalf("ensureLibrary from macOS Resources bundle failed: %v", err)
	}
	gotBytes, err := os.ReadFile(gotPath)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("macOS bundled library content mismatch: err=%v", err)
	}
}

func TestEnsureLibraryRejectsTamperedBundleAndFallsBackToNetwork(t *testing.T) {
	const member = "unicorn/lib/libunicorn.so.2"
	payload := []byte("authentic-network-unicorn-bytes")
	archive := makeMirrorTestZip(t, member, payload)
	archiveSum := sha256.Sum256(archive)
	libSum := sha256.Sum256(payload)

	appDir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(appDir, "ipaVault")
	_ = os.WriteFile(fakeExe, []byte("elf"), 0o755)
	// Write tampered bundled file -> MUST fail SHA-256 and fall back to network.
	_ = os.WriteFile(filepath.Join(appDir, "libunicorn.so.2.gz"), gzipBytes(t, []byte("tampered!")), 0o644)

	prevExeFn := executablePathFn
	executablePathFn = func() (string, error) { return fakeExe, nil }
	t.Cleanup(func() { executablePathFn = prevExeFn })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	selected := artifact{
		url:           srv.URL + "/unicorn.whl",
		archiveSHA256: hex.EncodeToString(archiveSum[:]),
		librarySHA256: hex.EncodeToString(libSum[:]),
		member:        member,
		filename:      "libunicorn.so.2",
	}

	gotPath, err := ensureLibrary(context.Background(), t.TempDir(), selected, srv.Client())
	if err != nil {
		t.Fatalf("expected fallback to network after tampered bundle, got err: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 network fallback hit, got %d", hits.Load())
	}
	gotBytes, _ := os.ReadFile(gotPath)
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("fallback payload mismatch")
	}
}

func TestStallGuardReader(t *testing.T) {
	// 1. Steady slow reader (drips every 30ms, total 120ms) MUST NOT trigger 70ms idle stall.
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < 4; i++ {
			time.Sleep(30 * time.Millisecond)
			_, _ = pw.Write([]byte("chunk"))
		}
		_ = pw.Close()
	}()

	var stalled atomic.Bool
	guarded, stop := newStallGuardReader(pr, 70*time.Millisecond, func() {
		stalled.Store(true)
		_ = pr.Close()
	})
	defer stop()

	out, err := io.ReadAll(guarded)
	if err != nil || string(out) != "chunkchunkchunkchunk" || stalled.Load() {
		t.Fatalf("steady slow reader should succeed without stall: out=%q err=%v stalled=%v", out, err, stalled.Load())
	}

	// 2. Truly stalled reader (never writes) MUST trigger stall callback quickly.
	pr2, pw2 := io.Pipe()
	defer pw2.Close()
	var stalled2 atomic.Bool
	guarded2, stop2 := newStallGuardReader(pr2, 60*time.Millisecond, func() {
		stalled2.Store(true)
		_ = pr2.Close()
	})
	defer stop2()

	_, _ = io.ReadAll(guarded2)
	if !stalled2.Load() {
		t.Fatalf("expected stalled reader to trigger onStall callback")
	}
}
