package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/avast/retry-go"
	"github.com/google/uuid"
	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/schollz/progressbar/v3"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	keychainServiceName = "ipatool-service"
	cookieJarFileName   = "cookies"
)

type AccountDTO struct {
	Name       string `json:"name"`
	Email      string `json:"email"`
	Country    string `json:"country,omitempty"`
	ProfileID  string `json:"profileId,omitempty"`
	StoreFront string `json:"storeFront,omitempty"`
}

type AppInfoDTO struct {
	ID                       int64    `json:"id"`
	BundleID                 string   `json:"bundleID"`
	Name                     string   `json:"name"`
	Version                  string   `json:"version"`
	Price                    float64  `json:"price"`
	PurchaseDate             string   `json:"purchaseDate,omitempty"`
	Platforms                []string `json:"platforms,omitempty"`
	ArtworkURL               string   `json:"artworkUrl,omitempty"`
	Developer                string   `json:"developer,omitempty"`
	Genre                    string   `json:"genre,omitempty"`
	Rating                   float64  `json:"rating,omitempty"`
	RatingCount              int64    `json:"ratingCount,omitempty"`
	FileSizeBytes            int64    `json:"fileSizeBytes,omitempty"`
	Description              string   `json:"description,omitempty"`
	FormattedPrice           string   `json:"formattedPrice,omitempty"`
	NotAvailableInStorefront bool     `json:"notAvailableInStorefront,omitempty"`
}

type SearchResultDTO struct {
	Count int          `json:"count"`
	Apps  []AppInfoDTO `json:"apps"`
}

type PurchasesResultDTO struct {
	Count      int          `json:"count"`
	TotalCount int          `json:"totalCount"`
	Page       int          `json:"page"`
	Apps       []AppInfoDTO `json:"apps"`
}

type VersionListDTO struct {
	BundleID                   string                        `json:"bundleID"`
	ExternalVersionIdentifiers []string                      `json:"externalVersionIdentifiers"`
	SourceID                   string                        `json:"sourceId,omitempty"`
	SourceName                 string                        `json:"sourceName,omitempty"`
	PreloadedMetadata          map[string]VersionMetadataDTO `json:"preloadedMetadata,omitempty"`
}

type VersionMetadataDTO struct {
	ExternalVersionID string `json:"externalVersionID"`
	DisplayVersion    string `json:"displayVersion"`
	ReleaseDate       string `json:"releaseDate"`
	SizeBytes         int64  `json:"sizeBytes,omitempty"`
	ArtworkURL        string `json:"artworkUrl,omitempty"`
	FromApple         bool   `json:"fromApple,omitempty"`
}

type LoginRequestDTO struct {
	Email              string `json:"email"`
	Password           string `json:"password"`
	AuthCode           string `json:"authCode,omitempty"`
	KeychainPassphrase string `json:"keychainPassphrase,omitempty"`
}

type LoginResponseDTO struct {
	Success     bool        `json:"success"`
	Requires2FA bool        `json:"requires2FA,omitempty"`
	ProfileID   string      `json:"profileId,omitempty"`
	Account     *AccountDTO `json:"account,omitempty"`
	Error       string      `json:"error,omitempty"`
}

type DownloadRequestDTO struct {
	App               AppInfoDTO `json:"app"`
	Platform          string     `json:"platform"`
	ExternalVersionID string     `json:"externalVersionID,omitempty"`
	DisplayVersion    string     `json:"displayVersion,omitempty"`
	AcquireLicense    bool       `json:"acquireLicense"`
	OutputDir         string     `json:"outputDir,omitempty"`
}

type DownloadTaskDTO struct {
	ID                string     `json:"id"`
	App               AppInfoDTO `json:"app"`
	Platform          string     `json:"platform"`
	ExternalVersionID string     `json:"externalVersionID,omitempty"`
	DisplayVersion    string     `json:"displayVersion,omitempty"`
	OutputPath        string     `json:"outputPath,omitempty"`
	Status            string     `json:"status"`
	Stage             string     `json:"stage,omitempty"`
	Progress          float64    `json:"progress"`
	DownloadedBytes   int64      `json:"downloadedBytes,omitempty"`
	TotalBytes        int64      `json:"totalBytes,omitempty"`
	SpeedBytesPerSec  float64    `json:"speedBytesPerSec,omitempty"`
	StatusMessage     string     `json:"statusMessage"`
	Error             string     `json:"error,omitempty"`
	StartedAt         string     `json:"startedAt"`
	CompletedAt       string     `json:"completedAt,omitempty"`
	Purchased         bool       `json:"purchased,omitempty"`
}

type SystemInfoDTO struct {
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
}

type BatchItemDTO struct {
	AppID             int64  `json:"appId,omitempty"`
	BundleID          string `json:"bundleID,omitempty"`
	AppName           string `json:"appName,omitempty"`
	ArtworkURL        string `json:"artworkUrl,omitempty"`
	ExternalVersionID string `json:"externalVersionID,omitempty"`
	DisplayVersion    string `json:"displayVersion,omitempty"`
	Platform          string `json:"platform,omitempty"`
}

type queuedDownloadJob struct {
	taskID     string
	req        DownloadRequestDTO
	outputFile string
	platform   appstore.Platform
}

type App struct {
	ctx                context.Context
	ctxCancel          context.CancelFunc
	wailsApp           *application.App
	mainWin            *application.WebviewWindow
	tray               *application.SystemTray
	trayIcon           []byte
	quitting           atomic.Bool
	uiLocale           string
	pendingFilesMu     sync.Mutex
	pendingFiles       *DroppedFilesEventDTO
	frontendReady      bool
	mu                 sync.Mutex
	store              appstore.AppStore
	keychainPassphrase string
	settings           AppSettings
	itunes             *itunesCache

	downloadsMu     sync.RWMutex
	downloads       map[string]*DownloadTaskDTO
	cancels         map[string]context.CancelFunc
	downloadQueue   []queuedDownloadJob
	activeDownloads int

	installsMu sync.RWMutex
	installs   map[string]*InstallTaskDTO

	bookmarksMu sync.RWMutex
	bookmarks   []VersionBookmarkDTO

	logsMu sync.RWMutex
	logs   []LogEntryDTO

	pkgMetaMu sync.RWMutex
	pkgMeta   map[string]savedPackageMeta

	profilesMu      sync.RWMutex
	activeProfileID string
	profiles        []AccountProfileDTO

	purchasesMu         sync.RWMutex
	purchasesCacheEmail string
	purchasesCache      []AppInfoDTO
	purchasesCacheTime  time.Time
	purchasesFlight     *purchasesFlight

	localPkgMu    sync.RWMutex
	localPkgCache map[string]cachedLocalPackage

	verMetaMu        sync.RWMutex
	verMetaCache     map[string]VersionMetadataDTO
	verMetaSeenAt    map[string]int64
	verMetaPersist   bool
	verMetaSaveTimer *time.Timer
	verMetaCancelMu  sync.Mutex
	verMetaCancel    context.CancelFunc

	wirelessDiscovery *wirelessDiscoveryState
	wirelessPairing   *wirelessPairingManager
	wirelessTunnels   *wirelessTunnelManager

	iconHandler        *iconProxyHandler
	windowBackdropMode string
	memTrimMu          sync.Mutex
	lastMemTrimAt      time.Time
}

func NewApp() *App {
	tuneDefaultHTTPTransport()
	ps := loadProfilesFromDisk()
	cfg := loadSettings()
	_ = applyProxySetting(cfg.ProxyMode, cfg.ProxyURL)
	verCache, verSeenAt := loadVersionMetaCacheFromDisk()
	return &App{
		settings:          cfg,
		itunes:            newItunesCache(),
		downloads:         make(map[string]*DownloadTaskDTO),
		cancels:           make(map[string]context.CancelFunc),
		installs:          make(map[string]*InstallTaskDTO),
		bookmarks:         loadBookmarksFromDisk(),
		logs:              make([]LogEntryDTO, 0, 64),
		pkgMeta:           loadPackageMetaIndex(),
		activeProfileID:   ps.ActiveID,
		profiles:          ps.Profiles,
		localPkgCache:     make(map[string]cachedLocalPackage, 32),
		verMetaCache:      verCache,
		verMetaSeenAt:     verSeenAt,
		verMetaPersist:    true,
		wirelessDiscovery: newWirelessDiscoveryState(),
		wirelessPairing:   newWirelessPairingManager(),
		wirelessTunnels:   newWirelessTunnelManager(),
	}
}

