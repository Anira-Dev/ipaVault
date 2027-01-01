package unicorn

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// executablePathFn allows unit tests to point bundled-library discovery at a
// temporary directory without relying on the Go test binary location.
var executablePathFn = os.Executable

func bundledLibraryCandidatePaths(exePath, filename string) []string {
	if exePath == "" || filename == "" || filepath.Base(filename) != filename {
		return nil
	}

	dirs := make([]string, 0, 2)
	addDir := func(p string) {
		if p == "" {
			return
		}
		d := filepath.Clean(filepath.Dir(p))
		for _, existing := range dirs {
			if existing == d {
				return
			}
		}
		dirs = append(dirs, d)
	}

	addDir(exePath)
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		addDir(resolved)
	}

	gzName := filename + ".gz"
	out := make([]string, 0, len(dirs)*9)
	for _, dir := range dirs {
		out = append(out,
			filepath.Join(dir, filename),
			filepath.Join(dir, gzName),
			filepath.Join(dir, "unicorn", filename),
			filepath.Join(dir, "unicorn", gzName),
			filepath.Join(dir, "..", "Resources", "unicorn", filename),
			filepath.Join(dir, "..", "Resources", "unicorn", gzName),
			filepath.Join(dir, "..", "Resources", filename),
			filepath.Join(dir, "..", "Resources", gzName),
			filepath.Join(dir, "..", "Frameworks", filename),
		)
	}
	return out
}

// tryInstallBundledLibrary looks for a build-bundled Unicorn shared library
// (raw or gzip-compressed) next to the running executable or inside a macOS
// .app bundle, verifies its extracted bytes strictly against the pinned
// SHA-256 digest, and atomically installs it into the user cache directory.
func tryInstallBundledLibrary(directory, destination string, selected artifact) (bool, error) {
	exePath, err := executablePathFn()
	if err != nil || exePath == "" {
		return false, nil
	}

	for _, candidate := range bundledLibraryCandidatePaths(exePath, selected.filename) {
		ok, err := copyAndVerifyBundledFile(candidate, directory, destination, selected.librarySHA256)
		if err != nil {
			continue
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func copyAndVerifyBundledFile(candidatePath, directory, destination, expectedSHA256 string) (bool, error) {
	f, err := os.Open(candidatePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	var src io.Reader = f
	if strings.HasSuffix(strings.ToLower(candidatePath), ".gz") {
		gz, gzErr := gzip.NewReader(f)
		if gzErr != nil {
			return false, gzErr
		}
		defer gz.Close()
		src = gz
	}

	tmp, err := os.CreateTemp(directory, ".unicorn-bundled-*")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(src, maxArtifactSize+1))
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if copyErr != nil {
		return false, copyErr
	}
	if syncErr != nil {
		return false, syncErr
	}
	if closeErr != nil {
		return false, closeErr
	}
	if written == 0 || written > maxArtifactSize {
		return false, fmt.Errorf("bundled Unicorn library size %d out of range", written)
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != expectedSHA256 {
		return false, fmt.Errorf("bundled Unicorn SHA-256 mismatch: got %s want %s", actual, expectedSHA256)
	}

	if err := installLibrary(tmpPath, destination, expectedSHA256); err != nil {
		return false, err
	}
	success = true
	return true, nil
}

// ExportBundledDir downloads, strictly SHA-256 verifies, and exports the
// pinned Unicorn shared library (and any platform dependencies) for goos/goarch
// into outDir. When compressGzip is true, each library is written as
// <filename>.gz using best-compression gzip so release installers and macOS
// .app/Contents/Resources bundles stay compact and unaffected by codesign.
func ExportBundledDir(ctx context.Context, goos, goarch, outDir string, compressGzip bool, client *http.Client) ([]string, error) {
	selected, err := artifactFor(goos, goarch)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = artifactHTTPClient
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}

	tmpCache, err := os.MkdirTemp("", "unicorn-export-*")
	if err != nil {
		return nil, fmt.Errorf("create staging cache: %w", err)
	}
	defer os.RemoveAll(tmpCache)

	all := make([]artifact, 0, len(selected.dependencies)+1)
	all = append(all, selected.dependencies...)
	all = append(all, selected)

	exported := make([]string, 0, len(all))
	for _, item := range all {
		libPath, err := ensureLibrary(ctx, tmpCache, item, client)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: %w", item.filename, err)
		}
		outName := item.filename
		if compressGzip {
			outName += ".gz"
		}
		outPath := filepath.Join(outDir, outName)
		if err := writeBundledArtifact(libPath, outPath, compressGzip); err != nil {
			return nil, err
		}
		exported = append(exported, outPath)
	}
	return exported, nil
}

func writeBundledArtifact(srcPath, dstPath string, compressGzip bool) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".unicorn-out-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	if compressGzip {
		gz, err := gzip.NewWriterLevel(tmp, gzip.BestCompression)
		if err != nil {
			_ = tmp.Close()
			return err
		}
		if _, err := io.Copy(gz, src); err != nil {
			_ = gz.Close()
			_ = tmp.Close()
			return err
		}
		if err := gz.Close(); err != nil {
			_ = tmp.Close()
			return err
		}
	} else {
		if _, err := io.Copy(tmp, src); err != nil {
			_ = tmp.Close()
			return err
		}
	}

	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(dstPath)
		if err2 := os.Rename(tmpPath, dstPath); err2 != nil {
			return err2
		}
	}
	success = true
	return nil
}
