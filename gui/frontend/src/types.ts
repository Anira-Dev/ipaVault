export type Platform =
  | ''
  | 'iphone'
  | 'ipad'
  | 'macos'
  | 'appletv'
  | 'watchos'
  | 'visionos';

export interface AccountInfo {
  name: string;
  email: string;
  country?: string;
  profileId?: string;
  storeFront?: string;
}

export interface AccountProfile {
  id: string;
  label: string;
  email: string;
  name: string;
  storeFront?: string;
  country?: string;
  active: boolean;
}

export interface AddProfileLoginPayload {
  profileId?: string;
  label?: string;
  email: string;
  password: string;
  authCode?: string;
  keychainPassphrase?: string;
}

export interface BatchDownloadItem {
  appId?: number;
  bundleID?: string;
  appName?: string;
  artworkUrl?: string;
  externalVersionID?: string;
  displayVersion?: string;
  platform?: Platform;
}

export interface AppInfo {
  id: number;
  bundleID: string;
  name: string;
  version: string;
  price: number;
  purchaseDate?: string;
  platforms?: string[];
  artworkUrl?: string;
  developer?: string;
  genre?: string;
  rating?: number;
  ratingCount?: number;
  fileSizeBytes?: number;
  description?: string;
  formattedPrice?: string;
  notAvailableInStorefront?: boolean;
}

export interface SearchResult {
  count: number;
  apps: AppInfo[];
}

export interface PurchasesResult {
  count: number;
  totalCount: number;
  page: number;
  apps: AppInfo[];
}

export interface VersionListResult {
  bundleID: string;
  externalVersionIdentifiers: string[];
  sourceId?: string;
  sourceName?: string;
  preloadedMetadata?: Record<string, VersionMetadata>;
}

export interface VersionMetadata {
  externalVersionID: string;
  displayVersion: string;
  releaseDate: string;
  sizeBytes?: number;
  artworkUrl?: string;
  fromApple?: boolean;
}

export interface VersionReleaseNote {
  version: string;
  releaseDate?: string;
  notes: string;
}

export interface VersionMetadataEvent {
  requestId: string;
  externalVersionID: string;
  metadata?: VersionMetadata;
  error?: string;
}

export interface VersionMetadataBatchEvent {
  requestId: string;
  items: Record<string, VersionMetadata>;
}

export interface VersionMetadataDoneEvent {
  requestId: string;
  pausedByRateLimit?: boolean;
  skippedAssetsCar?: boolean;
}

export type DownloadStatus =
  | 'queued'
  | 'acquiring-license'
  | 'downloading'
  | 'completed'
  | 'failed'
  | 'cancelled';

export interface DownloadTask {
  id: string;
  app: AppInfo;
  platform: Platform;
  externalVersionID?: string;
  displayVersion?: string;
  outputPath?: string;
  status: DownloadStatus;
  stage?: string;
  progress: number;
  downloadedBytes?: number;
  totalBytes?: number;
  speedBytesPerSec?: number;
  statusMessage: string;
  error?: string;
  startedAt: string;
  completedAt?: string;
  purchased?: boolean;
}

export type LanguagePreference = 'auto' | 'zh-CN' | 'en';
export type ProxyMode = 'direct' | 'system' | 'custom';
export type GlassMode = 'liquid' | 'frosted' | 'solid';

export interface VersionSourceConfig {
  id: string;
  name: string;
  type: 'apple' | 'custom';
  urlTemplate?: string;
  enabled: boolean;
}

export interface VersionSourceCheckResult {
  id: string;
  ok: boolean;
  count: number;
  durationMs: number;
  error?: string;
}