func (a *App) attachWails(wailsApp *application.App, mainWin *application.WebviewWindow, trayIcon []byte) {
	a.mu.Lock()
	a.wailsApp = wailsApp
	a.mainWin = mainWin
	a.trayIcon = trayIcon
	a.mu.Unlock()
}

func (a *App) startup() {
	ctx, cancel := context.WithCancel(context.Background())
	a.ctx = ctx
	a.ctxCancel = cancel

	cfg := a.GetSettings()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	backdrop := a.windowBackdropMode
	if backdrop == "" {
		backdrop = "unknown"
	}
	leanWV2 := strings.Contains(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"), "--disable-background-networking")
	a.addLog(
		"info",
		"system",
		"Application started",
		fmt.Sprintf(
			"v%s %s/%s go=%s cpus=%d glass=%s backdrop=%s tray=%t proxy=%s privacy=%t webview2Lean=%t memLimit=%dMB heap=%.1fMB",
			appVersion,
			runtime.GOOS,
			runtime.GOARCH,
			runtime.Version(),
			runtime.NumCPU(),
			cfg.GlassMode,
			backdrop,
			cfg.CloseToTray,
			cfg.ProxyMode,
			cfg.PrivacyMode,
			leanWV2,
			goSoftMemoryLimitBytes>>20,
			float64(ms.HeapAlloc)/(1024*1024),
		),
	)
	_, _ = a.ensureStore()
	a.prefetchPurchasesAsync()
}

func (a *App) shutdown() {
	a.quitting.Store(true)
	a.CancelVersionMetadataResolution()
	a.flushVersionMetaCache()
	saveReleaseNotesCacheToDisk()
	if a.wirelessPairing != nil {
		a.wirelessPairing.cancelAll()
	}
	if a.wirelessTunnels != nil {
		a.wirelessTunnels.closeAll()
	}
	a.downloadsMu.Lock()
	for _, cancel := range a.cancels {
		cancel()
	}
	a.downloadsMu.Unlock()
	a.replaceStore(nil)
	if a.ctxCancel != nil {
		a.ctxCancel()
	}
}

func closeAppStore(s appstore.AppStore) {
	if c, ok := s.(io.Closer); ok {
		_ = c.Close()
	}
}

type amdCloseHookSetter interface {
	SetAMDCloseHook(fn func(reason string))
}

type amdIdleReleaser interface {
	ReleaseIdleAMDSession() bool
}

func (a *App) attachStoreDiagnostics(s appstore.AppStore) {
	if s == nil {
		return
	}
	if setter, ok := s.(amdCloseHookSetter); ok {
		setter.SetAMDCloseHook(func(reason string) {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			a.addLog(
				"info",
				"system",
				"Released Unicorn Store AMD runtime",
				fmt.Sprintf("reason=%s heap=%.1fMB sys=%.1fMB", reason, float64(ms.HeapAlloc)/(1024*1024), float64(ms.HeapSys)/(1024*1024)),
			)
		})
	}
}

func (a *App) replaceStore(next appstore.AppStore) {
	a.mu.Lock()
	old := a.store
	a.store = next
	a.mu.Unlock()
	if old != nil && old != next {
		closeAppStore(old)
	}
}

func (a *App) releaseMemoryForBackground(reason string) {
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	var amdReleased bool
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()
	if releaser, ok := st.(amdIdleReleaser); ok {
		amdReleased = releaser.ReleaseIdleAMDSession()
	}

	iconsCleared, iconBytes := a.iconHandler.Clear()

	runtime.GC()
	debug.FreeOSMemory()
	procsTrimmed := trimProcessTreeWorkingSet()

	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	a.addLog(
		"info",
		"system",
		"Released background memory",
		fmt.Sprintf(
			"reason=%s heap=%.1fMB->%.1fMB sys=%.1fMB->%.1fMB amdReleased=%t iconsCleared=%d(%.1fMB) procsTrimmed=%d",
			reason,
			float64(before.HeapAlloc)/(1024*1024),
			float64(after.HeapAlloc)/(1024*1024),
			float64(before.HeapSys)/(1024*1024),
			float64(after.HeapSys)/(1024*1024),
			amdReleased,
			iconsCleared,
			float64(iconBytes)/(1024*1024),
			procsTrimmed,
		),
	)
}

func (a *App) releaseMemoryForBackgroundAsync(reason string) {
	a.memTrimMu.Lock()
	if time.Since(a.lastMemTrimAt) < 5*time.Second {
		a.memTrimMu.Unlock()
		return
	}
	a.lastMemTrimAt = time.Now()
	a.memTrimMu.Unlock()

	go func() {
		time.Sleep(350 * time.Millisecond)
		if a.quitting.Load() {
			return
		}
		a.releaseMemoryForBackground(reason)
	}()
}

func (a *App) emitEvent(name string, data any) {
	if a.wailsApp != nil {
		a.wailsApp.Event.Emit(name, data)
	}
}

func (a *App) emitMenuAction(action string) {
	a.emitEvent("menu:action", action)
}

func isDialogCancelledErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "cancel")
}

func (a *App) openFileDialog(title, defaultDir, filterName, filterPattern string) (string, error) {
	if a.wailsApp == nil {
		return "", errors.New("application not initialized")
	}
	dlg := a.wailsApp.Dialog.OpenFile().
		SetTitle(title).
		CanChooseFiles(true).
		CanChooseDirectories(false)
	if defaultDir != "" {
		dlg.SetDirectory(defaultDir)
	}
	if filterName != "" && filterPattern != "" {
		dlg.AddFilter(filterName, filterPattern)
	}
	if a.mainWin != nil {
		dlg.AttachToWindow(a.mainWin)
	}
	picked, err := dlg.PromptForSingleSelection()
	if isDialogCancelledErr(err) {
		return "", nil
	}
	return picked, err
}

func (a *App) openDirDialog(title, defaultDir string) (string, error) {
	if a.wailsApp == nil {
		return "", errors.New("application not initialized")
	}
	dlg := a.wailsApp.Dialog.OpenFile().
		SetTitle(title).
		CanChooseFiles(false).
		CanChooseDirectories(true).
		CanCreateDirectories(true)
	if defaultDir != "" {
		dlg.SetDirectory(defaultDir)
	}
	if a.mainWin != nil {
		dlg.AttachToWindow(a.mainWin)
	}
	picked, err := dlg.PromptForSingleSelection()
	if isDialogCancelledErr(err) {
		return "", nil
	}
	return picked, err
}

func (a *App) saveFileDialog(title, defaultFilename string, filters [][2]string) (string, error) {
	if a.wailsApp == nil {
		return "", errors.New("application not initialized")
	}
	dlg := a.wailsApp.Dialog.SaveFile().
		SetMessage(title).
		SetFilename(defaultFilename).
		CanCreateDirectories(true)
	for _, f := range filters {
		if f[0] != "" && f[1] != "" {
			dlg.AddFilter(f[0], f[1])
		}
	}
	if a.mainWin != nil {
		dlg.AttachToWindow(a.mainWin)
	}
	dest, err := dlg.PromptForSingleSelection()
	if isDialogCancelledErr(err) {
		return "", nil
	}
	return dest, err
}

func (a *App) ensureStore() (appstore.AppStore, error) {
	a.mu.Lock()
	if a.store != nil {
		s := a.store
		a.mu.Unlock()
		return s, nil
	}
	a.mu.Unlock()

	a.profilesMu.RLock()
	profileID := a.activeProfileID
	a.profilesMu.RUnlock()

	s, err := a.buildStoreForProfile(profileID)
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	var discarded appstore.AppStore
	if a.store == nil {
		a.store = s
	} else {
		discarded = s
		s = a.store
	}
	a.mu.Unlock()
	if discarded != nil {
		closeAppStore(discarded)
	}
	return s, nil
}

