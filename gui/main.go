package main

import (
	"context"
	"embed"
	"log"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func buildAppMenu(app *App) *menu.Menu {
	appMenu := menu.NewMenu()

	if runtime.GOOS == "darwin" {
		appMenu.Append(menu.AppMenu())
	}

	fileMenu := appMenu.AddSubmenu("File")
	fileMenu.AddText("Find App…", keys.CmdOrCtrl("k"), func(_ *menu.CallbackData) {
		app.emitMenuAction("focus-search")
	})
	fileMenu.AddText("Open Downloads Folder", keys.Combo("o", keys.CmdOrCtrlKey, keys.ShiftKey), func(_ *menu.CallbackData) {
		_ = app.OpenDownloadsFolder()
	})
	fileMenu.AddSeparator()
	fileMenu.AddText("Settings…", keys.CmdOrCtrl(","), func(_ *menu.CallbackData) {
		app.emitMenuAction("open-settings")
	})

	if runtime.GOOS == "darwin" {
		appMenu.Append(menu.EditMenu())
	}

	viewMenu := appMenu.AddSubmenu("View")
	viewMenu.AddText("Search", keys.CmdOrCtrl("1"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-search")
	})
	viewMenu.AddText("Purchases", keys.CmdOrCtrl("2"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-purchases")
	})
	viewMenu.AddText("Bookmarks", keys.CmdOrCtrl("3"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-bookmarks")
	})
	viewMenu.AddText("Downloads", keys.CmdOrCtrl("4"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-downloads")
	})
	viewMenu.AddText("Devices", keys.CmdOrCtrl("5"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-devices")
	})
	viewMenu.AddText("Logs", keys.CmdOrCtrl("6"), func(_ *menu.CallbackData) {
		app.emitMenuAction("nav-logs")
	})
	viewMenu.AddSeparator()
	viewMenu.AddText("Toggle Sidebar", keys.Combo("s", keys.CmdOrCtrlKey, keys.ShiftKey), func(_ *menu.CallbackData) {
		app.emitMenuAction("toggle-sidebar")
	})
	viewMenu.AddText("Refresh", keys.CmdOrCtrl("r"), func(_ *menu.CallbackData) {
		app.emitMenuAction("refresh")
	})

	accountMenu := appMenu.AddSubmenu("Account")
	accountMenu.AddText("Sign In…", nil, func(_ *menu.CallbackData) {
		app.emitMenuAction("open-signin")
	})
	accountMenu.AddText("Refresh Account Info", nil, func(_ *menu.CallbackData) {
		app.emitMenuAction("refresh-account")
	})

	if runtime.GOOS == "darwin" {
		appMenu.Append(menu.WindowMenu())
	}

	return appMenu
}

func main() {
	app := NewApp()
	isWin := runtime.GOOS == "windows"

	var appMenu *menu.Menu
	if !isWin {
		appMenu = buildAppMenu(app)
	}

	err := wails.Run(&options.App{
		Title:            "ipaVault",
		Width:            1140,
		Height:           760,
		MinWidth:         760,
		MinHeight:        540,
		Frameless:        isWin,
		BackgroundColour: &options.RGBA{R: 242, G: 242, B: 247, A: 0},
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newIconHandler(),
		},
		Menu:      appMenu,
		OnStartup: app.startup,
		OnShutdown: func(_ context.Context) {
			app.shutdown()
		},
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			Appearance:           mac.DefaultAppearance,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			About: &mac.AboutInfo{
				Title:   "ipaVault",
				Message: "Native App Store package vault for iOS, iPadOS, macOS, tvOS, watchOS, and visionOS.",
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			DisablePinchZoom:     true,
			BackdropType:         windows.Mica,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
