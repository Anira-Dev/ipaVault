package main

import (
	"embed"
	"log"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	goSoftMemoryLimitBytes = 160 << 20
	leanWebView2Args       = "--disable-background-networking --disable-component-update --disable-extensions --disable-sync --disable-default-apps --disable-features=Translate,OptimizationHints,MediaRouter --js-flags=--max-old-space-size=128"
)

func configureLeanWebView2Args() {
	if runtime.GOOS != "windows" {
		return
	}
	existing := strings.TrimSpace(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"))
	if existing == "" {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", leanWebView2Args)
		return
	}
	if !strings.Contains(existing, "--disable-background-networking") {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", existing+" "+leanWebView2Args)
	}
}

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.png
var appIconPNG []byte

//go:embed build/windows/icon.ico
var appIconICO []byte

func iconProxyMiddleware(iconHandler http.Handler) application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/_icon" {
				iconHandler.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type appMenuLabels struct {
	file                string
	findApp             string
	openDownloadsFolder string
	settings            string
	view                string
	search              string
	purchases           string
	bookmarks           string
	downloads           string
	devices             string
	logs                string
	toggleSidebar       string
	refresh             string
	account             string
	signIn              string
	refreshAccount      string
}

func appMenuCopy(isChinese bool) appMenuLabels {
	if isChinese {
		return appMenuLabels{
			file:                "文件",
			findApp:             "查找应用…",
			openDownloadsFolder: "打开下载文件夹",
			settings:            "设置…",
			view:                "显示",
			search:              "搜索",
			purchases:           "已购项目",
			bookmarks:           "版本书签",
			downloads:           "下载",
			devices:             "设备",
			logs:                "日志",
			toggleSidebar:       "切换侧边栏",
			refresh:             "刷新",
			account:             "账户",
			signIn:              "登录…",
			refreshAccount:      "刷新账户信息",
		}
	}
	return appMenuLabels{
		file:                "File",
		findApp:             "Find App…",
		openDownloadsFolder: "Open Downloads Folder",
		settings:            "Settings…",
		view:                "View",
		search:              "Search",
		purchases:           "Purchases",
		bookmarks:           "Bookmarks",
		downloads:           "Downloads",
		devices:             "Devices",
		logs:                "Logs",
		toggleSidebar:       "Toggle Sidebar",
		refresh:             "Refresh",
		account:             "Account",
		signIn:              "Sign In…",
		refreshAccount:      "Refresh Account Info",
	}
}

func buildAppMenu(wailsApp *application.App, app *App) *application.Menu {
	appMenu := wailsApp.NewMenu()
	labels := appMenuCopy(app.isChineseTrayUI())
	showLogs := app.GetSettings().ShowLogs

	if runtime.GOOS == "darwin" {
		appMenu.AddRole(application.AppMenu)
	}

	fileMenu := appMenu.AddSubmenu(labels.file)
	fileMenu.Add(labels.findApp).SetAccelerator("CmdOrCtrl+k").OnClick(func(_ *application.Context) {
		app.emitMenuAction("focus-search")
	})
	fileMenu.Add(labels.openDownloadsFolder).SetAccelerator("CmdOrCtrl+Shift+o").OnClick(func(_ *application.Context) {
		_ = app.OpenDownloadsFolder()
	})
	fileMenu.AddSeparator()
	fileMenu.Add(labels.settings).SetAccelerator("CmdOrCtrl+,").OnClick(func(_ *application.Context) {
		app.emitMenuAction("open-settings")
	})

	if runtime.GOOS == "darwin" {
		appMenu.AddRole(application.EditMenu)
	}

	viewMenu := appMenu.AddSubmenu(labels.view)
	viewMenu.Add(labels.search).SetAccelerator("CmdOrCtrl+1").OnClick(func(_ *application.Context) {
		app.emitMenuAction("nav-search")
	})
	viewMenu.Add(labels.purchases).SetAccelerator("CmdOrCtrl+2").OnClick(func(_ *application.Context) {
		app.emitMenuAction("nav-purchases")
	})
	viewMenu.Add(labels.bookmarks).SetAccelerator("CmdOrCtrl+3").OnClick(func(_ *application.Context) {
		app.emitMenuAction("nav-bookmarks")
	})
	viewMenu.Add(labels.downloads).SetAccelerator("CmdOrCtrl+4").OnClick(func(_ *application.Context) {
		app.emitMenuAction("nav-downloads")
	})
	viewMenu.Add(labels.devices).SetAccelerator("CmdOrCtrl+5").OnClick(func(_ *application.Context) {
		app.emitMenuAction("nav-devices")
	})
	if showLogs {
		viewMenu.Add(labels.logs).SetAccelerator("CmdOrCtrl+6").OnClick(func(_ *application.Context) {
			app.emitMenuAction("nav-logs")
		})
	}
	viewMenu.AddSeparator()
	viewMenu.Add(labels.toggleSidebar).SetAccelerator("CmdOrCtrl+Shift+s").OnClick(func(_ *application.Context) {
		app.emitMenuAction("toggle-sidebar")
	})
	viewMenu.Add(labels.refresh).SetAccelerator("CmdOrCtrl+r").OnClick(func(_ *application.Context) {
		app.emitMenuAction("refresh")
	})

	accountMenu := appMenu.AddSubmenu(labels.account)
	accountMenu.Add(labels.signIn).OnClick(func(_ *application.Context) {
		app.emitMenuAction("open-signin")
	})
	accountMenu.Add(labels.refreshAccount).OnClick(func(_ *application.Context) {
		app.emitMenuAction("refresh-account")
	})

	if runtime.GOOS == "darwin" {
		appMenu.AddRole(application.WindowMenu)
	}

	return appMenu
}

func (a *App) refreshAppMenu() {
	if runtime.GOOS == "windows" {
		return
	}
	a.mu.Lock()
	wailsApp := a.wailsApp
	a.mu.Unlock()
	if wailsApp == nil {
		return
	}
	wailsApp.Menu.Set(buildAppMenu(wailsApp, a))
}

func main() {
	waitForParentExitIfRequested(os.Args[1:])

	// Soft memory limit guides Go GC to promptly return freed pages to the OS
	// after large .ipa downloads/inspections without risking OOM crashes.
	debug.SetMemoryLimit(goSoftMemoryLimitBytes)

	if !ensureWebView2Runtime() {
		os.Exit(1)
	}
	configureLeanWebView2Args()

	app := NewApp()
	isWin := runtime.GOOS == "windows"
	iconHandler := newIconHandler()
	iconHandler.onLog = app.addLog
	app.iconHandler = iconHandler

	appIcon := appIconPNG
	if isWin && len(appIconICO) > 0 {
		appIcon = appIconICO
	}

	wailsApp := application.New(application.Options{
		Name:             "ipaVault",
		Description:      "Native App Store package vault for iOS, iPadOS, macOS, tvOS, watchOS, and visionOS.",
		Icon:             appIcon,
		FileAssociations: []string{".ipa"},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.aniradev.ipavault",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				app.handleSecondInstance(data.Args)
			},
		},
		Services: []application.Service{
			application.NewService(app),
		},
		Assets: application.AssetOptions{
			Handler:        application.AssetFileServerFS(assets),
			Middleware:     iconProxyMiddleware(iconHandler),
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		OnShutdown: app.shutdown,
	})

	if !isWin {
		wailsApp.Menu.Set(buildAppMenu(wailsApp, app))
	}

	// Option A memory optimization: in default Solid mode, skip DWM Acrylic /
	// translucent window compositing entirely to save GPU & compositor memory.
	initialGlass := app.GetSettings().GlassMode
	bgType := application.BackgroundTypeTranslucent
	bgColor := application.NewRGBA(242, 242, 247, 0)
	macBackdrop := application.MacBackdropTranslucent
	winBackdrop := application.Acrylic
	if initialGlass == GlassModeSolid {
		bgType = application.BackgroundTypeSolid
		bgColor = application.NewRGBA(242, 242, 247, 255)
		macBackdrop = application.MacBackdropNormal
		winBackdrop = application.None
		app.windowBackdropMode = "solid"
	} else {
		app.windowBackdropMode = "translucent"
	}

	mainWindow := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:               "main",
		Title:              "ipaVault",
		Width:              1140,
		Height:             760,
		MinWidth:           760,
		MinHeight:          540,
		Frameless:          isWin,
		EnableFileDrop:     true,
		ZoomControlEnabled: false,
		BackgroundType:     bgType,
		BackgroundColour:   bgColor,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
			Backdrop: macBackdrop,
		},
		Windows: application.WindowsWindow{
			BackdropType:        winBackdrop,
			Theme:               application.SystemDefault,
			DisableMenu:         true,
			EnableSwipeGestures: false,
		},
	})

	app.attachWails(wailsApp, mainWindow, appIcon)
	if app.GetSettings().CloseToTray {
		app.syncTrayState(true)
	}

	// Minimize to system tray on window close when CloseToTray is enabled.
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !app.quitting.Load() && app.GetSettings().CloseToTray {
			e.Cancel()
			mainWindow.Hide()
			app.addLog("info", "system", "Minimized to system tray", "Background downloads continue running")
			app.releaseMemoryForBackgroundAsync("tray-hide")
			return
		}
		e.Cancel()
		app.quitting.Store(true)
		go wailsApp.Quit()
	})

	// Release idle memory when the window is minimised (via titlebar, taskbar, or OS shortcut).
	mainWindow.OnWindowEvent(events.Common.WindowMinimise, func(_ *application.WindowEvent) {
		app.releaseMemoryForBackgroundAsync("window-minimise")
	})

	// Native OS file drop handler (.ipa -> InstallSheet, .pkg -> Package Inspector).
	mainWindow.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		if ctx := e.Context(); ctx != nil {
			app.handleDroppedFiles(ctx.DroppedFiles())
		}
	})

	// OS file association open handler (macOS Finder / Windows Explorer / Linux desktop).
	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		if ctx := e.Context(); ctx != nil {
			if files := ctx.OpenedFiles(); len(files) > 0 {
				app.handleOpenedFiles(files)
			} else if fn := ctx.Filename(); fn != "" {
				app.handleOpenedFiles([]string{fn})
			}
		}
	})

	app.startup()

	// Capture any .ipa/.pkg file passed on command line during cold launch (Windows/Linux).
	if len(os.Args) > 1 {
		app.handleOpenedFiles(os.Args[1:])
	}

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