func (a *App) GetSystemInfo() SystemInfoDTO {
	return SystemInfoDTO{
		Platform: runtime.GOOS,
		Arch:     runtime.GOARCH,
	}
}

func (a *App) GetWindowBackdropMode() string {
	if a.windowBackdropMode == "solid" || a.windowBackdropMode == "translucent" {
		return a.windowBackdropMode
	}
	if a.GetSettings().GlassMode == GlassModeSolid {
		return "solid"
	}
	return "translucent"
}

func (a *App) RestartApp() error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil && resolved != "" {
		exePath = resolved
	}
	cfg := a.GetSettings()
	a.addLog("info", "system", "Restarting application", fmt.Sprintf("glass=%s backdrop=%s", cfg.GlassMode, a.GetWindowBackdropMode()))
	if err := scheduleSelfRelaunch(exePath, os.Getpid()); err != nil {
		a.addLog("error", "system", "Failed to schedule application restart", err.Error())
		return err
	}
	go func() {
		time.Sleep(80 * time.Millisecond)
		a.QuitApp()
	}()
	return nil
}

func (a *App) WindowMinimise() {
	if a.mainWin != nil {
		a.mainWin.Minimise()
		a.releaseMemoryForBackgroundAsync("window-minimise")
	}
}

func (a *App) WindowToggleMaximise() {
	if a.mainWin != nil {
		a.mainWin.ToggleMaximise()
	}
}

func (a *App) WindowIsMaximised() bool {
	if a.mainWin != nil {
		return a.mainWin.IsMaximised()
	}
	return false
}

func (a *App) ShowMainWindow() {
	if a.mainWin == nil {
		return
	}
	if a.mainWin.IsMinimised() {
		a.mainWin.UnMinimise()
	}
	a.mainWin.Show()
	a.mainWin.Focus()
}

func (a *App) HideToTray() {
	if a.mainWin != nil {
		a.mainWin.Hide()
		a.releaseMemoryForBackgroundAsync("tray-hide")
	}
}

func (a *App) QuitApp() {
	a.quitting.Store(true)
	if a.wailsApp != nil {
		a.wailsApp.Quit()
	}
}

func (a *App) WindowClose() {
	if !a.quitting.Load() && a.GetSettings().CloseToTray && a.mainWin != nil && a.tray != nil {
		a.mainWin.Hide()
		a.addLog("info", "system", "Minimized to system tray", "Background downloads continue running")
		a.releaseMemoryForBackgroundAsync("tray-hide")
		return
	}
	a.QuitApp()
}

func (a *App) tr(zh, en string) string {
	if a.isChineseTrayUI() {
		return zh
	}
	return en
}

func (a *App) SetUILocale(loc string) {
	a.mu.Lock()
	changed := a.uiLocale != loc
	a.uiLocale = loc
	a.mu.Unlock()
	if changed {
		a.refreshTrayMenu()
		a.refreshTrayTooltip()
		a.refreshAppMenu()
	}
}

func (a *App) GetSettings() AppSettings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

func (a *App) UpdateSettings(next AppSettings) (AppSettings, error) {
	if next.MaxConcurrentDownloads < 1 {
		next.MaxConcurrentDownloads = 1
	} else if next.MaxConcurrentDownloads > 5 {
		next.MaxConcurrentDownloads = 5
	}
	next.GlassMode = normalizeGlassMode(next.GlassMode)
	next.VersionSources = normalizeVersionSources(next.VersionSources)
	next.ProxyURL = strings.TrimSpace(next.ProxyURL)
	next.ProxyMode = normalizeProxyMode(next.ProxyMode, next.ProxyURL)
	if err := applyProxySetting(next.ProxyMode, next.ProxyURL); err != nil {
		return a.GetSettings(), err
	}

	a.mu.Lock()
	prev := a.settings
	a.settings = next
	a.mu.Unlock()

	if err := saveSettings(next); err != nil {
		return next, err
	}
	if next.CloseToTray != prev.CloseToTray {
		a.syncTrayState(next.CloseToTray)
	} else if next.Language != prev.Language {
		a.refreshTrayMenu()
		a.refreshTrayTooltip()
	}
	if next.Language != prev.Language || next.ShowLogs != prev.ShowLogs {
		a.refreshAppMenu()
	}
	var changes []string
	if next.GlassMode != prev.GlassMode {
		changes = append(changes, fmt.Sprintf("glass=%s->%s", prev.GlassMode, next.GlassMode))
	}
	if next.ProxyMode != prev.ProxyMode {
		changes = append(changes, fmt.Sprintf("proxy=%s->%s", prev.ProxyMode, next.ProxyMode))
	}
	if next.CloseToTray != prev.CloseToTray {
		changes = append(changes, fmt.Sprintf("tray=%t", next.CloseToTray))
	}
	if next.MaxConcurrentDownloads != prev.MaxConcurrentDownloads {
		changes = append(changes, fmt.Sprintf("concurrency=%d", next.MaxConcurrentDownloads))
	}
	if next.PrivacyMode != prev.PrivacyMode {
		changes = append(changes, fmt.Sprintf("privacy=%t", next.PrivacyMode))
	}
	if next.ShowLogs != prev.ShowLogs {
		changes = append(changes, fmt.Sprintf("showLogs=%t", next.ShowLogs))
	}
	if len(changes) > 0 {
		a.addLog("info", "system", "Updated application settings", strings.Join(changes, " "))
	}
	a.dispatchDownloadQueue()
	return next, nil
}

func (a *App) SetKeychainPassphrase(passphrase string) {
	a.mu.Lock()
	a.keychainPassphrase = passphrase
	a.mu.Unlock()
}

func (a *App) PickDownloadFolder() (string, error) {
	return a.openDirDialog(a.tr("选择下载文件夹", "Choose Download Folder"), a.GetSettings().DownloadDir)
}

func (a *App) OpenDownloadsFolder() error {
	dir := a.GetSettings().DownloadDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return openPathInOS(dir, false)
}

func (a *App) RevealFile(filePath string) error {
	return openPathInOS(filePath, true)
}

func openPathInOS(target string, reveal bool) error {
	switch runtime.GOOS {
	case "darwin":
		if reveal {
			return exec.Command("open", "-R", target).Start()
		}
		return exec.Command("open", target).Start()
	case "windows":
		if reveal {
			return exec.Command("explorer", "/select,", target).Start()
		}
		return exec.Command("explorer", target).Start()
	default:
		dir := target
		if reveal {
			dir = filepath.Dir(target)
		}
		return exec.Command("xdg-open", dir).Start()
	}
}

func toAppDTO(src appstore.App) AppInfoDTO {
	platforms := make([]string, len(src.Platforms))
	for i, p := range src.Platforms {
		platforms[i] = string(p)
	}
	artwork := src.ArtworkURL512
	if artwork == "" {
		artwork = src.ArtworkURL100
	}
	if artwork == "" {
		artwork = src.ArtworkURL60
	}
	dto := AppInfoDTO{
		ID:             src.ID,
		BundleID:       src.BundleID,
		Name:           src.Name,
		Version:        src.Version,
		Price:          src.Price,
		Platforms:      platforms,
		ArtworkURL:     artwork,
		Developer:      src.ArtistName,
		Genre:          src.PrimaryGenreName,
		Rating:         src.AverageUserRating,
		RatingCount:    src.UserRatingCount,
		Description:    src.Description,
		FormattedPrice: src.FormattedPrice,
	}
	if dto.FormattedPrice == "" && src.Price > 0 && src.Currency != "" {
		dto.FormattedPrice = formatStorefrontPrice(src.Price, src.Currency, "")
	}
	if src.FileSizeBytes != "" {
		if sz, err := strconv.ParseInt(src.FileSizeBytes, 10, 64); err == nil {
			dto.FileSizeBytes = sz
		}
	}
	if !src.PurchaseDate.IsZero() {
		dto.PurchaseDate = src.PurchaseDate.Format(time.RFC3339)
	}
	return dto
}

