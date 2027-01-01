package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/afc"
	"github.com/google/uuid"
	"github.com/majd/ipatool/v2/pkg/appstore"
	"howett.net/plist"
)

const (
	installationProxyService = "com.apple.mobile.installation_proxy"
	afcServiceName           = "com.apple.afc"
	// blockedStoreVersionID exceeds every real App Store softwareVersionExternalIdentifier
	// so the App Store treats the installed copy as up to date while preserving full
	// purchase metadata (com.apple.iTunesStore.downloadInfo) for Offload -> Reinstall.
	blockedStoreVersionID uint64 = 2_000_000_000
)

type AppleDeviceDTO struct {
	UDID           string `json:"udid"`
	Name           string `json:"name"`
	Model          string `json:"model"`
	DeviceClass    string `json:"deviceClass"`
	OSVersion      string `json:"osVersion"`
	ConnectionType string `json:"connectionType"` // "USB" | "Network" | "Wireless"
	Paired         bool   `json:"paired,omitempty"`
	Online         bool   `json:"online,omitempty"`
}

type InstallRequestDTO struct {
	UDID         string `json:"udid"`
	DeviceName   string `json:"deviceName"`
	IPAPath      string `json:"ipaPath"`
	AppName      string `json:"appName,omitempty"`
	BlockUpdates bool   `json:"blockUpdates"`
}

type InstallTaskDTO struct {
	ID            string  `json:"id"`
	UDID          string  `json:"udid"`
	DeviceName    string  `json:"deviceName"`
	IPAPath       string  `json:"ipaPath"`
	AppName       string  `json:"appName"`
	BlockUpdates  bool    `json:"blockUpdates"`
	Status        string  `json:"status"` // preparing, uploading, installing, completed, failed
	Stage         string  `json:"stage,omitempty"`
	StagePercent  int     `json:"stagePercent,omitempty"`
	Progress      float64 `json:"progress"`
	StatusMessage string  `json:"statusMessage"`
	Error         string  `json:"error,omitempty"`
	StartedAt     string  `json:"startedAt"`
	CompletedAt   string  `json:"completedAt,omitempty"`
}

// listUSBDevicesFn allows unit tests to stub usbmuxd device enumeration.
var listUSBDevicesFn = defaultListUSBDevices

func defaultListUSBDevices() ([]AppleDeviceDTO, error) {
	list, err := ios.ListDevices()
	if err != nil {
		return nil, fmt.Errorf("unable to reach usbmuxd (ensure Apple Devices / iTunes driver is running): %w", err)
	}

	seen := make(map[string]bool)
	devices := make([]AppleDeviceDTO, 0, len(list.DeviceList))

	for _, entry := range list.DeviceList {
		udid := entry.Properties.SerialNumber
		if udid == "" || seen[udid] {
			continue
		}
		seen[udid] = true

		dto := AppleDeviceDTO{
			UDID:           udid,
			Name:           udid,
			DeviceClass:    "iPhone",
			ConnectionType: entry.Properties.ConnectionType,
			Paired:         true,
			Online:         true,
		}

		if vals, vErr := ios.GetValues(entry); vErr == nil {
			if vals.Value.DeviceName != "" {
				dto.Name = vals.Value.DeviceName
			}
			if vals.Value.ProductType != "" {
				dto.Model = vals.Value.ProductType
			}
			if vals.Value.DeviceClass != "" {
				dto.DeviceClass = vals.Value.DeviceClass
			}
			if vals.Value.ProductVersion != "" {
				dto.OSVersion = vals.Value.ProductVersion
			}
		}

		devices = append(devices, dto)
	}

	return devices, nil
}

func (a *App) ListConnectedDevices() ([]AppleDeviceDTO, error) {
	usbDevices, usbErr := listUSBDevicesFn()

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	pairings := loadAllWirelessPairings()
	var discovered []wirelessEndpoint
	var wirelessErr error
	if a.wirelessDiscovery != nil {
		discovered, wirelessErr = a.wirelessDiscovery.scan(ctx, false)
	}

	if usbErr != nil {
		// On Windows without Apple Devices / iTunes, usbmuxd is unavailable; never
		// block wireless device listing when mDNS or saved wireless pairings exist.
		if wirelessErr == nil || len(discovered) > 0 || len(pairings) > 0 {
			a.addLog("warn", "install", "usbmuxd unavailable; falling back to wireless devices", usbErr.Error())
			merged := mergeConnectedDevices(nil, discovered, pairings, a.wirelessDiscovery)
			a.triggerWirelessMetadataBackfill(merged)
			return merged, nil
		}
		return nil, usbErr
	}

	merged := mergeConnectedDevices(usbDevices, discovered, pairings, a.wirelessDiscovery)
	a.triggerWirelessMetadataBackfill(merged)
	return merged, nil
}