export const DEFAULT_VERSION_SOURCES: VersionSourceConfig[] = [
  { id: 'apple', name: 'Apple App Store', type: 'apple', enabled: true },
  {
    id: 'bilin',
    name: 'Bilin',
    type: 'custom',
    urlTemplate: 'https://apis.bilin.eu.org/history/{id}',
    enabled: true,
  },
  {
    id: 'timbrd',
    name: 'Timbrd',
    type: 'custom',
    urlTemplate: 'https://api.timbrd.com/apple/app-version/index.php?id={id}',
    enabled: true,
  },
  {
    id: 'agzy',
    name: 'Agzy',
    type: 'custom',
    urlTemplate: 'https://app.agzy.cn/searchVersion?appid={id}',
    enabled: true,
  },
  {
    id: 'iosdump',
    name: 'iosdump',
    type: 'custom',
    urlTemplate: 'https://iosdump.apdoilaan.work/history/{appId}',
    enabled: true,
  },
];

export interface AppSettings {
  ipatoolPath: string;
  downloadDir: string;
  defaultPlatform: Platform;
  autoPurchase: boolean;
  demoMode: boolean;
  language: LanguagePreference;
  includeAccountInFilename: boolean;
  autoLoadVersionMetadata: boolean;
  maxConcurrentDownloads: number;
  privacyMode: boolean;
  stripMetadataOnDownload: boolean;
  autoCheckUpdates: boolean;
  closeToTray: boolean;
  showLogs?: boolean;
  glassMode?: GlassMode;
  proxyMode?: ProxyMode;
  proxyUrl?: string;
  versionSources?: VersionSourceConfig[];
}

export interface DroppedFilesEvent {
  source?: 'drop' | 'open';
  ipaPath?: string;
  ipaName?: string;
  pkgPath?: string;
  pkgName?: string;
  totalFiles: number;
  unsupportedCount: number;
}

export interface FileAssociationStatus {
  supported: boolean;
  associated: boolean;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  tagName: string;
  hasUpdate: boolean;
  releaseNotes?: string;
  publishedAt?: string;
  releaseUrl?: string;
  assetName?: string;
  assetUrl?: string;
  assetSize?: number;
  canAutoUpdate: boolean;
}

export interface UpdateProgress {
  stage: 'downloading' | 'installing' | 'completed' | 'error';
  progress: number;
  message: string;
}

export interface BackupImportResult {
  settings: AppSettings;
  bookmarks: VersionBookmark[];
  addedBookmarks: number;
  restored: boolean;
}

export interface BinaryStatus {
  found: boolean;
  path: string;
  version: string;
  error?: string;
}

export interface LoginPayload {
  email: string;
  password: string;
  authCode?: string;
  keychainPassphrase?: string;
}

export interface LoginResponse {
  success: boolean;
  requires2FA?: boolean;
  profileId?: string;
  account?: AccountInfo;
  error?: string;
}

export interface DownloadRequest {
  app: AppInfo;
  platform: Platform;
  externalVersionID?: string;
  displayVersion?: string;
  acquireLicense?: boolean;
  outputDir?: string;
  keychainPassphrase?: string;
}

export interface AppleDevice {
  udid: string;
  name: string;
  model: string;
  deviceClass: string;
  osVersion: string;
  connectionType: string;
}

export interface InstallRequest {
  udid: string;
  deviceName?: string;
  ipaPath: string;
  appName?: string;
  blockUpdates: boolean;
}

export type InstallStatus = 'preparing' | 'uploading' | 'installing' | 'completed' | 'failed';

export interface InstallTask {
  id: string;
  udid: string;
  deviceName: string;
  ipaPath: string;
  appName: string;
  blockUpdates: boolean;
  status: InstallStatus;
  stage?: string;
  stagePercent?: number;
  progress: number;
  statusMessage: string;
  error?: string;
  startedAt: string;
  completedAt?: string;
}

export interface VersionBookmark {
  id: string;
  appId: number;
  bundleID: string;
  appName: string;
  developer?: string;
  artworkUrl?: string;
  platform: Platform;
  externalVersionID?: string;
  displayVersion: string;
  sizeBytes?: number;
  tag?: string;
  note?: string;
  createdAt: string;
}

