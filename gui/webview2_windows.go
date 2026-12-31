//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	webview2DownloadURLZH = "https://developer.microsoft.com/zh-cn/microsoft-edge/webview2/"
	webview2DownloadURLEN = "https://developer.microsoft.com/en-us/microsoft-edge/webview2/"
)

var (
	modUser32               = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW         = modUser32.NewProc("MessageBoxW")
	modKernel32WebView      = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultUILng = modKernel32WebView.NewProc("GetUserDefaultUILanguage")

	// Official WebView2 Runtime & Microsoft Edge preview channel GUIDs
	// checked by Wails v3's embedded webviewloader.
	webview2ChannelGUIDs = []string{
		"{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}", // Evergreen WebView2 Runtime
		"{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}", // Microsoft Edge Beta
		"{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}", // Microsoft Edge Dev
		"{65C35B14-6C1D-4122-AC46-7148CC9D6497}", // Microsoft Edge Canary
	}
)

// ensureWebView2Runtime verifies that Microsoft Edge WebView2 Runtime is
// installed before Wails v3 initializes its window. On stripped Windows
// editions (such as Enterprise / LTSC) where WebView2 is absent, it displays
// a native Win32 dialog offering to open Microsoft's official download page
// instead of silently crashing on launch.
func ensureWebView2Runtime() bool {
	if hasWebView2Runtime() {
		return true
	}

	title, body, downloadURL := webview2PromptContent(isWindowsChineseUI())
	if showWebView2MissingDialog(title, body) {
		_ = openURIOnOS(downloadURL)
	}
	return false
}

func hasWebView2Runtime() bool {
	if envFolder := strings.TrimSpace(os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER")); envFolder != "" {
		if hasEmbeddedWebView2DLL(envFolder) {
			return true
		}
	}

	const baseKey = `Software\Microsoft\EdgeUpdate\ClientState\`
	roots := []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER}
	accessModes := []uint32{registry.READ | registry.WOW64_32KEY, registry.READ}

	for _, guid := range webview2ChannelGUIDs {
		subKey := baseKey + guid
		for _, root := range roots {
			for _, access := range accessModes {
				if checkWebView2RegistryKey(root, subKey, access) {
					return true
				}
			}
		}
	}
	return false
}

func checkWebView2RegistryKey(root registry.Key, subKey string, access uint32) bool {
	k, err := registry.OpenKey(root, subKey, access)
	if err != nil {
		return false
	}
	defer k.Close()

	ebFolder, _, err := k.GetStringValue("EBWebView")
	if err != nil || strings.TrimSpace(ebFolder) == "" {
		return false
	}
	return hasEmbeddedWebView2DLL(ebFolder)
}

func hasEmbeddedWebView2DLL(folder string) bool {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return false
	}
	if !filepath.IsAbs(folder) {
		exe, err := os.Executable()
		if err != nil {
			return false
		}
		folder = filepath.Join(filepath.Dir(exe), folder)
	}

	var arch string
	switch runtime.GOARCH {
	case "arm64":
		arch = "arm64"
	case "amd64":
		arch = "x64"
	case "386":
		arch = "x86"
	default:
		return false
	}

	dllPath := filepath.Join(folder, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
	info, err := os.Stat(dllPath)
	return err == nil && !info.IsDir()
}

func isWindowsChineseUI() bool {
	langID, _, _ := procGetUserDefaultUILng.Call()
	// LANG_CHINESE primary language ID is 0x04.
	return (langID & 0x3ff) == 0x04
}

func webview2PromptContent(isChinese bool) (title, body, downloadURL string) {
	if isChinese {
		return "ipaVault — 缺少 WebView2 运行时",
			"当前 Windows 系统（如企业版 / LTSC 或精简版系统）未安装 Microsoft Edge WebView2 运行时，ipaVault 无法正常启动。\n\n" +
				"安装微软官方 WebView2 运行时不会影响您的系统和数据，安装完成后直接重新打开 ipaVault 即可（无需重装系统）。\n\n" +
				"是否立即前往微软官网下载？",
			webview2DownloadURLZH
	}
	return "ipaVault — WebView2 Runtime Required",
		"Microsoft Edge WebView2 Runtime is not installed on this Windows system (common on Windows Enterprise / LTSC editions), so ipaVault cannot start.\n\n" +
			"Installing the official WebView2 Runtime is safe and will not affect your files or system. Reopen ipaVault after installation completes.\n\n" +
			"Open the official Microsoft download page now?",
		webview2DownloadURLEN
}

func showWebView2MissingDialog(title, body string) bool {
	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return false
	}
	bodyPtr, err := syscall.UTF16PtrFromString(body)
	if err != nil {
		return false
	}
	const (
		mbYesNo         = 0x00000004
		mbIconWarning   = 0x00000030
		mbSetForeground = 0x00010000
		mbTopMost       = 0x00040000
		idYes           = 6
	)
	ret, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(bodyPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		mbYesNo|mbIconWarning|mbSetForeground|mbTopMost,
	)
	return ret == idYes
}
