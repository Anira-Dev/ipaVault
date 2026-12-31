package unicorn

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeMirrorTestZip(t *testing.T, member string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(member)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArtifactCandidateURLs(t *testing.T) {
	gh := "https://github.com/unicorn-engine/unicorn/releases/download/2.1.4/windows-mingw64-shared.7z"
	ghURLs := artifactCandidateURLs(gh)
	if len(ghURLs) < 4 || ghURLs[0] != gh {
		t.Fatalf("unexpected GitHub candidate URLs: %v", ghURLs)
	}
	if !strings.HasSuffix(ghURLs[1], gh) {
		t.Fatalf("expected mirror URL to wrap official URL, got %q", ghURLs[1])
	}

	pypi := "https://files.pythonhosted.org/packages/6c/ae/test.whl"
	pypiURLs := artifactCandidateURLs(pypi)
	if len(pypiURLs) != 3 || pypiURLs[0] != pypi || pypiURLs[1] != "https://mirrors.aliyun.com/pypi/packages/6c/ae/test.whl" {
		t.Fatalf("unexpected PyPI candidate URLs: %v", pypiURLs)
	}

	msys := "https://mirror.msys2.org/mingw/clangarm64/test.pkg.tar.zst"
	msysURLs := artifactCandidateURLs(msys)
	if len(msysURLs) != 3 || msysURLs[0] != msys || msysURLs[1] != "https://mirrors.ustc.edu.cn/msys2/mingw/clangarm64/test.pkg.tar.zst" {
		t.Fatalf("unexpected MSYS2 candidate URLs: %v", msysURLs)
	}

	custom := "http://127.0.0.1:8080/local.zip"
	if got := artifactCandidateURLs(custom); len(got) != 1 || got[0] != custom {
		t.Fatalf("unexpected custom candidate URLs: %v", got)
	}
}

func TestDownloadArtifactFromCandidatesHedgesSlowPrimaryAndRejectsTamperedMirror(t *testing.T) {
	const member = "unicorn/lib/libunicorn.so.2"
	payload := []byte("verified unicorn runtime payload")
	archive := makeMirrorTestZip(t, member, payload)
	archiveSum := sha256.Sum256(archive)
	libSum := sha256.Sum256(payload)

	selected := artifact{
		archiveSHA256: hex.EncodeToString(archiveSum[:]),
		librarySHA256: hex.EncodeToString(libSum[:]),
		member:        member,
		filename:      "libunicorn.so.2",
	}

	// 1. Primary hangs until cancelled.
	var primaryHits atomic.Int32
	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		<-r.Context().Done()
	}))
	defer primarySrv.Close()

	// 2. First mirror serves tampered bytes -> MUST be rejected by SHA-256 verification.
	var badMirrorHits atomic.Int32
	badMirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badMirrorHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("tampered html or corrupted binary"))
	}))
	defer badMirrorSrv.Close()

	// 3. Second mirror serves exact valid archive -> MUST succeed!
	var goodMirrorHits atomic.Int32
	goodMirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goodMirrorHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer goodMirrorSrv.Close()

	dir := t.TempDir()
	path, err := downloadArtifactFromCandidates(
		context.Background(),
		dir,
		selected,
		[]string{primarySrv.URL, badMirrorSrv.URL, goodMirrorSrv.URL},
		primarySrv.Client(),
		50*time.Millisecond,
		200*time.Millisecond,
	)
	if err != nil {
		t.Fatalf("expected fallback to valid mirror to succeed, got error: %v", err)
	}
	defer os.Remove(path)

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded archive: %v", err)
	}
	if string(got) != string(archive) {
		t.Fatal("downloaded archive bytes do not match expected archive")
	}
	if primaryHits.Load() != 1 || badMirrorHits.Load() != 1 || goodMirrorHits.Load() != 1 {
		t.Fatalf("unexpected hit counts: primary=%d badMirror=%d goodMirror=%d",
			primaryHits.Load(), badMirrorHits.Load(), goodMirrorHits.Load())
	}
}

func TestDownloadArtifactFromCandidatesFastPrimarySkipsMirror(t *testing.T) {
	const member = "unicorn/lib/libunicorn.so.2"
	payload := []byte("fast official payload")
	archive := makeMirrorTestZip(t, member, payload)
	archiveSum := sha256.Sum256(archive)
	libSum := sha256.Sum256(payload)

	selected := artifact{
		archiveSHA256: hex.EncodeToString(archiveSum[:]),
		librarySHA256: hex.EncodeToString(libSum[:]),
		member:        member,
		filename:      "libunicorn.so.2",
	}

	fastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer fastSrv.Close()

	var mirrorHits atomic.Int32
	mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer mirrorSrv.Close()

	dir := t.TempDir()
	path, err := downloadArtifactFromCandidates(
		context.Background(),
		dir,
		selected,
		[]string{fastSrv.URL, mirrorSrv.URL},
		fastSrv.Client(),
		500*time.Millisecond,
		2*time.Second,
	)
	if err != nil {
		t.Fatalf("fast primary failed: %v", err)
	}
	defer os.Remove(path)

	if mirrorHits.Load() != 0 {
		t.Fatalf("expected mirror NOT to be contacted when official URL is fast, got %d hits", mirrorHits.Load())
	}
}
