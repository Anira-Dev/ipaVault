<p align="center">
  <img src="./gui/build/appicon.png" width="108" height="108" alt="ipaVault 图标" />
</p>

<h1 align="center">ipaVault</h1>

<p align="center">
  基于 <a href="https://github.com/majd/ipatool"><code>ipatool</code></a> 的原生跨平台 Apple 应用归档与桌面客户端，采用 <strong>Wails v3 (Go) + 纯 Vue 3</strong> 构建，参考 <strong>Apple Human Interface Guidelines（HIG）</strong> 设计规范打造。
</p>

<p align="center">
  <a href="https://github.com/Anira-Dev/ipaVault/releases"><img src="https://img.shields.io/github/v/release/Anira-Dev/ipaVault?label=Release" alt="Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
  <img src="https://img.shields.io/badge/Stack-Wails%20v3%20%2B%20Vue%203-007aff" alt="Wails v3 + Vue 3" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-34c759" alt="Platforms" />
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="./README.en.md">English</a>
</p>

---

## 界面预览

> 开启「设置 → 外观材质 → 液态玻璃」实机效果（应用本身支持浅色 / 深色模式自适应）。

<p align="center">
  <img src="./docs/screenshots/04-bookmarks-light.jpg" alt="版本书签（多选标签、体积显示、一键全下）" width="100%" />
</p>

| 全平台应用搜索与结果一览 | 全量历史版本查询（真实版本号、体积与图标） |
| :---: | :---: |
| <img src="./docs/screenshots/01-search-light.jpg" alt="全平台应用搜索与结果一览" /> | <img src="./docs/screenshots/02-history-versions-light.jpg" alt="全量历史版本查询" /> |
| **安装包详情（液态玻璃 Page Sheet）** | **高速下载队列（实时网速、ETA 与侧栏角标）** |
| <img src="./docs/screenshots/03-package-detail-light.jpg" alt="安装包详情" /> | <img src="./docs/screenshots/05-downloads-light.jpg" alt="高速下载队列" /> |
| **原生安装到设备（支持阻止 App Store 更新）** | **偏好设置（外观材质三档切换与多源配置）** |
| <img src="./docs/screenshots/07-install-light.jpg" alt="原生安装到设备" /> | <img src="./docs/screenshots/08-settings-light.jpg" alt="偏好设置" /> |

---

## 核心特性

- **苹果风格桌面体验**
  - 基于 **Wails v3 + 纯 Vue 3 + TypeScript**，直接复用系统原生 WebView（macOS `WKWebView` / Windows `WebView2` / Linux `WebKitGTK`），轻量低内存、单文件分发。
  - 支持可选 **系统托盘后台下载**（默认关闭，可在设置中开启；开启后关闭窗口可最小化至托盘继续下载、悬停查看后台任务数、点击恢复、右键菜单一键跳转下载或退出）、**全窗口原生拖放安装**（直接将本地 `.ipa` 拖入窗口即刻弹出设备安装弹窗，拖入 `.pkg` 自动打开安装包详情解析）以及 **`.ipa` 文件关联**（Windows 安装版自动注册、便携版可在设置页免管理员权限一键开关，双击本地 `.ipa` 直接在单实例 ipaVault 中打开安装包详情并支持一键安装）。
  - **外观材质三档实时切换（默认简洁不透明 / 标准磨砂 / 进阶液态玻璃 Liquid Glass）**：Windows 11 搭配原生 `Acrylic` 窗口材质与 WebView2 曲面边缘 SVG 光学折射（macOS / Linux 自动无感降级为标准高斯磨砂），悬浮侧边栏、悬浮顶栏胶囊、滚动边缘柔化（Scroll Edge Effect）及全部 8 个二级弹窗统一支持，自动跟随系统浅色 / 深色模式与无障碍设置，全部配色通过 WCAG AA（≥ 4.5:1）对比度检验。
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
- **历史版本并行竞速、更新日志、真实图标 & 自定义版本书签**
  - 打开应用详情时通过多源并行竞速 + 持久化磁盘缓存快速解析历史版本的**具体版本号、发布日期、更新日志、安装包体积**以及**历史包内真实图标**（低流量局部读取并自动解码 Apple `CgBI`/`iDOT` 格式，方便避开节日促销“牛皮癣”图标），并内置 Apple ID 保守并发节流与限流自动熔断保护。
  - 支持 **历史版本多接口自动回退、详情页实时切换来源与自定义优先级**：默认优先使用苹果官方接口，失败或未入库时自动回退至第三方历史库（内置 Bilin / Timbrd / Agzy / iosdump，可在设置页自定义排序、开关、新增接口与一键测速，也可在应用详情页按需切换单个应用的版本源）。
  - 支持收藏常用历史版本（如 `养老版`、`纯净图标`、`无广告`、`体积小`），支持标签多选筛选、一键下载全部，并在设置页支持 **一键导出/恢复所有设置与书签（严格不含任何账号 ID 与登录凭据）**。