func (a *App) GetAccountInfo() (*AccountDTO, error) {
	store, err := a.ensureStore()
	if err != nil {
		return nil, err
	}
	out, err := store.AccountInfo()
	if err != nil {
		return nil, nil
	}
	a.profilesMu.RLock()
	activeID := a.activeProfileID
	a.profilesMu.RUnlock()
	a.upsertActiveProfileMetadata(activeID, "", out.Account)

	return &AccountDTO{
		Name:       out.Account.Name,
		Email:      out.Account.Email,
		Country:    countryFromStorefront(out.Account.StoreFront),
		ProfileID:  activeID,
		StoreFront: out.Account.StoreFront,
	}, nil
}

func (a *App) Login(req LoginRequestDTO) LoginResponseDTO {
	a.profilesMu.RLock()
	activeID := a.activeProfileID
	a.profilesMu.RUnlock()
	return a.AddAccountProfile(AddProfileLoginDTO{
		ProfileID:          activeID,
		Email:              req.Email,
		Password:           req.Password,
		AuthCode:           req.AuthCode,
		KeychainPassphrase: req.KeychainPassphrase,
	})
}

func (a *App) Revoke() error {
	a.profilesMu.RLock()
	activeID := a.activeProfileID
	a.profilesMu.RUnlock()
	_, err := a.DeleteAccountProfile(activeID)
	return err
}

// LookupApp resolves an app by numeric App ID or Bundle ID. For delisted apps that are no longer
// returned by App Store Lookup, it returns a synthetic AppInfoDTO from the numeric ID so users can
// still inspect versions or download their purchased delisted package.
func (a *App) LookupApp(appID int64, bundleID string, platformValue string) (AppInfoDTO, error) {
	bundleID = strings.TrimSpace(bundleID)
	if appID <= 0 && bundleID == "" {
		return AppInfoDTO{}, errors.New("enter an App ID or Bundle ID")
	}

	store, err := a.ensureStore()
	if err != nil {
		return AppInfoDTO{}, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return AppInfoDTO{}, fmt.Errorf("sign in with your Apple Account first: %w", err)
	}
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return AppInfoDTO{}, err
	}

	country := countryFromStorefront(info.Account.StoreFront)

	if bundleID != "" {
		res, lErr := store.Lookup(appstore.LookupInput{
			Account:  info.Account,
			BundleID: bundleID,
			Platform: platform,
		})
		if lErr == nil {
			dto := toAppDTO(res.App)
			enriched := a.itunes.enrich(a.ctx, []AppInfoDTO{dto}, country)
			if len(enriched) > 0 {
				enriched[0].NotAvailableInStorefront = false
				return enriched[0], nil
			}
			return dto, nil
		}
		if appID <= 0 {
			if item, ok := a.itunes.lookupByBundleID(a.ctx, bundleID); ok && item.TrackID > 0 {
				appID = item.TrackID
			} else {
				return AppInfoDTO{}, lErr
			}
		}
	}

	// Numeric App ID path (also works for delisted apps not found in public search/lookup)
	dto := AppInfoDTO{
		ID:       appID,
		BundleID: bundleID,
		Name:     fmt.Sprintf("App #%d", appID),
	}
	if bundleID != "" {
		dto.Name = bundleID
	}
	if enriched := a.itunes.enrich(a.ctx, []AppInfoDTO{dto}, country); len(enriched) > 0 {
		dto = enriched[0]
		if meta, ok := a.itunes.get(country, appID); ok && meta.ArtistName != "" && dto.Name == fmt.Sprintf("App #%d", appID) {
			dto.Developer = meta.ArtistName
		}
	}
	return dto, nil
}

func (a *App) Search(term string, platformValue string, limit int64) (SearchResultDTO, error) {
	store, err := a.ensureStore()
	if err != nil {
		return SearchResultDTO{}, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return SearchResultDTO{}, fmt.Errorf("sign in with your Apple Account first: %w", err)
	}
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return SearchResultDTO{}, err
	}
	if limit <= 0 {
		limit = 20
	}

	country := countryFromStorefront(info.Account.StoreFront)
	if platform != appstore.PlatformVisionOS && country != "" {
		if directApps, dErr := a.itunes.searchCatalog(a.ctx, term, country, limit, platform); dErr == nil {
			return SearchResultDTO{Count: len(directApps), Apps: directApps}, nil
		}
	}

	out, err := store.Search(appstore.SearchInput{
		Account:  info.Account,
		Term:     term,
		Limit:    limit,
		Platform: platform,
	})
	if err != nil {
		return SearchResultDTO{}, err
	}

	dtos := make([]AppInfoDTO, len(out.Results))
	needEnrich := false
	for i, item := range out.Results {
		dtos[i] = toAppDTO(item)
		if dtos[i].ArtworkURL == "" {
			needEnrich = true
		}
	}
	a.itunes.seedFromDTOs(country, dtos)
	if needEnrich {
		dtos = a.itunes.enrich(a.ctx, dtos, country)
	}
	return SearchResultDTO{Count: out.Count, Apps: dtos}, nil
}

func (a *App) invalidatePurchasesCache() {
	a.purchasesMu.Lock()
	a.purchasesCacheEmail = ""
	a.purchasesCache = nil
	a.purchasesMu.Unlock()
}

type allOwnedAppsFetcher interface {
	OwnedAppsAll(input appstore.OwnedAppsInput) (appstore.OwnedAppsOutput, error)
}

func (a *App) ListPurchases(page int, maxResults int, platformValue string) (PurchasesResultDTO, error) {
	return a.SearchPurchases("", page, maxResults, platformValue, false)
}

func (a *App) SearchPurchases(query string, page int, maxResults int, platformValue string, forceRefresh bool) (PurchasesResultDTO, error) {
	store, err := a.ensureStore()
	if err != nil {
		return PurchasesResultDTO{}, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return PurchasesResultDTO{}, fmt.Errorf("sign in with your Apple Account first: %w", err)
	}
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return PurchasesResultDTO{}, err
	}
	if page < 1 {
		page = 1
	}
	if maxResults < 1 {
		maxResults = 25
	}

	acc := info.Account

	allApps, err := a.loadOrFetchPurchases(store, acc, forceRefresh)
	if err != nil {
		return PurchasesResultDTO{}, err
	}

	needle := strings.ToLower(strings.TrimSpace(query))
	platStr := string(platform)

	filtered := make([]AppInfoDTO, 0, len(allApps))
	for _, item := range allApps {
		if platStr != "" {
			matchedPlatform := false
			for _, p := range item.Platforms {
				if p == platStr {
					matchedPlatform = true
					break
				}
			}
			if !matchedPlatform {
				continue
			}
		}
		if needle != "" {
			idStr := fmt.Sprintf("%d", item.ID)
			if !strings.Contains(strings.ToLower(item.Name), needle) &&
				!strings.Contains(strings.ToLower(item.BundleID), needle) &&
				!strings.Contains(idStr, needle) {
				continue
			}
		}
		filtered = append(filtered, item)
	}

	total := len(filtered)
	start := (page - 1) * maxResults
	if start >= total {
		return PurchasesResultDTO{
			Count:      0,
			TotalCount: total,
			Page:       page,
			Apps:       []AppInfoDTO{},
		}, nil
	}
	end := start + maxResults
	if end > total {
		end = total
	}

	pageSlice := filtered[start:end]
	country := countryFromStorefront(acc.StoreFront)
	enriched := a.itunes.enrich(a.ctx, pageSlice, country)

	// Quietly pre-warm the next page's iTunes artwork in a background goroutine
	if end < total && a.ctx != nil {
		nextEnd := end + maxResults
		if nextEnd > total {
			nextEnd = total
		}
		nextSlice := append([]AppInfoDTO(nil), filtered[end:nextEnd]...)
		go func(items []AppInfoDTO, cc string) {
			_ = a.itunes.enrich(a.ctx, items, cc)
		}(nextSlice, country)
	}

	return PurchasesResultDTO{
		Count:      len(enriched),
		TotalCount: total,
		Page:       page,
		Apps:       enriched,
	}, nil
}