export type LogLevel = 'info' | 'success' | 'warn' | 'error';
export type LogCategory = 'auth' | 'download' | 'install' | 'bookmark' | 'system';

export interface LogEntry {
  id: string;
  timestamp: string;
  level: LogLevel;
  category: LogCategory;
  message: string;
  detail?: string;
}

export interface LocalPackage {
  fileName: string;
  path: string;
  ext: string;
  sizeBytes: number;
  modifiedAt: string;
  appName: string;
  bundleID?: string;
  version?: string;
  appId?: number;
  artworkUrl?: string;
  platform?: Platform;
  hasStoreMetadata?: boolean;
}

export interface PackageEntry {
  path: string;
  sizeBytes: number;
  isDir?: boolean;
}

export interface PackageDetail {
  fileName: string;
  path: string;
  ext: string;
  sizeBytes: number;
  modifiedAt: string;
  appName: string;
  bundleID?: string;
  appId?: number;
  artworkUrl?: string;
  platform?: Platform;
  clientLabel?: string;
  storeVersion?: string;
  bundleVersion?: string;
  buildNumber?: string;
  externalVersionID?: string;
  appleId?: string;
  appleIdMasked?: string;
  purchaseDate?: string;
  artistName?: string;
  genre?: string;
  supportedDevices?: string[];
  minimumOSVersion?: string;
  sdkName?: string;
  xcodeVersion?: string;
  hasFairPlaySinf: boolean;
  hasStoreMetadata: boolean;
  entryCount: number;
  entries?: PackageEntry[];
}

export interface IpatoolBridge {
  getSystemInfo: () => Promise<{ platform: string; isDark: boolean }>;
  getSettings: () => Promise<AppSettings>;
  updateSettings: (patch: Partial<AppSettings>) => Promise<AppSettings>;
  checkBinary: (customPath?: string) => Promise<BinaryStatus>;
  pickFolder: () => Promise<string | null>;
  pickBinary: () => Promise<string | null>;
  revealFile: (filePath: string) => Promise<void>;
  openFolder: (dirPath: string) => Promise<void>;
  getAccountInfo: (keychainPassphrase?: string) => Promise<AccountInfo | null>;
  login: (payload: LoginPayload) => Promise<LoginResponse>;
  revoke: (keychainPassphrase?: string) => Promise<{ success: boolean }>;
  search: (params: {
    term: string;
    platform: Platform;
    limit: number;
    keychainPassphrase?: string;
  }) => Promise<SearchResult>;
  listPurchases: (params: {
    page: number;
    maxResults: number;
    platform: Platform;
    keychainPassphrase?: string;
  }) => Promise<PurchasesResult>;
  listVersions: (params: {
    id: number;
    bundleID: string;
    platform: Platform;
    keychainPassphrase?: string;
  }) => Promise<VersionListResult>;
  getVersionMetadata: (params: {
    id: number;
    bundleID: string;
    externalVersionID: string;
    platform: Platform;
    keychainPassphrase?: string;
  }) => Promise<VersionMetadata>;
  purchase: (params: {
    id: number;
    bundleID: string;
    platform: Platform;
    keychainPassphrase?: string;
  }) => Promise<{ success: boolean }>;
  listDownloads: () => Promise<DownloadTask[]>;
  startDownload: (request: DownloadRequest) => Promise<DownloadTask>;
  cancelDownload: (taskId: string) => Promise<boolean>;
  clearFinishedDownloads: () => Promise<DownloadTask[]>;
  showAppContextMenu: (appItem: AppInfo) => Promise<void>;
  onDownloadUpdated: (cb: (task: DownloadTask) => void) => () => void;
  onMenuAction: (cb: (action: string) => void) => () => void;
  onContextAppAction: (
    cb: (payload: { action: 'download' | 'versions' | 'purchase'; app: AppInfo }) => void,
  ) => () => void;
  onThemeUpdated: (cb: (payload: { isDark: boolean }) => void) => () => void;
}