func (a *App) triggerWirelessMetadataBackfill(devices []AppleDeviceDTO) {
	if a == nil || a.wirelessTunnels == nil {
		return
	}
	for _, d := range devices {
		if d.ConnectionType == "Wireless" && d.Paired && d.Online && (d.OSVersion == "" || d.Model == "") {
			a.probeWirelessDeviceMetadataAsync(d.UDID)
		}
	}
}

// deviceSession abstracts USB (usbmuxd) and iOS 27+ wireless tunnel transport
// channels so runInstall shares 100% of its metadata, BlockUpdates, Upgrade,
// and progress-reporting logic across both paths.
type deviceSession interface {
	Transport() string // "USB" | "Wireless"
	LookupApp(bundleID string) (installed bool, placeholder bool, err error)
	UploadIPA(localPath string, remoteName string, onProgress func(readBytes, totalBytes int64)) (remoteRelPath string, cleanup func(), err error)
	InstallOrUpgrade(remoteRelPath string, bundleID string, upgrade bool, metadataOverride []byte, onProgress func(percent int, status string)) error
	Close() error
}

type usbSession struct {
	device ios.DeviceEntry
}

func (s *usbSession) Transport() string { return "USB" }

func (s *usbSession) LookupApp(bundleID string) (bool, bool, error) {
	return lookupInstalledApp(s.device, bundleID)
}

func (s *usbSession) UploadIPA(localPath string, remoteName string, onProgress func(readBytes, totalBytes int64)) (string, func(), error) {
	afcClient, err := afc.New(s.device)
	if err != nil {
		return "", nil, fmt.Errorf("failed to connect to device AFC service (make sure device is unlocked and trusted): %w", err)
	}
	return uploadIPAWithAFC(afcClient, localPath, remoteName, onProgress, false)
}

func (s *usbSession) InstallOrUpgrade(remoteRelPath string, bundleID string, upgrade bool, metadataOverride []byte, onProgress func(percent int, status string)) error {
	return invokeInstallationProxy(s.device, remoteRelPath, bundleID, upgrade, metadataOverride, onProgress)
}

func (s *usbSession) Close() error { return nil }

type wirelessSession struct {
	tun         *activeWirelessTunnel
	invalidated bool
}

func (s *wirelessSession) Transport() string { return "Wireless" }

func (s *wirelessSession) markBroken() {
	s.invalidated = true
}

func (s *wirelessSession) LookupApp(bundleID string) (bool, bool, error) {
	conn, err := ios.ConnectToShimService(s.tun.device, installationProxyService)
	if err != nil {
		s.markBroken()
		return false, false, fmt.Errorf("无线连接 installation_proxy 失败 (wireless installation_proxy connect failed): %w", err)
	}
	defer conn.Close()
	installed, placeholder, err := lookupInstalledAppOnConn(conn, bundleID)
	if err != nil {
		if isLikelyWirelessTransportErr(err) {
			s.markBroken()
		}
		return false, false, err
	}
	return installed, placeholder, nil
}

func (s *wirelessSession) UploadIPA(localPath string, remoteName string, onProgress func(readBytes, totalBytes int64)) (string, func(), error) {
	conn, err := ios.ConnectToShimService(s.tun.device, afcServiceName)
	if err != nil {
		s.markBroken()
		return "", nil, fmt.Errorf("通过无线隧道连接 AFC 服务失败，请保持设备解锁并连接同一 Wi-Fi (wireless AFC connect failed): %w", err)
	}
	afcClient := afc.NewFromConn(conn)
	relPath, cleanup, err := uploadIPAWithAFC(afcClient, localPath, remoteName, onProgress, true)
	if err != nil {
		s.markBroken()
		return "", nil, err
	}
	return relPath, cleanup, nil
}

