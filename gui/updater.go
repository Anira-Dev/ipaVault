package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// appVersion is overridden at release build time via:
// -ldflags "-X main.appVersion=1.2.0"
var appVersion = "1.2.0"

const (
	githubRepoOwner = "Anira-Dev"
	githubRepoName  = "ipaVault"
)

type UpdateCheckDTO struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	TagName        string `json:"tagName"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseNotes   string `json:"releaseNotes,omitempty"`
	PublishedAt    string `json:"publishedAt,omitempty"`
	ReleaseURL     string `json:"releaseUrl,omitempty"`
	AssetName      string `json:"assetName,omitempty"`
	AssetURL       string `json:"assetUrl,omitempty"`
	AssetSize      int64  `json:"assetSize,omitempty"`
	CanAutoUpdate  bool   `json:"canAutoUpdate"`
}

type UpdateProgressDTO struct {
	Stage    string  `json:"stage"` // downloading | installing | completed | error
	Progress float64 `json:"progress"`
	Message  string  `json:"message"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubLatestRelease struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	HTMLURL     string               `json:"html_url"`
	PublishedAt string               `json:"published_at"`
	Assets      []githubReleaseAsset `json:"assets"`
}

func (a *App) GetAppVersion() string {
	return normalizeSemVer(appVersion)
}

func normalizeSemVer(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "gui-v")
	s = strings.TrimPrefix(s, "GUI-V")
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexAny(s, "-+"); idx > 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

// compareSemVer returns >0 if a > b, 0 if equal, <0 if a < b.
func compareSemVer(a, b string) int {
	pa := strings.Split(normalizeSemVer(a), ".")
	pb := strings.Split(normalizeSemVer(b), ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return 0
}

func isWindowsNSISInstalled() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	exePath, err := os.Executable()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(filepath.Dir(exePath), "Uninstall.exe"))
	return err == nil
}

func selectReleaseAsset(assets []githubReleaseAsset, goos, goarch string, isNSIS bool) (githubReleaseAsset, bool) {
	find := func(pred func(lower string) bool) (githubReleaseAsset, bool) {
		for _, a := range assets {
			if pred(strings.ToLower(a.Name)) {
				return a, true
			}
		}
		return githubReleaseAsset{}, false
	}

	switch goos {
	case "windows":
		if isNSIS {
			if a, ok := find(func(n string) bool { return strings.Contains(n, "setup") && strings.HasSuffix(n, ".exe") }); ok {
				return a, true
			}
		}
		if a, ok := find(func(n string) bool { return strings.Contains(n, "windows") && strings.HasSuffix(n, ".zip") }); ok {
			return a, true
		}
		if a, ok := find(func(n string) bool { return strings.Contains(n, "setup") && strings.HasSuffix(n, ".exe") }); ok {
			return a, true
		}
	case "darwin":
		if a, ok := find(func(n string) bool { return strings.Contains(n, "macos") && strings.Contains(n, goarch) && strings.HasSuffix(n, ".dmg") }); ok {
			return a, false
		}
		if a, ok := find(func(n string) bool { return strings.Contains(n, "macos") && strings.Contains(n, goarch) && strings.HasSuffix(n, ".zip") }); ok {
			return a, false
		}
	case "linux":
		if a, ok := find(func(n string) bool { return strings.Contains(n, "linux") && strings.HasSuffix(n, ".tar.gz") }); ok {
			return a, false
		}
	}
	return githubReleaseAsset{}, false
}

func isAllowedUpdateURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "github.com" {
		prefix := strings.ToLower(fmt.Sprintf("/%s/%s/releases/download/", githubRepoOwner, githubRepoName))
		legacyPrefix := strings.ToLower(fmt.Sprintf("/%s/ipatool-gui/releases/download/", githubRepoOwner))
		p := strings.ToLower(u.Path)
		return strings.HasPrefix(p, prefix) || strings.HasPrefix(p, legacyPrefix)
	}
	return host == "objects.githubusercontent.com" || host == "release-assets.githubusercontent.com"
}

func (a *App) emitUpdateProgress(stage string, progress float64, message string) {
	a.emitEvent("update:progress", UpdateProgressDTO{
		Stage:    stage,
		Progress: progress,
		Message:  message,
	})
}