func (a *App) isDefinitelyUnowned(email string, appID int64, bundleID string) bool {
	if strings.TrimSpace(email) == "" || (appID <= 0 && strings.TrimSpace(bundleID) == "") {
		return false
	}
	a.purchasesMu.RLock()
	defer a.purchasesMu.RUnlock()
	if len(a.purchasesCache) == 0 || !strings.EqualFold(a.purchasesCacheEmail, email) {
		return false
	}
	bidLower := strings.ToLower(strings.TrimSpace(bundleID))
	for _, owned := range a.purchasesCache {
		if appID > 0 && owned.ID == appID {
			return false
		}
		if bidLower != "" && strings.ToLower(strings.TrimSpace(owned.BundleID)) == bidLower {
			return false
		}
	}
	return true
}

func (a *App) ListVersions(appID int64, bundleID string, platformValue string) (VersionListDTO, error) {
	return a.ListVersionsFromSource(appID, bundleID, platformValue, "")
}

func (a *App) ListVersionsFromSource(appID int64, bundleID string, platformValue string, sourceID string) (VersionListDTO, error) {
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return VersionListDTO{}, err
	}

	sources := normalizeVersionSources(a.GetSettings().VersionSources)
	requestedID := strings.TrimSpace(sourceID)
	if strings.EqualFold(requestedID, "auto") {
		requestedID = ""
	}
	if requestedID != "" {
		var matched []VersionSourceConfig
		for _, s := range sources {
			if s.ID == requestedID {
				s.Enabled = true // explicitly selected by user in AppDetailSheet
				matched = append(matched, s)
				break
			}
		}
		if len(matched) == 0 {
			return VersionListDTO{}, fmt.Errorf("version source %q not found", requestedID)
		}
		sources = matched
	}

	var (
		store   appstore.AppStore
		acc     appstore.Account
		hasAuth bool
	)
	if s, sErr := a.ensureStore(); sErr == nil {
		store = s
		if info, aErr := store.AccountInfo(); aErr == nil {
			acc = info.Account
			hasAuth = true
		}
	}

	target := appstore.App{ID: appID, BundleID: bundleID}
	if hasAuth && target.ID <= 0 && bundleID != "" {
		if lookup, lErr := store.Lookup(appstore.LookupInput{Account: acc, BundleID: bundleID, Platform: platform}); lErr == nil {
			target = lookup.App
		}
	}
	if target.ID <= 0 && bundleID != "" && a.ctx != nil {
		if item, ok := a.itunes.lookupByBundleID(a.ctx, bundleID); ok && item.TrackID > 0 {
			target.ID = item.TrackID
		}
	}

	// Start parallel race across all enabled third-party sources right away in Auto mode
	// so both Apple enrichment AND unpurchased-app fallback reuse the exact same fast race.
	var sharedRace *thirdPartyRaceSession
	if requestedID == "" && platform != appstore.PlatformMacOS && target.ID > 0 {
		sharedRace = startThirdPartyRace(a.ctx, sources, target.ID)
	}

	returnFromRace := func(race *thirdPartyRaceSession) (VersionListDTO, bool) {
		ids, preloaded, winID, winName := race.waitAndSnapshotList(a.ctx)
		if len(ids) == 0 {
			return VersionListDTO{}, false
		}
		for _, vid := range ids {
			if m, ok := preloaded[vid]; ok {
				a.putCachedVersionMeta(target.ID, target.BundleID, string(platform), vid, m)
			}
			if cached, ok := a.getCachedVersionMeta(target.ID, target.BundleID, string(platform), vid); ok {
				preloaded[vid] = mergeVersionMeta(preloaded[vid], cached)
			}
		}
		a.streamRemainingToFallback(target.ID, target.BundleID, string(platform), race)
		a.addLog("info", "system", "Loaded version history from parallel third-party sources", fmt.Sprintf("%s -> %s (%d versions)", winName, target.BundleID, len(ids)))
		return VersionListDTO{
			BundleID:                   target.BundleID,
			ExternalVersionIdentifiers: ids,
			SourceID:                   winID,
			SourceName:                 winName,
			PreloadedMetadata:          preloaded,
		}, true
	}

	var lastErr error
	for _, src := range sources {
		if !src.Enabled {
			continue
		}

		if src.Type == "apple" {
			if !hasAuth {
				lastErr = errors.New("sign in with your Apple Account to query Apple App Store")
				if sharedRace != nil {
					if dto, ok := returnFromRace(sharedRace); ok {
						return dto, nil
					}
					return VersionListDTO{BundleID: target.BundleID, ExternalVersionIdentifiers: []string{}}, lastErr
				}
				continue
			}

			// Fast-path for unpurchased apps in Auto mode: when the account's owned-apps
			// cache is hydrated and confirms this app is not purchased, skip Apple's
			// multi-round-trip failure chain (saving 4–5s and unnecessary Apple API calls)
			// and return straight from the already-running parallel third-party race.
			if requestedID == "" && sharedRace != nil && a.isDefinitelyUnowned(acc.Email, target.ID, target.BundleID) {
				if dto, ok := returnFromRace(sharedRace); ok {
					return dto, nil
				}
			}

			out, aErr := store.ListVersions(appstore.ListVersionsInput{
				Context:  a.ctx,
				Account:  acc,
				App:      target,
				Platform: platform,
			})
			if aErr == nil && len(out.ExternalVersionIdentifiers) > 0 {
				preloaded := make(map[string]VersionMetadataDTO)
				if sharedRace != nil {
					select {
					case <-sharedRace.firstCh:
					case <-time.After(150 * time.Millisecond):
						// Do not hold up Apple's response; remaining sources stream via version:meta:batch.
					}
					if fastMeta := sharedRace.snapshot(); len(fastMeta) > 0 {
						for _, vid := range out.ExternalVersionIdentifiers {
							if m, ok := fastMeta[vid]; ok {
								preloaded[vid] = m
								a.putCachedVersionMeta(target.ID, target.BundleID, string(platform), vid, m)
							}
						}
					}
				}
				// Always overlay persistent cached metadata (includes Apple-verified icons/sizes)
				for _, vid := range out.ExternalVersionIdentifiers {
					if cached, ok := a.getCachedVersionMeta(target.ID, target.BundleID, string(platform), vid); ok {
						preloaded[vid] = mergeVersionMeta(preloaded[vid], cached)
					}
				}
				return VersionListDTO{
					BundleID:                   target.BundleID,
					ExternalVersionIdentifiers: out.ExternalVersionIdentifiers,
					SourceID:                   src.ID,
					SourceName:                 src.Name,
					PreloadedMetadata:          preloaded,
				}, nil
			}
			if aErr != nil {
				lastErr = aErr
			}
			// Reuse the already-running parallel third-party race immediately instead of
			// starting a slow serial fallback loop (e.g. waiting seconds on Bilin before Timbrd).
			if sharedRace != nil {
				if dto, ok := returnFromRace(sharedRace); ok {
					return dto, nil
				}
				break
			}
			continue
		}

		// Explicit single third-party source selection (or Apple disabled in Auto mode)
		if platform == appstore.PlatformMacOS {
			if requestedID != "" {
				lastErr = errors.New("third-party version archives only index iOS/iPadOS apps")
			}
			continue
		}
		if requestedID == "" && sharedRace != nil {
			if dto, ok := returnFromRace(sharedRace); ok {
				return dto, nil
			}
			break
		}
		ids, preloaded, tErr := fetchThirdPartyVersions(a.ctx, src, target.ID)
		if tErr == nil && len(ids) > 0 {
			a.addLog("info", "system", "Loaded version history from fallback source", fmt.Sprintf("%s -> %s (%d versions)", src.Name, target.BundleID, len(ids)))
			return VersionListDTO{
				BundleID:                   target.BundleID,
				ExternalVersionIdentifiers: ids,
				SourceID:                   src.ID,
				SourceName:                 src.Name,
				PreloadedMetadata:          preloaded,
			}, nil
		}
		if tErr != nil {
			lastErr = tErr
		}
	}

	if lastErr != nil {
		return VersionListDTO{}, lastErr
	}
	return VersionListDTO{
		BundleID:                   target.BundleID,
		ExternalVersionIdentifiers: []string{},
	}, nil
}

