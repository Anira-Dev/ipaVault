<p align="center">
  <img src="./gui/build/appicon.png" width="108" height="108" alt="ipaVault 图标" />
</p>

<h1 align="center">ipaVault</h1>

<p align="center">
  基于 <a href="https://github.com/majd/ipatool"><code>ipatool</code></a> 的原生跨平台 Apple 应用归档与桌面客户端，采用 <strong>Wails v3 (Go) + 纯 Vue 3</strong> 构建，参考 <strong>Apple Human Interface Guidelines（HIG）</strong> 设计规范打造。
</p>

<p align="center">
  <a href="https://github.com/Anira-Dev/ipaVault/releases"><img src="https://img.shields.io/github/v/release/Anira-Dev/ipaVault?label=Release" alt="Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-orange.svg" alt="License: MITNC-1.0" /></a>
  <img src="https://img.shields.io/badge/Stack-Wails%20v3%20%2B%20Vue%203-007aff" alt="Wails v3 + Vue 3" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-34c759" alt="Platforms" />
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="./README.en.md">English</a>
</p>

> [!NOTE]
> **维护与平台测试说明：** 作者目前是一名正在备考的学生，本项目后续大概率仅做低频维护，甚至可能不再继续维护。此外，本项目**仅在 Windows 平台进行了实际测试，macOS（及 Linux）版本由 GitHub Actions 自动构建、尚未真机实测**，如遇到问题欢迎提 Issue，但不保证一定会修复。如果你需要持续高频更新、活跃维护的工具，建议优先关注上游原项目 [`majd/ipatool`](https://github.com/majd/ipatool) 或社区其他活跃的同类项目（如 [**iPadn**](https://github.com/mengangs/ipadn)（强烈推荐）、[`pdx15/ipatool-webGUI`](https://github.com/pdx15/ipatool-webGUI)、[`a23bc/ipatool-gui`](https://github.com/a23bc/ipatool-gui)）。

---

## 界面预览

<p align="center">
  <img src="./docs/screenshots/01-purchases.jpg" alt="已购项目全库搜索与账号隐私模式" width="100%" />
</p>

| 应用详情与历史版本（居中 Page Sheet） | 全平台搜索与历史搜索记录 |
| :---: | :---: |
| <img src="./docs/screenshots/02-app-detail.jpg" alt="应用详情与历史版本" /> | <img src="./docs/screenshots/03-search.jpg" alt="全平台搜索与历史搜索记录" /> |
| **版本书签（多选标签、一键全下、导入导出）** | **下载与本地安装包管理** |
| <img src="./docs/screenshots/04-bookmarks.jpg" alt="版本书签" /> | <img src="./docs/screenshots/05-downloads.jpg" alt="下载与本地安装包管理" /> |
| **Apple 设备直连原生安装** | **偏好设置（多语言、接口优先级与隐私模式）** |
| <img src="./docs/screenshots/06-devices.jpg" alt="Apple 设备直连原生安装" /> | <img src="./docs/screenshots/07-settings.jpg" alt="偏好设置" /> |

---

## 核心特性

- **苹果风格桌面体验**
  - 基于 **Wails v3 + 纯 Vue 3 + TypeScript**，直接复用系统原生 WebView（macOS `WKWebView` / Windows `WebView2` / Linux `WebKitGTK`），轻量低内存、单文件分发。
  - 支持可选 **系统托盘后台下载**（默认关闭，可在设置中开启；开启后关闭窗口可最小化至托盘继续下载、悬停查看后台任务数、点击恢复、右键菜单一键跳转下载或退出）与 **全窗口原生拖放安装**（直接将本地 `.ipa` 拖入窗口即刻弹出设备安装弹窗，拖入 `.pkg` 自动打开安装包详情解析）。
  - Windows 11 无边框一体化窗口 + Mica 材质，macOS 原生 `TitleBarHiddenInset` 透明毛玻璃；自动跟随系统浅色 / 深色模式，全部配色通过 WCAG AA（≥ 4.5:1）对比度检验。
  - Go 侧像素级自动裁剪 macOS PNG 图标透明留白，全平台图标视觉尺寸统一对齐。
  - 内置中英文国际化（跟随系统 / 简体中文 / English）。
- **多 Apple ID 账号一键切换 & 隐私模式**
  - 支持保存国区、美区、日区等多个 Apple 账户（独立 Cookie 与系统钥匙串隔离，完整支持双重认证），一键无缝切换。
  - 支持开启 **账号隐私模式**：左下角与已购项目页仅显示账号国家/地区（头像显示如 `US`、`CN`），隐藏姓名与邮箱，截图录屏无隐私泄露。
- **全平台搜索、已购全库搜索与已下架应用下载**
  - 支持 **iOS、iPadOS、macOS、tvOS、watchOS、visionOS** 六大平台搜索，商店价格与货币自动跟随当前账号地区，支持直接粘贴 **App Store 链接或数字 App ID** 直达应用详情，并自动持久化保存历史搜索记录。
  - **已购项目全库实时搜索**：单次拉取并内存缓存全部已购应用，按应用名称、Bundle ID 或数字 App ID 毫秒级检索。
  - **按 ID 直下 & 跨区未上架提醒**：支持直接通过数字 App ID 查看历史版本或下载已下架的已购应用；遇到未在当前账号地区上架的应用时清晰提示并支持一键切换账号。
  - **批量清单下载**：支持多行粘贴 `AppID`、`BundleID` 或 `ID@外部版本ID` 批量入队（自动解析应用名称），并可在设置中自定义同时下载并发数（1–5）。
- **历史版本多源回退、真实图标预览 & 自定义版本书签**
  - 打开应用详情时自动并发解析历史版本的**具体版本号、发布日期、安装包体积**以及**历史包内真实图标**（低流量局部读取并自动解码 Apple `CgBI`/`iDOT` 格式，方便避开节日促销“牛皮癣”图标）。
  - 支持 **历史版本多接口自动回退、详情页实时切换来源与自定义优先级**：默认优先使用苹果官方接口，失败或未入库时自动回退至第三方历史库（内置 Bilin / Timbrd / Agzy / iosdump，可在设置页自定义排序、开关、新增接口与一键测速，也可在应用详情页按需切换单个应用的版本源）。
  - 支持收藏常用历史版本（如 `养老版`、`纯净图标`、`无广告`、`体积小`），支持标签多选筛选、一键下载全部，并在设置页支持 **一键导出/恢复所有设置与书签（严格不含任何账号 ID 与登录凭据）**。
- **Apple 设备 USB 直连原生安装 & 阻止更新**
  - 通过 `usbmuxd` + AFC + `com.apple.mobile.installation_proxy` 将已签名的 `.ipa` 原生安装到 iPhone / iPad，**免越狱、免开发者模式**。
  - 默认保留 `iTunesMetadata.plist`，支持后续在 App Store 中正常更新；安装时也可勾选 **阻止 App Store 更新**（无损移除 `iTunesMetadata.plist` 且不破坏官方签名）。
- **本地安装包详情解析 & 脱敏运行日志**
  - 自动扫描下载目录下的 `.ipa` 与 `.pkg`（读取包内元数据与官方图标），默认使用系统真实「下载」文件夹与 App Store 应用名命名，支持 **按应用分组折叠** 与平铺列表切换、可选在文件名中附带购买账号 ID、可选 **下载时直接生成无更新 IPA**，并在设置页内置 **系统直连 / 跟随系统代理 / 自定义代理（HTTP/HTTPS/SOCKS5）** 与 **应用内检查更新 / Windows 一键自动更新**。
  - 点击任意本地安装包即可打开 **安装包详情**：实时解析包内版本、构建号、商店版本 ID、适用设备（`UIDeviceFamily`）、最低系统要求、编译 SDK、Xcode 版本、FairPlay 加密与 App Store 更新支持状态，并内置可搜索的 **包内文件浏览器**。
  - 完整记录登录、下载、安装过程日志，写入文件与导出时均自动对多账号邮箱、姓名、本机用户名路径、设备 UDID 及敏感凭据脱敏。

---

## 下载与使用

前往 [**GitHub Releases**](https://github.com/Anira-Dev/ipaVault/releases) 下载对应系统的独立可执行包，**普通用户无需安装 Go、Node.js 或任何运行环境**，解压双击即可使用：

- **Windows**：`ipaVault-setup-windows-amd64.exe`（NSIS 安装版，推荐，免管理员权限、带开始菜单/桌面快捷方式与卸载程序）或 `ipaVault-windows-amd64.zip`（绿色便携版；复用系统自带 WebView2；USB 直装需安装 Apple 设备或 iTunes 驱动）
- **macOS（未实测）**：`ipaVault-macos-arm64.dmg`（Apple Silicon）/ `ipaVault-macos-amd64.dmg`（Intel，拖入 Applications 即可），同时提供 `.zip`
- **Linux（未实测）**：`ipaVault-linux-amd64.tar.gz`（需系统已安装 GTK3 与 WebKit2GTK）

---

## 本地从源码编译

### 环境要求
- **Go 1.26+**
- **Node.js 20+**

### 1. 构建 Vue 3 前端
```bash
cd gui/frontend
npm ci
npm run typecheck
npm run build
```

### 2. 编译独立原生可执行文件
**Windows（PowerShell）：**
```powershell
cd gui
go build -tags "production" -ldflags "-w -s -H windowsgui" -o build/bin/ipaVault.exe .
```

**macOS / Linux：**
```bash
cd gui
# macOS
go build -tags "production" -ldflags "-w -s" -o build/bin/ipaVault .
# Linux (GTK3 + WebKitGTK 4.1)
go build -tags "production,gtk3" -ldflags "-w -s" -o build/bin/ipaVault .
```

### GitHub Actions 自动跨平台发版
推送形如 `gui-v*` 的标签（例如 `git tag gui-v1.2.0 && git push origin gui-v1.2.0`），或在仓库 Actions 中手动触发 **Build & Release GUI (Wails v3 + Vue 3)**，即可自动编译并发布 macOS（`arm64` / `amd64`）、Windows（`amd64`）与 Linux（`amd64`）安装包。

---

## 命令行（`ipatool` CLI）

本仓库根目录完整保留了上游 [`majd/ipatool`](https://github.com/majd/ipatool) 的 Go 核心与 CLI 命令：

```bash
go build -o ipatool .
./ipatool --help
```

---

## 致谢上游

本项目的实现离不开以下优秀开源项目：

- [**majd/ipatool**](https://github.com/majd/ipatool) — 提供强大的 App Store 认证、搜索、已购列表、历史版本查询以及 `.ipa` / macOS `.pkg` 原生解密下载核心；
- [**danielpaulus/go-ios**](https://github.com/danielpaulus/go-ios) — 纯 Go 实现的 `usbmuxd` / AFC / `installation_proxy` 协议库，支撑跨平台直连 Apple 设备原生安装；
- [**wailsapp/wails**](https://github.com/wailsapp/wails) — 轻量优雅的 Go + Web 前端原生桌面应用框架；
- [**dickwu/apple-design-skill**](https://github.com/dickwu/apple-design-skill) — 提供 Apple Human Interface Guidelines 设计规范参考与 WCAG 对比度审计工具。

---

## 许可证

本项目及其桌面端 GUI（`gui/`）采用 [**MIT + NO CLAUDE License (MITNC-1.0)**](./LICENSE) 许可协议（`SPDX-License-Identifier: LicenseRef-MITNC-1.0`）。

上游 [`majd/ipatool`](https://github.com/majd/ipatool) 核心代码保留其原始 MIT 许可证与版权声明，详见 [LICENSE-MIT-UPSTREAM](./LICENSE-MIT-UPSTREAM)。
