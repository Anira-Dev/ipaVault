# ipaVault Desktop GUI (Wails v3 + Vue 3)

Native cross-platform desktop interface for `ipatool`, designed following Apple Human Interface Guidelines (semantic light/dark tokens, WCAG AA >= 4.5:1 contrast).

## Architecture

- **Desktop Runtime**: [Wails v3](https://v3.wails.io) — uses the OS native WebView (WKWebView on macOS, WebView2 on Windows, WebKitGTK on Linux) with native System Tray and OS file drag-and-drop for a single standalone binary with low memory footprint.
- **Go Backend (`gui/app.go`)**: Imports `github.com/majd/ipatool/v2/pkg/appstore` directly in-process — no CLI subprocess overhead, with real-time download progress events and iTunes artwork enrichment.
- **Frontend (`gui/frontend/`)**: Pure **Vue 3 + TypeScript + Vite**.

## Development & Build

### 1. Build Vue 3 Frontend

```bash
cd gui/frontend
npm install
npm run typecheck
npm run build
```

### 2. Build Standalone Native Binary (Go 1.26+)

**Windows:**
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

### 3. Automated Cross-Platform Packaging

Push a tag matching `gui-v*` (or trigger **Build & Release GUI** manually in GitHub Actions) to build macOS (arm64 & amd64), Windows (amd64), and Linux (amd64) packages automatically.