func (a *App) GetVersionMetadata(appID int64, bundleID string, externalVersionID string, platformValue string) (VersionMetadataDTO, error) {
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return VersionMetadataDTO{}, err
	}
	if cached, ok := a.getCachedVersionMeta(appID, bundleID, string(platform), externalVersionID); ok {
		return cached, nil
	}

	store, err := a.ensureStore()
	if err != nil {
		return VersionMetadataDTO{}, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return VersionMetadataDTO{}, err
	}

	target := appstore.App{ID: appID, BundleID: bundleID}
	if target.ID <= 0 && bundleID != "" {
		if lookup, lErr := store.Lookup(appstore.LookupInput{Account: info.Account, BundleID: bundleID, Platform: platform}); lErr == nil {
			target = lookup.App
		}
	}

	out, err := store.GetVersionMetadata(appstore.GetVersionMetadataInput{
		Context:   a.ctx,
		Account:   info.Account,
		App:       target,
		VersionID: externalVersionID,
		Platform:  platform,
	})
	if err != nil {
		return VersionMetadataDTO{}, err
	}

	dto := VersionMetadataDTO{
		ExternalVersionID: externalVersionID,
		DisplayVersion:    out.DisplayVersion,
		ReleaseDate:       out.ReleaseDate.Format(time.RFC3339),
		SizeBytes:         out.SizeBytes,
		ArtworkURL:        out.ArtworkURL,
		FromApple:         true,
	}
	a.putCachedVersionMeta(target.ID, target.BundleID, string(platform), externalVersionID, dto)
	return dto, nil
}

func (a *App) Purchase(appID int64, bundleID string, platformValue string) error {
	store, err := a.ensureStore()
	if err != nil {
		return err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return err
	}
	platform, err := appstore.ParsePlatform(platformValue)
	if err != nil {
		return err
	}

	target := appstore.App{ID: appID, BundleID: bundleID}
	if bundleID != "" {
		if lookup, lErr := store.Lookup(appstore.LookupInput{Account: info.Account, BundleID: bundleID, Platform: platform}); lErr == nil {
			target = lookup.App
		}
	}

	err = store.Purchase(appstore.PurchaseInput{
		Account:  info.Account,
		App:      target,
		Platform: platform,
	})
	if errors.Is(err, appstore.ErrLicenseAlreadyExists) {
		return nil
	}
	if err == nil {
		a.invalidatePurchasesCache()
	}
	return err
}

func (a *App) ListDownloads() []DownloadTaskDTO {
	a.downloadsMu.RLock()
	defer a.downloadsMu.RUnlock()

	list := make([]DownloadTaskDTO, 0, len(a.downloads))
	for _, task := range a.downloads {
		list = append(list, *task)
	}
	return list
}

func (a *App) CancelDownload(taskID string) bool {
	a.downloadsMu.Lock()
	// Check if task is still waiting in the queue
	for i, job := range a.downloadQueue {
		if job.taskID == taskID {
			a.downloadQueue = append(a.downloadQueue[:i], a.downloadQueue[i+1:]...)
			if task, ok := a.downloads[taskID]; ok {
				task.Status = "cancelled"
				task.Progress = 0
				task.StatusMessage = "Cancelled"
				snapshot := *task
				a.downloadsMu.Unlock()
				a.emitEvent("download:updated", snapshot)
				a.refreshTrayTooltip()
				a.addLog("warn", "download", "Cancelled queued download", snapshot.App.Name)
				return true
			}
			a.downloadsMu.Unlock()
			return true
		}
	}

	cancel, ok := a.cancels[taskID]
	delete(a.cancels, taskID)
	a.downloadsMu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

func (a *App) ClearFinishedDownloads() []DownloadTaskDTO {
	a.downloadsMu.Lock()
	for id, t := range a.downloads {
		if t.Status == "completed" || t.Status == "failed" || t.Status == "cancelled" {
			delete(a.downloads, id)
		}
	}
	list := make([]DownloadTaskDTO, 0, len(a.downloads))
	for _, t := range a.downloads {
		list = append(list, *t)
	}
	a.downloadsMu.Unlock()
	return list
}

func (a *App) updateDownload(taskID string, mutate func(t *DownloadTaskDTO)) {
	a.downloadsMu.Lock()
	task, ok := a.downloads[taskID]
	if ok {
		prevStatus := task.Status
		mutate(task)
		snapshot := *task
		statusChanged := snapshot.Status != prevStatus
		a.downloadsMu.Unlock()
		a.emitEvent("download:updated", snapshot)
		if statusChanged {
			a.refreshTrayTooltip()
		}
		return
	}
	a.downloadsMu.Unlock()
}

func (a *App) StartDownload(req DownloadRequestDTO) (DownloadTaskDTO, error) {
	store, err := a.ensureStore()
	if err != nil {
		return DownloadTaskDTO{}, err
	}
	info, err := store.AccountInfo()
	if err != nil {
		return DownloadTaskDTO{}, fmt.Errorf("sign in with your Apple Account first: %w", err)
	}
	platform, err := appstore.ParsePlatform(req.Platform)
	if err != nil {
		return DownloadTaskDTO{}, err
	}

	outputDir := req.OutputDir
	if outputDir == "" {
		outputDir = a.GetSettings().DownloadDir
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return DownloadTaskDTO{}, err
	}

	ext := ".ipa"
	if platform == appstore.PlatformMacOS {
		ext = ".pkg"
	}
	baseName := strings.TrimSpace(req.App.Name)
	if baseName == "" {
		baseName = req.App.BundleID
	}
	if baseName == "" {
		baseName = fmt.Sprintf("%d", req.App.ID)
	}
	verSuffix := req.DisplayVersion
	if verSuffix == "" {
		verSuffix = req.ExternalVersionID
	}
	if verSuffix == "" {
		verSuffix = req.App.Version
	}
	if verSuffix == "" {
		verSuffix = "latest"
	}

	cfg := a.GetSettings()
	nameParts := []string{sanitizeDisplayFileName(baseName), sanitizeDisplayFileName(verSuffix)}
	if cfg.IncludeAccountInFilename && strings.TrimSpace(info.Account.Email) != "" {
		nameParts = append(nameParts, sanitizeDisplayFileName(info.Account.Email))
	}
	outputFile := filepath.Join(outputDir, strings.Join(nameParts, "_")+ext)

	taskID := uuid.NewString()
	task := &DownloadTaskDTO{
		ID:                taskID,
		App:               req.App,
		Platform:          req.Platform,
		ExternalVersionID: req.ExternalVersionID,
		DisplayVersion:    verSuffix,
		OutputPath:        outputFile,
		Status:            "queued",
		Stage:             "queued",
		Progress:          -1,
		StatusMessage:     "Queued…",
		StartedAt:         time.Now().Format(time.RFC3339),
	}

	a.downloadsMu.Lock()
	a.downloads[taskID] = task
	a.downloadQueue = append(a.downloadQueue, queuedDownloadJob{
		taskID:     taskID,
		req:        req,
		outputFile: outputFile,
		platform:   platform,
	})
	a.downloadsMu.Unlock()

	a.emitEvent("download:updated", *task)
	a.refreshTrayTooltip()

	a.addLog("info", "download", "Download queued", fmt.Sprintf("%s (%s) [%s] -> %s", req.App.Name, verSuffix, req.Platform, outputFile))
	a.dispatchDownloadQueue()

	return *task, nil
}

func (a *App) StartBatchDownloads(items []BatchItemDTO, defaultPlatform string) ([]DownloadTaskDTO, error) {
	if len(items) == 0 {
		return nil, errors.New("no apps specified for batch download")
	}
	cfg := a.GetSettings()

	type resolvedBatchItem struct {
		plat       string
		name       string
		bundleID   string
		appID      int64
		version    string
		artworkURL string
		extVerID   string
	}

	resolved := make([]resolvedBatchItem, len(items))
	var numericSeed []AppInfoDTO
	for i, item := range items {
		plat := item.Platform
		if plat == "" {
			plat = defaultPlatform
		}
		if plat == "" {
			plat = cfg.DefaultPlatform
		}
		resolved[i] = resolvedBatchItem{
			plat:       plat,
			name:       strings.TrimSpace(item.AppName),
			bundleID:   strings.TrimSpace(item.BundleID),
			appID:      item.AppID,
			version:    strings.TrimSpace(item.DisplayVersion),
			artworkURL: item.ArtworkURL,
			extVerID:   strings.TrimSpace(item.ExternalVersionID),
		}
		if resolved[i].name == "" && resolved[i].appID > 0 {
			numericSeed = append(numericSeed, AppInfoDTO{ID: resolved[i].appID})
		}
	}

	// Pre-warm iTunes metadata in a single batch HTTP request for all bare numeric App IDs.
	if len(numericSeed) > 0 && a.ctx != nil && a.itunes != nil {
		activeCountry := ""
		if store, sErr := a.ensureStore(); sErr == nil {
			if info, aErr := store.AccountInfo(); aErr == nil {
				activeCountry = countryFromStorefront(info.Account.StoreFront)
			}
		}
		_ = a.itunes.enrich(a.ctx, numericSeed, activeCountry)
	}

	// Concurrently resolve display names & artwork for any remaining bare ID / BundleID items
	// while preserving the original input order.
	var needLookup []int
	for i := range resolved {
		if resolved[i].name == "" && (resolved[i].appID > 0 || resolved[i].bundleID != "") {
			needLookup = append(needLookup, i)
		}
	}
	if len(needLookup) > 0 {
		workers := 6
		if len(needLookup) < workers {
			workers = len(needLookup)
		}
		ch := make(chan int, len(needLookup))
		for _, idx := range needLookup {
			ch <- idx
		}
		close(ch)

		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for idx := range ch {
					r := &resolved[idx]
					if lookedUp, lErr := a.LookupApp(r.appID, r.bundleID, r.plat); lErr == nil {
						if lookedUp.Name != "" {
							r.name = lookedUp.Name
						}
						if r.bundleID == "" && lookedUp.BundleID != "" {
							r.bundleID = lookedUp.BundleID
						}
						if r.appID == 0 && lookedUp.ID > 0 {
							r.appID = lookedUp.ID
						}
						if r.version == "" && lookedUp.Version != "" {
							r.version = lookedUp.Version
						}
						if r.artworkURL == "" && lookedUp.ArtworkURL != "" {
							r.artworkURL = lookedUp.ArtworkURL
						}
					}
				}
			}()
		}
		wg.Wait()
	}

	tasks := make([]DownloadTaskDTO, 0, len(resolved))
	for _, r := range resolved {
		name := r.name
		if name == "" {
			if r.bundleID != "" {
				name = r.bundleID
			} else if r.appID > 0 {
				name = fmt.Sprintf("App #%d", r.appID)
			}
		}

		task, err := a.StartDownload(DownloadRequestDTO{
			App: AppInfoDTO{
				ID:         r.appID,
				BundleID:   r.bundleID,
				Name:       name,
				Version:    r.version,
				ArtworkURL: r.artworkURL,
			},
			Platform:          r.plat,
			ExternalVersionID: r.extVerID,
			DisplayVersion:    r.version,
			AcquireLicense:    cfg.AutoPurchase,
			OutputDir:         cfg.DownloadDir,
		})
		if err != nil {
			a.addLog("error", "download", "Batch item skipped", fmt.Sprintf("%s — %v", name, err))
			continue
		}
		tasks = append(tasks, task)
	}

	return tasks, nil
}