// newUpdaterHTTPClient creates an HTTP client for GitHub update checks and downloads.
// Because Apple App Store defaults to Direct mode (for account safety) while GitHub is often
// throttled or unreachable directly in mainland China, update requests automatically prefer:
// 1. Custom proxy (if configured), 2. Active OS System Proxy (Windows registry / env), 3. Direct.
func (a *App) newUpdaterHTTPClient(timeout time.Duration, forceDirect bool) (*http.Client, func(), bool) {
	captureOriginalProxyEnv()
	cfg := a.GetSettings()

	var tr *http.Transport
	if baseTr, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = baseTr.Clone()
	} else {
		tr = &http.Transport{}
	}

	usedAutoSysProxy := false
	if forceDirect {
		tr.Proxy = nil
	} else {
		tr.Proxy = resolveUpdaterProxyFunc(cfg.ProxyMode, cfg.ProxyURL, readSystemProxyURL)
		if normalizeProxyMode(cfg.ProxyMode, cfg.ProxyURL) != ProxyModeCustom && readSystemProxyURL() != nil {
			usedAutoSysProxy = true
		}
	}

	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("refusing insecure non-HTTPS redirect during update")
			}
			return nil
		},
	}
	return client, tr.CloseIdleConnections, usedAutoSysProxy
}

func (a *App) doUpdaterGET(ctx context.Context, rawURL string, accept string, timeout time.Duration) (*http.Response, func(), error) {
	makeReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set("User-Agent", "ipaVault/"+normalizeSemVer(appVersion))
		return req, nil
	}

	client, cleanup, usedAutoSysProxy := a.newUpdaterHTTPClient(timeout, false)
	req, err := makeReq()
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	resp, err := client.Do(req)
	if err == nil {
		return resp, cleanup, nil
	}
	cleanup()

	// If an auto-detected Windows System Proxy is stale/unreachable (e.g. proxy client exited
	// without clearing ProxyEnable), gracefully fall back to direct once.
	if usedAutoSysProxy && ctx.Err() == nil {
		directClient, directCleanup, _ := a.newUpdaterHTTPClient(timeout, true)
		req2, err2 := makeReq()
		if err2 != nil {
			directCleanup()
			return nil, func() {}, err
		}
		resp2, err2 := directClient.Do(req2)
		if err2 == nil {
			return resp2, directCleanup, nil
		}
		directCleanup()
	}
	return nil, func() {}, err
}

func resolveUpdaterProxyFunc(
	mode string,
	rawURL string,
	sysProxyFn func() *url.URL,
) func(*http.Request) (*url.URL, error) {
	if normalizeProxyMode(mode, rawURL) == ProxyModeCustom {
		if u, err := validateProxyURL(rawURL); err == nil && u != nil {
			return http.ProxyURL(u)
		}
	}
	if sysProxyFn != nil {
		if sysURL := sysProxyFn(); sysURL != nil {
			return http.ProxyURL(sysURL)
		}
	}
	return http.ProxyFromEnvironment
}

func (a *App) CheckForUpdates() (UpdateCheckDTO, error) {
	current := normalizeSemVer(appVersion)
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()

	endpoint := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", githubRepoOwner, githubRepoName)
	resp, cleanup, err := a.doUpdaterGET(reqCtx, endpoint, "application/vnd.github+json", 12*time.Second)
	defer cleanup()
	if err != nil {
		return UpdateCheckDTO{CurrentVersion: current}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return UpdateCheckDTO{CurrentVersion: current}, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var rel githubLatestRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&rel); err != nil {
		return UpdateCheckDTO{CurrentVersion: current}, err
	}

	latest := normalizeSemVer(rel.TagName)
	hasUpdate := latest != "" && compareSemVer(latest, current) > 0
	asset, canAuto := selectReleaseAsset(rel.Assets, runtime.GOOS, runtime.GOARCH, isWindowsNSISInstalled())

	return UpdateCheckDTO{
		CurrentVersion: current,
		LatestVersion:  latest,
		TagName:        rel.TagName,
		HasUpdate:      hasUpdate,
		ReleaseNotes:   strings.TrimSpace(rel.Body),
		PublishedAt:    rel.PublishedAt,
		ReleaseURL:     rel.HTMLURL,
		AssetName:      asset.Name,
		AssetURL:       asset.BrowserDownloadURL,
		AssetSize:      asset.Size,
		CanAutoUpdate:  canAuto && asset.BrowserDownloadURL != "",
	}, nil
}