- **Apple 设备 USB / Wi-Fi 无线原生安装 & 无损阻止更新**
  - **支持 iOS 27+ 无线配对与免 USB 远程安装（Windows & macOS 均已真机实测）**：无需数据线、免管理员权限、免装虚拟网卡驱动与 Apple Devices 驱动——同一 Wi-Fi 下通过局域网 mDNS 广播 + 6 位配对码即可完成配对，经用户态 TLS-PSK 加密隧道直连 `AFC` 与 `installation_proxy` 高速安装 `.ipa`（实测 23–25 MB/s，空闲 2 分钟自动断开零额外耗电）；同时完整保留 USB 直连（`usbmuxd`）通道并自动优先 USB（提示：无线配对需电脑与 iPhone 双方局域网直连，若开有代理 TUN / 局域网代理建议配对时暂时关闭）。
  - 支持将已签名的 `.ipa` 原生安装或原地 `Upgrade` 到 iPhone / iPad，自动将设备内部代号映射为具体机型名称（如 `iPhone 17`）；Windows 未检测到 USB 设备时提供一键直达 Microsoft Store 安装官方「Apple 设备」驱动的快捷入口。
  - 下载与安装自动写入完整苹果官方购买记录（含 `AltDSID` 与家庭共享兼容），确保 iOS「卸载 App」后可直接点击桌面图标重新安装；勾选 **阻止 App Store 更新** 时仅无损抬高外部版本 ID（保留购买记录且不破坏官方签名），防更新的同时依然支持卸载后直接重装。
- **本地安装包详情解析 & 脱敏运行日志**
  - 自动扫描下载目录下的 `.ipa` 与 `.pkg`（读取包内元数据与官方图标），默认使用系统真实「下载」文件夹与 App Store 应用名命名，支持 **按应用分组折叠** 与平铺列表切换、可选在文件名中附带购买账号 ID、可选 **下载时直接生成无更新 IPA**，并在设置页内置 **系统直连 / 跟随系统代理 / 自定义代理（HTTP/HTTPS/SOCKS5）** 与 **应用内检查更新 / Windows 一键自动更新**。
  - 点击任意本地安装包即可打开 **安装包详情**：实时解析包内版本、构建号、商店版本 ID、适用设备（`UIDeviceFamily`）、最低系统要求、编译 SDK、Xcode 版本、FairPlay 加密与 App Store 更新支持状态，并内置可搜索的 **包内文件浏览器**。
  - 完整记录登录、下载、安装过程日志，写入文件与导出时均自动对多账号邮箱、姓名、本机用户名路径、设备 UDID 及敏感凭据脱敏。

---

## 下载与使用

