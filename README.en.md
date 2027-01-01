<p align="center">
  <img src="./gui/build/appicon.png" width="108" height="108" alt="ipaVault icon" />
</p>

<h1 align="center">ipaVault</h1>

<p align="center">
  A lightweight, native cross-platform Apple app archive & desktop GUI for <a href="https://github.com/majd/ipatool"><code>ipatool</code></a>, built with <strong>Wails v3 (Go) + Vue 3</strong> and designed following <strong>Apple Human Interface Guidelines (HIG)</strong>.
</p>

<p align="center">
  <a href="https://github.com/Anira-Dev/ipaVault/releases"><img src="https://img.shields.io/github/v/release/Anira-Dev/ipaVault?label=Release" alt="Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
  <img src="https://img.shields.io/badge/Stack-Wails%20v3%20%2B%20Vue%203-007aff" alt="Wails v3 + Vue 3" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-34c759" alt="Platforms" />
</p>

<p align="center">
  <a href="./README.md">简体中文</a> · <strong>English</strong>
</p>

---

## Screenshots

> Captured with *Settings → Appearance Material → Liquid Glass* (the app natively adapts to both Light & Dark Mode).

<p align="center">
  <img src="./docs/screenshots/04-bookmarks-light.jpg" alt="Version Bookmarks (Tags, Sizes & Batch Download)" width="100%" />
</p>

| Full-Platform App Store Search | Historical Versions Lookup (Sizes & Real Icons) |
| :---: | :---: |
| <img src="./docs/screenshots/01-search-light.jpg" alt="Full-Platform App Store Search" /> | <img src="./docs/screenshots/02-history-versions-light.jpg" alt="Historical Versions Lookup" /> |
| **Package Details (Liquid Glass Page Sheet)** | **High-Speed Downloads (Live Speed, ETA & Badge)** |
| <img src="./docs/screenshots/03-package-detail-light.jpg" alt="Package Details" /> | <img src="./docs/screenshots/05-downloads-light.jpg" alt="High-Speed Downloads" /> |
| **Native USB Device Install Sheet** | **Settings (Appearance Material, Proxy & Backup)** |
| <img src="./docs/screenshots/07-install-light.jpg" alt="Native USB Device Install" /> | <img src="./docs/screenshots/08-settings-light.jpg" alt="Settings" /> |

---

## Features

- **Apple HIG Desktop UI**
  - Powered by **Wails v3 + Vue 3 + TypeScript**, using the OS native WebView (`WKWebView` / `WebView2` / `WebKitGTK`) for a lightweight, low-memory standalone binary.
  - Optional **System Tray background downloads** (off by default, toggleable in Settings), **native `.ipa` / `.pkg` drag-and-drop** directly onto the window, and **`.ipa` file association** (registered automatically by the Windows NSIS installer and macOS `Info.plist`, with a no-admin 1-click toggle in Settings for Windows portable builds; double-clicking any `.ipa` opens Package Details in the single running ipaVault instance).
  - **3-mode Appearance Material (Solid default / Frosted / Advanced Liquid Glass)**: Combines Windows 11 native `Acrylic` backdrop with WebView2 curved-bezel SVG optical refraction (gracefully falling back to Gaussian frosted glass on macOS/Linux), floating inset sidebar, floating toolbar pills, Scroll Edge Effect, and Liquid Glass across all 8 modal sheets; adapts automatically to system Light/Dark Mode with WCAG AA (≥ 4.5:1) verified contrast.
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
- **Parallel Version History, Release Notes, Real Icons & Sanitized Backup**
  - Races 5 version sources in parallel with persistent disk caching to load display versions, release dates, **per-version App Store release notes**, **exact package sizes**, and **real per-version IPA icons** (low-bandwidth partial-zip fetch with pure-Go Apple `CgBI`/`iDOT` decoding), backed by conservative Apple ID throttling and rate-limit circuit breakers.
  - **Multi-source version history fallback, per-app switcher & custom priority**: queries Apple's official API first by default and automatically falls back to third-party archives (`Bilin` / `Timbrd` / `Agzy` / `iosdump`) on failure or unpurchased apps — switch sources per app right inside App Details, or reorder, toggle, extend, and test them in Settings.
  - Save favorite historical versions as **Version Bookmarks** with multi-select tags, notes, 1-click Download All, plus **1-click Settings & Bookmarks Backup/Restore** in Settings (strictly excludes Apple Account IDs, emails, and credentials).