declare global {
  interface Window {
    ipatool?: IpatoolBridge;
  }
}

export const PLATFORM_OPTIONS: Array<{ value: Platform; label: string; shortLabel: string }> = [
  { value: 'iphone', label: 'iOS', shortLabel: 'iOS' },
  { value: 'ipad', label: 'iPadOS', shortLabel: 'iPadOS' },
  { value: 'macos', label: 'macOS', shortLabel: 'macOS' },
  { value: 'appletv', label: 'tvOS', shortLabel: 'tvOS' },
  { value: 'watchos', label: 'watchOS', shortLabel: 'watchOS' },
  { value: 'visionos', label: 'visionOS', shortLabel: 'visionOS' },
];

export const DEMO_ACCOUNT: AccountInfo = {
  name: 'Alex Morgan',
  email: 'alex.morgan@icloud.com',
};

export const DEMO_APPS: AppInfo[] = [
  {
    id: 389801252,
    bundleID: 'com.burbn.instagram',
    name: 'Instagram',
    version: '374.0.0',
    price: 0,
    developer: 'Instagram, Inc.',
    genre: 'Photo & Video',
    rating: 4.7,
    fileSizeBytes: 286400000,
    formattedPrice: 'Free',
    platforms: ['iphone', 'ipad'],
    purchaseDate: '2025-11-18T09:12:00Z',
    description: 'Bringing you closer to the people and things you love.',
  },
  {
    id: 414478124,
    bundleID: 'com.tencent.xin',
    name: 'WeChat',
    version: '8.0.57',
    price: 0,
    developer: 'WeChat',
    genre: 'Social Networking',
    rating: 4.5,
    fileSizeBytes: 512000000,
    formattedPrice: 'Free',
    platforms: ['iphone', 'ipad', 'watchos'],
    purchaseDate: '2025-09-02T14:30:00Z',
    description: 'Messaging, voice & video calls, Moments, and Mini Programs.',
  },
  {
    id: 836500024,
    bundleID: 'com.tencent.xinWeChat',
    name: 'WeChat for Mac',
    version: '4.0.3',
    price: 0,
    developer: 'WeChat',
    genre: 'Social Networking',
    rating: 4.4,
    fileSizeBytes: 248000000,
    formattedPrice: 'Free',
    platforms: ['macos'],
    purchaseDate: '2026-01-14T10:20:00Z',
    description: 'Native macOS client for messaging and file transfers.',
  },
  {
    id: 544007664,
    bundleID: 'com.google.ios.youtube',
    name: 'YouTube',
    version: '20.14.2',
    price: 0,
    developer: 'Google',
    genre: 'Photo & Video',
    rating: 4.7,
    fileSizeBytes: 312000000,
    formattedPrice: 'Free',
    platforms: ['iphone', 'ipad', 'appletv'],
    purchaseDate: '2025-06-21T16:45:00Z',
    description: 'Watch, upload, and share videos across all your devices.',
  },
  {
    id: 324684580,
    bundleID: 'com.spotify.client',
    name: 'Spotify',
    version: '9.0.28',
    price: 0,
    developer: 'Spotify AB',
    genre: 'Music',
    rating: 4.8,
    fileSizeBytes: 194000000,
    formattedPrice: 'Free',
    platforms: ['iphone', 'ipad', 'watchos', 'appletv'],
    purchaseDate: '2025-03-09T08:00:00Z',
    description: 'Listen to songs, albums, playlists, and podcasts.',
  },
  {
    id: 904280696,
    bundleID: 'com.culturedcode.ThingsiPhone',
    name: 'Things 3',
    version: '3.21.4',
    price: 9.99,
    developer: 'Cultured Code GmbH & Co. KG',
    genre: 'Productivity',
    rating: 4.9,
    fileSizeBytes: 42000000,
    formattedPrice: '$9.99',
    platforms: ['iphone', 'watchos'],
    purchaseDate: '2024-12-11T19:00:00Z',
    description: 'Award-winning personal task manager built for Apple platforms.',
  },
];