func (s *wirelessSession) InstallOrUpgrade(remoteRelPath string, bundleID string, upgrade bool, metadataOverride []byte, onProgress func(percent int, status string)) error {
	conn, err := ios.ConnectToShimService(s.tun.device, installationProxyService)
	if err != nil {
		s.markBroken()
		return fmt.Errorf("通过无线隧道连接安装服务失败，请检查 Wi-Fi 连接 (wireless installation_proxy connect failed): %w", err)
	}
	defer conn.Close()
	if err := invokeInstallationProxyOnConn(conn, remoteRelPath, bundleID, upgrade, metadataOverride, onProgress); err != nil {
		if isLikelyWirelessTransportErr(err) {
			s.markBroken()
			return fmt.Errorf("Wi-Fi 安装通信中断或超时，请保持设备解锁与 Wi-Fi 稳定后重试 (wireless installation interrupted): %w", err)
		}
		return err
	}
	return nil
}

func (s *wirelessSession) Close() error {
	if s.tun == nil {
		return nil
	}
	if s.invalidated {
		return s.tun.Close()
	}
	s.tun.release()
	return nil
}

func isLikelyWirelessTransportErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "closed network connection") ||
		strings.Contains(msg, "eof")
}

func uploadIPAWithAFC(
	afcClient *afc.Client,
	localPath string,
	remoteName string,
	onProgress func(readBytes, totalBytes int64),
	wireless bool,
) (string, func(), error) {
	_ = afcClient.MkDir("/PublicStaging")
	remoteFullPath := "/PublicStaging/" + remoteName
	remoteRelPath := "PublicStaging/" + remoteName

	f, err := os.Open(localPath)
	if err != nil {
		afcClient.Close()
		return "", nil, fmt.Errorf("failed to open IPA file: %w", err)
	}
	stat, err := f.Stat()
	if err != nil {
		f.Close()
		afcClient.Close()
		return "", nil, err
	}

	const afcUploadChunkSize = 2 * 1024 * 1024 // 2 MiB per AFC write avoids 32 KiB per-RTT stalls over Wi-Fi

	fd, err := afcClient.Open(remoteFullPath, afc.WRITE_ONLY_CREATE_TRUNC)
	if err != nil {
		f.Close()
		afcClient.Close()
		if wireless {
			return "", nil, fmt.Errorf("通过 Wi-Fi 打开设备暂存文件失败 (wireless AFC open failed): %w", err)
		}
		return "", nil, fmt.Errorf("failed to open remote staging file on device: %w", err)
	}

	reader := &countingReader{
		r:      f,
		total:  stat.Size(),
		onRead: onProgress,
	}

	buf := make([]byte, afcUploadChunkSize)
	_, copyErr := io.CopyBuffer(fd, reader, buf)
	closeErr := fd.Close()
	f.Close()
	err = copyErr
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = afcClient.Remove(remoteFullPath)
		afcClient.Close()
		if wireless {
			return "", nil, fmt.Errorf("Wi-Fi 传输 IPA 中断或超时，请保持设备解锁并连接同一 Wi-Fi 后重试 (wireless IPA upload failed): %w", err)
		}
		return "", nil, fmt.Errorf("failed to upload IPA to device: %w", err)
	}

	cleanup := func() {
		_ = afcClient.Remove(remoteFullPath)
		afcClient.Close()
	}
	return remoteRelPath, cleanup, nil
}

// openDeviceSessionFn allows unit tests to verify deviceSession dispatch without
// real USB hardware or wireless tunnels.
var openDeviceSessionFn = defaultOpenDeviceSession

func defaultOpenDeviceSession(a *App, ctx context.Context, udid string) (deviceSession, error) {
	// Always prefer USB/usbmuxd when the same UDID is physically connected.
	if dev, err := findDeviceByUDID(udid); err == nil {
		return &usbSession{device: dev}, nil
	} else if a != nil && a.wirelessTunnels != nil && hasWirelessPairing(udid) {
		tun, wErr := a.acquireWirelessTunnel(ctx, udid)
		if wErr != nil {
			return nil, wErr
		}
		return &wirelessSession{tun: tun}, nil
	} else {
		return nil, err
	}
}

func (a *App) PickLocalIPA() (string, error) {
	return a.openFileDialog(
		a.tr("选择 IPA 安装包", "Select IPA Package"),
		a.GetSettings().DownloadDir,
		a.tr("iOS 应用安装包 (*.ipa)", "iOS App Package (*.ipa)"),
		"*.ipa",
	)
}

func (a *App) ListInstalls() []InstallTaskDTO {
	a.installsMu.RLock()
	defer a.installsMu.RUnlock()

	out := make([]InstallTaskDTO, 0, len(a.installs))
	for _, t := range a.installs {
		out = append(out, *t)
	}
	return out
}

