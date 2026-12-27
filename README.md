<p align="center">
  <img src="./gui/build/appicon.png" width="108" height="108" alt="ipatool-gui icon" />
</p>

<h1 align="center">ipatool-gui</h1>

<p align="center">
  A lightweight, native cross-platform desktop GUI for <a href="https://github.com/majd/ipatool"><code>ipatool</code></a>, built with <strong>Wails v2 (Go) + Vue 3</strong> and designed following <strong>Apple Human Interface Guidelines (Liquid Glass)</strong>.
</p>

<p align="center">
  <a href="https://github.com/Anira-Dev/ipatool-gui/releases"><img src="https://img.shields.io/github/v/release/Anira-Dev/ipatool-gui?label=Release" alt="Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-orange.svg" alt="License: MITNC-1.0" /></a>
  <img src="https://img.shields.io/badge/Stack-Wails%20v2%20%2B%20Vue%203-007aff" alt="Wails v2 + Vue 3" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-34c759" alt="Platforms" />
</p>

---

## Screenshots / 界面预览

<p align="center">
  <img src="./docs/screenshots/01-purchases.jpg" alt="Purchased Apps Library & Privacy Mode" width="100%" />
</p>

| App Details & Version History | App Store Search & History |
| :---: | :---: |
| <img src="./docs/screenshots/02-app-detail.jpg" alt="App Details & Version History" /> | <img src="./docs/screenshots/03-search.jpg" alt="App Store Search & Search History" /> |
| **Version Bookmarks (`养老版` Tags & Export)** | **Downloads & Local IPA/PKG Manager** |
| <img src="./docs/screenshots/04-bookmarks.jpg" alt="Version Bookmarks" /> | <img src="./docs/screenshots/05-downloads.jpg" alt="Downloads & Local Packages" /> |
| **Apple Devices (Native USB Install)** | **Settings (i18n, Concurrency & Privacy Mode)** |
| <img src="./docs/screenshots/06-devices.jpg" alt="Apple Devices" /> | <img src="./docs/screenshots/07-settings.jpg" alt="Settings" /> |

---

## Features / 核心特性

- **Apple HIG + Liquid Glass Desktop UI**：
  - Built on **Wails v2 + Vue 3 + TypeScript** (no Electron bloat — reuses OS native WKWebView / WebView2 / WebKitGTK).
  - Frameless integrated window chrome on Windows 11 (Mica) and native `TitleBarHiddenInset` vibrancy on macOS; automatic system Light/Dark Mode with WCAG AA (≥ 4.5:1) verified semantic colors.
  - Pixel-accurate transparent icon border trimming for crisp, uniform macOS & iOS App Store artwork.
  - Full **i18n** support (Follow System / 简体中文 / English).
- **Multi-Apple ID Account Switcher & Privacy Mode**：
  - Save and switch between multiple Apple Accounts across regions (CN / US / JP / etc.) with isolated cookies and system keychains, full 2FA support.
  - Optional **Privacy Mode** displays only the account's country/region badge (e.g. `US`, `CN`) in the sidebar and Purchases header, hiding name and email.
- **Full-Platform App Store Search, Purchases & Delisted Apps**：
  - Search across **iOS, iPadOS, macOS, tvOS, watchOS, and visionOS** with persistent search history.
  - **Instant full-library Purchases search** across all owned apps by name, Bundle ID, or App ID.
  - **Direct ID Download** to inspect or download delisted purchased apps by numeric App ID.
  - **Batch List Download** (`AppID`, `BundleID`, or `ID@ExternalVersionID`) with configurable download concurrency (1–5).
- **Historical Versions & Version Bookmarks**：
  - Automatically resolve display version numbers & release dates in App Details (toggleable in Settings, ON by default).
  - Save favorite historical versions (e.g. `养老版` / `Classic`) as **Version Bookmarks** with custom tags & notes, 1-click download all, and JSON import/export.
- **Native Apple Device Installation & Update Blocking**：
  - Connect iPhone / iPad over USB (`usbmuxd` + AFC + `com.apple.mobile.installation_proxy`) to install App Store-signed `.ipa` packages natively — no jailbreak or developer mode required.
  - Supports future **App Store updates** by default, or toggle **Block App Store Updates** (strips `iTunesMetadata.plist` cleanly without breaking the App Store signature).
- **Local Package Manager & Redacted Diagnostic Logs**：
  - Automatically scans your download folder for `.ipa` and `.pkg` packages with metadata & artwork, App Store display filenames, and optional Apple Account ID suffix.
  - Real-time activity logs for sign-in, downloads, and device installations with automatic PII/credential redaction on write and export.

---

## Download / 安装使用

Grab the latest standalone binary from [**GitHub Releases**](https://github.com/Anira-Dev/ipatool-gui/releases) — no Go, Node.js, or external runtime required for end users:

- **Windows**: `ipatool-gui-windows-amd64.zip` (requires Windows 10/11 built-in WebView2; for USB device installation, install Apple Devices or iTunes drivers)
- **macOS**: `ipatool-gui-macos-arm64.zip` / `ipatool-gui-macos-amd64.zip`
- **Linux**: `ipatool-gui-linux-amd64.tar.gz` (requires GTK3 & WebKit2GTK)

---

## Building from Source / 本地编译

### Prerequisites
- **Go 1.26+**
- **Node.js 20+**

### 1. Build the Vue 3 Frontend
```bash
cd gui/frontend
npm ci
npm run typecheck
npm run build
```

### 2. Build the Standalone Desktop Binary
**Windows (PowerShell):**
```powershell
cd gui
go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o build/bin/ipatool-gui.exe .
```

**macOS / Linux:**
```bash
cd gui
go build -tags "desktop,production" -ldflags "-w -s" -o build/bin/ipatool-gui .
```

### Automated Releases (GitHub Actions)
Push a tag matching `gui-v*` (e.g. `git tag gui-v1.0.0 && git push origin gui-v1.0.0`) or run **Build & Release GUI (Wails v2 + Vue 3)** manually via `workflow_dispatch` to automatically build and publish macOS (`arm64` / `amd64`), Windows (`amd64`), and Linux (`amd64`) binaries.

---

## CLI Usage (`ipatool`)

This repository preserves the full upstream [`majd/ipatool`](https://github.com/majd/ipatool) Go core & CLI in the repository root.

```bash
go build -o ipatool .
./ipatool --help
```

## License

This project and its desktop GUI (`gui/`) are licensed under the [**MIT + NO CLAUDE License (MITNC-1.0)**](./LICENSE) (`SPDX-License-Identifier: LicenseRef-MITNC-1.0`).

Upstream [`majd/ipatool`](https://github.com/majd/ipatool) core files retain their original MIT License copyright and permission notice in [LICENSE-MIT-UPSTREAM](./LICENSE-MIT-UPSTREAM).