func (a *App) dispatchDownloadQueue() {
	maxConc := a.GetSettings().MaxConcurrentDownloads
	if maxConc < 1 {
		maxConc = 2
	}

	for {
		a.downloadsMu.Lock()
		if a.activeDownloads >= maxConc || len(a.downloadQueue) == 0 {
			a.downloadsMu.Unlock()
			return
		}
		job := a.downloadQueue[0]
		a.downloadQueue = a.downloadQueue[1:]
		a.activeDownloads++
		dlCtx, cancel := context.WithCancel(a.ctx)
		a.cancels[job.taskID] = cancel
		a.downloadsMu.Unlock()

		go func(j queuedDownloadJob, ctx context.Context) {
			defer func() {
				a.downloadsMu.Lock()
				delete(a.cancels, j.taskID)
				a.activeDownloads--
				a.downloadsMu.Unlock()
				a.dispatchDownloadQueue()
			}()

			store, err := a.ensureStore()
			if err != nil {
				a.updateDownload(j.taskID, func(t *DownloadTaskDTO) {
					t.Status = "failed"
					t.Progress = 0
					t.Error = err.Error()
					t.StatusMessage = "Download failed"
				})
				return
			}
			info, err := store.AccountInfo()
			if err != nil {
				a.updateDownload(j.taskID, func(t *DownloadTaskDTO) {
					t.Status = "failed"
					t.Progress = 0
					t.Error = "sign in with your Apple Account first"
					t.StatusMessage = "Download failed"
				})
				return
			}

			a.runDownload(ctx, store, info.Account, j.platform, j.req, j.taskID, j.outputFile)
		}(job, dlCtx)
	}
}