func (a *App) ClearFinishedInstalls() []InstallTaskDTO {
	a.installsMu.Lock()
	for id, t := range a.installs {
		if t.Status == "completed" || t.Status == "failed" {
			delete(a.installs, id)
		}
	}
	out := make([]InstallTaskDTO, 0, len(a.installs))
	for _, t := range a.installs {
		out = append(out, *t)
	}
	a.installsMu.Unlock()
	return out
}

func (a *App) updateInstall(taskID string, mutate func(t *InstallTaskDTO)) {
	a.installsMu.Lock()
	task, ok := a.installs[taskID]
	if ok {
		mutate(task)
		snapshot := *task
		a.installsMu.Unlock()
		a.emitEvent("install:updated", snapshot)
		return
	}
	a.installsMu.Unlock()
}

func (a *App) StartInstall(req InstallRequestDTO) (InstallTaskDTO, error) {
	if strings.TrimSpace(req.UDID) == "" {
		return InstallTaskDTO{}, errors.New("select a connected Apple device first")
	}
	if strings.TrimSpace(req.IPAPath) == "" {
		return InstallTaskDTO{}, errors.New("IPA file path is required")
	}
	if _, err := os.Stat(req.IPAPath); err != nil {
		return InstallTaskDTO{}, fmt.Errorf("IPA file not found: %w", err)
	}

	appName := req.AppName
	if appName == "" {
		appName = filepath.Base(req.IPAPath)
	}
	deviceName := req.DeviceName
	if deviceName == "" {
		deviceName = req.UDID
	}

	taskID := uuid.NewString()
	task := &InstallTaskDTO{
		ID:            taskID,
		UDID:          req.UDID,
		DeviceName:    deviceName,
		IPAPath:       req.IPAPath,
		AppName:       appName,
		BlockUpdates:  req.BlockUpdates,
		Status:        "preparing",
		Stage:         "preparing",
		Progress:      2,
		StatusMessage: "Preparing package…",
		StartedAt:     time.Now().Format(time.RFC3339),
	}

	a.installsMu.Lock()
	a.installs[taskID] = task
	a.installsMu.Unlock()

	a.emitEvent("install:updated", *task)

	mode := "allow-updates"
	if req.BlockUpdates {
		mode = "block-updates"
	}
	a.addLog("info", "install", "Starting native device installation", fmt.Sprintf("%s -> %s (%s)", appName, deviceName, mode))
	go a.runInstall(req, taskID)

	return *task, nil
}