export const DEMO_VERSIONS: Record<
  string,
  Array<{ id: string; display: string; date: string; sizeBytes: number; notes?: string }>
> = {
  default: [
    {
      id: '873420194',
      display: '3.21.4',
      date: '2026-11-12T10:00:00Z',
      sizeBytes: 44040192,
      notes: '• 优化启动速度与内存占用\n• 修复部分设备深色模式显示问题',
    },
    {
      id: '871194022',
      display: '3.21.3',
      date: '2026-09-24T10:00:00Z',
      sizeBytes: 43201331,
      notes: '• 适配最新系统特性\n• 提升后台同步稳定性并修复若干已知问题',
    },
    {
      id: '868901445',
      display: '3.21.0',
      date: '2026-07-08T10:00:00Z',
      sizeBytes: 41943040,
      notes: '• 全新界面视觉升级\n• 新增多项实用功能与快捷操作',
    },
    { id: '864209110', display: '3.20.5', date: '2026-04-19T10:00:00Z', sizeBytes: 39845888 },
    { id: '859881203', display: '3.20.0', date: '2026-01-30T10:00:00Z', sizeBytes: 38168166 },
  ],
};

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '';
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(value >= 100 || unit === 0 ? 0 : 1)} ${units[unit]}`;
}

export function formatSpeed(bytesPerSec?: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '';
  const formatted = formatBytes(bytesPerSec);
  return formatted ? `${formatted}/s` : '';
}

export function formatEta(remainingBytes: number, bytesPerSec: number, locale: 'zh-CN' | 'en'): string {
  if (remainingBytes <= 0 || bytesPerSec <= 0) return '';
  const secs = Math.ceil(remainingBytes / bytesPerSec);
  if (!Number.isFinite(secs) || secs <= 0 || secs > 86400) return '';
  const mins = Math.floor(secs / 60);
  const rem = secs % 60;
  if (locale === 'zh-CN') {
    if (mins >= 60) {
      const hrs = Math.floor(mins / 60);
      return `剩余 ${hrs} 小时 ${mins % 60} 分`;
    }
    return mins > 0 ? `剩余 ${mins} 分 ${rem} 秒` : `剩余 ${rem} 秒`;
  }
  if (mins >= 60) {
    const hrs = Math.floor(mins / 60);
    return `${hrs}h ${mins % 60}m left`;
  }
  return mins > 0 ? `${mins}m ${rem}s left` : `${rem}s left`;
}

export function formatDate(iso?: string): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleDateString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
  });
}

const FREE_PRICE_RE = /^(free|免费|免費|無料|무료|kostenlos|gratuit|gratis)$/i;

export function formatPrice(app: AppInfo): string {
  const formatted = app.formattedPrice?.trim();
  if ((!app.price || app.price === 0) && (!formatted || FREE_PRICE_RE.test(formatted))) {
    return 'Free';
  }
  if (formatted) return formatted;
  if (!app.price || app.price === 0) return 'Free';
  return app.price.toFixed(2);
}

const COUNTRY_NAMES_ZH: Record<string, string> = {
  CN: '中国大陆',
  US: '美国',
  JP: '日本',
  HK: '中国香港',
  TW: '中国台湾',
  GB: '英国',
  CA: '加拿大',
  AU: '澳大利亚',
  SG: '新加坡',
  KR: '韩国',
  DE: '德国',
  FR: '法国',
};

const COUNTRY_NAMES_EN: Record<string, string> = {
  CN: 'China Mainland',
  US: 'United States',
  JP: 'Japan',
  HK: 'Hong Kong',
  TW: 'Taiwan',
  GB: 'United Kingdom',
  CA: 'Canada',
  AU: 'Australia',
  SG: 'Singapore',
  KR: 'South Korea',
  DE: 'Germany',
  FR: 'France',
};

export function maskEmail(email?: string): string {
  const s = (email || '').trim();
  if (!s) return '';
  const idx = s.indexOf('@');
  if (idx < 0) return s.length <= 2 ? '***' : `${s.slice(0, 2)}***`;
  const local = s.slice(0, idx);
  const domain = s.slice(idx + 1);
  return local.length <= 2 ? `***@${domain}` : `${local.slice(0, 2)}***@${domain}`;
}

const PACKAGE_EXT_SUFFIX_RE = /\.(?:ipa|pkg|zip|dmg|app)$/i;
const INLINE_EMAIL_RE = /(^|[\s/\\(_\[-])([a-z0-9.%+-]+)@([a-z0-9-]+(?:\.[a-z0-9-]+)+)/gi;

function escapeRegexLiteral(raw: string): string {
  return raw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function maskEmailsInText(
  input: string | undefined,
  enabled: boolean,
  knownIdentifiers?: string[],
): string {
  let text = input || '';
  if (!enabled || !text) return text;

  if (knownIdentifiers) {
    for (const rawId of knownIdentifiers) {
      const id = rawId.trim();
      if (!id || id.length < 3) continue;
      const atIdx = id.indexOf('@');
      const masked = atIdx >= 0 ? `***@${id.slice(atIdx + 1)}` : '***';
      text = text.replace(new RegExp(escapeRegexLiteral(id), 'gi'), masked);
    }
  }

  if (!text.includes('@')) return text;
  return text.replace(
    INLINE_EMAIL_RE,
    (_match, prefix: string, _local: string, rawDomain: string) => {
      const extMatch = rawDomain.match(PACKAGE_EXT_SUFFIX_RE);
      const ext = extMatch ? extMatch[0] : '';
      const domain = ext ? rawDomain.slice(0, -ext.length) : rawDomain;
      if (!domain.includes('.')) {
        return `${prefix}***@${rawDomain}`;
      }
      return `${prefix}***@${domain}${ext}`;
    },
  );
}

export function formatCountryRegion(country: string | undefined, locale: 'zh-CN' | 'en'): string {
  const code = (country || '').toUpperCase().trim();
  if (!code) return locale === 'zh-CN' ? '未知地区' : 'Unknown Region';
  const name = locale === 'zh-CN' ? COUNTRY_NAMES_ZH[code] : COUNTRY_NAMES_EN[code];
  return name ? `${name} (${code})` : code;
}

export function parseBookmarkTags(raw?: string): string[] {
  if (!raw) return [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of raw.split(/[,，、]+/)) {
    const trimmed = part.trim();
    if (trimmed && !seen.has(trimmed)) {
      seen.add(trimmed);
      out.push(trimmed);
    }
  }
  return out;
}

export function joinBookmarkTags(tags: string[]): string {
  return parseBookmarkTags(tags.join(',')).join(', ');
}

export function formatPlatformLabel(platform?: string): string {
  const key = (platform || '').toLowerCase().trim();
  switch (key) {
    case '':
    case 'iphone':
    case 'ios':
      return 'iOS';
    case 'ipad':
    case 'ipados':
      return 'iPadOS';
    case 'macos':
    case 'mac':
      return 'macOS';
    case 'appletv':
    case 'tvos':
      return 'tvOS';
    case 'watchos':
      return 'watchOS';
    case 'visionos':
      return 'visionOS';
    default:
      return platform || 'iOS';
  }
}

export function extractAppIdFromSearch(input: string): number | null {
  const trimmed = input.trim();
  if (!trimmed) return null;
  const idMatch = trimmed.match(/(?:^|[^a-zA-Z0-9])id(\d{5,})(?:\D|$)/i);
  if (idMatch) {
    const n = Number(idMatch[1]);
    return Number.isSafeInteger(n) && n > 0 ? n : null;
  }
  if (/^\d{5,}$/.test(trimmed)) {
    const n = Number(trimmed);
    return Number.isSafeInteger(n) && n > 0 ? n : null;
  }
  return null;
}