func (a *App) runDownload(
	ctx context.Context,
	store appstore.AppStore,
	acc appstore.Account,
	platform appstore.Platform,
	req DownloadRequestDTO,
	taskID string,
	outputFile string,
) {
	defer func() {
		a.downloadsMu.Lock()
		delete(a.cancels, taskID)
		a.downloadsMu.Unlock()
	}()

	var lastErr error
	purchaseRequired := false
	purchased := false
	justPurchased := false

	err := retry.Do(func() error {
		if errors.Is(lastErr, appstore.ErrPasswordTokenExpired) {
			loginRes, lErr := store.Login(appstore.LoginInput{Email: acc.Email, Password: acc.Password})
			if lErr != nil {
				return lErr
			}
			acc = loginRes.Account
		}

		target := appstore.App{ID: req.App.ID, BundleID: req.App.BundleID}
		if req.App.BundleID != "" {
			if lookup, lErr := store.Lookup(appstore.LookupInput{Account: acc, BundleID: req.App.BundleID, Platform: platform}); lErr == nil {
				target = lookup.App
				// If queued with placeholder name (e.g. "App #123" or bundle ID), upgrade filename to real App Store display name
				if target.Name != "" && (strings.HasPrefix(req.App.Name, "App #") || req.App.Name == req.App.BundleID) {
					req.App.Name = target.Name
					ext := filepath.Ext(outputFile)
					verSuffix := req.DisplayVersion
					if verSuffix == "" || verSuffix == "latest" {
						if target.Version != "" {
							verSuffix = target.Version
							req.DisplayVersion = target.Version
						} else if req.ExternalVersionID != "" {
							verSuffix = req.ExternalVersionID
						} else {
							verSuffix = "latest"
						}
					}
					cfg := a.GetSettings()
					parts := []string{sanitizeDisplayFileName(target.Name), sanitizeDisplayFileName(verSuffix)}
					if cfg.IncludeAccountInFilename && strings.TrimSpace(acc.Email) != "" {
						parts = append(parts, sanitizeDisplayFileName(acc.Email))
					}
					outputFile = filepath.Join(filepath.Dir(outputFile), strings.Join(parts, "_")+ext)
					a.updateDownload(taskID, func(t *DownloadTaskDTO) {
						t.App.Name = target.Name
						t.DisplayVersion = verSuffix
						t.OutputPath = outputFile
					})
				}
			}
		}

		if errors.Is(lastErr, appstore.ErrLicenseRequired) {
			purchaseRequired = true
		}

		if purchaseRequired {
			a.addLog("info", "download", "Acquiring App Store license", req.App.BundleID)
			a.updateDownload(taskID, func(t *DownloadTaskDTO) {
				t.Status = "acquiring-license"
				t.Stage = "acquiring-license"
				t.StatusMessage = "Acquiring App Store license…"
			})
			if pErr := store.Purchase(appstore.PurchaseInput{Account: acc, App: target, Platform: platform}); pErr != nil && !errors.Is(pErr, appstore.ErrLicenseAlreadyExists) {
				return pErr
			}
			if refreshed, iErr := store.AccountInfo(); iErr == nil {
				acc = refreshed.Account
			}
			purchaseRequired = false
			purchased = true
			justPurchased = true
			a.invalidatePurchasesCache()
			a.addLog("success", "download", "License acquired", req.App.BundleID)
		}

		bar := progressbar.NewOptions64(
			1,
			progressbar.OptionSetWriter(io.Discard),
			progressbar.OptionThrottle(120*time.Millisecond),
		)

		stopPoll := make(chan struct{})
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			var (
				prevBytes   int64
				prevTime    = time.Now()
				smoothSpeed float64
			)
			for {
				select {
				case <-stopPoll:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					st := bar.State()
					pct := st.CurrentPercent * 100
					cur := int64(st.CurrentBytes)
					if st.CurrentNum > cur {
						cur = st.CurrentNum
					}
					var total int64
					if st.Max > 1 {
						total = st.Max
					}
					now := time.Now()
					dt := now.Sub(prevTime).Seconds()
					if dt >= 0.18 {
						if cur > prevBytes {
							inst := float64(cur-prevBytes) / dt
							if smoothSpeed <= 0 {
								smoothSpeed = inst
							} else {
								smoothSpeed = 0.35*inst + 0.65*smoothSpeed
							}
							prevBytes = cur
							prevTime = now
						} else if dt >= 1.5 {
							// Decay speed gently if stalled momentarily
							smoothSpeed *= 0.6
							prevTime = now
						}
					}
					if smoothSpeed <= 0 && st.KBsPerSecond > 0 {
						smoothSpeed = st.KBsPerSecond * 1024
					}

					if (pct > 0 && pct <= 100) || cur > 0 {
						a.updateDownload(taskID, func(t *DownloadTaskDTO) {
							t.Status = "downloading"
							t.Progress = pct
							t.DownloadedBytes = cur
							t.TotalBytes = total
							t.SpeedBytesPerSec = smoothSpeed
							t.StatusMessage = fmt.Sprintf("Downloading… %.0f%%", pct)
						})
					}
				}
			}
		}()

		a.updateDownload(taskID, func(t *DownloadTaskDTO) {
			t.Status = "downloading"
			t.Stage = "downloading"
			t.StatusMessage = "Downloading package from App Store…"
		})

		resolvedExtVerID := req.ExternalVersionID
		if resolvedExtVerID == "" && platform == appstore.PlatformMacOS {
			if extID, vErr := resolveLatestMacOSExternalVersionID(ctx, acc.StoreFront, target.ID, target.BundleID); vErr == nil && extID != "" {
				resolvedExtVerID = extID
				a.addLog("info", "download", "Resolved latest macOS version ID", fmt.Sprintf("%s -> %s", req.App.Name, resolvedExtVerID))
			} else if vErr != nil {
				a.addLog("warn", "download", "Direct macOS version lookup failed, falling back to ipatool", vErr.Error())
			}
		}

		var (
			out  appstore.DownloadOutput
			dErr error
		)
		downloadWithBackoff := func() (appstore.DownloadOutput, error) {
			res, err := store.Download(appstore.DownloadInput{
				Context:           ctx,
				Account:           acc,
				App:               target,
				OutputPath:        outputFile,
				Progress:          bar,
				ExternalVersionID: resolvedExtVerID,
				Platform:          platform,
				ApplySinfs:        true,
			})
			if err == nil || !justPurchased || !errors.Is(err, appstore.ErrLicenseRequired) {
				return res, err
			}
			// Apple's storefront can take a moment to propagate a freshly acquired free license
			// before historical version downloads succeed — retry with gentle stepped backoff.
			for _, delay := range []time.Duration{
				350 * time.Millisecond,
				800 * time.Millisecond,
				1600 * time.Millisecond,
				3000 * time.Millisecond,
			} {
				select {
				case <-ctx.Done():
					return res, ctx.Err()
				case <-time.After(delay):
				}
				res, err = store.Download(appstore.DownloadInput{
					Context:           ctx,
					Account:           acc,
					App:               target,
					OutputPath:        outputFile,
					Progress:          bar,
					ExternalVersionID: resolvedExtVerID,
					Platform:          platform,
					ApplySinfs:        true,
				})
				if err == nil || !errors.Is(err, appstore.ErrLicenseRequired) {
					return res, err
				}
			}
			return res, err
		}

		out, dErr = downloadWithBackoff()
		justPurchased = false
		close(stopPoll)
		if dErr != nil {
			return dErr
		}

		if !out.SinfsApplied && !(platform == appstore.PlatformMacOS && len(out.Sinfs) == 0) {
			a.updateDownload(taskID, func(t *DownloadTaskDTO) {
				t.Stage = "signing"
				t.StatusMessage = "Signing package metadata…"
			})
			if sErr := store.ReplicateSinf(appstore.ReplicateSinfInput{Sinfs: out.Sinfs, PackagePath: out.DestinationPath}); sErr != nil {
				return sErr
			}
		}

		if platform != appstore.PlatformMacOS && strings.EqualFold(filepath.Ext(out.DestinationPath), ".ipa") && a.GetSettings().StripMetadataOnDownload {
			a.updateDownload(taskID, func(t *DownloadTaskDTO) {
				t.Stage = "stripping"
				t.StatusMessage = "Marking IPA to block App Store updates…"
			})
			patchedPath, patchErr := blockUpdatesInIPA(out.DestinationPath)
			if patchErr != nil {
				return fmt.Errorf("failed to patch iTunesMetadata.plist: %w", patchErr)
			}
			if repErr := replaceFileAcrossVolumes(patchedPath, out.DestinationPath); repErr != nil {
				_ = os.Remove(patchedPath)
				return fmt.Errorf("failed to save no-update IPA: %w", repErr)
			}
			a.addLog("info", "download", "Raised softwareVersionExternalIdentifier to block App Store updates (purchase record preserved)", filepath.Base(out.DestinationPath))
		}

		a.updateDownload(taskID, func(t *DownloadTaskDTO) {
			t.Status = "completed"
			t.Stage = "completed"
			t.Progress = 100
			t.SpeedBytesPerSec = 0
			t.OutputPath = out.DestinationPath
			t.Purchased = purchased
			t.StatusMessage = "Completed"
			t.CompletedAt = time.Now().Format(time.RFC3339)
		})
		a.recordDownloadedPackageMeta(out.DestinationPath, req.App, req.DisplayVersion, req.Platform)
		a.addLog("success", "download", "Download completed", fmt.Sprintf("%s -> %s", req.App.Name, out.DestinationPath))
		return nil
	},
		retry.LastErrorOnly(true),
		retry.DelayType(retry.FixedDelay),
		retry.Delay(time.Millisecond),
		retry.Attempts(4),
		retry.RetryIf(func(err error) bool {
			lastErr = err
			if errors.Is(err, context.Canceled) {
				return false
			}
			if errors.Is(err, appstore.ErrPasswordTokenExpired) {
				return true
			}
			if errors.Is(err, appstore.ErrLicenseRequired) && req.AcquireLicense {
				return true
			}
			return false
		}),
	)

	if err != nil {
		if errors.Is(err, context.Canceled) {
			a.addLog("warn", "download", "Download cancelled", req.App.Name)
			a.updateDownload(taskID, func(t *DownloadTaskDTO) {
				t.Status = "cancelled"
				t.Progress = 0
				t.StatusMessage = "Cancelled"
			})
			return
		}
		a.addLog("error", "download", "Download failed", fmt.Sprintf("%s — %v", req.App.Name, err))
		a.updateDownload(taskID, func(t *DownloadTaskDTO) {
			t.Status = "failed"
			t.Progress = 0
			t.Error = err.Error()
			t.StatusMessage = "Download failed"
		})
	}
}

func sanitizeFileName(input string) string {
	var b strings.Builder
	for _, r := range input {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// sanitizeDisplayFileName preserves Unicode/App Store display names (including Chinese)
// while removing characters illegal in Windows/macOS/Linux filenames.
func sanitizeDisplayFileName(input string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(input) {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('-')
		default:
			if r >= 32 {
				b.WriteRune(r)
			}
		}
	}
	out := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if out == "" {
		return "app"
	}
	return out
}

// replaceFileAcrossVolumes moves src to dst, falling back to same-directory temp copy
// when src (e.g. %TEMP% on C:) and dst (e.g. Downloads on D:) live on different drives.
func replaceFileAcrossVolumes(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpDst := dst + ".noupdate.tmp"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	_ = in.Close()
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	_ = os.Remove(src)
	return nil
}