func (a *App) runInstall(req InstallRequestDTO, taskID string) {
	startedAt := time.Now()
	stage := "connect"
	transport := "unknown"
	var pkgSizeMB float64
	if st, err := os.Stat(req.IPAPath); err == nil {
		pkgSizeMB = float64(st.Size()) / (1024 * 1024)
	}

	fail := func(err error) {
		a.addLog(
			"error",
			"install",
			"Device installation failed",
			fmt.Sprintf(
				"%s on %s (transport=%s stage=%s size=%.1fMB elapsed=%.1fs) — %v",
				req.AppName,
				req.DeviceName,
				transport,
				stage,
				pkgSizeMB,
				time.Since(startedAt).Seconds(),
				err,
			),
		)
		a.updateInstall(taskID, func(t *InstallTaskDTO) {
			t.Status = "failed"
			t.Progress = 0
			t.Error = err.Error()
			t.StatusMessage = "Installation failed"
		})
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	session, err := openDeviceSessionFn(a, ctx, req.UDID)
	if err != nil {
		fail(err)
		return
	}
	defer session.Close()
	transport = session.Transport()
	stage = "prepare"
	a.addLog(
		"info",
		"install",
		fmt.Sprintf("Connected to Apple device (%s)", transport),
		fmt.Sprintf("%s -> %s (size=%.1fMB blockUpdates=%t)", req.AppName, req.DeviceName, pkgSizeMB, req.BlockUpdates),
	)

	bundleID, rawMetadata, inspectErr := inspectIPAForInstall(req.IPAPath)
	if inspectErr != nil {
		a.addLog("warn", "install", "Could not pre-inspect IPA metadata", inspectErr.Error())
	}

	var activeAcc *appstore.Account
	if store, sErr := a.ensureStore(); sErr == nil {
		if info, aErr := store.AccountInfo(); aErr == nil && strings.TrimSpace(info.Account.Email) != "" {
			accCopy := info.Account
			activeAcc = &accCopy
		}
	}

	metadataOverride, repairedMeta, blockedMeta, metaErr := prepareInstallMetadataOverride(rawMetadata, req.BlockUpdates, activeAcc)
	if metaErr != nil {
		fail(fmt.Errorf("failed to prepare App Store purchase metadata: %w", metaErr))
		return
	}
	if repairedMeta {
		a.addLog("info", "install", "Backfilled App Store purchaser record (com.apple.iTunesStore.downloadInfo) for legacy IPA", filepath.Base(req.IPAPath))
	}
	if req.BlockUpdates {
		if len(rawMetadata) == 0 {
			a.addLog("info", "install", "IPA has no iTunesMetadata.plist; uploading directly", filepath.Base(req.IPAPath))
		} else if blockedMeta {
			a.addLog("info", "install", "Blocking App Store updates via ClientOptions.iTunesMetadata (keeping purchase record intact)", filepath.Base(req.IPAPath))
		}
	}

	upgradeExisting := false
	if bundleID != "" {
		if installed, isPlaceholder, lErr := session.LookupApp(bundleID); lErr != nil {
			a.addLog("warn", "install", "Device app lookup skipped", fmt.Sprintf("%s: %v", bundleID, lErr))
		} else if installed {
			upgradeExisting = true
			if isPlaceholder {
				a.addLog("info", "install", "Detected offloaded placeholder app; restoring in place with Upgrade", bundleID)
			} else {
				a.addLog("info", "install", "Detected existing installation; updating in place with Upgrade", bundleID)
			}
		}
	}

	remoteFileName := fmt.Sprintf("ipatool_%d_%s", time.Now().UnixNano(), sanitizeFileName(filepath.Base(req.IPAPath)))
	if !strings.HasSuffix(strings.ToLower(remoteFileName), ".ipa") {
		remoteFileName += ".ipa"
	}

	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "uploading"
		t.Stage = "uploading"
		t.StagePercent = 0
		t.Progress = 10
		t.StatusMessage = "Transferring IPA to device…"
	})

	stage = "upload"
	uploadStartedAt := time.Now()
	lastEmit := time.Now()
	remoteRelPath, cleanupUpload, err := session.UploadIPA(req.IPAPath, remoteFileName, func(readBytes, totalBytes int64) {
		if totalBytes <= 0 || time.Since(lastEmit) < 180*time.Millisecond {
			return
		}
		lastEmit = time.Now()
		uploadPct := int((float64(readBytes) / float64(totalBytes)) * 100)
		pct := 10 + (float64(readBytes)/float64(totalBytes))*40
		a.updateInstall(taskID, func(t *InstallTaskDTO) {
			t.Status = "uploading"
			t.Stage = "uploading"
			t.StagePercent = uploadPct
			t.Progress = pct
			t.StatusMessage = fmt.Sprintf("Transferring to device… %d%%", uploadPct)
		})
	})
	if err != nil {
		fail(err)
		return
	}
	if cleanupUpload != nil {
		defer cleanupUpload()
	}

	uploadDur := time.Since(uploadStartedAt)
	stage = "install"
	installStartedAt := time.Now()
	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "installing"
		t.Stage = "installing"
		t.StagePercent = 0
		t.Progress = 52
		t.StatusMessage = "Installing natively on device…"
	})

	if err := session.InstallOrUpgrade(remoteRelPath, bundleID, upgradeExisting, metadataOverride, func(pct int, status string) {
		overall := 52 + (float64(pct) * 0.48)
		if overall > 99 {
			overall = 99
		}
		a.updateInstall(taskID, func(t *InstallTaskDTO) {
			t.Status = "installing"
			t.Stage = status
			t.StagePercent = pct
			t.Progress = overall
			if status != "" {
				t.StatusMessage = fmt.Sprintf("%s (%d%%)", humanizeInstallStatus(status), pct)
			}
		})
	}); err != nil {
		fail(err)
		return
	}

	installDur := time.Since(installStartedAt)
	totalDur := time.Since(startedAt)
	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "completed"
		t.Stage = "completed"
		t.StagePercent = 100
		t.Progress = 100
		t.StatusMessage = "Installed"
		t.CompletedAt = time.Now().Format(time.RFC3339)
	})
	a.addLog(
		"success",
		"install",
		fmt.Sprintf("Installed natively on Apple device (%s)", session.Transport()),
		fmt.Sprintf(
			"%s -> %s (size=%.1fMB upgrade=%t blockUpdates=%t upload=%.1fs install=%.1fs total=%.1fs)",
			req.AppName,
			req.DeviceName,
			pkgSizeMB,
			upgradeExisting,
			req.BlockUpdates,
			uploadDur.Seconds(),
			installDur.Seconds(),
			totalDur.Seconds(),
		),
	)
}

