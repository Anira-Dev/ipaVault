<p align="center">
  <img src="./gui/build/appicon.png" width="108" height="108" alt="ipaVault icon" />
</p>

<h1 align="center">ipaVault</h1>

<p align="center">
  A lightweight, native cross-platform Apple app archive & desktop GUI for <a href="https://github.com/majd/ipatool"><code>ipatool</code></a>, built with <strong>Wails v3 (Go) + Vue 3</strong> and designed following <strong>Apple Human Interface Guidelines (HIG)</strong>.
</p>

<p align="center">
  <a href="https://github.com/Anira-Dev/ipaVault/releases"><img src="https://img.shields.io/github/v/release/Anira-Dev/ipaVault?label=Release" alt="Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-orange.svg" alt="License: MITNC-1.0" /></a>
  <img src="https://img.shields.io/badge/Stack-Wails%20v3%20%2B%20Vue%203-007aff" alt="Wails v3 + Vue 3" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-34c759" alt="Platforms" />
</p>

<p align="center">
  <a href="./README.md">简体中文</a> · <strong>English</strong>
</p>

> [!NOTE]
> **Maintenance & Platform Notice:** I am currently a student preparing for exams, so this project may only receive infrequent updates or become unmaintained in the future. Additionally, **only the Windows build has been tested** — the macOS and Linux builds are built via CI and have not been tested on real hardware. Feel free to open an issue if you run into problems, though fixes are not guaranteed. If you are looking for a more actively maintained project, please consider upstream [`majd/ipatool`](https://github.com/majd/ipatool) or other active community projects such as [**iPadn**](https://github.com/mengangs/ipadn) *(highly recommended)*, [`pdx15/ipatool-webGUI`](https://github.com/pdx15/ipatool-webGUI), and [`a23bc/ipatool-gui`](https://github.com/a23bc/ipatool-gui).

---

## Screenshots

<p align="center">
  <img src="./docs/screenshots/01-purchases.jpg" alt="Purchased Apps Library & Privacy Mode" width="100%" />
</p>

| App Details & Version History | App Store Search & History |
| :---: | :---: |
| <img src="./docs/screenshots/02-app-detail.jpg" alt="App Details & Version History" /> | <img src="./docs/screenshots/03-search.jpg" alt="App Store Search & Search History" /> |
| **Version Bookmarks (Multi-Select Tags & Export)** | **Downloads & Local IPA/PKG Manager** |
| <img src="./docs/screenshots/04-bookmarks.jpg" alt="Version Bookmarks" /> | <img src="./docs/screenshots/05-downloads.jpg" alt="Downloads & Local Packages" /> |
| **Apple Devices (Native USB Install)** | **Settings (i18n, Sources, Backup & Privacy Mode)** |
| <img src="./docs/screenshots/06-devices.jpg" alt="Apple Devices" /> | <img src="./docs/screenshots/07-settings.jpg" alt="Settings" /> |

---

## Features

- **Apple HIG Desktop UI**
  - Powered by **Wails v3 + Vue 3 + TypeScript**, using the OS native WebView (`WKWebView` / `WebView2` / `WebKitGTK`) for a lightweight, low-memory standalone binary.
  - Optional **System Tray background downloads** (off by default, toggleable in Settings; when enabled, minimizes to tray on close, shows active background downloads on hover, click to restore, right-click menu to open Downloads/Devices or quit) and **native `.ipa` / `.pkg` drag-and-drop** directly onto the window to install to your Apple device or inspect package metadata.
  - Frameless integrated window chrome on Windows 11 (Mica) and native `TitleBarHiddenInset` vibrancy on macOS; automatic system Light/Dark Mode with WCAG AA (≥ 4.5:1) verified semantic colors.
  - Pixel-accurate transparent border trimming for crisp, uniformly aligned macOS and iOS App Store icons.
  - Built-in **i18n** (Follow System, Simplified Chinese, English).
- **Multi-Apple ID Account Switcher & Privacy Mode**
  - Save and switch between multiple Apple Accounts across regions (`CN` / `US` / `JP` / etc.) with isolated cookies and system keychains, plus full 2FA support.
  - Optional **Privacy Mode** shows only the account's country/region code (e.g. `US`, `CN`) in the sidebar and Purchases header, hiding name and email.
- **Full-Platform Search, Purchases & Delisted Apps**
  - Search across **iOS, iPadOS, macOS, tvOS, watchOS, and visionOS** with storefront-accurate pricing/currency, direct **App Store URL / numeric App ID** paste-to-open in the search bar, and persistent search history.
  - **Instant full-library Purchases search** across all owned apps by name, Bundle ID, or numeric App ID.
  - **Direct ID Download** to inspect or download delisted purchased apps by numeric App ID, with clear region-availability notices and 1-click account switching when an app is not listed in the active storefront.
  - **Batch List Download** (`AppID`, `BundleID`, or `ID@ExternalVersionID`) with automatic display-name resolution and configurable download concurrency (1–5).
- **Multi-Source Historical Versions, Real Per-Version Icons & Sanitized Backup**
  - Automatically resolves display version numbers, release dates, **exact package sizes**, and **real per-version IPA icons** (low-bandwidth partial-zip fetch with pure-Go Apple `CgBI`/`iDOT` decoding so you can avoid promotional holiday icons).
  - **Multi-source version history fallback, per-app switcher & custom priority**: queries Apple's official API first by default and automatically falls back to third-party archives (`Bilin` / `Timbrd` / `Agzy` / `iosdump`) on failure or unpurchased apps — switch sources per app right inside App Details, or reorder, toggle, extend, and test them in Settings.
  - Save favorite historical versions as **Version Bookmarks** with multi-select tags, notes, 1-click Download All, plus **1-click Settings & Bookmarks Backup/Restore** in Settings (strictly excludes Apple Account IDs, emails, and credentials).
- **Native Apple Device Installation & Update Blocking**
  - Connect an iPhone or iPad over USB (`usbmuxd` + AFC + `com.apple.mobile.installation_proxy`) to install App Store-signed `.ipa` packages natively — no jailbreak or developer mode required.
  - Preserves `iTunesMetadata.plist` by default for future **App Store updates**, or enable **Block App Store Updates** to strip it cleanly without breaking the App Store signature.
- **Local Package Inspector & Redacted Diagnostic Logs**
  - Automatically scans your download folder (defaulting to the OS system Downloads folder) for `.ipa` and `.pkg` files with **Group by App** collapsible cards, embedded artwork & metadata, App Store display filenames, optional **Save No-Update IPA on Download**, optional Apple Account ID suffix, **Direct / System Proxy / Custom Proxy** selector with 1-click testing, and **in-app update checks with 1-click Windows auto-update**.
  - Click any local package to open the **Package Details Inspector**: view bundle version, build number, external version ID, supported devices (`UIDeviceFamily`), minimum OS, build SDK, Xcode version, FairPlay DRM & App Store update status, plus a searchable **Archive Contents Browser**.
  - Real-time activity logs for sign-in, downloads, and device installations with automatic PII/credential redaction on write and export.

---

## Installation

Download the latest standalone binary from [**GitHub Releases**](https://github.com/Anira-Dev/ipaVault/releases) — no Go, Node.js, or external runtime required:

- **Windows**: `ipaVault-setup-windows-amd64.exe` (NSIS installer, recommended) or `ipaVault-windows-amd64.zip` (portable; uses Windows 10/11 built-in WebView2; install Apple Devices or iTunes drivers for USB device installation)
- **macOS (Untested)**: `ipaVault-macos-arm64.dmg` / `ipaVault-macos-amd64.dmg` (drag-to-Applications DMG) or `.zip`
- **Linux (Untested)**: `ipaVault-linux-amd64.tar.gz` (requires GTK3 & WebKit2GTK)

---

## Building from Source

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
go build -tags "production" -ldflags "-w -s -H windowsgui" -o build/bin/ipaVault.exe .
```

**macOS / Linux:**
```bash
cd gui
# macOS
go build -tags "production" -ldflags "-w -s" -o build/bin/ipaVault .
# Linux (GTK3 + WebKitGTK 4.1)
go build -tags "production,gtk3" -ldflags "-w -s" -o build/bin/ipaVault .
```

### Automated Releases (GitHub Actions)
Push a tag matching `gui-v*` (e.g. `git tag gui-v1.2.0 && git push origin gui-v1.2.0`) or trigger **Build & Release GUI (Wails v3 + Vue 3)** manually via `workflow_dispatch` to build and publish macOS (`arm64` / `amd64`), Windows (`amd64`), and Linux (`amd64`) packages automatically.

---

## CLI Usage (`ipatool`)

This repository preserves the full upstream [`majd/ipatool`](https://github.com/majd/ipatool) Go core and CLI in the repository root.

```bash
go build -o ipatool .
./ipatool --help
```

---

## Acknowledgments

This project would not be possible without these upstream open-source projects:

- [**majd/ipatool**](https://github.com/majd/ipatool) — The upstream Go core that powers App Store authentication, search, purchase history, version lookup, and native `.ipa` / macOS `.pkg` decryption and downloads.
- [**danielpaulus/go-ios**](https://github.com/danielpaulus/go-ios) — Pure-Go `usbmuxd` / AFC / `installation_proxy` implementation enabling cross-platform USB installation on Apple devices.
- [**wailsapp/wails**](https://github.com/wailsapp/wails) — Lightweight Go + Web frontend desktop application framework.
- [**dickwu/apple-design-skill**](https://github.com/dickwu/apple-design-skill) — Apple Human Interface Guidelines design reference and WCAG contrast verification tooling.

---

## License

This project and its desktop GUI (`gui/`) are licensed under the [**MIT + NO CLAUDE License (MITNC-1.0)**](./LICENSE) (`SPDX-License-Identifier: LicenseRef-MITNC-1.0`).

Upstream [`majd/ipatool`](https://github.com/majd/ipatool) core files retain their original MIT License copyright and permission notice in [LICENSE-MIT-UPSTREAM](./LICENSE-MIT-UPSTREAM).
