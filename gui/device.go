package main

import (
	"archive/zip"
	"bytes"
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
	"howett.net/plist"
)

const installationProxyService = "com.apple.mobile.installation_proxy"

type AppleDeviceDTO struct {
	UDID           string `json:"udid"`
	Name           string `json:"name"`
	Model          string `json:"model"`
	DeviceClass    string `json:"deviceClass"`
	OSVersion      string `json:"osVersion"`
	ConnectionType string `json:"connectionType"`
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

func (a *App) ListConnectedDevices() ([]AppleDeviceDTO, error) {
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

func (a *App) PickLocalIPA() (string, error) {
	return a.openFileDialog(
		"Select IPA Package",
		a.GetSettings().DownloadDir,
		"iOS App Package (*.ipa)",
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
	fail := func(err error) {
		a.addLog("error", "install", "Device installation failed", fmt.Sprintf("%s on %s — %v", req.AppName, req.DeviceName, err))
		a.updateInstall(taskID, func(t *InstallTaskDTO) {
			t.Status = "failed"
			t.Progress = 0
			t.Error = err.Error()
			t.StatusMessage = "Installation failed"
		})
	}

	device, err := findDeviceByUDID(req.UDID)
	if err != nil {
		fail(err)
		return
	}

	uploadPath := req.IPAPath
	if req.BlockUpdates {
		if !ipaHasStoreMetadata(req.IPAPath) {
			a.addLog("info", "install", "IPA already has iTunesMetadata.plist removed; uploading directly", filepath.Base(req.IPAPath))
		} else {
			a.addLog("info", "install", "Stripping iTunesMetadata.plist to block App Store updates", req.IPAPath)
			a.updateInstall(taskID, func(t *InstallTaskDTO) {
				t.Status = "preparing"
				t.Stage = "stripping-metadata"
				t.Progress = 6
				t.StatusMessage = "Stripping iTunesMetadata.plist to block App Store updates…"
			})
			strippedPath, sErr := stripITunesMetadataFromIPA(req.IPAPath)
			if sErr != nil {
				fail(fmt.Errorf("failed to prepare update-blocked IPA: %w", sErr))
				return
			}
			defer os.Remove(strippedPath)
			uploadPath = strippedPath
		}
	}

	afcClient, err := afc.New(device)
	if err != nil {
		fail(fmt.Errorf("failed to connect to device AFC service (make sure device is unlocked and trusted): %w", err))
		return
	}
	defer afcClient.Close()

	_ = afcClient.MkDir("/PublicStaging")

	remoteFileName := fmt.Sprintf("ipatool_%d_%s", time.Now().UnixNano(), sanitizeFileName(filepath.Base(req.IPAPath)))
	if !strings.HasSuffix(strings.ToLower(remoteFileName), ".ipa") {
		remoteFileName += ".ipa"
	}
	remoteFullPath := "/PublicStaging/" + remoteFileName
	remoteRelPath := "PublicStaging/" + remoteFileName

	f, err := os.Open(uploadPath)
	if err != nil {
		fail(fmt.Errorf("failed to open IPA file: %w", err))
		return
	}
	stat, err := f.Stat()
	if err != nil {
		f.Close()
		fail(err)
		return
	}

	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "uploading"
		t.Stage = "uploading"
		t.StagePercent = 0
		t.Progress = 10
		t.StatusMessage = "Transferring IPA to device…"
	})

	lastEmit := time.Now()
	reader := &countingReader{
		r:     f,
		total: stat.Size(),
		onRead: func(readBytes, totalBytes int64) {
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
		},
	}

	err = afcClient.WriteToFile(reader, remoteFullPath)
	f.Close()
	if err != nil {
		_ = afcClient.Remove(remoteFullPath)
		fail(fmt.Errorf("failed to upload IPA to device: %w", err))
		return
	}
	defer func() {
		_ = afcClient.Remove(remoteFullPath)
	}()

	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "installing"
		t.Stage = "installing"
		t.StagePercent = 0
		t.Progress = 52
		t.StatusMessage = "Installing natively on device…"
	})

	if err := invokeInstallationProxy(device, remoteRelPath, func(pct int, status string) {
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

	a.updateInstall(taskID, func(t *InstallTaskDTO) {
		t.Status = "completed"
		t.Stage = "completed"
		t.StagePercent = 100
		t.Progress = 100
		t.StatusMessage = "Installed"
		t.CompletedAt = time.Now().Format(time.RFC3339)
	})
	a.addLog("success", "install", "Installed natively on Apple device", fmt.Sprintf("%s -> %s", req.AppName, req.DeviceName))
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

func ipaHasStoreMetadata(ipaPath string) bool {
	r, err := zip.OpenReader(ipaPath)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, f := range r.File {
		normalized := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if strings.EqualFold(normalized, "iTunesMetadata.plist") {
			return true
		}
	}
	return false
}

// stripITunesMetadataFromIPA copies the IPA zip byte-for-byte without iTunesMetadata.plist.
// Because iTunesMetadata.plist lives outside Payload/*.app, removing it preserves the official
// App Store code signature and SINF while preventing the App Store from detecting/prompting updates.
func stripITunesMetadataFromIPA(srcPath string) (string, error) {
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

type installProxyResponse struct {
	Status           string `plist:"Status"`
	PercentComplete  int    `plist:"PercentComplete"`
	Error            string `plist:"Error"`
	ErrorDescription string `plist:"ErrorDescription"`
}

func invokeInstallationProxy(
	device ios.DeviceEntry,
	packagePath string,
	onProgress func(percent int, status string),
) error {
	conn, err := ios.ConnectToService(device, installationProxyService)
	if err != nil {
		return fmt.Errorf("failed to connect to installation_proxy: %w", err)
	}
	defer conn.Close()

	codec := ios.NewPlistCodec()

	request := map[string]any{
		"Command":     "Install",
		"PackagePath": packagePath,
		"ClientOptions": map[string]any{
			"PackageType": "Customer",
		},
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
			if resp.ErrorDescription != "" {
				return fmt.Errorf("%s: %s", resp.Error, resp.ErrorDescription)
			}
			return errors.New(resp.Error)
		}

		if resp.Status == "Complete" {
			return nil
		}

		if onProgress != nil {
			onProgress(resp.PercentComplete, resp.Status)
		}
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