func findDeviceByUDID(udid string) (ios.DeviceEntry, error) {
	list, err := ios.ListDevices()
	if err != nil {
		return ios.DeviceEntry{}, fmt.Errorf("failed to list connected devices: %w", err)
	}
	for _, entry := range list.DeviceList {
		if entry.Properties.SerialNumber == udid {
			return entry, nil
		}
	}
	return ios.DeviceEntry{}, errors.New("selected Apple device is no longer connected")
}

func inspectIPAForInstall(ipaPath string) (bundleID string, rawMetadata []byte, err error) {
	r, err := zip.OpenReader(ipaPath)
	if err != nil {
		return "", nil, err
	}
	defer r.Close()

	for _, f := range r.File {
		normalized := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if bundleID == "" && isMainAppInfoPlistPath(normalized) {
			if rc, oErr := f.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				rc.Close()
				if rErr == nil {
					var info map[string]any
					if _, uErr := plist.Unmarshal(data, &info); uErr == nil {
						bundleID = plistString(info, "CFBundleIdentifier")
					}
				}
			}
		} else if len(rawMetadata) == 0 && strings.EqualFold(normalized, "iTunesMetadata.plist") {
			if rc, oErr := f.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
				rc.Close()
				if rErr == nil && len(data) > 0 {
					rawMetadata = data
				}
			}
		}
		if bundleID != "" && len(rawMetadata) > 0 {
			break
		}
	}
	return bundleID, rawMetadata, nil
}

// prepareInstallMetadataOverride prepares an optional binary iTunesMetadata.plist
// payload for installation_proxy's ClientOptions["iTunesMetadata"]:
//  1. If a legacy IPA lacks com.apple.iTunesStore.downloadInfo and the signed-in
//     account matches (or no account is recorded), it backfills the full purchaser
//     record in memory so App Store recognition and Offload -> Reinstall work.
//  2. If blockUpdates is true, it raises softwareVersionExternalIdentifier to
//     blockedStoreVersionID (2,000,000,000) while keeping the purchase record intact.
func prepareInstallMetadataOverride(
	rawMetadata []byte,
	blockUpdates bool,
	activeAcc *appstore.Account,
) (override []byte, repaired bool, blocked bool, err error) {
	if len(rawMetadata) == 0 {
		return nil, false, false, nil
	}

	var meta map[string]any
	if _, err := plist.Unmarshal(rawMetadata, &meta); err != nil {
		return nil, false, false, fmt.Errorf("failed to parse iTunesMetadata.plist: %w", err)
	}
	if meta == nil {
		return nil, false, false, nil
	}

	if _, hasDownloadInfo := meta["com.apple.iTunesStore.downloadInfo"]; !hasDownloadInfo && activeAcc != nil && strings.TrimSpace(activeAcc.Email) != "" {
		existingEmail := plistString(meta, "appleId", "apple-id", "userName")
		if existingEmail == "" || strings.EqualFold(existingEmail, strings.TrimSpace(activeAcc.Email)) {
			meta = appstore.EnrichPurchaseMetadata(meta, *activeAcc)
			repaired = true
		}
	}

	if blockUpdates {
		meta["softwareVersionExternalIdentifier"] = blockedStoreVersionID
		blocked = true
	}

	if !repaired && !blocked {
		return nil, false, false, nil
	}

	encoded, err := plist.Marshal(meta, plist.BinaryFormat)
	if err != nil {
		return nil, false, false, fmt.Errorf("failed to encode iTunesMetadata override: %w", err)
	}
	return encoded, repaired, blocked, nil
}