func isValidMicrosoftStoreProductID(id string) bool {
	if len(id) < 8 || len(id) > 16 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !isAlphaNum {
			return false
		}
	}
	return true
}

func (a *App) OpenExternalURL(targetURL string) error {
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil {
		return errors.New("invalid URL")
	}
	if runtime.GOOS == "windows" && strings.EqualFold(u.Scheme, "ms-windows-store") {
		productID := strings.TrimSpace(u.Query().Get("productid"))
		if !strings.EqualFold(u.Host, "pdp") || !isValidMicrosoftStoreProductID(productID) {
			return errors.New("invalid Microsoft Store URL")
		}
		storeURI := "ms-windows-store://pdp/?productid=" + strings.ToUpper(productID)
		if err := openURIOnOS(storeURI); err == nil {
			return nil
		}
		fallback := "https://apps.microsoft.com/detail/" + strings.ToLower(productID)
		if a.wailsApp != nil {
			return a.wailsApp.Browser.OpenURL(fallback)
		}
		return openURIOnOS(fallback)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("invalid URL")
	}
	if a.wailsApp != nil {
		return a.wailsApp.Browser.OpenURL(u.String())
	}
	return openPathInOS(u.String(), false)
}

func (a *App) ApplyUpdate(assetURL string, assetName string) error {
	if runtime.GOOS != "windows" {
		return errors.New("automatic in-place update is currently supported on Windows only; please download from GitHub Releases")
	}
	if !isAllowedUpdateURL(assetURL) {
		return errors.New("refusing to download update from untrusted URL")
	}

	a.addLog("info", "system", "Starting automatic update", assetName)
	a.emitUpdateProgress("downloading", 0, "Downloading update…")

	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()

	resp, cleanup, err := a.doUpdaterGET(reqCtx, assetURL, "", 10*time.Minute)
	defer cleanup()
	if err != nil {
		a.emitUpdateProgress("error", 0, err.Error())
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
		a.emitUpdateProgress("error", 0, err.Error())
		return err
	}

	safeName := sanitizeFileName(filepath.Base(assetName))
	if safeName == "" {
		safeName = "ipaVault-update.bin"
	}
	tmpDir, err := os.MkdirTemp("", "ipavault-update-*")
	if err != nil {
		a.emitUpdateProgress("error", 0, err.Error())
		return err
	}
	downloadPath := filepath.Join(tmpDir, safeName)

	outFile, err := os.OpenFile(downloadPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		a.emitUpdateProgress("error", 0, err.Error())
		return err
	}

	total := resp.ContentLength
	var written int64
	lastEmit := time.Now()
	buf := make([]byte, 64*1024)
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				outFile.Close()
				a.emitUpdateProgress("error", 0, wErr.Error())
				return wErr
			}
			written += int64(n)
			if total > 0 && time.Since(lastEmit) >= 150*time.Millisecond {
				lastEmit = time.Now()
				pct := float64(written) * 100 / float64(total)
				if pct > 99 {
					pct = 99
				}
				a.emitUpdateProgress("downloading", pct, fmt.Sprintf("Downloading update… %.0f%%", pct))
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			outFile.Close()
			a.emitUpdateProgress("error", 0, rErr.Error())
			return rErr
		}
	}
	if err := outFile.Close(); err != nil {
		a.emitUpdateProgress("error", 0, err.Error())
		return err
	}

	a.emitUpdateProgress("installing", 100, "Installing update and restarting…")
	lowerName := strings.ToLower(safeName)

	if strings.HasSuffix(lowerName, ".exe") {
		if err := exec.Command(downloadPath).Start(); err != nil {
			a.emitUpdateProgress("error", 0, err.Error())
			return err
		}
		a.addLog("success", "system", "Launched installer for update", safeName)
		go func() {
			time.Sleep(400 * time.Millisecond)
			a.QuitApp()
		}()
		return nil
	}

	if strings.HasSuffix(lowerName, ".zip") {
		exePath, err := os.Executable()
		if err != nil {
			a.emitUpdateProgress("error", 0, err.Error())
			return err
		}
		exePath, _ = filepath.EvalSymlinks(exePath)
		stagedExe := exePath + ".update.new"
		bundledSidecarName := "libunicorn.dll.gz"
		destSidecar := filepath.Join(filepath.Dir(exePath), bundledSidecarName)
		stagedSidecar := destSidecar + ".update.new"

		hasSidecar, err := extractPortableUpdateFromZip(downloadPath, stagedExe, bundledSidecarName, stagedSidecar)
		if err != nil {
			a.emitUpdateProgress("error", 0, err.Error())
			return err
		}

		// Launch a short UTF-8 self-deleting batch helper to swap the running exe after exit and relaunch.
		// chcp 65001 ensures non-ASCII paths (e.g. Chinese folder names) work cleanly on Windows.
		pid := os.Getpid()
		batPath := filepath.Join(tmpDir, "apply-update.bat")
		esc := func(p string) string { return strings.ReplaceAll(p, "%", "%%") }
		moveSidecarLine := ""
		if hasSidecar {
			moveSidecarLine = fmt.Sprintf("if exist \"%s\" move /Y \"%s\" \"%s\" >NUL\r\n",
				esc(stagedSidecar), esc(stagedSidecar), esc(destSidecar))
		}
		bat := fmt.Sprintf("@echo off\r\nchcp 65001 >NUL\r\nsetlocal\r\n:waitloop\r\ntasklist /FI \"PID eq %d\" 2>NUL | find /I \"%d\" >NUL\r\nif \"%%ERRORLEVEL%%\"==\"0\" (\r\n  ping -n 2 127.0.0.1 >NUL\r\n  goto waitloop\r\n)\r\nmove /Y \"%s\" \"%s\" >NUL\r\n%sif exist \"%s\" start \"\" \"%s\"\r\nrmdir /S /Q \"%s\" >NUL 2>&1\r\n",
			pid, pid, esc(stagedExe), esc(exePath), moveSidecarLine, esc(exePath), esc(exePath), esc(tmpDir))

		if err := os.WriteFile(batPath, []byte(bat), 0o600); err != nil {
			_ = os.Remove(stagedExe)
			_ = os.Remove(stagedSidecar)
			a.emitUpdateProgress("error", 0, err.Error())
			return err
		}

		cmd := exec.Command("cmd.exe", "/C", "start", "", "/B", batPath)
		if err := cmd.Start(); err != nil {
			_ = os.Remove(stagedExe)
			_ = os.Remove(stagedSidecar)
			a.emitUpdateProgress("error", 0, err.Error())
			return err
		}

		a.addLog("success", "system", "Scheduled portable self-update and restart", safeName)
		go func() {
			time.Sleep(350 * time.Millisecond)
			a.QuitApp()
		}()
		return nil
	}

	return errors.New("unsupported update package format")
}

