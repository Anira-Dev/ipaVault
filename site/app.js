(() => {
  'use strict';

  const REPO = 'Anira-Dev/ipaVault';
  const RELEASES_URL = `https://github.com/${REPO}/releases/latest`;
  const RELEASE_CACHE_KEY = 'ipavault.pages.latestRelease.v1';
  const LANG_STORAGE_KEY = 'ipavault.pages.lang.v1';
  const FALLBACK_VERSION = 'v2.1.0';
  const darkMedia = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;

  const SCREENSHOTS = [
    {
      light: './screenshots/01-search-light.jpg',
      dark: './screenshots/01-search-light.jpg',
      title: {
        'zh-CN': '全平台搜索 & 隐私保护',
        en: 'Full-Platform Search & Privacy Mode',
      },
      desc: {
        'zh-CN': '支持 iOS / iPadOS / macOS / tvOS / watchOS / visionOS 六大平台搜索，也可直接粘贴 App Store 链接或数字 App ID 打开详情。',
        en: 'Search across iOS, iPadOS, macOS, tvOS, watchOS, and visionOS—or paste an App Store URL or numeric App ID directly into the toolbar.',
      },
    },
    {
      light: './screenshots/02-history-versions-light.jpg',
      dark: './screenshots/02-history-versions-light.jpg',
      title: {
        'zh-CN': '全量历史版本查询 & 真实图标',
        en: 'Historical Versions Lookup & Real Icons',
      },
      desc: {
        'zh-CN': '多源并行竞速解析全量历史版本号、更新日志、安装包体积与真实包内图标，并内置持久化磁盘缓存与 Apple ID 防风控熔断保护。',
        en: 'Races 5 version sources in parallel with persistent disk cache to display version numbers, release notes, exact sizes, and real embedded icons with Apple ID rate-limit protection.',
      },
    },
    {
      light: './screenshots/03-package-detail-light.jpg',
      dark: './screenshots/03-package-detail-light.jpg',
      title: {
        'zh-CN': '安装包详情（液态玻璃 Page Sheet）',
        en: 'Package Details (Liquid Glass Sheet)',
      },
      desc: {
        'zh-CN': '本地解析 .ipa / .pkg 真实包内图标、SDK 版本、签名与 DRM 状态，支持一键无损阻止 App Store 更新及浏览包内文件列表。',
        en: 'Inspects local .ipa / .pkg bundles for real embedded icons, SDK metadata, and DRM status, with 1-click Block App Store Updates and archive browsing.',
      },
    },
    {
      light: './screenshots/04-bookmarks-light.jpg',
      dark: './screenshots/04-bookmarks-light.jpg',
      title: {
        'zh-CN': '版本书签（多选标签、体积显示 & 批量下载）',
        en: 'Version Bookmarks (Tags, Sizes & Batch Download)',
      },
      desc: {
        'zh-CN': '收藏常用历史版本并自动显示包体积，支持「养老版」「体积小」等多选标签筛选、一键全下与 JSON 导入导出。',
        en: 'Pin favorite historical builds with multi-select tags, automatic package size display, 1-click download all, and JSON import/export.',
      },
    },
    {
      light: './screenshots/05-downloads-light.jpg',
      dark: './screenshots/05-downloads-light.jpg',
      title: {
        'zh-CN': '下载队列与实时网速（侧栏角标联动）',
        en: 'Downloads Queue & Live Transfer Speed',
      },
      desc: {
        'zh-CN': '展示实时下载网速、已下载体积与预计剩余时间（ETA），侧边栏自动显示活跃下载数量角标，支持按应用折叠分组管理。',
        en: 'Real-time download speed, transferred size, ETA, live sidebar task badge, collapsible app grouping, and 1-click package inspection.',
      },
    },
    {
      light: './screenshots/06-devices-light.jpg',
      dark: './screenshots/06-devices-light.jpg',
      title: {
        'zh-CN': 'Apple 设备 USB 直连 & 实时安装进度',
        en: 'Connected Apple Devices & Live Install Progress',
      },
      desc: {
        'zh-CN': '自动识别通过 USB 连接的 iPhone / iPad 设备与系统版本，侧边栏实时显示安装百分比进度角标；Windows 未检测到设备时可一键直达 Microsoft Store 下载官方「Apple 设备」。',
        en: 'Detects USB-connected iPhone and iPad devices with live sidebar install progress badges, UDID redaction under Privacy Mode, and a 1-click Microsoft Store shortcut for Apple Devices on Windows.',
      },
    },
    {
      light: './screenshots/07-install-light.jpg',
      dark: './screenshots/07-install-light.jpg',
      title: {
        'zh-CN': '原生安装到设备（支持阻止商店更新）',
        en: 'Native Device Install Sheet',
      },
      desc: {
        'zh-CN': '基于纯 Go 版 go-ios 原地安装/升级本地 .ipa 并自动补全完整购买记录（支持卸载 App 后直接重装），安装前可无损开启「阻止 App Store 更新」且不修改原包。',
        en: 'Installs or upgrades local .ipa files via pure-Go go-ios with complete purchaser metadata (preserving Offload → Reinstall), plus non-destructive App Store update blocking.',
      },
    },
    {
      light: './screenshots/08-settings-light.jpg',
      dark: './screenshots/08-settings-light.jpg',
      title: {
        'zh-CN': '偏好设置（液态玻璃三档切换、网络代理与整机备份）',
        en: 'Preferences (Liquid Glass, Proxy & Backup)',
      },
      desc: {
        'zh-CN': '支持「简洁不透明（默认）/ 标准磨砂 / 液态玻璃」三档实时切换、5 个历史版本源拖拽排序与测速、可选托盘与日志页开关、.ipa 文件关联与脱敏备份。',
        en: 'Switch live between Solid (default), Frosted, and Liquid Glass, reorder & test 5 version sources, toggle system tray, logs tab, and .ipa association, and export sanitized backups.',
      },
    },
  ];

  const I18N = {
    'zh-CN': {
      'doc.title': 'ipaVault — 原生跨平台 Apple 应用归档与桌面客户端',
      'a11y.skip': '跳至正文内容',
      'nav.screenshots': '界面预览',
      'nav.features': '核心特性',
      'nav.download': '下载安装',
      'nav.credits': '致谢上游',
      'nav.get': '立即下载',
      'hero.title': '原生、轻盈的 Apple 应用归档库',
      'hero.subtitle':
        '基于 ipatool 核心，采用 Wails v3 与纯 Vue 3 构建。支持多区 Apple ID 一键切换、历史版本与包内真实图标预览、版本书签归档，以及 USB 与 iOS 27+ Wi-Fi 免线原生安装到设备。',
      'hero.downloadLatest': '下载最新版本',
      'hero.github': '查看 GitHub 源码',
      'hero.allDownloads': '查看全部平台安装包',
      'gallery.eyebrow': '界面预览',
      'gallery.title': '每一处细节，遵循 Apple 设计语言',
      'gallery.desc':
        '自动跟随系统浅色与深色模式，Liquid Glass 导航层与不透明内容层严格分离，全部语义配色通过 WCAG AA 对比度校验。',
      'gallery.tab0': '全平台搜索',
      'gallery.tab1': '历史版本',
      'gallery.tab2': '安装包详情',
      'gallery.tab3': '版本书签',
      'gallery.tab4': '下载管理',
      'gallery.tab5': 'Apple 设备',
      'gallery.tab6': '原生安装',
      'gallery.tab7': '偏好设置',
      'features.eyebrow': '核心特性',
      'features.title': '从查找、归档到直连安装，一气呵成',
      'features.desc':
        '围绕高频使用痛点打磨的高并发 Go 后端与原生桌面体验，省去命令行繁琐参数与重复操作。',
      'feat1.title': '多区账号一键切换 & 隐私保护',
      'feat1.desc':
        '独立隔离国区、美区、日区等多个 Apple ID 的 Cookie 与系统钥匙串，完整支持 2FA 双重认证；开启隐私模式后自动遮挡邮箱、姓名、UDID 及文件名中的账号信息。',
      'feat1.tag1': '2FA 双重认证',
      'feat1.tag2': '隐私脱敏模式',
      'feat2.title': '历史版本竞速、更新日志 & 防风控',
      'feat2.desc':
        '内置 Apple 官方 + 4 大社区源并行竞速与持久化磁盘缓存，异步展示各版本更新日志、精确包体积与包内真实图标（含 CgBI 解码），并内置 Apple ID 保守节流与限流熔断保护。',
      'feat2.tag1': '5 源并行竞速',
      'feat2.tag2': '历史更新日志',
      'feat3.title': 'USB / Wi-Fi 免线安装 & 无损防更新',
      'feat3.desc':
        '支持 USB 直连与 iOS 27+ 局域网无线配对远程安装（免数据线、免管理员权限、免装驱动），自动写入完整购买记录（含 AltDSID 与家庭共享），阻止 App Store 更新的同时仍支持「卸载 App」后直接重装。',
      'feat3.tag1': 'iOS 27+ 无线免线',
      'feat3.tag2': '阻止 App Store 更新',
      'feat4.title': '版本书签 & 批量清单下载',
      'feat4.desc':
        '为常驻版本打上「养老版」「体积小」等多选标签并自动补齐体积显示，支持一键下载全部、多行 ID 清单批量入队，以及不含账号敏感数据的整机配置备份与恢复。',
      'feat4.tag1': '多选标签筛选',
      'feat4.tag2': '脱敏配置备份',
      'feat5.title': '六大平台检索 & 下架应用直下',
      'feat5.desc':
        '覆盖 iOS、iPadOS、macOS、tvOS、watchOS 与 visionOS；搜索框直接粘贴 App Store 链接或数字 App ID 即可打开详情，并支持通过数字 ID 下载已下架的已购应用。',
      'feat5.tag1': '链接 / ID 直达',
      'feat5.tag2': 'macOS .pkg 原生解密',
      'feat6.title': '进阶 Liquid Glass & 原生轻量架构',
      'feat6.desc':
        'Wails v3 复用系统原生 WebView，提供「简洁不透明（默认）/ 标准磨砂 / 进阶液态玻璃」三档实时切换（Windows 支持 Acrylic 与曲面边缘光学折射），内置可选托盘、日志页开关、三段代理与应用内更新。',
      'feat6.tag1': 'Liquid Glass 折射',
      'feat6.tag2': 'Wails v3 + Vue 3',
      'download.eyebrow': '获取 ipaVault',
      'download.title': '选择你的平台下载',
      'download.desc': '自动同步 GitHub Releases 最新产物，免费开源，零遥测追踪。',
      'dl.winBadge': '已实测',
      'dl.ciBadge': 'CI 自动构建',
      'dl.winDesc':
        '支持 Windows 10 / 11（64 位）。安装版自动注册 .ipa 文件关联并支持应用内一键自动更新，未检测到设备时可一键唤起 Microsoft Store 安装官方「Apple 设备」驱动；同时提供免安装绿色便携版。',
      'dl.winSetup': '下载安装版 (.exe)',
      'dl.winZip': '下载便携版 (.zip)',
      'dl.macSourceBadge': '实测可用 · 源码编译',
      'dl.macSourceDesc':
        '社区已真机实测登录、下载与安装均正常（原生 WKWebView）。因 GitHub Actions 免费 macOS 构建机长期排队超时，当前 Release 暂不附带预编译 .dmg，可按 README 步骤本地编译。',
      'dl.macBuildGuide': '查看从源码编译步骤 →',
      'dl.macDesc':
        '提供 Apple Silicon（arm64）与 Intel（amd64）磁盘镜像，原生 WKWebView 渲染。首次打开如遇隔离提示可执行 xattr 解除。',
      'dl.macArm': 'Apple Silicon (.dmg)',
      'dl.macIntel': 'Intel (.dmg)',
      'dl.linuxDesc':
        '基于 GTK3 与 WebKitGTK 4.1 构建的单文件二进制压缩包（amd64），适合 Ubuntu / Debian / Arch 等主流发行版。',
      'dl.linuxTar': '下载 Linux 压缩包 (.tar.gz)',
      'dl.allReleases': '查看历史版本 →',
      'notice.title': '维护与平台测试说明',
      'notice.body':
        '作者目前正在备考，本项目仅做低频维护；Windows 及 macOS（社区真机实测登录、下载与安装均正常，当前因免费构建机排队超时需从源码本地编译）均已验证可用，Linux 安装包由 GitHub Actions 自动构建、尚未真机实测。如需高频持续维护的工具，欢迎同时关注上游 <a href="https://github.com/majd/ipatool" target="_blank" rel="noopener noreferrer">majd/ipatool</a> 或社区活跃项目 <a href="https://github.com/mengangs/ipadn" target="_blank" rel="noopener noreferrer">mengangs/ipadn</a>。',
      'credits.eyebrow': '开源生态',
      'credits.title': '致谢上游项目',
      'credits.desc':
        'ipaVault 站在以下优秀开源项目的肩膀上，本项目及桌面端 GUI 采用标准 MIT 协议开源。',
      'credits.ipatool':
        '提供 App Store 认证、搜索、已购列表、历史版本查询，以及原版 .ipa 下载与 macOS .pkg 原生解密核心',
      'credits.goios':
        '纯 Go 实现的 usbmuxd / AFC / installation_proxy 协议库，支撑跨平台直连 Apple 设备安装',
      'credits.wails': '轻量优雅的 Go + Web 前端原生桌面应用框架（v3 稳定版）',
      'credits.hig': '提供 Apple Human Interface Guidelines 设计规范参考与 WCAG 对比度审计工具',
      'credits.idevice': '提供苹果 RemotePairing 与 OPACK 私有协议的开源社区研究与测试向量参考',
      'credits.iloader': '为 iOS 27+ 免 USB 无线配对功能提供产品与交互灵感',
      'footer.copy': 'Copyright © 2026 Anira-Dev · 基于 MIT License 开源',
      'footer.security': '安全策略',
      'pill.template': '最新版本 {ver} · MIT 免费开源',
      'cta.win': '下载 Windows 安装版 ({ver})',
      'cta.mac': '下载 macOS 版 ({ver})',
      'cta.macSource': '查看 macOS 编译指南',
      'cta.linux': '下载 Linux 版 ({ver})',
      'cta.generic': '下载最新版本 ({ver})',
      'meta.recommended': '已为当前系统匹配',
    },
    en: {
      'doc.title': 'ipaVault — Native Cross-Platform Apple App Archive & Desktop GUI',
      'a11y.skip': 'Skip to content',
      'nav.screenshots': 'Preview',
      'nav.features': 'Features',
      'nav.download': 'Download',
      'nav.credits': 'Credits',
      'nav.get': 'Download',
      'hero.title': 'Native Apple App Archive, Built for Craft.',
      'hero.subtitle':
        'A lightweight cross-platform desktop GUI for ipatool built with Wails v3 and Vue 3. Switch multi-region Apple IDs, inspect historical builds with real embedded icons, organize bookmarks, and install natively over USB or iOS 27+ Wi-Fi Wireless Pairing.',
      'hero.downloadLatest': 'Download Latest',
      'hero.github': 'View on GitHub',
      'hero.allDownloads': 'All platform downloads',
      'gallery.eyebrow': 'Interface Preview',
      'gallery.title': 'Crafted Following Apple Human Interface Guidelines',
      'gallery.desc':
        'Automatically adapts to system Light and Dark Mode, separating Liquid Glass navigation from opaque content cards with WCAG AA verified contrast.',
      'gallery.tab0': 'Search',
      'gallery.tab1': 'Versions',
      'gallery.tab2': 'Package Info',
      'gallery.tab3': 'Bookmarks',
      'gallery.tab4': 'Downloads',
      'gallery.tab5': 'Devices',
      'gallery.tab6': 'Install Sheet',
      'gallery.tab7': 'Settings',
      'features.eyebrow': 'Core Capabilities',
      'features.title': 'Search, Archive, and Install—All in One Native App',
      'features.desc':
        'A concurrent Go backend paired with a clean desktop interface, eliminating repetitive CLI flags and manual lookups.',
      'feat1.title': 'Multi-Region Accounts & Privacy Mode',
      'feat1.desc':
        'Save and switch between CN, US, JP, and other Apple Accounts with isolated cookies and system keychains plus full 2FA. Privacy Mode redacts emails, names, UDIDs, and filename IDs.',
      'feat1.tag1': 'Full 2FA Support',
      'feat1.tag2': 'Privacy Redaction',
      'feat2.title': '5-Source Racing, Release Notes & Rate-Limit Guard',
      'feat2.desc':
        'Races Apple official lookup and 4 community archives in parallel with persistent disk caching, showing per-version release notes, exact sizes, and real bundle icons (CgBI) with Apple ID throttling and circuit-breaker protection.',
      'feat2.tag1': '5-Source Parallel Race',
      'feat2.tag2': 'Version Release Notes',
      'feat3.title': 'USB & iOS 27+ Wireless Install · Lossless Update Block',
      'feat3.desc':
        'Install or upgrade .ipa packages over USB or iOS 27+ Wi-Fi Wireless Pairing (no cable, admin rights, or TUN drivers needed) with full purchaser metadata (AltDSID & Family Sharing), blocking updates without breaking Offload → Reinstall.',
      'feat3.tag1': 'iOS 27+ Wi-Fi Install',
      'feat3.tag2': 'Block App Store Updates',
      'feat4.title': 'Version Bookmarks & Batch Queue',
      'feat4.desc':
        'Organize favorite historical builds with multi-select tags and automatic package size backfill, download all in one click, queue multiline ID lists, and export sanitized backups.',
      'feat4.tag1': 'Multi-Select Tags',
      'feat4.tag2': 'Sanitized Backup',
      'feat5.title': '6-Platform Search & Delisted Apps',
      'feat5.desc':
        'Covers iOS, iPadOS, macOS, tvOS, watchOS, and visionOS. Paste an App Store URL or numeric App ID straight into Search, and download delisted purchased apps by ID.',
      'feat5.tag1': 'URL / ID Direct Open',
      'feat5.tag2': 'macOS .pkg Decryption',
      'feat6.title': 'Advanced Liquid Glass & Native Runtime',
      'feat6.desc':
        'Uses OS native WebViews via Wails v3 with live Solid (default) / Frosted / Liquid Glass switching (Windows Acrylic + curved-edge optical refraction), opt-in tray & logs tab, 3-mode proxy, and 1-click auto-updates.',
      'feat6.tag1': 'Liquid Glass',
      'feat6.tag2': 'Wails v3 + Vue 3',
      'download.eyebrow': 'Get ipaVault',
      'download.title': 'Download for Your Platform',
      'download.desc': 'Automatically linked to the latest GitHub Release. Free, MIT-licensed, zero telemetry.',
      'dl.winBadge': 'Tested',
      'dl.ciBadge': 'CI Built',
      'dl.winDesc':
        'For Windows 10 / 11 (64-bit). The installer registers .ipa file associations, supports 1-click in-app updates, and offers a direct Microsoft Store shortcut for Apple Devices drivers; a portable ZIP is also available.',
      'dl.winSetup': 'Download Installer (.exe)',
      'dl.winZip': 'Download Portable (.zip)',
      'dl.macSourceBadge': 'Verified · From Source',
      'dl.macSourceDesc':
        'Verified on real macOS hardware by the community (sign-in, downloads, and installation all work on native WKWebView). Prebuilt .dmg installers are currently omitted due to CI runner queue timeouts — build locally from source.',
      'dl.macBuildGuide': 'View macOS Build Guide →',
      'dl.macDesc':
        'Disk images for Apple Silicon (arm64) and Intel (amd64) using native WKWebView. Clear quarantine via xattr on first launch if prompted.',
      'dl.macArm': 'Apple Silicon (.dmg)',
      'dl.macIntel': 'Intel (.dmg)',
      'dl.linuxDesc':
        'Standalone amd64 archive built with GTK3 and WebKitGTK 4.1 for Ubuntu, Debian, Arch, and other major distributions.',
      'dl.linuxTar': 'Download Linux Archive (.tar.gz)',
      'dl.allReleases': 'View all releases →',
      'notice.title': 'Maintenance & Platform Testing Notice',
      'notice.body':
        'The author is currently preparing for exams, so updates may be infrequent. Both Windows and macOS (community-verified on real hardware for sign-in, downloads, and installation; currently build-from-source due to CI runner queue timeouts) have been tested, while Linux packages are built via GitHub Actions and untested on real hardware. For actively maintained alternatives, see upstream <a href="https://github.com/majd/ipatool" target="_blank" rel="noopener noreferrer">majd/ipatool</a> or <a href="https://github.com/mengangs/ipadn" target="_blank" rel="noopener noreferrer">mengangs/ipadn</a>.',
      'credits.eyebrow': 'Open Source',
      'credits.title': 'Upstream Acknowledgments',
      'credits.desc':
        'ipaVault builds upon these outstanding open-source projects and is released under the standard MIT License.',
      'credits.ipatool':
        'App Store authentication, search, purchases, version lookup, original .ipa downloads, and native macOS .pkg decryption core',
      'credits.goios':
        'Pure-Go usbmuxd / AFC / installation_proxy library enabling native cross-platform USB installation',
      'credits.wails': 'Lightweight Go + Web native desktop framework (Wails v3 stable)',
      'credits.hig': 'Apple Human Interface Guidelines reference and WCAG contrast verification tooling',
      'credits.idevice': 'Open-source protocol research and test-vector references for Apple RemotePairing and OPACK',
      'credits.iloader': 'Product and workflow inspiration for iOS 27+ USB-free wireless pairing',
      'footer.copy': 'Copyright © 2026 Anira-Dev · Licensed under MIT',
      'footer.security': 'Security Policy',
      'pill.template': 'Latest {ver} · Free & Open Source (MIT)',
      'cta.win': 'Download for Windows ({ver})',
      'cta.mac': 'Download for macOS ({ver})',
      'cta.macSource': 'macOS Build Guide',
      'cta.linux': 'Download for Linux ({ver})',
      'cta.generic': 'Download Latest ({ver})',
      'meta.recommended': 'Matched for your OS',
    },
  };

  function detectInitialLang() {
    const params = new URLSearchParams(window.location.search);
    const q = params.get('lang');
    if (q === 'en') return 'en';
    if (q === 'zh' || q === 'zh-CN') return 'zh-CN';
    try {
      const saved = localStorage.getItem(LANG_STORAGE_KEY);
      if (saved === 'en' || saved === 'zh-CN') return saved;
    } catch {
      // Ignore storage errors
    }
    return 'zh-CN';
  }

  function detectOS() {
    const ua = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || navigator.userAgent || '';
    const lower = ua.toLowerCase();
    if (lower.includes('win')) return 'windows';
    if (lower.includes('mac')) return 'macos';
    if (lower.includes('linux')) return 'linux';
    return 'windows';
  }

  function formatMB(bytes) {
    if (!bytes || bytes <= 0) return '';
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function normalizeVersion(tag) {
    if (!tag) return FALLBACK_VERSION;
    return tag.replace(/^gui-/, '');
  }

  let currentLang = detectInitialLang();
  let activeIndex = 0;
  let releaseData = null;
  const userOS = detectOS();

  function t(key) {
    const dict = I18N[currentLang] || I18N['zh-CN'];
    return dict[key] || I18N['zh-CN'][key] || key;
  }

  function applyTranslations() {
    document.documentElement.lang = currentLang;
    document.title = t('doc.title');

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (!key) return;
      const dict = I18N[currentLang] || I18N['zh-CN'];
      const val = dict[key] || I18N['zh-CN'][key];
      if (!val) return;
      if (key === 'notice.body') {
        el.innerHTML = val;
      } else {
        el.textContent = val;
      }
    });

    document.querySelectorAll('[data-lang]').forEach((btn) => {
      const isSelected = btn.getAttribute('data-lang') === currentLang;
      btn.setAttribute('aria-pressed', isSelected ? 'true' : 'false');
    });

    renderGallery(activeIndex);
    renderReleaseBindings();
  }

  function renderGallery(index) {
    activeIndex = (index + SCREENSHOTS.length) % SCREENSHOTS.length;
    const item = SCREENSHOTS[activeIndex];
    const img = document.getElementById('gallery-image');
    const titleEl = document.getElementById('gallery-caption-title');
    const textEl = document.getElementById('gallery-caption-text');
    const lbImg = document.getElementById('lightbox-img');
    const lbTitle = document.getElementById('lightbox-title');

    const title = item.title[currentLang] || item.title['zh-CN'];
    const desc = item.desc[currentLang] || item.desc['zh-CN'];
    const isDark = Boolean(darkMedia && darkMedia.matches);
    const src = isDark ? item.dark : item.light;

    if (img) {
      img.src = src;
      img.alt = title;
    }
    if (titleEl) titleEl.textContent = title;
    if (textEl) textEl.textContent = desc;
    if (lbImg) {
      lbImg.src = src;
      lbImg.alt = title;
    }
    if (lbTitle) lbTitle.textContent = title;

    document.querySelectorAll('#gallery-tabs .gallery__tab').forEach((tab) => {
      const idx = Number(tab.getAttribute('data-index'));
      tab.setAttribute('aria-selected', idx === activeIndex ? 'true' : 'false');
    });
  }

  function findAsset(assets, predicate) {
    if (!Array.isArray(assets)) return null;
    return assets.find((a) => a && typeof a.name === 'string' && predicate(a.name.toLowerCase())) || null;
  }

  function renderReleaseBindings() {
    const ver = normalizeVersion(releaseData && releaseData.tag_name);
    const assets = (releaseData && releaseData.assets) || [];

    const pillText = document.getElementById('version-pill-text');
    if (pillText) {
      pillText.textContent = t('pill.template').replace('{ver}', ver);
    }

    const winSetup = findAsset(assets, (n) => n.includes('setup') && n.endsWith('.exe'));
    const winZip = findAsset(assets, (n) => n.includes('windows') && n.endsWith('.zip'));
    const macArm = findAsset(assets, (n) => n.includes('macos') && n.includes('arm64') && n.endsWith('.dmg'));
    const macIntel = findAsset(assets, (n) => n.includes('macos') && (n.includes('amd64') || n.includes('intel')) && n.endsWith('.dmg'));
    const linuxTar = findAsset(assets, (n) => n.includes('linux') && (n.endsWith('.tar.gz') || n.endsWith('.appimage')));

    const setLink = (id, asset) => {
      const el = document.getElementById(id);
      if (!el) return;
      el.href = asset ? asset.browser_download_url : RELEASES_URL;
    };

    setLink('dl-win-setup', winSetup);
    setLink('dl-win-zip', winZip);
    setLink('dl-linux-tar', linuxTar);

    const macBuildUrl =
      currentLang === 'en'
        ? `https://github.com/${REPO}/blob/main/README.en.md#building-from-source`
        : `https://github.com/${REPO}#%E6%9C%AC%E5%9C%B0%E4%BB%8E%E6%BA%90%E7%A0%81%E7%BC%96%E8%AF%91`;

    const macBadge = document.getElementById('badge-macos');
    const macDesc = document.getElementById('desc-macos');
    const macPrimary = document.getElementById('dl-mac-primary');
    const macSecondary = document.getElementById('dl-mac-secondary');
    const macMeta = document.getElementById('meta-macos');

    if (macArm || macIntel) {
      if (macBadge) macBadge.textContent = t('dl.winBadge');
      if (macDesc) macDesc.textContent = t('dl.macDesc');
      if (macPrimary) {
        macPrimary.href = macArm ? macArm.browser_download_url : macIntel.browser_download_url;
        macPrimary.textContent = macArm ? t('dl.macArm') : t('dl.macIntel');
        macPrimary.removeAttribute('target');
      }
      if (macSecondary) {
        if (macArm && macIntel) {
          macSecondary.href = macIntel.browser_download_url;
          macSecondary.textContent = t('dl.macIntel');
          macSecondary.className = 'btn btn--tinted btn--sm';
          macSecondary.removeAttribute('target');
        } else {
          macSecondary.href = macBuildUrl;
          macSecondary.textContent = t('dl.macBuildGuide');
          macSecondary.className = 'btn btn--plain btn--sm';
          macSecondary.setAttribute('target', '_blank');
        }
      }
      if (macMeta) {
        const parts = [ver, 'arm64 / amd64'];
        if (macArm && macArm.size) parts.push(`DMG ${formatMB(macArm.size)}`);
        macMeta.textContent = parts.join(' · ');
      }
    } else {
      if (macBadge) macBadge.textContent = t('dl.macSourceBadge');
      if (macDesc) macDesc.textContent = t('dl.macSourceDesc');
      if (macPrimary) {
        macPrimary.href = macBuildUrl;
        macPrimary.textContent = t('dl.macBuildGuide');
        macPrimary.setAttribute('target', '_blank');
      }
      if (macSecondary) {
        macSecondary.href = `https://github.com/${REPO}/releases`;
        macSecondary.textContent = t('dl.allReleases');
        macSecondary.className = 'btn btn--plain btn--sm';
        macSecondary.setAttribute('target', '_blank');
      }
      if (macMeta) {
        macMeta.textContent = 'Go 1.26+ · Node 20+ · WKWebView';
      }
    }

    const winMeta = document.getElementById('meta-windows');
    if (winMeta) {
      const parts = [ver, 'amd64'];
      if (winSetup && winSetup.size) parts.push(`EXE ${formatMB(winSetup.size)}`);
      if (winZip && winZip.size) parts.push(`ZIP ${formatMB(winZip.size)}`);
      winMeta.textContent = parts.join(' · ');
    }

    const linuxMeta = document.getElementById('meta-linux');
    if (linuxMeta) {
      const parts = [ver, 'amd64'];
      if (linuxTar && linuxTar.size) parts.push(`TAR.GZ ${formatMB(linuxTar.size)}`);
      linuxMeta.textContent = parts.join(' · ');
    }

    // Highlight matching OS card & update hero CTA
    ['windows', 'macos', 'linux'].forEach((os) => {
      const card = document.getElementById(`card-${os}`);
      if (card) card.classList.toggle('dl-card--recommended', os === userOS);
    });

    const heroBtn = document.getElementById('hero-primary-download');
    const heroLabel = document.getElementById('hero-primary-label');
    if (heroBtn && heroLabel) {
      if (userOS === 'windows') {
        heroBtn.href = winSetup ? winSetup.browser_download_url : RELEASES_URL;
        heroLabel.textContent = t('cta.win').replace('{ver}', ver);
      } else if (userOS === 'macos') {
        if (macArm || macIntel) {
          heroBtn.href = (macArm || macIntel).browser_download_url;
          heroLabel.textContent = t('cta.mac').replace('{ver}', ver);
        } else {
          heroBtn.href = '#download';
          heroLabel.textContent = t('cta.macSource');
        }
      } else if (userOS === 'linux') {
        heroBtn.href = linuxTar ? linuxTar.browser_download_url : RELEASES_URL;
        heroLabel.textContent = t('cta.linux').replace('{ver}', ver);
      } else {
        heroBtn.href = RELEASES_URL;
        heroLabel.textContent = t('cta.generic').replace('{ver}', ver);
      }
    }
  }

  async function loadLatestRelease() {
    try {
      const cachedRaw = sessionStorage.getItem(RELEASE_CACHE_KEY);
      if (cachedRaw) {
        const cached = JSON.parse(cachedRaw);
        if (cached && cached.ts && Date.now() - cached.ts < 10 * 60 * 1000 && cached.data) {
          releaseData = cached.data;
          renderReleaseBindings();
          return;
        }
      }
    } catch {
      // Ignore cache read error
    }

    try {
      const res = await fetch(`https://api.github.com/repos/${REPO}/releases/latest`, {
        headers: { Accept: 'application/vnd.github+json' },
      });
      if (!res.ok) return;
      const data = await res.json();
      if (data && data.tag_name) {
        releaseData = data;
        try {
          sessionStorage.setItem(RELEASE_CACHE_KEY, JSON.stringify({ ts: Date.now(), data }));
        } catch {
          // Ignore cache write error
        }
        renderReleaseBindings();
      }
    } catch {
      // Graceful fallback to static version & releases URL
    }
  }

  // Lightbox controls
  const lightbox = document.getElementById('lightbox');
  const lightboxClose = document.getElementById('lightbox-close');
  const zoomBtn = document.getElementById('gallery-zoom-btn');

  function openLightbox() {
    if (!lightbox) return;
    lightbox.setAttribute('aria-hidden', 'false');
    document.body.style.overflow = 'hidden';
    if (lightboxClose) lightboxClose.focus();
  }

  function closeLightbox() {
    if (!lightbox) return;
    lightbox.setAttribute('aria-hidden', 'true');
    document.body.style.overflow = '';
    if (zoomBtn) zoomBtn.focus();
  }

  if (zoomBtn) zoomBtn.addEventListener('click', openLightbox);
  if (lightboxClose) lightboxClose.addEventListener('click', closeLightbox);
  if (lightbox) {
    lightbox.addEventListener('click', (e) => {
      if (e.target === lightbox) closeLightbox();
    });
  }

  document.addEventListener('keydown', (e) => {
    if (lightbox && lightbox.getAttribute('aria-hidden') === 'false') {
      if (e.key === 'Escape') {
        closeLightbox();
      } else if (e.key === 'ArrowLeft') {
        renderGallery(activeIndex - 1);
      } else if (e.key === 'ArrowRight') {
        renderGallery(activeIndex + 1);
      }
    }
  });

  // Gallery tabs & arrows
  document.querySelectorAll('#gallery-tabs .gallery__tab').forEach((tab) => {
    tab.addEventListener('click', () => {
      renderGallery(Number(tab.getAttribute('data-index')) || 0);
    });
  });

  const prevBtn = document.getElementById('gallery-prev');
  const nextBtn = document.getElementById('gallery-next');
  if (prevBtn) prevBtn.addEventListener('click', () => renderGallery(activeIndex - 1));
  if (nextBtn) nextBtn.addEventListener('click', () => renderGallery(activeIndex + 1));

  // Language switcher
  document.querySelectorAll('[data-lang]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const next = btn.getAttribute('data-lang');
      if (next !== 'zh-CN' && next !== 'en') return;
      currentLang = next;
      try {
        localStorage.setItem(LANG_STORAGE_KEY, next);
      } catch {
        // Ignore storage errors
      }
      applyTranslations();
    });
  });

  if (darkMedia && typeof darkMedia.addEventListener === 'function') {
    darkMedia.addEventListener('change', () => renderGallery(activeIndex));
  }

  // Initialize
  applyTranslations();
  void loadLatestRelease();
})();