// blockUpdatesInIPA copies the IPA zip byte-for-byte while raising
// softwareVersionExternalIdentifier in iTunesMetadata.plist to blockedStoreVersionID.
// Keeping iTunesMetadata.plist (and com.apple.iTunesStore.downloadInfo) intact
// preserves official code signatures, App Store ownership, and Offload -> Reinstall.
func blockUpdatesInIPA(srcPath string) (string, error) {
	srcReader, err := zip.OpenReader(srcPath)
	if err != nil {
		return "", err
	}
	defer srcReader.Close()

	tmpFile, err := os.CreateTemp("", "ipatool-noupdates-*.ipa")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()

	dstWriter := zip.NewWriter(tmpFile)
	for _, f := range srcReader.File {
		normalized := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if strings.EqualFold(normalized, "iTunesMetadata.plist") {
			rc, oErr := f.Open()
			if oErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", oErr
			}
			raw, rErr := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
			rc.Close()
			if rErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", rErr
			}
			var meta map[string]any
			if _, uErr := plist.Unmarshal(raw, &meta); uErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("failed to decode iTunesMetadata.plist: %w", uErr)
			}
			if meta == nil {
				meta = make(map[string]any)
			}
			meta["softwareVersionExternalIdentifier"] = blockedStoreVersionID
			encoded, mErr := plist.Marshal(meta, plist.BinaryFormat)
			if mErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("failed to encode updated iTunesMetadata.plist: %w", mErr)
			}
			w, cErr := dstWriter.Create("iTunesMetadata.plist")
			if cErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", cErr
			}
			if _, wErr := w.Write(encoded); wErr != nil {
				dstWriter.Close()
				tmpFile.Close()
				_ = os.Remove(tmpPath)
				return "", wErr
			}
			continue
		}
		if err := dstWriter.Copy(f); err != nil {
			dstWriter.Close()
			tmpFile.Close()
			_ = os.Remove(tmpPath)
			return "", err
		}
	}

	if err := dstWriter.Close(); err != nil {
		tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

func lookupInstalledApp(device ios.DeviceEntry, bundleID string) (installed bool, placeholder bool, err error) {
	conn, err := ios.ConnectToService(device, installationProxyService)
	if err != nil {
		return false, false, fmt.Errorf("failed to connect to installation_proxy: %w", err)
	}
	defer conn.Close()
	return lookupInstalledAppOnConn(conn, bundleID)
}

func lookupInstalledAppOnConn(conn ios.DeviceConnectionInterface, bundleID string) (installed bool, placeholder bool, err error) {
	codec := ios.NewPlistCodec()
	request := map[string]any{
		"Command": "Lookup",
		"ClientOptions": map[string]any{
			"ApplicationType": "Any",
			"BundleIDs":       []string{bundleID},
			"ReturnAttributes": []string{
				"CFBundleIdentifier",
				"IsPlaceholder",
				"IsDemotedApp",
			},
		},
	}

	reqBytes, err := codec.Encode(request)
	if err != nil {
		return false, false, err
	}
	if err := conn.Send(reqBytes); err != nil {
		return false, false, err
	}

	respBytes, err := codec.Decode(conn.Reader())
	if err != nil {
		return false, false, err
	}

	var resp map[string]any
	if _, err := plist.Unmarshal(respBytes, &resp); err != nil {
		return false, false, err
	}
	if errStr := plistString(resp, "Error"); errStr != "" {
		return false, false, errors.New(errStr)
	}

	lookupResult, ok := resp["LookupResult"].(map[string]any)
	if !ok {
		return false, false, errors.New("missing LookupResult in device response")
	}
	entry, ok := lookupResult[bundleID].(map[string]any)
	if !ok || entry == nil {
		return false, false, nil
	}

	isPlaceholder, _ := entry["IsPlaceholder"].(bool)
	isDemoted, _ := entry["IsDemotedApp"].(bool)
	return true, isPlaceholder || isDemoted, nil
}

type installProxyResponse struct {
	Status           string `plist:"Status"`
	PercentComplete  int    `plist:"PercentComplete"`
	Error            string `plist:"Error"`
	ErrorDescription string `plist:"ErrorDescription"`
}

func invokeInstallationProxy(
	device ios.DeviceEntry,
	packagePath string,
	bundleID string,
	upgrade bool,
	metadataOverride []byte,
	onProgress func(percent int, status string),
) error {
	conn, err := ios.ConnectToService(device, installationProxyService)
	if err != nil {
		return fmt.Errorf("failed to connect to installation_proxy: %w", err)
	}
	defer conn.Close()
	return invokeInstallationProxyOnConn(conn, packagePath, bundleID, upgrade, metadataOverride, onProgress)
}

func invokeInstallationProxyOnConn(
	conn ios.DeviceConnectionInterface,
	packagePath string,
	bundleID string,
	upgrade bool,
	metadataOverride []byte,
	onProgress func(percent int, status string),
) error {
	codec := ios.NewPlistCodec()

	command := "Install"
	if upgrade {
		command = "Upgrade"
	}

	clientOptions := map[string]any{}
	if trimmed := strings.TrimSpace(bundleID); trimmed != "" {
		clientOptions["CFBundleIdentifier"] = trimmed
	}
	if len(metadataOverride) > 0 {
		clientOptions["iTunesMetadata"] = metadataOverride
	}

	request := map[string]any{
		"Command":       command,
		"PackagePath":   packagePath,
		"ClientOptions": clientOptions,
	}

	reqBytes, err := codec.Encode(request)
	if err != nil {
		return fmt.Errorf("failed to encode install request: %w", err)
	}

	if err := conn.Send(reqBytes); err != nil {
		return fmt.Errorf("failed to send install request: %w", err)
	}

	reader := conn.Reader()
	for {
		respBytes, err := codec.Decode(reader)
		if err != nil {
			return fmt.Errorf("installation interrupted: %w", err)
		}

		var resp installProxyResponse
		if err := plist.NewDecoder(bytes.NewReader(respBytes)).Decode(&resp); err != nil {
			return fmt.Errorf("failed to decode device response: %w", err)
		}

		if resp.Error != "" {
			return formatInstallProxyError(resp.Error, resp.ErrorDescription)
		}

		if resp.Status == "Complete" {
			return nil
		}

		if onProgress != nil {
			onProgress(resp.PercentComplete, resp.Status)
		}
	}
}

func formatInstallProxyError(errCode, errDesc string) error {
	raw := errCode
	if errDesc != "" {
		raw = fmt.Sprintf("%s: %s", errCode, errDesc)
	}
	lower := strings.ToLower(raw)

	switch {
	case strings.Contains(lower, "0xe8008029") || strings.Contains(lower, "code signature version is no longer supported"):
		return fmt.Errorf("该历史版本过旧，缺少 iOS 15+ 要求的 DER 代码签名格式，无法在 iOS 15 及以上系统原生安装；请改选 2021 年下半年之后的较新历史版本重试。(Legacy pre-iOS 15 code signature unsupported on iOS 15+; please choose a newer version) [%s]", raw)
	case strings.Contains(lower, "deviceosversiontoolow") || strings.Contains(lower, "minimum os version"):
		return fmt.Errorf("该版本要求的最低系统版本高于当前设备的 iOS 版本，请改选更早的历史版本安装。(App requires a newer iOS version than this device) [%s]", raw)
	case strings.Contains(lower, "incorrectarchitecture"):
		return fmt.Errorf("该历史版本仅包含旧版 32 位架构，无法在 iOS 11 及以上 64 位设备安装，请改选较新版本。(32-bit legacy app unsupported on 64-bit iOS) [%s]", raw)
	case strings.Contains(lower, "mismatchedapplicationidentifierentitlement") || strings.Contains(lower, "different signing"):
		return fmt.Errorf("设备上已存在不同签名来源的同名应用（如自签/企业签版本），请先卸载原有应用后再安装官方正版。(Existing app has a different signing identity; uninstall it first) [%s]", raw)
	default:
		return errors.New(raw)
	}
}

func humanizeInstallStatus(status string) string {
	switch status {
	case "CreatingStagingDirectory":
		return "Preparing staging directory"
	case "ExtractingPackage":
		return "Extracting package"
	case "InspectingPackage":
		return "Inspecting package"
	case "TakingInstallLock":
		return "Locking install session"
	case "PreflightingApplication":
		return "Preflighting application"
	case "InstallingEmbeddedProfile":
		return "Installing profile"
	case "VerifyingApplication":
		return "Verifying App Store signature"
	case "CreatingContainer":
		return "Creating app container"
	case "InstallingApplication":
		return "Installing application"
	case "PostflightingApplication":
		return "Finalizing installation"
	case "SandboxingApplication":
		return "Applying sandbox"
	case "GeneratingApplicationMap":
		return "Updating Home Screen"
	default:
		return status
	}
}

type countingReader struct {
	r      io.Reader
	total  int64
	read   int64
	onRead func(read, total int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.read += int64(n)
		if c.onRead != nil {
			c.onRead(c.read, c.total)
		}
	}
	return n, err
}