func extractSingleExeFromZip(zipPath, destExePath string) error {
	_, err := extractPortableUpdateFromZip(zipPath, destExePath, "", "")
	return err
}

func extractPortableUpdateFromZip(zipPath, destExePath, sidecarName, destSidecarPath string) (bool, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false, err
	}
	defer zr.Close()

	var (
		extractedExe     bool
		extractedSidecar bool
	)

	writeEntry := func(f *zip.File, dest string, mode os.FileMode, minBytes int64) error {
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()

		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(dest)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(dest)
			return closeErr
		}
		if minBytes > 0 && n < minBytes {
			_ = os.Remove(dest)
			return errors.New("extracted file is unexpectedly small")
		}
		return nil
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if !extractedExe && strings.HasSuffix(strings.ToLower(base), ".exe") {
			if err := writeEntry(f, destExePath, 0o755, 1024*1024); err != nil {
				return false, err
			}
			extractedExe = true
			continue
		}
		if sidecarName != "" && destSidecarPath != "" && !extractedSidecar && strings.EqualFold(base, sidecarName) {
			if err := writeEntry(f, destSidecarPath, 0o644, 1024); err != nil {
				_ = os.Remove(destExePath)
				return false, err
			}
			extractedSidecar = true
		}
	}
	if !extractedExe {
		if extractedSidecar {
			_ = os.Remove(destSidecarPath)
		}
		return false, errors.New("no .exe binary found inside update archive")
	}
	return extractedSidecar, nil
}