- **Native Apple Device Installation (USB & iOS 27+ Wireless) & Lossless Update Blocking**
  - **iOS 27+ Wireless Pairing & USB-Free Remote Install (Verified on Windows & macOS)**: Pair and install `.ipa` packages over the same Wi-Fi network without a USB cable, admin privileges, virtual TUN drivers, or Apple Devices drivers — uses local mDNS discovery, 6-digit PIN pairing, and a userspace TLS-PSK encrypted tunnel to `AFC` and `installation_proxy` (~23–25 MB/s over Wi-Fi, auto-closes after 2 minutes idle), while preserving USB (`usbmuxd`) support and preferring USB automatically when both are connected (tip: temporarily disable VPN / TUN / LAN proxies on both your computer and iPhone during pairing).
  - Installs or `Upgrade`s App Store-signed `.ipa` packages natively with human-readable Apple model names (e.g. `iPhone 17`), plus a 1-click Microsoft Store shortcut for Apple Devices drivers on Windows.
  - Populates complete Apple purchaser metadata (including `AltDSID` and Family Sharing fields) so iOS **Offload App → Reinstall App** works natively; enabling **Block App Store Updates** keeps the full purchase record intact and only raises the external version ID without breaking the App Store signature or Offload → Reinstall.
- **Local Package Inspector & Redacted Diagnostic Logs**
  - Automatically scans your download folder (defaulting to the OS system Downloads folder) for `.ipa` and `.pkg` files with **Group by App** collapsible cards, embedded artwork & metadata, App Store display filenames, optional **Save No-Update IPA on Download**, optional Apple Account ID suffix, **Direct / System Proxy / Custom Proxy** selector with 1-click testing, and **in-app update checks with 1-click Windows auto-update**.
  - Click any local package to open the **Package Details Inspector**: view bundle version, build number, external version ID, supported devices (`UIDeviceFamily`), minimum OS, build SDK, Xcode version, FairPlay DRM & App Store update status, plus a searchable **Archive Contents Browser**.
  - Real-time activity logs for sign-in, downloads, and device installations with automatic PII/credential redaction on write and export.

---

## Installation

