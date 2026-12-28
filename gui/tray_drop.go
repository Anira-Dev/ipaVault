package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type DroppedFilesEventDTO struct {
	Source           string `json:"source,omitempty"` // "drop" | "open"
	IPAPath          string `json:"ipaPath,omitempty"`
	IPAName          string `json:"ipaName,omitempty"`
	PKGPath          string `json:"pkgPath,omitempty"`
	PKGName          string `json:"pkgName,omitempty"`
	TotalFiles       int    `json:"totalFiles"`
	UnsupportedCount int    `json:"unsupportedCount"`
}

// classifyDroppedFiles inspects OS file paths dropped onto the main window.
// It selects the first existing .ipa package (for direct native device installation)
// or the first .pkg package (for Package Inspector), ignoring directories and counting
// unsupported files so the frontend can display clear feedback.
func classifyDroppedFiles(paths []string) DroppedFilesEventDTO {
	res := DroppedFilesEventDTO{
		TotalFiles: len(paths),
	}
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			res.UnsupportedCount++
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			res.UnsupportedCount++
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".ipa":
			if res.IPAPath == "" {
				res.IPAPath = p
				res.IPAName = filepath.Base(p)
			}
		case ".pkg":
			if res.PKGPath == "" {
				res.PKGPath = p
				res.PKGName = filepath.Base(p)
			}
		default:
			res.UnsupportedCount++
		}
	}
	return res
}

func (a *App) handleDroppedFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	classified := classifyDroppedFiles(paths)
	classified.Source = "drop"
	a.ShowMainWindow()
	if classified.IPAPath != "" {
		a.addLog("info", "install", "Dropped local .ipa onto window", classified.IPAName)
	} else if classified.PKGPath != "" {
		a.addLog("info", "system", "Dropped local .pkg onto window", classified.PKGName)
	}
	a.dispatchPackageFilesEvent(classified)
}

func (a *App) handleOpenedFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	classified := classifyDroppedFiles(paths)
	if classified.IPAPath == "" && classified.PKGPath == "" {
		return
	}
	classified.Source = "open"
	if classified.IPAPath != "" {
		a.addLog("info", "system", "Opened .ipa via file association", classified.IPAName)
	} else if classified.PKGPath != "" {
		a.addLog("info", "system", "Opened .pkg via file association", classified.PKGName)
	}
	a.dispatchPackageFilesEvent(classified)
}

func (a *App) handleSecondInstance(args []string) {
	a.ShowMainWindow()
	var fileArgs []string
	for _, arg := range args {
		trimmed := strings.TrimSpace(arg)
		if trimmed == "" || strings.HasPrefix(trimmed, "-") {
			continue
		}
		fileArgs = append(fileArgs, trimmed)
	}
	if len(fileArgs) > 0 {
		a.handleOpenedFiles(fileArgs)
	}
}

func (a *App) dispatchPackageFilesEvent(evt DroppedFilesEventDTO) {
	a.pendingFilesMu.Lock()
	if !a.frontendReady {
		copyEvt := evt
		a.pendingFiles = &copyEvt
		a.pendingFilesMu.Unlock()
		return
	}
	a.pendingFilesMu.Unlock()
	a.ShowMainWindow()
	a.emitEvent("app:files-dropped", evt)
}

// ConsumePendingFiles marks the Vue frontend as ready to receive live file-open/drop events
// and returns any .ipa/.pkg file queued during cold startup via OS file association.
func (a *App) ConsumePendingFiles() *DroppedFilesEventDTO {
	a.pendingFilesMu.Lock()
	a.frontendReady = true
	evt := a.pendingFiles
	a.pendingFiles = nil
	a.pendingFilesMu.Unlock()
	return evt
}

func (a *App) isChineseTrayUI() bool {
	a.mu.Lock()
	loc := a.uiLocale
	lang := a.settings.Language
	a.mu.Unlock()

	if loc != "" {
		return strings.HasPrefix(strings.ToLower(loc), "zh")
	}
	if lang == "en" {
		return false
	}
	if lang == "zh-CN" {
		return true
	}
	envLang := strings.ToLower(os.Getenv("LANG") + " " + os.Getenv("LC_ALL"))
	if strings.Contains(envLang, "en_") {
		return false
	}
	return true
}

func (a *App) syncTrayState(enabled bool) {
	a.mu.Lock()
	wailsApp := a.wailsApp
	existing := a.tray
	iconBytes := a.trayIcon
	if !enabled {
		a.tray = nil
	}
	a.mu.Unlock()

	if !enabled {
		if existing != nil {
			existing.Destroy()
		}
		return
	}

	if wailsApp == nil || existing != nil {
		return
	}

	tray := wailsApp.SystemTray.New()
	if len(iconBytes) > 0 {
		tray.SetIcon(iconBytes)
	}
	tray.SetTooltip("ipaVault")
	tray.OnClick(func() {
		a.ShowMainWindow()
	})
	tray.OnDoubleClick(func() {
		a.ShowMainWindow()
	})

	a.mu.Lock()
	a.tray = tray
	a.mu.Unlock()

	a.refreshTrayMenu()
	a.refreshTrayTooltip()
}

func (a *App) refreshTrayMenu() {
	a.mu.Lock()
	wailsApp := a.wailsApp
	tray := a.tray
	a.mu.Unlock()
	if wailsApp == nil || tray == nil {
		return
	}

	zh := a.isChineseTrayUI()
	openLabel := "Open ipaVault"
	downloadsLabel := "Downloads"
	devicesLabel := "Apple Devices"
	quitLabel := "Quit ipaVault"
	if zh {
		openLabel = "打开 ipaVault"
		downloadsLabel = "下载管理"
		devicesLabel = "设备安装"
		quitLabel = "退出 ipaVault"
	}

	menu := wailsApp.NewMenu()
	menu.Add(openLabel).OnClick(func(_ *application.Context) {
		a.ShowMainWindow()
	})
	menu.Add(downloadsLabel).OnClick(func(_ *application.Context) {
		a.ShowMainWindow()
		a.emitMenuAction("nav-downloads")
	})
	menu.Add(devicesLabel).OnClick(func(_ *application.Context) {
		a.ShowMainWindow()
		a.emitMenuAction("nav-devices")
	})
	menu.AddSeparator()
	menu.Add(quitLabel).OnClick(func(_ *application.Context) {
		a.QuitApp()
	})

	tray.SetMenu(menu)
}

func (a *App) activeDownloadCount() int {
	a.downloadsMu.RLock()
	defer a.downloadsMu.RUnlock()
	count := 0
	for _, task := range a.downloads {
		if task.Status == "queued" || task.Status == "acquiring-license" || task.Status == "downloading" {
			count++
		}
	}
	return count
}

func (a *App) refreshTrayTooltip() {
	a.mu.Lock()
	tray := a.tray
	a.mu.Unlock()
	if tray == nil {
		return
	}

	active := a.activeDownloadCount()
	if active <= 0 {
		tray.SetTooltip("ipaVault")
		return
	}
	if a.isChineseTrayUI() {
		tray.SetTooltip(fmt.Sprintf("ipaVault — 正在后台下载 (%d)", active))
	} else {
		tray.SetTooltip(fmt.Sprintf("ipaVault — Downloading (%d)", active))
	}
}