前往 [**GitHub Releases**](https://github.com/Anira-Dev/ipaVault/releases) 下载对应系统的独立可执行包，**普通用户无需安装 Go、Node.js 或任何运行环境**，解压双击即可使用：

- **Windows**：`ipaVault-setup-windows-amd64.exe`（NSIS 安装版，推荐，免管理员权限、带开始菜单/桌面快捷方式与卸载程序）或 `ipaVault-windows-amd64.zip`（绿色便携版；复用系统自带 WebView2；USB 直装需安装 Apple 设备或 iTunes 驱动）
- **macOS**：`ipaVault-macos-arm64.dmg`（Apple Silicon，实测可用）或 `ipaVault-macos-amd64.dmg`（Intel）。由于应用采用开源 ad-hoc 签名、未经 Apple Developer 公证，通过浏览器下载后会带有系统隔离标记；首次打开若提示「已损坏，无法打开」，请先在终端执行 `xattr -dr com.apple.quarantine ~/Downloads/ipaVault-macos-*.dmg` 再挂载，拖入「应用程序」后若仍被拦截，执行 `xattr -dr com.apple.quarantine /Applications/ipaVault.app` 即可正常打开（若使用无线配对，请在「系统设置 → 隐私与安全性 → 本地网络」允许 ipaVault，并确保电脑与 iPhone 双方均关闭拦截局域网的代理/VPN）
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

## 更新日志

### `v2.1.4`（2027-01-01）— macOS 全链路原生中文多语言 & Bonjour 无线配对异步自诊断
- **macOS 原生多语言完整适配**：
  - macOS `.app` 包新增 `CFBundleLocalizations`（`zh_CN` / `zh-Hans` / `en`）、`CFBundleAllowMixedLocalizations` 以及 `zh-Hans.lproj` / `en.lproj` 的 `InfoPlist.strings`（含中英文双语本地网络权限说明并经 `plutil -lint` 校验），修复 macOS 下 WKWebView 右键菜单（剪切/拷贝/粘贴/拼写与语法/自动填充）、系统编辑/窗口菜单与文件选择弹窗按钮回退英文的问题；
  - macOS 顶部原生菜单栏（`文件 / 显示 / 账户`）及全部 6 处原生打开/保存文件弹窗标题支持随应用语言实时中英双语热切换，菜单「日志」项同步遵循全局 `ShowLogs` 开关。
- **macOS 无线配对 Bonjour 异步回调与自诊断增强**：
  - 为 macOS `DNSServiceRegister` 接入 `DNSServiceRegisterReply` CGo 回调与 `poll + DNSServiceProcessResult` 事件泵，不再吞掉 macOS 15+ 本地网络隐私异步返回的 `kDNSServiceErr_PolicyDenied (-65570)` / `kDNSServiceErr_NoAuth (-65555)`，拦截时立即中止静默等待并弹出清晰的系统设置授权指引；
  - 成功注册后在日志中记录 `mDNSResponder` 真实确认信息与活跃网卡/IP，并剥离 macOS 主机名尾部 `.local` 后缀。
- **CodeQL 安全加固**：为 CDTunnel 握手请求补充载荷长度上界校验，抽离苹果 SRP-3072 配对派生公共函数，代码扫描告警保持 `0 Open`。

<details>
<summary>展开查看历史版本（v1.0.0 – v2.1.3）</summary>

#### `v2.1.3`（2027-01-01）— 修复不透明模式窄窗布局错位 & 直角贴底 Tab Bar
- **修复「简洁不透明」模式窗口缩窄（`≤ 820px`）左侧空出空白区的问题**：
  - 修正 CSS 层叠顺序，将 `@media (max-width: 820px)` 响应式规则移至所有材质覆写之后，彻底解决缩窄窗口隐藏侧边栏后顶栏与主内容区仍被左侧 `248px` 桌面偏移顶住的问题。
- **「简洁不透明」模式底部 Tab Bar 样式统一**：
  - 将不透明模式下的窄窗底部 Tab Bar 改为全宽贴底直角栏（`width: 100%; bottom: 0; border-radius: 0` + 顶部细分隔线），与平直贴边的顶栏和侧边栏视觉完全一致（磨砂与液态玻璃模式仍保留悬浮圆角玻璃胶囊）。
- **新增布局防回归自动化测试**：
  - 新增 Vitest 样式层叠回归用例（`layout.test.ts`），永久校验窄窗响应式顺序与不透明 Tab Bar 直角约束。

#### `v2.1.2`（2027-01-01）— 全链路内存深度瘦身、无黑窗无缝重启 & 脱敏诊断日志增强
- **全链路内存深度瘦身（Windows 实测前台总内存降低 66%，后台常驻物理内存降至 ~30 MB）**：
  - **Unicorn 原生内存生命周期回收**：修复切号/登出/退出时旧 `AppStore` 实例未释放 Unicorn Store AMD 虚拟机的问题，新增 `30s` 空闲自动释放机制并在后台已购列表预热完成后立即回收空闲运行时，Go 进程私有内存由约 `682 MB` 降至 `~79 MB`（下降 88%）；
  - **精简 WebView2 与纯色不透明原生窗口**：配置 Go `160 MiB` 软内存上限与精简版 WebView2 参数；默认「简洁不透明」模式直接启用纯色原生窗口（跳过系统 DWM Acrylic / 透明合成层），SVG 液态玻璃折射滤镜改为仅在「液态玻璃」模式下按需挂载并在切离时彻底卸载；
  - **图标代理缓存预算上限**：`/_icon` 内存缓存新增 `16 MiB` 字节预算、`256` 条目上限与 `2 MiB` 单图上限，避免长期浏览后无限增长；
  - **最小化 / 进托盘后台主动内存裁剪**：最小化窗口或隐藏至系统托盘时自动释放空闲 Unicorn 会话、清空图标缓存、触发 GC 归还堆页，并在 Windows 端遍历裁剪 `ipaVault.exe` 及全部 `msedgewebview2.exe` 子进程树工作集，后台总物理常驻内存降至 `~30 MB`（不影响后台下载）。
- **跨材质一键无黑窗无缝重启**：
  - 在「设置 → 外观材质」跨过「简洁不透明 ↔ 标准磨砂 / 液态玻璃」边界时，自动展示提示条与 **「立即重启」** 按钮（在「标准磨砂 ↔ 液态玻璃」之间切换仍秒切免重启）；
  - 重启采用纯原生 `--wait-pid` 进程接管机制（Windows 通过内核 `OpenProcess(SYNCHRONIZE)` + `WaitForSingleObject` 静默等待单实例锁释放），全程零 CMD/Terminal 黑框闪烁、毫秒级无缝拉起。
- **全链路脱敏诊断日志增强**：
  - 启动日志新增完整运行环境横幅（版本、OS/Arch、Go 版本、CPU、材质与原生窗口模式、托盘/代理模式、WebView2 精简标记、内存上限与初始堆）；
  - 补充 Unicorn 释放原因、后台内存裁剪前后堆对比与裁剪进程数、图标缓存淘汰统计、设置变更脱敏差异以及 USB/无线安装通道与分阶段耗时日志，方便问题定位且严守隐私脱敏红线（绝不记录代理密码、账号凭据或明文隐私字段）。

#### `v2.1.1`（2027-01-01）— 离线内置 Unicorn 运行库、macOS 原生无线配对与封签修复
- **全平台内置 Unicorn 认证运行库（首次登录 0 外网依赖）**：
  - 安装包与便携包构建期自动拉取、校验并内嵌高压缩 `.gz` 版 Unicorn 运行库（Windows `libunicorn.dll.gz` 约 5.4 MB、macOS `Contents/Resources/unicorn/libunicorn.2.dylib.gz`、Linux `libunicorn.so.2.gz`）；首次登录毫秒级本地解压并严格校验锁定 SHA-256，完全不依赖 GitHub 或代理（校验异常时自动回退联网兜底，且新增非 `gh-proxy` 镜像源与 `20s` 无字节卡死保护）；
  - Windows 便携版应用内自动更新支持同步提取并原子替换 `libunicorn.dll.gz`。
- **macOS 原生 Bonjour 无线配对广播 & 打包封签修复**：
  - macOS 端改为调用系统原生 Bonjour API（`DNSServiceRegister`）交由 `mDNSResponder` 广播 `_remotepairing-pairable-host._tcp`（彻底解决 `zeroconf` 绑定 UDP 5353 冲突导致 iPhone 看不到 Mac 主机的问题），监听升级为 IPv4/IPv6 双栈并自动过滤 `utun*`/`awdl*`/`bridge*`/`vmnet*` 等虚拟网卡；
  - 补齐 macOS `Info.plist` 必需字段与 `NSLocalNetworkUsageDescription` / `NSBonjourServices` 本地网络权限声明，并加入 `plutil -lint` 与 `codesign --force --deep --sign -` 全包封签校验。
- **Windows 安装器与 Apple HIG 界面打磨**：
  - Windows NSIS 安装器新增组件选择页，支持自由勾选/取消**创建桌面快捷方式**；
  - 新增常见 iOS 安装系统拒签错误的中英双语友好提示（覆盖 `0xe8008029` 旧版非 DER 签名不支持 iOS 15+、`DeviceOSVersionTooLow` 系统版本过低、`IncorrectArchitecture` 32 位旧包及签名来源冲突，并保留原始错误码）；
  - 修复简洁不透明（`solid`）模式下窄窗底部 Tab Bar 仍透出底层卡片文字的问题，修复 3 处无线配对破坏性确认按钮样式（`btn--destructive`），补齐浅/深色红绿橙文本对比度 Token（全部 ≥ 4.5:1），并消除「安装到设备」跳转「无线配对」时的双层弹窗叠加与 `Esc` 双关问题。

#### `v2.1.0`（2027-01-01）— iOS 27+ 无线配对与免 USB 远程安装
- **全新 iOS 27+ 无线配对与免数据线远程安装（实机验证）**：
  - 支持同一 Wi-Fi 局域网内**全程免 USB 数据线、免管理员权限、免装虚拟网卡与 Apple Devices 驱动**完成无线配对与 `.ipa` 远程原生安装（Windows 11 + iPhone 17 / iOS 27.3.1 真机实测 Wi-Fi 传输 ~23–25 MB/s，70 MB 应用约 6 秒装完）；
  - 实现 `_remotepairing._tcp` 双策略 mDNS 扫描（穿透 Windows 公用 Wi-Fi 防火墙）、`_remotepairing-pairable-host._tcp` 主机广播与 SRP-3072 6 位配对码握手（兼容旧固件 `awaiting_pin` / `awaiting_trust`），以及基于 TLS-PSK + gVisor 用户态网络栈的 CoreDevice 加密隧道（空闲 2 分钟自动断开释放，不增加手机静置耗电）；
  - 新增 Apple HIG + Liquid Glass 风格**「无线配对」弹窗**（零延迟大字展示 6 位配对码、步骤引导、局域网扫描、单设备移除配对与重置全部配对），凭据以 `0600` 权限仅存本机且**严格排除出配置备份导出**，日志自动脱敏 PIN 码与密钥；
  - 统一抽象 USB / Wi-Fi 双安装通道：同一设备同时在线时自动优先 USB，Windows 无 `usbmuxd` 时优雅降级展示无线设备，并 100% 复用完整购买记录、无损阻止 App Store 更新、`Upgrade` 原地恢复与实时进度；AFC 写入分块升级至 `2 MiB`。
- **无线设备系统版本自动回填 & Apple 具体机型名称映射**：
  - 无线隧道 RSD 握手直接读取并持久化回填设备 `OSVersion`、`Model` 与 `DeviceClass`，通过 `devices:updated` 事件实时刷新前端；
  - 设备页与安装弹窗自动将内部代号（如 `iPhone18,3`）映射为直观机型名称（如 `iPhone 17`、`iPhone 17 Pro`、`iPhone Air` 及历代 iPhone / iPad），并区分 `USB` / `Wi-Fi` / `Wi-Fi · 离线` 状态。

#### `v2.0.8`（2027-01-01）— Unicorn 认证运行库多镜像加速（国内无代理首次登录秒开）
- **新增全平台 Unicorn 运行库多镜像阶梯竞速与自动回退**：
  - 针对中国大陆直连 GitHub Releases / PyPI / MSYS2 首次登录时常超时失败的问题，优先请求官方源，若 `1.8s` 内未响应则自动并行启用高速国内镜像并依次容灾回退（Windows x64 支持 `cdn.gh-proxy.org` / `edgeone.gh-proxy.org` / `hk.gh-proxy.org` / `gh-proxy.org` / `gh-proxy.com`，macOS / Linux 支持阿里云与清华 TUNA PyPI 镜像，Windows ARM64 支持中科大 USTC 与清华 TUNA MSYS2 镜像）；
  - 海外与已配置代理用户 `< 1.8s` 仍直走官方源，国内无代理实测下载解压仅需约 `3.8s`；所有镜像产物依然强制执行**压缩包 + 解压动态库双重 SHA-256 校验**，发现异常自动拒绝并切换备用源。

#### `v2.0.7`（2026-12-31）— Windows 缺失 WebView2 运行时引导弹窗 & macOS 布局优化
- **Windows 启动前 WebView2 运行时检测与原生弹窗引导**：
  - 在 Windows 端 Wails 初始化窗口前检测系统是否安装 Microsoft Edge WebView2 运行时（对齐底层加载器检查 `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` 及 `HKLM`/`HKCU` 各通道 `ClientState` 与 `EmbeddedBrowserWebView.dll`）；
  - 针对 Windows 企业版 / LTSC 或精简版等默认不含 WebView2 的系统，不再双击直接闪退，而是按系统语言弹出原生中/英文警告框并支持一键跳转微软官网下载页。
- **macOS 界面布局与文案细节打磨**：
  - 放宽 macOS 左上角红绿灯按钮与 `ipaVault` 侧边栏图标间距，修复收起侧边栏及窄窗模式下顶栏与红绿灯重叠的样式 Bug；
  - 对齐客户端中英文防更新阶段进度文案与新版无损防更新机制，同步更新 macOS 社区实机验证状态与 GitHub Pages 介绍文案。

#### `v2.0.6`（2026-12-30）— Windows 端一键直达 Microsoft Store 下载「Apple 设备」
- **新增 Windows 端「下载 Apple 设备」直达入口**：
  - 在「设备」页未检测到已连接设备以及「安装到设备」弹窗空设备提示中，针对 Windows 平台新增 **「下载 Apple 设备」** 快捷按钮；
  - 通过原生 Win32 `ShellExecuteW` 直接唤起 Microsoft Store 协议（`ms-windows-store://pdp/?productid=9NP83LWLPZ9K`）直达苹果官方「Apple 设备」商品页（无自带商店的系统自动回退至网页版），并对协议白名单与 `productid` 做严格校验。

#### `v2.0.5`（2026-12-30）— 紧急修复新设备首次登录失败（`AppleMediaServices` 校验不匹配）
- **修复新设备首次登录报错 `apple SAP asset AppleMediaServices has size 14819592, expected 14813888`**：
  - 将 `github.com/blacktop/go-macho` 与 `github.com/go-compressions/lzfse` 严格锁回上游 `majd/ipatool` 校验一致的版本（`v1.1.282` / `v0.3.0`），彻底修复全新环境首次从苹果恢复镜像提取 SAP 认证运行时资产时的 Mach-O 导出体积与 SHA-256 校验失败问题；
  - 在 `.github/dependabot.yml` 中屏蔽 SAP 资产提取相关核心依赖的自动升级，避免后续依赖更新再次破坏首次登录校验。

#### `v2.0.4`（2026-12-30）— 历史版本极速加载、Apple ID 防风控熔断 & 搜索浮层修复
- **历史版本与更新日志加载大幅提速**：
  - 所有已启用的第三方历史版本源改为**并行竞速 + 实时流式推送**（15 分钟共享缓存），版本号、发布日期与包体积（含修复 `Agzy` 人类可读体积解析如 `925.9 MB`）毫秒级呈现；
  - 新增**持久化磁盘缓存**（`version-meta-cache.json` 与 `release-notes-cache.json`），历史版本元数据与更新日志重启秒开，且 Apple 实测图标永久优先保留不被批量预览淘汰；
  - 未购应用在「自动」模式下若本地已购缓存确认未购买，直接跳过 Apple 多轮失败链、秒级复用并行第三方竞速结果；更新日志单地区超时缩短至 `6s`。
- **Apple ID 安全防风控 & 状态透明化**：
  - Apple 官方元数据并发降至保守的 `3` 协程 + `160ms` 请求节流，避免突发并发触发风控；支持按页独立探测 `Assets.car` 并在确认无独立历史图标后自动短路剩余探测，大幅减少 Apple 请求数；
  - 内置 `HTTP 503 / 429` 与 Apple `2059`（暂时不可用）自动熔断保护，对单条瞬时网络波动提供 1 次退避重试；
  - 历史版本详情页新增**醒目黄色状态提示条**（统一覆盖 `Assets.car` 说明、Apple 限流暂停提示及个别版本失败提示），明确告知不影响下载，并提供单行加载状态与「补查」按钮。
- **顶部搜索框与浮层修复**：
  - 修复液态玻璃 / 磨砂模式下搜索历史浮层过透、与下方页面文字重影的问题；
  - 搜索首页空输入时不再重复弹出历史下拉列表，中文输入法（IME）拼音组合期间自动收起浮层并防止误触提交。

#### `v2.0.3`（2026-12-30）— 同步上游 `majd/ipatool#718`（`AltDSID` & 家庭共享购买记录）
- **同步上游 `majd/ipatool` PR #718**：
  - 登录时自动保存 Apple 返回的 `altDsPersonId`（`AltDSID`）并写入下载 `.ipa` 的 `com.apple.iTunesStore.downloadInfo.accountInfo["AltDSID"]`；
  - 兼容 **家庭共享（Family Sharing）** 应用：仅补齐缺失的购买者/下载者字段，不再覆盖商店已返回的独立 `PurchaserID` / `DownloaderID` / `FamilyID` 与原始 `purchaseDate`；
  - 桌面端安装旧包自动补齐元数据时同步接入上游逻辑，支持一并补全 `AltDSID` 并保留商店原始字段。

#### `v2.0.2`（2026-12-30）— 修复「卸载 App」后无法直接重装 & 历史版本更新日志
- **修复卸载后无法直接重新安装 App**：
  - 下载 `.ipa` 时写入完整的苹果官方购买记录字段（`com.apple.iTunesStore.downloadInfo`、`DSPersonID`、`downloader-id`、`purchaser-id`、`appleId`、数值型 `itemId` 与 `purchaseDate`），确保 App Store 正常识别已装应用，并在 iOS「设置 → iPhone 储存空间 → 卸载 App」后可直接点击「重新安装 App」恢复；
  - USB 原生安装前新增 `installation_proxy` `Lookup` 检测，已安装或卸载占位的应用自动改用 `Upgrade` 原地覆盖/恢复并保留文稿与数据；安装旧版工具下载的 `.ipa` 时自动在内存中补全缺失的购买记录；
  - **无损阻止 App Store 更新**：改为保留完整 `iTunesMetadata.plist` 购买记录、仅抬高 `softwareVersionExternalIdentifier`（通过 `ClientOptions.iTunesMetadata` 传入，不修改原包），阻止更新的同时仍支持卸载后直接重装。
- **历史版本展示更新日志**：打开「应用详情」时异步抓取对应地区 App Store 历史版本更新说明与发布日期，在每条历史版本下方展示带单行摘要的「更新日志」折叠栏（点击可展开完整多行日志，支持复制）。

#### `v2.0.1`（2026-12-30）— 窄窗导航栏修复 & 日志页全局开关
- **窄窗模式修复**：窗口缩小至 `≤ 820px` 切换为底部悬浮 Tab Bar 时，自动隐藏左上角无效的侧边栏开关按钮；底部悬浮 Tab Bar 同步升级为液态玻璃胶囊并补齐「版本书签」入口。
- **全局「显示『日志』导航页」开关**：设置中新增全局开关（默认关闭，支持配置备份），统一控制大窗侧边栏、窄窗底部 Tab Bar 及 `Ctrl/Cmd+6` 快捷键中的日志入口显示。

#### `v2.0.0`（2026-12-30）— 进阶 Liquid Glass 液态玻璃 & 全界面 Apple HIG 焕新
- **外观材质三档热切换**：在「设置 → 外观材质」新增 **简洁不透明（默认）/ 标准磨砂 / 液态玻璃（Liquid Glass）** 即时切换（支持配置备份导入导出，并自动尊重系统「减弱透明度 / 减弱动态」无障碍设置）。
- **跨平台进阶 Liquid Glass 光学引擎**：
  - Windows 11 窗口底材升级为原生 `Acrylic`，在 WebView2（Chromium）上通过离屏 Canvas 生成圆角胶囊法线置换图，实现**中心文字 100% 锐利、弧面边缘真实光学折射与微弱色散** + 动态镜面高光环（macOS `WKWebView` 与 Linux `WebKitGTK` 自动优雅降级为高斯磨砂玻璃）；
  - 重构为 macOS 26 风格**悬浮圆角侧边栏 + 悬浮玻璃顶栏胶囊 + 正文全高滚动穿透 + Scroll Edge Effect 柔化羽化带**，并支持滚动感知顶栏标题（页面顶部自动收拢为极简圆钮，滚动后丝滑展开标题）；
  - 全部 **8 个二级弹窗（Page Sheet）**、拖放浮层、搜索历史弹出层、Toast 通知与窄窗底部 Tab Bar 全面接入液态玻璃与深/浅双模式调优。
- **全界面 Apple HIG 细节打磨**：统一浅/深双模式卡片柔边与悬浮阴影、升级已购项目胶囊搜索框、对称铺满设置页分段控件、精简搜索页（已有历史记录时直接展示历史搜索卡片并隐藏冗余新手引导）。

#### `v1.1.7`（2026-12-30）— 同步上游 `ipatool v2.8.3` & 标准 MIT 协议
- **同步上游 `majd/ipatool v2.8.3`**：
  - 跨进程串行化认证状态更新（Anisette / AMD / kbsync 文件锁 `auth.lock` + 互斥锁），桌面端各账号独立状态目录同步启用 `StateDirectory` 保护，避免并发或与 CLI 共存时写坏登录态；
  - 改用 HTML 词法解析器提取 Apple 网关错误页文本，报错信息更清晰可读。
- **许可证统一为标准 MIT License**：项目主协议切换为标准 MIT，清理冗余协议文件。

#### `v1.1.6`（2026-12-29）— 书签体积显示、安装进度角标 & 安全加固
- **版本书签显示安装包体积**：收藏历史版本时自动记录并展示精确包体积（如 `240 MB`），已保存的旧书签打开「版本书签」页时会自动后台并发补齐体积并持久化缓存（同步支持备份导入/导出）。
- **侧边栏「设备」实时安装进度**：向设备安装 `.ipa` 期间，左侧边栏「设备」项右侧实时显示安装百分比角标（安装完成后自动隐藏），切换至其他页面也能一眼掌握进度。
- **安全加固 & 依赖升级**：修复 CodeQL 告警（`/_icon` 代理防 SSRF 锚定预编译正则与重定向校验、`AppIcon` 严格域名校验、已购磁盘缓存升级为本地随机盐 PBKDF2-HMAC-SHA256）、前端升级至 Vite 8（`npm audit` 0 漏洞）、完善 `SECURITY.md` 与低噪月度 Dependabot 配置。

#### `v1.1.5`（2026-12-28）— `.ipa` 文件关联 & 本地包真实图标
- **支持关联 `.ipa` 文件（单实例）**：Windows NSIS 安装器自动注册（卸载自动清理），便携版可在「设置」中免管理员一键开关；macOS 通过 `Info.plist` 声明。双击本地 `.ipa` 即可在单实例 ipaVault 中打开**安装包详情**并支持一键安装到设备。
- **本地 `.ipa` 优先提取包内真实图标**：下载列表与安装包详情页现直接解析 `Payload/<App>.app/` 中的真实版本图标（含 Apple `CgBI` / `iDOT` 解码），避免被 App Store 最新促销图标覆盖。
- **下载列表排版优化**：将 `Bundle ID · 保存日期` 独立换行显示，避免长文件名与包名挤在同一行被截断。

#### `v1.1.4`（2026-12-28）— Wails v3 稳定版架构升级
- **桌面框架升级至 Wails v3.2.0**：Go 后端与 Vue 3 前端（`@wailsio/runtime`）全面迁移，禁用系统级滑动返回手势，修复 Windows 任务栏图标圆角显示。
- **可选系统托盘后台下载**：新增「开启系统托盘（关闭时最小化到托盘）」开关，**默认关闭**，支持实时热切换与中英文动态托盘菜单，悬停显示后台下载数。
- **全窗口原生拖放**：直接拖入 `.ipa` 立即弹出**原生安装到设备**弹窗，拖入 `.pkg` 自动打开**安装包详情**。
- **安装包详情一键阻止 App Store 更新**：支持在包体详情页无损移除 `iTunesMetadata.plist`（附不可逆提示与二次确认）；安装弹窗会自动识别已去更新的 `.ipa` 并置灰锁定开关。
- **隐私模式增强 & 侧边栏角标**：隐私模式下自动遮挡文件名与路径中的 Apple ID；侧边栏「下载」项在有活跃任务时显示实时数量角标。

#### `v1.1.3`（2026-12-28）
- 下载任务列表新增**实时下载网速（EWMA 平滑）**、已下载 / 总大小以及**预计剩余时间（ETA）**显示。

#### `v1.1.2`（2026-12-28）
- 支持在多账号列表中**随时行内修改已保存 Apple 账号的备注标签**。
- GitHub Actions 发版改为**全自动根据 git tag 注入版本号**（含 Windows PE 文件属性、NSIS 安装器与 macOS `Info.plist`）。

#### `v1.1.1`（2026-12-28）— Go 高并发与细节打磨
- **历史版本并发加速**：新增 Go 8 协程池流式解析、Keep-Alive 连接池调优、不可变缓存与第三方元数据并行预取。
- **已购项目与搜索加速**：新增哈希磁盘缓存、启动/切号后台预热、Singleflight 请求合并、翻页图标预加载，以及公共搜索 5 分钟 TTL 缓存与负缓存。
- **本地包并发扫描**：6 协程并行扫描 `.ipa`/`.pkg` 并按 `(路径, 大小, 修改时间)` 缓存。
- **体验修复**：书签标签/备注同步显示到应用详情页；统一 Apple 平台名称大小写；兼容京东等将短版本号与构建号反写的应用（`PreferReadableVersion`）；优化列表分组栏间距与 CSS 变量。

#### `v1.1.0`（2026-12-28）— 实用功能大更新
- **应用内检查更新 & Windows 一键自动更新**：自动优先走系统代理（失效回落直连），兼容 NSIS 安装版与绿色便携版（支持中文路径）。
- **三段式网络代理选择器**：支持「系统直连（默认） / 跟随系统代理 / 自定义（HTTP/HTTPS/SOCKS5）」及一键测速。
- **效率增强**：搜索框支持直接粘贴 App Store 链接或数字 App ID 打开详情；内置新增 `Agzy` 源（共 5 源）并支持详情页单次切换；免费应用自动获取许可证后阶梯退避重试；下载库支持**按应用分组折叠**；支持**下载时自动阻止 App Store 更新**。
- **隐私与 UI**：隐私模式下隐藏已连接设备的 UDID；动态加宽顶部搜索框；旧配置自动补齐 `Agzy` 源。

#### `v1.0.8`（2026-12-28）
- 项目与 GitHub 仓库正式更名为 **`ipaVault`**，配置目录统一至 `%APPDATA%\ipaVault\` 并支持无感自动迁移旧 `ipatool-gui` 数据。

#### `v1.0.7`（2026-12-28）
- 默认下载路径改为**自动读取系统真实「下载」文件夹**。
- 设置页新增**一键导出/恢复设置与书签**（白名单导出，严格排除任何 Apple 账号 ID、邮箱与登录凭据）。
- README 默认显示简体中文，英文作为备选（`README.en.md`）。

#### `v1.0.6`（2026-12-28）
- 重绘全新 Apple App Store 风格极简单层超椭圆下载图标。

#### `v1.0.5`（2026-12-28）
- 新增**历史版本多接口自动回退与自定义优先级**（默认 Apple 官方优先，失败/未入库回退 Bilin / Timbrd / iosdump），支持排序、开关、新增自定义源与一键测速。

#### `v1.0.4`（2026-12-28）
- 搜索绕过上游 `Configurator/2.21` UA，修复「米家」等应用搜不到的问题。
- 新增纯 Go Apple `iDOT` 多流 `CgBI` PNG 解码，并在详情页针对 `Assets.car` 图标应用增加说明提示。

#### `v1.0.3`（2026-12-27）
- 历史版本支持低流量读取**包内真实图标**，版本书签支持**标签多选筛选**与「纯净图标」预设。
- 禁用鼠标侧键/触摸板滑动返回；仅在按 `Tab` 键导航时显示焦点蓝框；修复拖拽选文本误点遮罩关闭弹窗。
- 新增每周自动检测上游 `majd/ipatool` 更新的 GitHub Actions 工作流（`upstream-sync.yml`）。

#### `v1.0.2`（2026-12-27）
- 新增**本地安装包详情解析**与可搜索的**包内文件浏览器**。
- 应用未在当前账号地区上架时给出提示并支持一键切换账号。
- 价格与货币跟随账号商店地区，历史版本显示精确包体积；完成全面中英文国际化与隐私脱敏加固。

#### `v1.0.1`（2026-12-27）
- GitHub Actions 新增 **Windows NSIS 安装版（`.exe`）** 与 **macOS `.dmg`** 自动打包；完善中英文 README 与上游致谢。

#### `v1.0.0`（2026-12-27）— 首个正式版本
- 基于 `majd/ipatool` + **Wails v2 (Go) + Vue 3** 发布首个原生跨平台桌面客户端（`MITNC-1.0`）。
- 支持 Apple 账户登录/多账号切换（含 2FA）、全平台搜索、已购项目浏览、历史版本下载、原版 `.ipa` 下载与 macOS `.pkg` 原生解密、USB 直连 Apple 设备原生安装（`go-ios`）及版本书签。

</details>

---

## 致谢上游

本项目的实现离不开以下优秀开源项目：

- [**majd/ipatool**](https://github.com/majd/ipatool) — 提供强大的 App Store 认证、搜索、已购列表、历史版本查询以及原版 `.ipa` 下载与 macOS `.pkg` 原生解密核心；
- [**danielpaulus/go-ios**](https://github.com/danielpaulus/go-ios) — 纯 Go 实现的 `usbmuxd` / AFC / `installation_proxy` 协议库，支撑跨平台直连 Apple 设备原生安装；
- [**wailsapp/wails**](https://github.com/wailsapp/wails) — 轻量优雅的 Go + Web 前端原生桌面应用框架；
- [**jkcoxson/idevice**](https://github.com/jkcoxson/idevice) — 提供苹果 RemotePairing 与 OPACK 私有协议的开源社区研究与测试向量参考；
- [**nab138/iloader**](https://github.com/nab138/iloader) — 为 iOS 27+ 免 USB 无线配对功能提供产品与交互灵感；
- [**dickwu/apple-design-skill**](https://github.com/dickwu/apple-design-skill) — 提供 Apple Human Interface Guidelines 设计规范参考与 WCAG 对比度审计工具。

---

## 许可证

本项目及其桌面端 GUI（`gui/`）与上游 [`majd/ipatool`](https://github.com/majd/ipatool) 核心代码均采用 [**MIT License**](./LICENSE) 许可协议，并在 [LICENSE](./LICENSE) 中完整保留了双方版权声明。

---

## 用户协议与免责声明

1. **非官方声明**：本应用（ipaVault）为独立开源项目，与 **Apple Inc.** 没有任何关联、合作、授权或官方背书关系。App Store、iOS、iPadOS、macOS 及 Apple ID 均为 Apple Inc. 的注册商标。
2. **账号风险自担**：使用本工具登录、查询、获取许可证、下载或管理 App Store 应用所产生的一切风险均由用户自行承担。**如因使用本工具导致您的 Apple ID 受限、锁定、封禁或其他任何形式的损失，本项目及作者概不负责。**
3. **合规使用**：本工具仅用于下载官方 App Store 正版签名安装包，不提供任何绕过 FairPlay DRM（砸壳）或破解功能。下载与使用本软件即表示您已阅读并同意本协议，请自觉遵守当地法律法规及 Apple 服务条款。