Download the latest standalone binary from [**GitHub Releases**](https://github.com/Anira-Dev/ipaVault/releases) — no Go, Node.js, or external runtime required:

- **Windows**: `ipaVault-setup-windows-amd64.exe` (NSIS installer, recommended) or `ipaVault-windows-amd64.zip` (portable; uses Windows 10/11 built-in WebView2; install Apple Devices or iTunes drivers for USB device installation)
- **macOS**: `ipaVault-macos-arm64.dmg` (Apple Silicon, community verified) or `ipaVault-macos-amd64.dmg` (Intel). Builds are ad-hoc signed and not notarized, so browser downloads carry the macOS quarantine flag; if macOS reports the app "is damaged and can't be opened", run `xattr -dr com.apple.quarantine ~/Downloads/ipaVault-macos-*.dmg` before mounting, and run `xattr -dr com.apple.quarantine /Applications/ipaVault.app` after dragging to Applications if still blocked (for wireless pairing, allow ipaVault under *System Settings → Privacy & Security → Local Network* and temporarily disable VPN / LAN proxy on both your Mac and iPhone)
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

## Changelog

### `v2.1.4` (2027-01-01) — Native macOS Localization & Bonjour Wireless Pairing Diagnostics
- **Complete Native macOS Localization**:
  - Added `CFBundleLocalizations` (`zh_CN`, `zh-Hans`, `en`), `CFBundleAllowMixedLocalizations`, and `plutil -lint`–verified `zh-Hans.lproj` / `en.lproj` `InfoPlist.strings` (including localized `NSLocalNetworkUsageDescription`) to macOS `.app` bundles so AppKit/WKWebView context menus, Edit/Window system menus, and Open/Save panels render natively in Simplified Chinese or English;
  - Localized the native macOS/Linux top menu bar (`File / View / Account`) with live language hot-switching (and synced the `Logs` menu item with the global `ShowLogs` toggle), plus all 6 native file open/save dialog titles.
- **macOS Wireless Pairing Bonjour Callback & Diagnostics**:
  - Wired a `DNSServiceRegisterReply` CGo callback with a `poll` + `DNSServiceProcessResult` pump in `wireless_mdns_darwin.go` so asynchronous macOS 15+ Local Network Privacy denials (`kDNSServiceErr_PolicyDenied -65570` / `kDNSServiceErr_NoAuth -65555`) fail fast with actionable System Settings guidance instead of hanging silently;
  - Logs confirmed `mDNSResponder` registrations along with active interface/IP summaries and strips trailing `.local` suffixes from macOS host display names.
- **CodeQL Security Hardening**: Added upper-bound validation for CDTunnel handshake payloads and unified Apple SRP-3072 pairing derivation, keeping Code Scanning at `0 Open` alerts.

<details>
<summary>View earlier releases (v1.0.0 – v2.1.3)</summary>

#### `v2.1.3` (2027-01-01) — Solid Mode Compact Window Layout Fix & Flush Rectangular Bottom Tab Bar
- **Fixed empty left gutter when resizing below `820px` in Solid mode**:
  - Moved `@media (max-width: 820px)` rules after all Glass Mode overrides in `apple.css` so solid-mode desktop sidebar offsets can no longer override compact full-width `.toolbar` (`left: 0`) and `.content` (`padding-left: 16px`) rules once the sidebar collapses.
- **Flush rectangular bottom Tab Bar in Solid mode**:
  - Styled the compact bottom `.tabbar` in Solid mode as a full-width edge-to-edge docked bar (`width: 100%; bottom: 0; border-radius: 0` with a hairline top separator) matching the flat toolbar and sidebar, while keeping floating glass capsules in Frosted and Liquid Glass modes.
- **Added CSS regression test**:
  - Added Vitest layout assertions (`layout.test.ts`) enforcing compact media-query cascade ordering and solid-mode Tab Bar geometry.

#### `v2.1.2` (2027-01-01) — Deep Memory Optimization, Seamless Zero-Console Restart & Enhanced Diagnostic Logging
- **End-to-End Memory Optimization (~66% lower foreground Private RAM, ~30 MB background Working Set on Windows)**:
  - **Unicorn native memory lifecycle & idle release**: Properly closes replaced/revoked/shutdown `AppStore` instances, adds a `30s` idle auto-close timer for cached Unicorn Store AMD sessions, and releases idle sessions right after startup background purchases prefetch finishes — cutting Go process Private RAM from ~`682 MB` to ~`79 MB` (-88%);
  - **Lean WebView2 & opaque native Solid window**: Sets a `160 MiB` Go soft memory limit and lean WebView2 browser flags; uses pure opaque native windows (`BackgroundTypeSolid` / no DWM Acrylic) in default Solid mode, and mounts the SVG Liquid Glass refraction filter only when `liquid` mode is active;
  - **Bounded icon proxy cache**: Caps `/_icon` in-memory artwork cache at `16 MiB` / `256` entries (`2 MiB` max single entry) with eviction telemetry;
  - **Background memory trim on minimize / hide to tray**: Releases idle Unicorn sessions, clears icon cache, triggers GC + OS page return, and trims the working set of `ipaVault.exe` and all descendant `msedgewebview2.exe` processes on Windows (~`30 MB` total Working Set while background downloads continue uninterrupted).
- **1-Click Zero-Console Restart for Native Material Transitions**:
  - Displays an inline **Restart Now** banner in Settings whenever switching across the Solid ↔ Frosted / Liquid Glass boundary (switching between Frosted ↔ Liquid Glass remains instant without restarting);
  - Uses native `--wait-pid` handoff (`OpenProcess(SYNCHRONIZE)` + `WaitForSingleObject` on Windows) before Wails single-instance lock initialization — completely eliminating CMD/Terminal flashes for a fast, seamless restart.
- **Privacy-Safe Diagnostic Logging Improvements**:
  - Adds a structured startup environment banner (version, OS/Arch, Go runtime, CPU count, glass & native backdrop mode, tray/proxy mode, WebView2 lean flag, memory limit, and initial heap);
  - Logs Unicorn release reasons, background memory trim deltas and trimmed process counts, icon cache eviction stats, sanitized settings deltas (never logging proxy credentials), and USB/Wireless install transport & stage timings.

#### `v2.1.1` (2027-01-01) — Offline Bundled Unicorn Runtime, Native macOS Bonjour Pairing & Bundle Signing
- **Offline Bundled Unicorn Auth Runtime (Zero External Downloads on First Sign-In)**:
  - Bundles gzip-compressed, SHA-256–verified Unicorn runtime libraries directly inside release packages (Windows `libunicorn.dll.gz`, macOS `Contents/Resources/unicorn/libunicorn.2.dylib.gz`, Linux `libunicorn.so.2.gz`); first-time sign-in extracts and verifies the pinned digest locally in milliseconds without contacting GitHub or mirrors (falling back to hardened multi-mirror downloads with `20s` stall detection if missing or tampered);
  - Portable Windows in-app auto-updater now extracts and atomically replaces `libunicorn.dll.gz` alongside `ipaVault.exe`.
- **Native macOS Bonjour Wireless Pairing & Signed App Bundles**:
  - Uses Apple's native `DNSServiceRegister` (`<dns_sd.h>`) on macOS so `mDNSResponder` advertises `_remotepairing-pairable-host._tcp` cleanly without UDP 5353 port conflicts, listens on dual-stack TCP (IPv4/IPv6), and filters virtual/VPN interfaces (`utun*`, `awdl*`, `bridge*`, `vmnet*`);
  - Completes macOS `Info.plist` metadata (`CFBundleVersion`, `LSMinimumSystemVersion=11.0`, `NSLocalNetworkUsageDescription`, `NSBonjourServices`), validates with `plutil -lint`, and seals `.app` bundles with `codesign --force --deep --sign -` + strict verification.
- **Windows Installer & Apple HIG UI Polish**:
  - Added a components page to the Windows NSIS installer so **Create Desktop Shortcut** is optional;
  - Added friendly bilingual explanations for common iOS installation rejections (`0xe8008029` legacy pre-iOS 15 DER signature incompatibility, `DeviceOSVersionTooLow`, `IncorrectArchitecture` 32-bit apps, and signing identity mismatches, while preserving the raw error code);
  - Fixed the compact-window Tab Bar remaining translucent in Solid appearance mode, fixed 3 destructive confirmation buttons (`btn--destructive`), added WCAG AA (≥ 4.5:1) semantic status text color tokens (`--red-text` / `--green-text` / `--orange-text`), and eliminated stacked modal sheets and double-`Escape` dismissal between Install and Wireless Pairing sheets.

#### `v2.1.0` (2027-01-01) — iOS 27+ Wireless Pairing & USB-Free Remote Installation
- **iOS 27+ Wireless Pairing & USB-Free Remote `.ipa` Installation (Hardware Verified)**:
  - Pair and install signed `.ipa` packages over the same Wi-Fi network with **no USB cable, no administrator privileges, no virtual TUN driver, and no Apple Devices / iTunes driver required** (verified on Windows 11 + iPhone 17 / iOS 27.3.1 at ~23–25 MB/s over Wi-Fi);
  - Implements dual-strategy `_remotepairing._tcp` mDNS discovery (piercing Windows Public Wi-Fi firewalls), `_remotepairing-pairable-host._tcp` host advertising with SRP-3072 6-digit PIN pairing (plus legacy `awaiting_pin` / `awaiting_trust` fallback), and a gVisor userspace TLS-PSK CoreDevice tunnel with automatic 2-minute idle teardown;
  - Adds an Apple HIG + Liquid Glass **Wireless Pairing Sheet** (zero-delay large 6-digit PIN display, guided iOS steps, LAN scanner, per-device removal, and full reset); stores pairing keys locally with `0600` permissions strictly excluded from configuration backups, with automatic PIN/key redaction in logs;
  - Unifies USB and Wireless install transports under `deviceSession` (preferring USB when both are connected, gracefully falling back to wireless devices when `usbmuxd` is absent) while reusing full purchaser metadata, lossless Block App Store Updates, `Upgrade` in-place restore, and `2 MiB` buffered AFC uploads.
- **Automatic Wireless OS Version Backfill & Human-Readable Apple Model Names**:
  - Reads `OSVersion`, `Model`, and `DeviceClass` directly from RSD handshake `Properties`, persists them locally, and emits `devices:updated` for instant UI refresh;
  - Maps Apple hardware identifiers (e.g. `iPhone18,3`) to friendly product names (`iPhone 17`, `iPhone 17 Pro`, `iPhone Air`, and modern iPhone/iPad models) across the Devices view and Install Sheet with `USB` / `Wi-Fi` / `Wi-Fi · Offline` status pills.

#### `v2.0.8` (2027-01-01) — Multi-Mirror Acceleration for Unicorn Auth Runtime (No-Proxy First Sign-In)
- **Added cross-platform multi-mirror staggered hedging and fallback for Unicorn runtime downloads**:
  - Resolves first-time sign-in timeouts in regions where direct GitHub Releases / PyPI / MSYS2 connections stall: tries the official URL first, hedges to high-speed mirrors after `1.8s`, and falls back automatically across verified mirrors (GitHub mirrors for Windows x64, Aliyun & Tsinghua TUNA PyPI for macOS/Linux, USTC & Tsinghua TUNA MSYS2 for Windows ARM64);
  - Fast official connections finish untouched without contacting mirrors; every downloaded archive and extracted library remains strictly verified against upstream's pinned SHA-256 checksums before use.

#### `v2.0.7` (2026-12-31) — Windows WebView2 Runtime Missing Prompt & macOS Layout Polish
- **Windows pre-flight WebView2 Runtime check & download prompt**:
  - Checks for Microsoft Edge WebView2 Runtime before Wails initializes its window (verifying `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` as well as `HKLM`/`HKCU` EdgeUpdate `ClientState` entries and `EmbeddedBrowserWebView.dll`);
  - Prevents silent crash-on-launch on Windows Enterprise / LTSC or stripped Windows editions by showing a native bilingual (Chinese/English) Win32 warning dialog with a 1-click jump to Microsoft's official WebView2 download page.
- **macOS UI polish & copy alignment**:
  - Widened macOS traffic-light clearance beside the sidebar brand icon and fixed a CSS selector bug that could let the toolbar overlap traffic lights when the sidebar is collapsed or in compact mode;
  - Aligned in-app update-blocking progress stage labels with the lossless version-ID mechanism and updated macOS community verification status across README and GitHub Pages.

#### `v2.0.6` (2026-12-30) — Direct Microsoft Store Shortcut for Apple Devices on Windows
- **Added 1-click "Get Apple Devices" shortcut on Windows**:
  - Displays a **Get Apple Devices** button in both the Devices empty state and the Install to Device sheet when no iOS/iPadOS device is detected on Windows;
  - Launches the official Microsoft Store **Apple Devices** page (`ms-windows-store://pdp/?productid=9NP83LWLPZ9K`) natively via Win32 `ShellExecuteW` with strict protocol/product-ID validation and automatic web fallback (`apps.microsoft.com`) on editions without the Store app.

#### `v2.0.5` (2026-12-30) — Hotfix: First-Time Sign-In Failure on Fresh Machines (`AppleMediaServices` Size Mismatch)
- **Fixed first-time Apple sign-in error `apple SAP asset AppleMediaServices has size 14819592, expected 14813888`**:
  - Re-pinned `github.com/blacktop/go-macho` (`v1.1.282`) and `github.com/go-compressions/lzfse` (`v0.3.0`) to match upstream `majd/ipatool`, fixing Mach-O export size and SHA-256 verification failures when extracting Apple SAP runtime assets on fresh machines without a prior local cache;
  - Added SAP asset extraction dependencies to `.github/dependabot.yml` ignore rules so automated dependency bumps cannot break first-time authentication again.

#### `v2.0.4` (2026-12-30) — Faster Version History Loading, Apple ID Rate-Limit Protection & Search Popover Fixes
- **Much faster version history & release notes loading**:
  - Races all enabled third-party version sources concurrently with live streaming and a shared 15-minute cache so version numbers, release dates, and package sizes (including human-readable size parsing like `925.9 MB` from `Agzy`) appear almost immediately;
  - Added persistent disk caches (`version-meta-cache.json` and `release-notes-cache.json`) for instant repeat loads across restarts, prioritizing Apple-verified historical icons ahead of bulk third-party previews during eviction;
  - Added an unpurchased-app fast path in Auto mode when the local purchases cache confirms an app is unowned, reusing the live parallel third-party race immediately; tightened per-storefront release notes timeout to `6s`.
- **Apple ID rate-limit safety & transparent status feedback**:
  - Lowered Apple official metadata concurrency to a conservative `3` workers with `160ms` dispatch pacing, and added per-page `Assets.car` probe short-circuiting to cut unnecessary Apple requests while still discovering historical loose PNG icons on older pages;
  - Built-in automatic circuit breaker for `HTTP 503 / 429` and Apple `2059` (temporarily unavailable) errors, plus 1 gentle backoff retry for transient per-item network glitches;
  - Added high-visibility amber inline status banners in App Details covering `Assets.car` notes, Apple rate-limit pauses, and partial probe failures, alongside per-row loading indicators and individual **Fetch** retry buttons.
- **Toolbar search input & popover fixes**:
  - Fixed overly transparent Liquid Glass / Frosted search history popovers bleeding underlying page text;
  - Suppressed duplicate history popovers on the Search home view when the input is empty, and hid the popover during IME composition while guarding against premature form submission.

#### `v2.0.3` (2026-12-30) — Upstream `majd/ipatool#718` Sync (`AltDSID` & Family Sharing Metadata)
- **Merged upstream `majd/ipatool` PR #718**:
  - Saves `altDsPersonId` (`AltDSID`) returned during login and writes it into `com.apple.iTunesStore.downloadInfo.accountInfo["AltDSID"]` in downloaded `.ipa` packages;
  - Preserves distinct Store-supplied `PurchaserID`, `DownloaderID`, `FamilyID`, and original `purchaseDate` fields for **Family Sharing** apps instead of overwriting them;
  - Desktop legacy-IPA metadata repair during USB install now delegates to the same upstream helper, carrying `AltDSID` and preserving existing store fields.

#### `v2.0.2` (2026-12-30) — Offload → Reinstall Fix & Version History Release Notes
- **Fixed Offload App → Reinstall App failure**:
  - Populates complete App Store purchaser fields (`com.apple.iTunesStore.downloadInfo`, `DSPersonID`, `downloader-id`, `purchaser-id`, `appleId`, numeric `itemId`, and `purchaseDate`) in `iTunesMetadata.plist` on download so iOS recognizes the installed IPA as owned by your Apple Account and allows **Offload App → Reinstall App** directly;
  - Runs `installation_proxy` `Lookup` before native USB install and automatically switches to `Upgrade` for existing or offloaded placeholder apps (preserving user data in place), while automatically backfilling missing purchaser metadata in memory for legacy IPAs;
  - **Non-destructive "Block App Store Updates"**: Keeps the full `iTunesMetadata.plist` purchase record intact and only raises `softwareVersionExternalIdentifier` (passed via `ClientOptions.iTunesMetadata` without rewriting the `.ipa`), blocking App Store updates without breaking Offload → Reinstall.
- **Version history release notes**: Asynchronously fetches App Store release notes and release dates per version in App Details, displaying a collapsible **Release Notes** row with an inline 1-line preview and selectable full changelog text.

#### `v2.0.1` (2026-12-30) — Compact Tab Bar Fix & Global Show Logs Toggle
- **Compact layout fix (`≤ 820px`)**: Automatically hides the top-left sidebar toggle button when the bottom floating Tab Bar is active; upgraded the bottom Tab Bar to a Liquid Glass capsule and added the Bookmarks tab.
- **Global "Show Logs Tab" setting**: Added a setting (off by default, included in backups) that globally controls visibility of Activity Logs across the desktop sidebar, compact bottom Tab Bar, and `Cmd/Ctrl+6` shortcut.

#### `v2.0.0` (2026-12-30) — Advanced Liquid Glass & Full Apple HIG Visual Overhaul
- **3-mode Appearance Material switcher**: Added instant live switching between **Solid (default)**, **Frosted**, and **Liquid Glass** in Settings (included in backups, honoring OS Reduce Transparency and Reduce Motion).
- **Cross-platform Advanced Liquid Glass**:
  - Upgraded Windows 11 backdrop to native `Acrylic` paired with precomputed offscreen-canvas SVG optical bezel refraction on WebView2 (keeping center text 100% crisp while curving scrolling colors at the rim; automatic Gaussian frosted fallback on macOS `WKWebView` and Linux `WebKitGTK`).
  - Re-architected the shell into a macOS 26-inspired **floating inset sidebar**, **floating glass toolbar capsules**, **full-height scroll-through content**, **Scroll Edge Effect**, and **scroll-aware compact toolbar title**.
  - Extended Liquid Glass with tuned Light/Dark elevation across all **8 modal Page Sheets**, drag-and-drop overlay, search popover, toasts, and narrow-window tab bar.
- **Full Apple HIG polish pass**: Softened card borders and elevation shadows for both Light and Dark Mode, upgraded Purchases search to a pill search field, made Settings segmented controls full-width symmetrical, and streamlined the Search page to show Recent Searches directly when history exists.

#### `v1.1.7` (2026-12-30) — Upstream `ipatool v2.8.3` Sync & Standard MIT License
- **Merged upstream `majd/ipatool v2.8.3`**:
  - Serializes Anisette / AMD / kbsync authentication state updates across processes via `auth.lock` + mutex, wired up with per-account `StateDirectory` in the desktop GUI;
  - Uses an HTML tokenizer to extract clean, readable messages from Apple gateway error pages.
- **Switched to standard MIT License**: Unified the repository under standard MIT and removed the redundant upstream license file.

#### `v1.1.6` (2026-12-29) — Bookmark Size, Install Progress Badge & Security Hardening
- **Package size in Version Bookmarks**: Bookmarks now record and display exact package sizes (e.g. `240 MB`) alongside the platform badge, and existing bookmarks automatically backfill missing sizes concurrently in the background (persisted and included in backups).
- **Live install progress on sidebar Devices item**: Displays a real-time percentage badge next to **Devices** in the sidebar while an `.ipa` installation is running (auto-hides once finished).
- **Security hardening & dependency updates**: Resolved CodeQL alerts (strict anchored pre-compiled allowlist + redirect validation for `/_icon`, hostname parsing in `AppIcon`, per-installation salted PBKDF2-HMAC-SHA256 cache keys), upgraded frontend build to Vite 8 (`0` prod npm vulnerabilities), updated `SECURITY.md`, and tuned Dependabot to monthly low-noise updates.

#### `v1.1.5` (2026-12-28) — `.ipa` File Association & Real Local Bundle Icons
- **`.ipa` file association (Single Instance)**: Registered automatically by the Windows NSIS installer (cleaned up on uninstall) and macOS `Info.plist`, plus a no-admin 1-click toggle in Settings for Windows portable builds. Double-clicking any `.ipa` opens **Package Details** in the single running ipaVault instance.
- **Real embedded bundle icons for local `.ipa` files**: Downloads list and Package Details now extract the actual `Payload/<App>.app/` icon PNG (including Apple `CgBI`/`iDOT` decoding) instead of showing the latest promotional App Store icon.
- **Cleaner Downloads row layout**: Placed `Bundle ID · Saved Date` on its own line below the filename to prevent awkward mid-word wraps.

#### `v1.1.4` (2026-12-28) — Wails v3 Stable Upgrade
- **Upgraded to Wails v3.2.0**: Migrated Go backend and Vue 3 frontend (`@wailsio/runtime`), disabled OS swipe-back gestures, and restored rounded squircle Windows taskbar icon.
- **Opt-in System Tray background downloads**: Added *Enable System Tray (Minimize on Close)* toggle (**off by default**) with live toggle, dynamic bilingual tray menu, and active download count tooltip.
- **Native window drag-and-drop**: Drop a `.ipa` anywhere on the window to open the **Install to Apple Device** sheet, or drop a `.pkg` to open **Package Details**.
- **In-place Block App Store Updates**: Added a 1-click button in Package Details to strip `iTunesMetadata.plist` (with irreversible warning and confirmation); InstallSheet locks the toggle on for pre-stripped `.ipa` files.
- **Privacy Mode & Sidebar Badge**: Masks Apple IDs inside package filenames and paths under Privacy Mode; shows an active download count badge on the sidebar Downloads item.

#### `v1.1.3` (2026-12-28)
- Added real-time download speed (EWMA smoothed), transferred/total bytes, and ETA to the Downloads view.

#### `v1.1.2` (2026-12-28)
- Added inline editing of saved Apple Account profile labels.
- Automated version injection from git tags in GitHub Actions (including Windows PE resources, NSIS installer, and macOS `Info.plist`).

#### `v1.1.1` (2026-12-28) — Go Concurrency & Polish
- **Faster version history**: Added 8-goroutine worker pool streaming, HTTP Keep-Alive pool tuning, immutable cache, and parallel third-party metadata prefetch.
- **Faster Purchases & Search**: Added hashed disk cache, background pre-warming, singleflight deduplication, next-page artwork prefetch, and 5-min search TTL + negative cache.
- **Parallel local package scan**: 6-goroutine scan cached by `(path, size, modTime)`.
- **UX fixes**: Synced bookmark tags/notes into App Details, unified Apple platform casing, handled swapped short-version/build-number apps (`PreferReadableVersion`), and tightened `.list-section-bar` spacing and CSS tokens.

#### `v1.1.0` (2026-12-28)
- **In-app update checker & Windows 1-click auto-updater**: Prefers system proxy automatically with direct fallback; supports both NSIS installer and portable ZIP (UTF-8 path safe).
- **3-mode Network & Proxy selector**: Direct (default) / System Proxy / Custom (HTTP/HTTPS/SOCKS5) with 1-click connectivity test.
- **Productivity features**: App Store URL/ID paste-to-open in Search, built-in `Agzy` source (5 total) + per-app source switcher, stepped license retry backoff, collapsible **Group by App** download library, and **Block App Store Updates on Download**.
- **Privacy & UI**: Masked device UDIDs under Privacy Mode, responsive wider search input, and automatic seeding of `Agzy` for legacy configs.

#### `v1.0.8` (2026-12-28)
- Renamed app and repository to **`ipaVault`**, with centralized `%APPDATA%\ipaVault\` config directory and seamless migration from `ipatool-gui`.

#### `v1.0.7` (2026-12-28)
- Defaulted download folder to the OS system Downloads directory.
- Added sanitized 1-click **Settings & Bookmarks Backup/Restore** (strictly excludes Apple Account IDs, emails, and credentials).
- Defaulted `README.md` to Simplified Chinese with English as `README.en.md`.

#### `v1.0.6` (2026-12-28)
- Redesigned app icon in a clean single-layer Apple App Store squircle style.

#### `v1.0.5` (2026-12-28)
- Added multi-source historical version fallback and custom priority order (Apple official first, falling back to Bilin / Timbrd / iosdump) with enable toggles, custom sources, and speed tests.

#### `v1.0.4` (2026-12-28)
- Bypassed upstream `Configurator/2.21` UA in catalog search (fixing missing apps like Mi Home).
- Added pure-Go Apple `iDOT` multi-stream `CgBI` PNG decoding and a notice when historical icons are packed inside `Assets.car`.

#### `v1.0.3` (2026-12-27)
- Added low-bandwidth per-version real IPA icon previews, multi-select bookmark tag filters, and a *Clean Icon* preset.
- Disabled mouse side-button/swipe-back navigation, restricted focus rings to `Tab` keyboard navigation, and fixed accidental modal backdrop dismiss.
- Added weekly upstream `majd/ipatool` sync check workflow (`upstream-sync.yml`).

#### `v1.0.2` (2026-12-27)
- Added **Local Package Inspector** and searchable **Archive Contents Browser**.
- Added region-unavailable notice with 1-click account switching, storefront-accurate currency/prices, full i18n, privacy redaction hardening, and non-blocking CI releases.

#### `v1.0.1` (2026-12-27)
- Added Windows NSIS installer (`.exe`) and macOS `.dmg` packaging to GitHub Actions; updated bilingual README and acknowledgments.

#### `v1.0.0` (2026-12-27) — Initial Release
- First cross-platform desktop client based on `majd/ipatool` + **Wails v2 (Go) + Vue 3** (`MITNC-1.0`).
- Supported Apple Account sign-in/switching (with 2FA), full-platform search, purchases, historical versions, original `.ipa` downloads & native macOS `.pkg` decryption, USB device install (`go-ios`), and version bookmarks.

</details>

---

## Acknowledgments

This project would not be possible without these upstream open-source projects:

- [**majd/ipatool**](https://github.com/majd/ipatool) — The upstream Go core that powers App Store authentication, search, purchase history, version lookup, original `.ipa` downloads, and native macOS `.pkg` decryption.
- [**danielpaulus/go-ios**](https://github.com/danielpaulus/go-ios) — Pure-Go `usbmuxd` / AFC / `installation_proxy` implementation enabling cross-platform USB installation on Apple devices.
- [**wailsapp/wails**](https://github.com/wailsapp/wails) — Lightweight Go + Web frontend desktop application framework.
- [**jkcoxson/idevice**](https://github.com/jkcoxson/idevice) — Open-source protocol research and test-vector references for Apple's RemotePairing and OPACK protocols.
- [**nab138/iloader**](https://github.com/nab138/iloader) — Product and workflow inspiration for iOS 27+ USB-free wireless pairing.
- [**dickwu/apple-design-skill**](https://github.com/dickwu/apple-design-skill) — Apple Human Interface Guidelines design reference and WCAG contrast verification tooling.

---

## License

This project, its desktop GUI (`gui/`), and the upstream [`majd/ipatool`](https://github.com/majd/ipatool) core are licensed under the [**MIT License**](./LICENSE), with both copyright notices preserved in [LICENSE](./LICENSE).

---

## User Agreement & Disclaimer

1. **No Affiliation with Apple**: This application (ipaVault) is an independent open-source project and is **not** affiliated with, associated with, endorsed by, or officially connected to **Apple Inc.** in any way. App Store, iOS, iPadOS, macOS, and Apple ID are trademarks of Apple Inc.
2. **Use at Your Own Risk**: All risks arising from using this tool to sign in, search, acquire licenses, download, or manage App Store packages are borne solely by the user. **This project and its authors assume no responsibility or liability if using this tool results in your Apple ID being restricted, locked, suspended, banned, or any other loss.**
3. **Lawful Use Only**: This tool only downloads official App Store–signed packages and does not provide any FairPlay DRM bypass or decryption/cracking features. By downloading or using this software, you acknowledge and agree to these terms and accept full responsibility for complying with applicable laws and Apple's Terms of Service.
