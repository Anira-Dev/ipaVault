<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  AlertCircle,
  Bookmark,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clock,
  Download,
  ExternalLink,
  FileText,
  FolderOpen,
  Hash,
  History,
  Info,
  ListChecks,
  Loader2,
  Maximize2,
  Minimize2,
  Minus,
  PanelLeft,
  Pencil,
  Plus,
  RefreshCw,
  ScrollText,
  Search,
  Settings,
  ShoppingBag,
  Smartphone,
  Sparkles,
  Tablet,
  Trash2,
  Upload,
  User,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next';
import { wailsBridge } from './bridge';
import { useI18n } from './i18n';
import AppIcon from './components/AppIcon.vue';
import AppDetailSheet from './components/AppDetailSheet.vue';
import BatchDownloadSheet from './components/BatchDownloadSheet.vue';
import BookmarkSheet from './components/BookmarkSheet.vue';
import DirectDownloadSheet from './components/DirectDownloadSheet.vue';
import InstallSheet from './components/InstallSheet.vue';
import LiquidGlassFilter from './components/LiquidGlassFilter.vue';
import PackageDetailSheet from './components/PackageDetailSheet.vue';
import SettingsSheet from './components/SettingsSheet.vue';
import SignInSheet from './components/SignInSheet.vue';
import WirelessPairingSheet from './components/WirelessPairingSheet.vue';
import appIconUrl from './assets/appicon.png';
import {
  DEMO_ACCOUNT,
  DEMO_APPS,
  PLATFORM_OPTIONS,
  extractAppIdFromSearch,
  formatBytes,
  formatCountryRegion,
  formatDate,
  formatDeviceMetaLine,
  formatEta,
  formatPlatformLabel,
  formatPrice,
  formatSpeed,
  isDeviceOnline,
  maskEmailsInText,
  parseBookmarkTags,
  type AccountInfo,
  type AppInfo,
  type AppSettings,
  type AppleDevice,
  type BackupImportResult,
  type BatchDownloadItem,
  type DownloadTask,
  type DroppedFilesEvent,
  type InstallTask,
  type LocalPackage,
  type LogCategory,
  type LogEntry,
  type Platform,
  type UpdateCheckResult,
  type UpdateProgress,
  type VersionBookmark,
} from './types';

type NavTab = 'search' | 'purchases' | 'bookmarks' | 'downloads' | 'devices' | 'logs';

const { t, locale, setLanguagePreference } = useI18n();

const isNative = wailsBridge.isNative();
const hostPlatform = ref<'darwin' | 'windows' | 'linux'>('darwin');
const isMaximised = ref(false);
const sidebarOpen = ref(true);
const activeTab = ref<NavTab>('search');
const contentScrolled = ref(false);
const contentScrollRef = ref<HTMLElement | null>(null);

function handleContentScroll(e: Event) {
  const el = e.target as HTMLElement | null;
  contentScrolled.value = Boolean(el && el.scrollTop > 36);
}

const settings = ref<AppSettings>({
  ipatoolPath: '',
  downloadDir: '~/Downloads',
  defaultPlatform: 'iphone',
  autoPurchase: true,
  demoMode: !isNative,
  language: 'auto',
  includeAccountInFilename: false,
  autoLoadVersionMetadata: true,
  maxConcurrentDownloads: 2,
  privacyMode: false,
  stripMetadataOnDownload: false,
  autoCheckUpdates: true,
  closeToTray: false,
  showLogs: false,
  glassMode: 'solid',
  proxyMode: 'direct',
  proxyUrl: '',
});

const appVersion = ref('1.2.0');
const updateInfo = ref<UpdateCheckResult | null>(null);
const updateProgress = ref<UpdateProgress | null>(null);
const checkingUpdate = ref(false);
const applyingUpdate = ref(false);
const updateError = ref('');
const updateBannerDismissed = ref(false);

const keychainPassphrase = ref('');
const account = ref<AccountInfo | null>(null);

// Search state
const SEARCH_HISTORY_KEY = 'ipatool.searchHistory.v1';
const searchInputRef = ref<HTMLInputElement | null>(null);
const searchTerm = ref('');
const lastSearchedTerm = ref('');
const searchFocused = ref(false);
const searchComposing = ref(false);
const searchHistory = ref<string[]>(loadSearchHistory());
const platform = ref<Platform>('iphone');
const searchResults = ref<AppInfo[]>([]);
const searching = ref(false);
const searchError = ref('');
const hasSearched = ref(false);

function loadSearchHistory(): string[] {
  try {
    const raw = localStorage.getItem(SEARCH_HISTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

function persistSearchHistory(list: string[]) {
  searchHistory.value = list;
  try {
    localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(list));
  } catch {
    // Ignore storage quota errors
  }
}

function recordSearchHistory(term: string) {
  const trimmed = term.trim();
  if (!trimmed) return;
  const next = [trimmed, ...searchHistory.value.filter((item) => item.toLowerCase() !== trimmed.toLowerCase())].slice(0, 20);
  persistSearchHistory(next);
}

function removeSearchHistoryItem(term: string) {
  persistSearchHistory(searchHistory.value.filter((item) => item !== term));
}

function clearSearchHistory() {
  persistSearchHistory([]);
}

const filteredSearchHistory = computed(() => {
  const q = searchTerm.value.trim().toLowerCase();
  if (!q) return searchHistory.value.slice(0, 8);
  return searchHistory.value.filter((item) => item.toLowerCase().includes(q)).slice(0, 8);
});

const showSearchPopover = computed(() => {
  if (!searchFocused.value || searchComposing.value) return false;
  if (filteredSearchHistory.value.length === 0) return false;
  // On the Search home view with empty query, the full Recent Searches card is
  // already rendered directly below the toolbar — avoid a duplicate overlapping list.
  if (activeTab.value === 'search' && !hasSearched.value && !searchTerm.value.trim()) {
    return false;
  }
  return true;
});

// Purchases state
const purchases = ref<AppInfo[]>([]);
const purchasesQuery = ref('');
const purchasesPage = ref(1);
const purchasesTotal = ref(0);
const loadingPurchases = ref(false);
const purchasesError = ref('');
let purchasesSearchTimer: ReturnType<typeof setTimeout> | null = null;

// Downloads state
const DOWNLOADS_GROUPED_KEY = 'ipavault.downloadsGrouped.v1';
const downloads = ref<DownloadTask[]>([]);
const localPackages = ref<LocalPackage[]>([]);
const loadingLocalPackages = ref(false);
const pendingDeletePkgPath = ref<string | null>(null);
const downloadsGrouped = ref<boolean>(localStorage.getItem(DOWNLOADS_GROUPED_KEY) !== 'false');
const expandedPackageGroups = ref<Record<string, boolean>>({});
let pendingDeleteTimer: ReturnType<typeof setTimeout> | null = null;

function setDownloadsGrouped(grouped: boolean) {
  downloadsGrouped.value = grouped;
  try {
    localStorage.setItem(DOWNLOADS_GROUPED_KEY, grouped ? 'true' : 'false');
  } catch {
    // Ignore storage errors
  }
}

function togglePackageGroup(key: string) {
  expandedPackageGroups.value = {
    ...expandedPackageGroups.value,
    [key]: !expandedPackageGroups.value[key],
  };
}

interface LocalPackageGroup {
  key: string;
  appName: string;
  bundleID?: string;
  artworkUrl?: string;
  macIcon: boolean;
  totalSizeBytes: number;
  latestModifiedAt: string;
  packages: LocalPackage[];
}

const groupedLocalPackages = computed<LocalPackageGroup[]>(() => {
  const map = new Map<string, LocalPackageGroup>();
  for (const pkg of localPackages.value) {
    const key = pkg.bundleID
      ? pkg.bundleID.toLowerCase()
      : pkg.appId
        ? `id:${pkg.appId}`
        : `name:${pkg.appName.toLowerCase()}`;
    let group = map.get(key);
    if (!group) {
      group = {
        key,
        appName: pkg.appName,
        bundleID: pkg.bundleID,
        artworkUrl: pkg.artworkUrl,
        macIcon: pkg.ext === '.pkg' || pkg.platform === 'macos',
        totalSizeBytes: 0,
        latestModifiedAt: pkg.modifiedAt,
        packages: [],
      };
      map.set(key, group);
    }
    group.packages.push(pkg);
    group.totalSizeBytes += pkg.sizeBytes;
    if (!group.artworkUrl && pkg.artworkUrl) group.artworkUrl = pkg.artworkUrl;
    if (!group.bundleID && pkg.bundleID) group.bundleID = pkg.bundleID;
    if (pkg.modifiedAt > group.latestModifiedAt) group.latestModifiedAt = pkg.modifiedAt;
  }
  return Array.from(map.values());
});

// Devices & Native Install state
const devices = ref<AppleDevice[]>([]);
const loadingDevices = ref(false);
const devicesError = ref('');
const installs = ref<InstallTask[]>([]);
const installTarget = ref<{ ipaPath: string; appName: string; deviceUdid?: string } | null>(null);
const pendingInstallTarget = ref<{ ipaPath: string; appName: string; deviceUdid?: string } | null>(null);
const confirmingRemoveDeviceUdid = ref('');
const removingDeviceUdid = ref('');

// Version Bookmarks state
const bookmarks = ref<VersionBookmark[]>([]);
const selectedBookmarkTags = ref<string[]>([]);
const bookmarkDraft = ref<Partial<VersionBookmark> | null>(null);
const showBookmarkSheet = ref(false);

// Activity Logs state
const logs = ref<LogEntry[]>([]);
const logFilter = ref<'all' | LogCategory>('all');

// Modals & sheets
const selectedApp = ref<AppInfo | null>(null);
const inspectedPackagePath = ref<string | null>(null);
const showSignIn = ref(false);
const showSettings = ref(false);
const showWirelessPairing = ref(false);
const showDirectDownload = ref(false);
const showBatchDownload = ref(false);

// Toast feedback (non-intrusive, Apple HIG feedback.md)
const toastMessage = ref('');
let toastTimer: ReturnType<typeof setTimeout> | null = null;

function notify(message: string) {
  toastMessage.value = message;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toastMessage.value = '';
  }, 3200);
}

function localizedPrice(appItem: AppInfo): string {
  const raw = formatPrice(appItem);
  return raw === 'Free' ? t('search.free') : raw;
}

function localizedDownloadStatus(task: DownloadTask): string {
  if (task.error) return task.error;
  if (task.stage === 'stripping') return t('downloads.stageStripping');
  if (task.stage === 'signing') return t('downloads.stageSigning');
  switch (task.status) {
    case 'queued':
      return t('downloads.stageQueued');
    case 'acquiring-license':
      return t('downloads.stageLicense');
    case 'downloading': {
      const parts: string[] = [];
      if (task.progress > 0 && task.progress <= 100) {
        parts.push(t('downloads.downloadingPct', { pct: Math.round(task.progress) }));
      } else {
        parts.push(t('downloads.stageDownloading'));
      }
      const speedText = formatSpeed(task.speedBytesPerSec);
      if (speedText) parts.push(speedText);
      if (task.totalBytes && task.totalBytes > 0 && task.downloadedBytes && task.downloadedBytes > 0) {
        parts.push(`${formatBytes(task.downloadedBytes)} / ${formatBytes(task.totalBytes)}`);
        if (task.speedBytesPerSec && task.speedBytesPerSec > 0 && task.totalBytes > task.downloadedBytes) {
          const etaText = formatEta(task.totalBytes - task.downloadedBytes, task.speedBytesPerSec, locale.value);
          if (etaText) parts.push(etaText);
        }
      }
      return parts.join(' · ');
    }
    case 'completed':
      return t('downloads.completed');
    case 'cancelled':
      return t('downloads.cancelled');
    case 'failed':
      return t('downloads.failed');
    default:
      return task.statusMessage;
  }
}

const INSTALL_STAGE_KEYS = {
  CreatingStagingDirectory: 'install.stageCreatingStagingDirectory',
  ExtractingPackage: 'install.stageExtractingPackage',
  InspectingPackage: 'install.stageInspectingPackage',
  TakingInstallLock: 'install.stageTakingInstallLock',
  PreflightingApplication: 'install.stagePreflightingApplication',
  InstallingEmbeddedProfile: 'install.stageInstallingEmbeddedProfile',
  VerifyingApplication: 'install.stageVerifyingApplication',
  CreatingContainer: 'install.stageCreatingContainer',
  InstallingApplication: 'install.stageInstallingApplication',
  PostflightingApplication: 'install.stagePostflightingApplication',
  SandboxingApplication: 'install.stageSandboxingApplication',
  GeneratingApplicationMap: 'install.stageGeneratingApplicationMap',
} as const;

function localizedInstallStatus(task: InstallTask): string {
  if (task.error) return task.error;
  if (task.status === 'completed') return t('install.stageCompleted');
  if (task.status === 'failed') return t('install.stageFailed');
  if (task.stage === 'stripping-metadata') return t('install.stageStripping');
  if (task.status === 'preparing') return t('install.stagePreparing');
  if (task.status === 'uploading') {
    if (task.stagePercent && task.stagePercent > 0) {
      return t('install.stageUploadingPct', { pct: task.stagePercent });
    }
    return t('install.stageUploading');
  }
  if (task.stage && task.stage in INSTALL_STAGE_KEYS) {
    const key = INSTALL_STAGE_KEYS[task.stage as keyof typeof INSTALL_STAGE_KEYS];
    const label = t(key);
    return task.stagePercent && task.stagePercent > 0 ? `${label} (${task.stagePercent}%)` : label;
  }
  if (task.status === 'installing') return t('install.stageInstalling');
  return task.statusMessage;
}

function displayAccountToastName(acc: AccountInfo): string {
  if (settings.value.privacyMode) {
    return formatCountryRegion(acc.country, locale.value);
  }
  return acc.name || acc.email;
}

function displayFileText(text?: string): string {
  return maskEmailsInText(
    text,
    settings.value.privacyMode,
    account.value?.email ? [account.value.email] : undefined,
  );
}

const activeDownloadCount = computed(
  () =>
    downloads.value.filter(
      (task) =>
        task.status === 'queued' ||
        task.status === 'acquiring-license' ||
        task.status === 'downloading',
    ).length,
);

const activeInstallProgress = computed<number | null>(() => {
  const active = installs.value.filter(
    (task) =>
      task.status === 'preparing' ||
      task.status === 'uploading' ||
      task.status === 'installing',
  );
  if (active.length === 0) return null;
  const total = active.reduce((sum, task) => {
    const p = Number.isFinite(task.progress) ? task.progress : 0;
    return sum + Math.max(0, Math.min(100, p));
  }, 0);
  return Math.max(0, Math.min(99, Math.round(total / active.length)));
});

const finishedDownloadCount = computed(
  () =>
    downloads.value.filter(
      (task) =>
        task.status === 'completed' || task.status === 'failed' || task.status === 'cancelled',
    ).length,
);

const viewTitle = computed(() => {
  if (activeTab.value === 'search') return t('nav.search');
  if (activeTab.value === 'purchases') return t('nav.purchases');
  if (activeTab.value === 'bookmarks') return t('nav.bookmarks');
  if (activeTab.value === 'devices') return t('nav.devices');
  if (activeTab.value === 'logs') return t('nav.logs');
  return t('nav.downloads');
});

const bookmarkTags = computed(() => {
  const set = new Set<string>();
  for (const b of bookmarks.value) {
    for (const tagItem of parseBookmarkTags(b.tag)) {
      set.add(tagItem);
    }
  }
  return Array.from(set);
});

function toggleBookmarkTagFilter(tagName: string) {
  if (selectedBookmarkTags.value.includes(tagName)) {
    selectedBookmarkTags.value = selectedBookmarkTags.value.filter((tItem) => tItem !== tagName);
  } else {
    selectedBookmarkTags.value = [...selectedBookmarkTags.value, tagName];
  }
}

const filteredBookmarks = computed(() => {
  if (selectedBookmarkTags.value.length === 0) return bookmarks.value;
  return bookmarks.value.filter((b) => {
    const itemTags = parseBookmarkTags(b.tag);
    return selectedBookmarkTags.value.every((needed) => itemTags.includes(needed));
  });
});

const filteredLogs = computed(() => {
  if (logFilter.value === 'all') return logs.value;
  return logs.value.filter((entry) => entry.category === logFilter.value);
});

function formatLogTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString(undefined, { hour12: false });
}

const finishedInstallCount = computed(
  () => installs.value.filter((item) => item.status === 'completed' || item.status === 'failed').length,
);

const accountAvatarText = computed(() => {
  if (!account.value) return '';
  if (settings.value.privacyMode) {
    return (account.value.country || '--').toUpperCase();
  }
  const parts = account.value.name.trim().split(/\s+/);
  return parts
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase() || '')
    .join('');
});

const accountPrimaryLabel = computed(() => {
  if (!account.value) return t('account.signIn');
  if (settings.value.privacyMode) {
    return formatCountryRegion(account.value.country, locale.value);
  }
  return account.value.name;
});

const accountSecondaryLabel = computed(() => {
  if (!account.value) return t('account.appleAccount');
  if (settings.value.privacyMode) {
    return t('account.privacyHidden');
  }
  return account.value.email;
});

const purchasesOwnerLabel = computed(() => {
  if (!account.value) return t('purchases.yourAccount');
  if (settings.value.privacyMode) {
    return formatCountryRegion(account.value.country, locale.value);
  }
  return account.value.email;
});

const quickSuggestions = ['WeChat', 'Instagram', 'YouTube', 'Spotify', 'Things'];

async function refreshAccount() {
  if (settings.value.demoMode || !isNative) {
    account.value = DEMO_ACCOUNT;
    return;
  }
  try {
    account.value = await wailsBridge.getAccountInfo();
  } catch {
    account.value = null;
  }
}

async function runSearch(overrideTerm?: string) {
  if (overrideTerm === undefined && searchComposing.value) return;
  const query = (overrideTerm ?? searchTerm.value).trim();
  if (overrideTerm !== undefined) {
    searchTerm.value = overrideTerm;
  }
  if (!query) return;

  searchFocused.value = false;
  lastSearchedTerm.value = query;
  recordSearchHistory(query);
  activeTab.value = 'search';
  searching.value = true;
  searchError.value = '';
  hasSearched.value = true;

  try {
    if (settings.value.demoMode || !isNative) {
      const lower = query.toLowerCase();
      const filtered = DEMO_APPS.filter((a) => {
        const matchesQuery =
          a.name.toLowerCase().includes(lower) ||
          a.bundleID.toLowerCase().includes(lower) ||
          (a.developer || '').toLowerCase().includes(lower);
        const matchesPlatform =
          !platform.value || !a.platforms || a.platforms.includes(platform.value);
        return matchesQuery && matchesPlatform;
      });
      searchResults.value = filtered.length > 0 ? filtered : DEMO_APPS.slice(0, 4);
      return;
    }

    const directAppId = extractAppIdFromSearch(query);
    if (directAppId) {
      try {
        const lookedUp = await wailsBridge.lookupApp(directAppId, '', platform.value);
        searchResults.value = [lookedUp];
        selectedApp.value = lookedUp;
        return;
      } catch {
        // Fall back to standard catalog search if direct ID lookup fails
      }
    }

    const res = await wailsBridge.search(query, platform.value, 24);
    searchResults.value = res.apps;
  } catch (err) {
    searchError.value = err instanceof Error ? err.message : t('search.unavailableTitle');
    searchResults.value = [];
  } finally {
    searching.value = false;
  }
}

async function loadPurchases(page = 1, forceRefresh = false) {
  loadingPurchases.value = true;
  purchasesError.value = '';
  purchasesPage.value = page;

  try {
    const q = purchasesQuery.value.trim().toLowerCase();
    if (settings.value.demoMode || !isNative) {
      const filtered = DEMO_APPS.filter((a) => {
        const matchPlatform =
          !platform.value || !a.platforms || a.platforms.includes(platform.value);
        const matchQuery =
          !q ||
          a.name.toLowerCase().includes(q) ||
          a.bundleID.toLowerCase().includes(q) ||
          String(a.id).includes(q);
        return matchPlatform && matchQuery;
      });
      purchases.value = filtered;
      purchasesTotal.value = filtered.length;
      return;
    }

    const res = await wailsBridge.searchPurchases(
      purchasesQuery.value.trim(),
      page,
      25,
      platform.value,
      forceRefresh,
    );
    purchases.value = res.apps;
    purchasesTotal.value = res.totalCount;
  } catch (err) {
    purchasesError.value = err instanceof Error ? err.message : t('purchases.errorTitle');
    purchases.value = [];
  } finally {
    loadingPurchases.value = false;
  }
}

function handlePurchasesQueryInput() {
  if (purchasesSearchTimer) clearTimeout(purchasesSearchTimer);
  purchasesSearchTimer = setTimeout(() => {
    void loadPurchases(1, false);
  }, 60);
}

function clearPurchasesQuery() {
  purchasesQuery.value = '';
  if (purchasesSearchTimer) clearTimeout(purchasesSearchTimer);
  void loadPurchases(1, false);
}

async function handlePurchase(appItem: AppInfo) {
  try {
    if (settings.value.demoMode || !isNative) {
      notify(t('detail.licenseAcquiredPreview', { name: appItem.name }));
      return;
    }
    await wailsBridge.purchase(appItem, platform.value);
    notify(t('detail.licenseAcquired', { name: appItem.name }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

function upsertDownload(task: DownloadTask) {
  const idx = downloads.value.findIndex((item) => item.id === task.id);
  if (idx >= 0) {
    downloads.value[idx] = task;
  } else {
    downloads.value.unshift(task);
  }
}

async function handleStartDownload(payload: {
  app: AppInfo;
  externalVersionID?: string;
  displayVersion?: string;
}) {
  const { app: appItem, externalVersionID, displayVersion } = payload;

  if (settings.value.demoMode || !isNative) {
    const id = `demo-${Date.now()}`;
    const ext = platform.value === 'macos' ? '.pkg' : '.ipa';
    const ver = displayVersion || appItem.version || t('downloads.latest');
    const task: DownloadTask = {
      id,
      app: appItem,
      platform: platform.value,
      externalVersionID,
      displayVersion: ver,
      outputPath: `${settings.value.downloadDir}/${appItem.bundleID}_${ver}${ext}`,
      status: 'downloading',
      progress: 12,
      statusMessage: t('downloads.downloadingPct', { pct: 12 }),
      startedAt: new Date().toISOString(),
    };
    upsertDownload(task);
    notify(t('downloads.startedVersion', { name: appItem.name, version: ver }));

    let pct = 12;
    const timer = setInterval(() => {
      pct += 22;
      if (pct >= 100) {
        clearInterval(timer);
        upsertDownload({
          ...task,
          status: 'completed',
          progress: 100,
          statusMessage: t('downloads.completed'),
          completedAt: new Date().toISOString(),
        });
      } else {
        upsertDownload({
          ...task,
          progress: pct,
          statusMessage: t('downloads.downloadingPct', { pct }),
        });
      }
    }, 350);
    return;
  }

  try {
    const task = await wailsBridge.startDownload({
      app: appItem,
      platform: platform.value,
      externalVersionID,
      displayVersion,
      acquireLicense: settings.value.autoPurchase,
      outputDir: settings.value.downloadDir,
    });
    upsertDownload(task);
    notify(t('downloads.started', { name: appItem.name }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleCancelDownload(taskId: string) {
  if (settings.value.demoMode || !isNative) {
    const existing = downloads.value.find((d) => d.id === taskId);
    if (existing) {
      upsertDownload({
        ...existing,
        status: 'cancelled',
        progress: 0,
        statusMessage: t('downloads.cancelled'),
      });
    }
    return;
  }
  await wailsBridge.cancelDownload(taskId);
}

async function handleClearFinished() {
  if (settings.value.demoMode || !isNative) {
    downloads.value = downloads.value.filter(
      (task) =>
        task.status === 'queued' ||
        task.status === 'acquiring-license' ||
        task.status === 'downloading',
    );
    return;
  }
  downloads.value = await wailsBridge.clearFinishedDownloads();
}

async function refreshLocalPackages() {
  if (!isNative) return;
  loadingLocalPackages.value = true;
  try {
    localPackages.value = await wailsBridge.listLocalPackages();
  } catch {
    localPackages.value = [];
  } finally {
    loadingLocalPackages.value = false;
  }
}

async function handleDeleteLocalPackage(pkg: LocalPackage) {
  if (pendingDeletePkgPath.value !== pkg.path) {
    pendingDeletePkgPath.value = pkg.path;
    if (pendingDeleteTimer) clearTimeout(pendingDeleteTimer);
    pendingDeleteTimer = setTimeout(() => {
      if (pendingDeletePkgPath.value === pkg.path) {
        pendingDeletePkgPath.value = null;
      }
    }, 4000);
    return;
  }

  pendingDeletePkgPath.value = null;
  if (pendingDeleteTimer) {
    clearTimeout(pendingDeleteTimer);
    pendingDeleteTimer = null;
  }

  try {
    await wailsBridge.deleteLocalPackage(pkg.path);
    localPackages.value = localPackages.value.filter((p) => p.path !== pkg.path);
    notify(t('downloads.deletedPackage', { name: displayFileText(pkg.fileName) }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleViewAppFromPackage(payload: {
  appId?: number;
  bundleID?: string;
  platform?: string;
}) {
  inspectedPackagePath.value = null;
  if (!isNative) return;
  const targetPlatform = (payload.platform || platform.value || 'iphone') as Platform;
  try {
    const app = await wailsBridge.lookupApp(payload.appId || 0, payload.bundleID || '', targetPlatform);
    platform.value = targetPlatform;
    selectedApp.value = app;
  } catch (err) {
    notify(err instanceof Error ? err.message : t('search.unavailableTitle'));
  }
}

async function refreshDevices() {
  loadingDevices.value = true;
  devicesError.value = '';
  try {
    if (!isNative) {
      devices.value = [];
      return;
    }
    devices.value = await wailsBridge.listConnectedDevices();
  } catch (err) {
    devicesError.value = err instanceof Error ? err.message : t('devices.emptyTitle');
    devices.value = [];
  } finally {
    loadingDevices.value = false;
  }
}

function upsertInstall(task: InstallTask) {
  const idx = installs.value.findIndex((item) => item.id === task.id);
  if (idx >= 0) {
    installs.value[idx] = task;
  } else {
    installs.value.unshift(task);
  }
}

function openInstallSheet(ipaPath: string, appName: string, deviceUdid?: string) {
  installTarget.value = { ipaPath, appName, deviceUdid };
  if (devices.value.length === 0) {
    void refreshDevices();
  }
}

function openWirelessPairingFromInstall() {
  if (installTarget.value) {
    pendingInstallTarget.value = { ...installTarget.value };
    installTarget.value = null;
  }
  showWirelessPairing.value = true;
}

function handleWirelessPaired(udid?: string) {
  if (udid && pendingInstallTarget.value) {
    pendingInstallTarget.value = { ...pendingInstallTarget.value, deviceUdid: udid };
  }
  void refreshDevices();
}

function handleWirelessPairingClose() {
  showWirelessPairing.value = false;
  if (pendingInstallTarget.value) {
    installTarget.value = pendingInstallTarget.value;
    pendingInstallTarget.value = null;
  }
}

async function handlePickLocalIPA(deviceUdid?: string) {
  const picked = await wailsBridge.pickLocalIPA();
  if (!picked) return;
  const parts = picked.split(/[\\/]/);
  const name = parts[parts.length - 1] || picked;
  openInstallSheet(picked, name, deviceUdid);
}

async function handleRemoveWirelessDevice(dev: AppleDevice) {
  if (!dev.udid) return;
  if (confirmingRemoveDeviceUdid.value !== dev.udid) {
    confirmingRemoveDeviceUdid.value = dev.udid;
    return;
  }
  removingDeviceUdid.value = dev.udid;
  try {
    await wailsBridge.removeWirelessPairing(dev.udid);
    confirmingRemoveDeviceUdid.value = '';
    notify(t('devices.pairingRemoved', { name: dev.name }));
    await refreshDevices();
  } catch (err) {
    notify(err instanceof Error ? err.message : String(err));
  } finally {
    removingDeviceUdid.value = '';
  }
}

async function handleConfirmInstall(payload: {
  udid: string;
  deviceName: string;
  blockUpdates: boolean;
}) {
  if (!installTarget.value) return;
  const { ipaPath, appName } = installTarget.value;
  installTarget.value = null;

  try {
    const task = await wailsBridge.startInstall({
      udid: payload.udid,
      deviceName: payload.deviceName,
      ipaPath,
      appName,
      blockUpdates: payload.blockUpdates,
    });
    upsertInstall(task);
    activeTab.value = 'devices';
    notify(t('devices.started', { device: payload.deviceName, name: displayFileText(appName) }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleClearFinishedInstalls() {
  installs.value = await wailsBridge.clearFinishedInstalls();
}

function openAddBookmark(draft?: Partial<VersionBookmark>) {
  bookmarkDraft.value = draft ?? { platform: platform.value };
  showBookmarkSheet.value = true;
}

function handleBookmarkFromDetail(payload: {
  app: AppInfo;
  externalVersionID?: string;
  displayVersion?: string;
  sizeBytes?: number;
  artworkUrl?: string;
  existing?: VersionBookmark;
}) {
  if (payload.existing) {
    openAddBookmark({
      ...payload.existing,
      sizeBytes: payload.sizeBytes || payload.existing.sizeBytes,
      artworkUrl: payload.artworkUrl || payload.existing.artworkUrl || payload.app.artworkUrl,
    });
    return;
  }
  openAddBookmark({
    appId: payload.app.id,
    bundleID: payload.app.bundleID,
    appName: payload.app.name,
    developer: payload.app.developer,
    artworkUrl: payload.artworkUrl || payload.app.artworkUrl,
    platform: platform.value,
    externalVersionID: payload.externalVersionID,
    displayVersion: payload.displayVersion || payload.app.version || '',
    sizeBytes: payload.sizeBytes,
  });
}

let hydratingBookmarkSizes = false;
async function hydrateBookmarkSizesIfNeeded() {
  if (!isNative || hydratingBookmarkSizes) return;
  const needsSize = bookmarks.value.some(
    (b) => (!b.sizeBytes || b.sizeBytes <= 0) && Boolean(b.externalVersionID),
  );
  if (!needsSize) return;
  hydratingBookmarkSizes = true;
  try {
    bookmarks.value = await wailsBridge.hydrateBookmarkSizes();
  } catch {
    // Non-fatal background enrichment
  } finally {
    hydratingBookmarkSizes = false;
  }
}

async function handleSaveBookmark(item: VersionBookmark) {
  try {
    bookmarks.value = await wailsBridge.saveBookmark(item);
    showBookmarkSheet.value = false;
    bookmarkDraft.value = null;
    notify(t('bookmarks.saved'));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleDeleteBookmark(id: string) {
  bookmarks.value = await wailsBridge.deleteBookmark(id);
  notify(t('bookmarks.deleted'));
}

async function handleExportBookmarks() {
  try {
    const dest = await wailsBridge.exportBookmarks();
    if (dest) notify(t('bookmarks.exported', { path: dest }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleImportBookmarks() {
  try {
    bookmarks.value = await wailsBridge.importBookmarks();
    notify(t('bookmarks.imported'));
    void hydrateBookmarkSizesIfNeeded();
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleDownloadBookmark(bm: VersionBookmark) {
  const prevPlatform = platform.value;
  platform.value = bm.platform || 'iphone';
  await handleStartDownload({
    app: {
      id: bm.appId,
      bundleID: bm.bundleID,
      name: bm.appName,
      version: bm.displayVersion,
      price: 0,
      developer: bm.developer,
      artworkUrl: bm.artworkUrl,
    },
    externalVersionID: bm.externalVersionID,
    displayVersion: bm.displayVersion,
  });
  platform.value = prevPlatform;
}

async function handleDownloadAllBookmarks() {
  const list = filteredBookmarks.value;
  if (list.length === 0) return;
  if (isNative && !settings.value.demoMode) {
    const items: BatchDownloadItem[] = list.map((bm) => ({
      appId: bm.appId,
      bundleID: bm.bundleID,
      appName: bm.appName,
      artworkUrl: bm.artworkUrl,
      externalVersionID: bm.externalVersionID,
      displayVersion: bm.displayVersion,
      platform: bm.platform || 'iphone',
    }));
    const tasks = await wailsBridge.startBatchDownloads(items, platform.value);
    for (const task of tasks) upsertDownload(task);
    activeTab.value = 'downloads';
    notify(t('bookmarks.downloadAllStarted', { count: tasks.length }));
    return;
  }
  for (const bm of list) {
    await handleDownloadBookmark(bm);
  }
  activeTab.value = 'downloads';
}

async function handleDirectDownload(payload: {
  app: AppInfo;
  platform: Platform;
  externalVersionID?: string;
}) {
  const prevPlatform = platform.value;
  platform.value = payload.platform;
  await handleStartDownload({
    app: payload.app,
    externalVersionID: payload.externalVersionID,
  });
  platform.value = prevPlatform;
  activeTab.value = 'downloads';
}

function handleDirectInspect(payload: { app: AppInfo; platform: Platform }) {
  platform.value = payload.platform;
  selectedApp.value = payload.app;
}

async function handleBatchEnqueue(payload: { items: BatchDownloadItem[]; platform: Platform }) {
  if (payload.items.length === 0) return;
  try {
    const tasks = await wailsBridge.startBatchDownloads(payload.items, payload.platform);
    for (const task of tasks) upsertDownload(task);
    activeTab.value = 'downloads';
    notify(t('batch.started', { count: tasks.length }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

function handleAccountSwitched(acc: AccountInfo | null) {
  account.value = acc;
  purchases.value = [];
  purchasesQuery.value = '';
  purchasesTotal.value = 0;
  searchResults.value = [];
  hasSearched.value = false;
  if (acc) {
    notify(t('account.switchedTo', { name: displayAccountToastName(acc) }));
    if (activeTab.value === 'purchases') {
      void loadPurchases(1);
    }
  }
}

async function handleClearLogs() {
  logs.value = await wailsBridge.clearLogs();
}

async function handleExportLogs() {
  try {
    const dest = await wailsBridge.exportLogs();
    if (dest) notify(t('logs.exported', { path: dest }));
  } catch (err) {
    notify(err instanceof Error ? err.message : t('downloads.failed'));
  }
}

async function handleUpdateSettings(patch: Partial<AppSettings>) {
  const next: AppSettings = { ...settings.value, ...patch };
  try {
    settings.value = await wailsBridge.updateSettings(next);
  } catch (err) {
    notify(err instanceof Error ? err.message : String(err));
    return;
  }
  if (patch.language !== undefined) {
    setLanguagePreference(patch.language);
  }
  if (patch.defaultPlatform !== undefined) {
    platform.value = patch.defaultPlatform;
  }
  if (patch.downloadDir !== undefined) {
    void refreshLocalPackages();
  }
  if (patch.demoMode !== undefined) {
    await refreshAccount();
    if (activeTab.value === 'purchases') {
      await loadPurchases(1);
    }
  }
}

async function handleUpdateKeychainPassphrase(value: string) {
  keychainPassphrase.value = value;
  await wailsBridge.setKeychainPassphrase(value);
}

async function handleCheckForUpdates(silent = false) {
  if (checkingUpdate.value) return;
  checkingUpdate.value = true;
  if (!silent) updateError.value = '';
  try {
    const res = await wailsBridge.checkForUpdates();
    updateInfo.value = res;
    if (res.hasUpdate) {
      updateBannerDismissed.value = false;
    }
    if (!silent && !res.hasUpdate) {
      notify(t('settings.upToDate', { version: res.currentVersion || appVersion.value }));
    }
  } catch (err) {
    if (!silent) {
      updateError.value = err instanceof Error ? err.message : String(err);
    }
  } finally {
    checkingUpdate.value = false;
  }
}

async function handleApplyUpdate() {
  const info = updateInfo.value;
  if (!info || !info.hasUpdate || applyingUpdate.value) return;
  if (!info.canAutoUpdate || !info.assetUrl) {
    if (info.releaseUrl) {
      await wailsBridge.openExternalURL(info.releaseUrl);
    }
    return;
  }
  applyingUpdate.value = true;
  updateError.value = '';
  updateProgress.value = { stage: 'downloading', progress: 0, message: '' };
  try {
    await wailsBridge.applyUpdate(info.assetUrl, info.assetName || '');
  } catch (err) {
    applyingUpdate.value = false;
    updateError.value = err instanceof Error ? err.message : String(err);
    notify(t('settings.updateCheckFail', { error: updateError.value }));
  }
}

const APPLE_DEVICES_STORE_URL = 'ms-windows-store://pdp/?productid=9NP83LWLPZ9K';

async function openAppleDevicesStore() {
  try {
    await wailsBridge.openExternalURL(APPLE_DEVICES_STORE_URL);
  } catch {
    await wailsBridge.openExternalURL('https://apps.microsoft.com/detail/9np83lwlpz9k');
  }
}

async function handleOpenReleasePage() {
  const url = updateInfo.value?.releaseUrl || 'https://github.com/Anira-Dev/ipaVault/releases';
  await wailsBridge.openExternalURL(url);
}

async function handleBackupRestored(result: BackupImportResult) {
  const prevDir = settings.value.downloadDir;
  const prevDemo = settings.value.demoMode;
  settings.value = result.settings;
  bookmarks.value = result.bookmarks;
  setLanguagePreference(result.settings.language || 'auto');
  platform.value = result.settings.defaultPlatform || 'iphone';
  if (result.settings.downloadDir !== prevDir) {
    void refreshLocalPackages();
  }
  if (result.settings.demoMode !== prevDemo) {
    await refreshAccount();
    if (activeTab.value === 'purchases') {
      await loadPurchases(1);
    }
  }
}

async function handleToggleMaximise() {
  await wailsBridge.windowToggleMaximise();
  isMaximised.value = await wailsBridge.windowIsMaximised();
}

function handleToolbarDblClick(e: MouseEvent) {
  if (hostPlatform.value !== 'windows') return;
  const target = e.target as HTMLElement;
  if (target.closest('button, input, form')) return;
  void handleToggleMaximise();
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Tab') {
    document.documentElement.dataset.kbNav = 'true';
  }
  if (
    e.key === 'BrowserBack' ||
    e.key === 'BrowserForward' ||
    (e.altKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight'))
  ) {
    e.preventDefault();
    return;
  }
  const mod = e.metaKey || e.ctrlKey;
  if (e.key === 'Escape') {
    if (showWirelessPairing.value) return;
    if (inspectedPackagePath.value) inspectedPackagePath.value = null;
    else if (showBatchDownload.value) showBatchDownload.value = false;
    else if (showDirectDownload.value) showDirectDownload.value = false;
    else if (showBookmarkSheet.value) showBookmarkSheet.value = false;
    else if (installTarget.value) installTarget.value = null;
    else if (selectedApp.value) selectedApp.value = null;
    else if (showSettings.value) showSettings.value = false;
    else if (showSignIn.value) showSignIn.value = false;
    return;
  }
  if (!mod) return;
  if (e.key.toLowerCase() === 'k') {
    e.preventDefault();
    searchInputRef.value?.focus();
    searchInputRef.value?.select();
  } else if (e.key === ',') {
    e.preventDefault();
    showSettings.value = true;
  } else if (e.key === '1') {
    e.preventDefault();
    activeTab.value = 'search';
  } else if (e.key === '2') {
    e.preventDefault();
    activeTab.value = 'purchases';
  } else if (e.key === '3') {
    e.preventDefault();
    activeTab.value = 'bookmarks';
  } else if (e.key === '4') {
    e.preventDefault();
    activeTab.value = 'downloads';
  } else if (e.key === '5') {
    e.preventDefault();
    activeTab.value = 'devices';
  } else if (e.key === '6' && settings.value.showLogs) {
    e.preventDefault();
    activeTab.value = 'logs';
  } else if (e.shiftKey && e.key.toLowerCase() === 's') {
    e.preventDefault();
    sidebarOpen.value = !sidebarOpen.value;
  }
}

let resizeTimer: ReturnType<typeof setTimeout> | null = null;
function handleWindowResize() {
  if (hostPlatform.value !== 'windows' || !isNative) return;
  if (resizeTimer) clearTimeout(resizeTimer);
  resizeTimer = setTimeout(async () => {
    isMaximised.value = await wailsBridge.windowIsMaximised();
  }, 120);
}

// Clear keyboard-nav focus ring on pointer click or window blur (e.g. screenshot overlay)
function clearKbNav() {
  delete document.documentElement.dataset.kbNav;
}

// Prevent browser mouse side-button (Back/Forward) navigation in native desktop WebView
function handleMouseNavBlock(e: MouseEvent) {
  if (e.button === 3 || e.button === 4) {
    e.preventDefault();
    e.stopPropagation();
  }
}

let unsubDownloads = () => {};
let unsubInstalls = () => {};
let unsubDevicesUpdated = () => {};
let unsubLogs = () => {};
let unsubMenu = () => {};
let unsubUpdateProgress = () => {};
let unsubFilesDropped = () => {};
let autoUpdateTimer: ReturnType<typeof setTimeout> | null = null;

onMounted(async () => {
  window.addEventListener('keydown', handleKeydown);
  window.addEventListener('pointerdown', clearKbNav, true);
  window.addEventListener('blur', clearKbNav);
  window.addEventListener('resize', handleWindowResize);
  window.addEventListener('mousedown', handleMouseNavBlock, true);
  window.addEventListener('mouseup', handleMouseNavBlock, true);
  window.addEventListener('auxclick', handleMouseNavBlock, true);

  const sys = await wailsBridge.getSystemInfo();
  if (sys.platform === 'darwin' || sys.platform === 'windows' || sys.platform === 'linux') {
    hostPlatform.value = sys.platform;
  }
  if (hostPlatform.value === 'windows' && isNative) {
    isMaximised.value = await wailsBridge.windowIsMaximised();
  }

  settings.value = await wailsBridge.getSettings();
  appVersion.value = await wailsBridge.getAppVersion();
  setLanguagePreference(settings.value.language || 'auto');
  void wailsBridge.setUILocale(locale.value);
  platform.value = settings.value.defaultPlatform || 'iphone';
  await refreshAccount();
  downloads.value = await wailsBridge.listDownloads();
  installs.value = await wailsBridge.listInstalls();
  bookmarks.value = await wailsBridge.listBookmarks();
  logs.value = await wailsBridge.listLogs();
  if (isNative) {
    void refreshDevices();
    void refreshLocalPackages();
    if (settings.value.autoCheckUpdates) {
      autoUpdateTimer = setTimeout(() => {
        void handleCheckForUpdates(true);
      }, 2500);
    }
  }

  unsubUpdateProgress = wailsBridge.onUpdateProgress((prog) => {
    updateProgress.value = prog;
    if (prog.stage === 'error') {
      applyingUpdate.value = false;
    }
  });

  unsubDownloads = wailsBridge.onDownloadUpdated((task) => {
    upsertDownload(task);
    if (task.status === 'completed') {
      void refreshLocalPackages();
    }
  });

  unsubInstalls = wailsBridge.onInstallUpdated((task) => {
    upsertInstall(task);
  });

  unsubDevicesUpdated = wailsBridge.onDevicesUpdated((evt) => {
    if (evt?.udid) {
      let matched = false;
      devices.value = devices.value.map((d) => {
        if (d.udid !== evt.udid) return d;
        matched = true;
        return {
          ...d,
          osVersion: evt.osVersion || d.osVersion,
          model: evt.model || d.model,
          deviceClass: evt.deviceClass || d.deviceClass,
        };
      });
      if (matched) return;
    }
    void refreshDevices();
  });

  unsubLogs = wailsBridge.onLogEntry((entry) => {
    logs.value.unshift(entry);
    if (logs.value.length > 1000) logs.value.pop();
  });

  const handleIncomingPackageFiles = (evt: DroppedFilesEvent) => {
    if (evt.ipaPath) {
      const name = evt.ipaName || evt.ipaPath.split(/[\\/]/).pop() || 'package.ipa';
      if (evt.source === 'open') {
        inspectedPackagePath.value = evt.ipaPath;
        notify(t('drop.ipaOpenedDetail', { name: displayFileText(name) }));
      } else {
        openInstallSheet(evt.ipaPath, name);
        notify(t('drop.ipaOpened', { name: displayFileText(name) }));
      }
      return;
    }
    if (evt.pkgPath) {
      const name = evt.pkgName || evt.pkgPath.split(/[\\/]/).pop() || 'package.pkg';
      inspectedPackagePath.value = evt.pkgPath;
      notify(t('drop.pkgOpened', { name: displayFileText(name) }));
      return;
    }
    if (evt.source !== 'open') {
      notify(t('drop.unsupported'));
    }
  };

  unsubFilesDropped = wailsBridge.onFilesDropped(handleIncomingPackageFiles);

  if (isNative) {
    const pending = await wailsBridge.consumePendingFiles();
    if (pending) {
      handleIncomingPackageFiles(pending);
    }
  }

  unsubMenu = wailsBridge.onMenuAction((action) => {
    switch (action) {
      case 'focus-search':
        searchInputRef.value?.focus();
        break;
      case 'open-settings':
        showSettings.value = true;
        break;
      case 'open-signin':
        showSignIn.value = true;
        break;
      case 'nav-search':
        activeTab.value = 'search';
        break;
      case 'nav-purchases':
        activeTab.value = 'purchases';
        break;
      case 'nav-bookmarks':
        activeTab.value = 'bookmarks';
        break;
      case 'nav-downloads':
        activeTab.value = 'downloads';
        break;
      case 'nav-devices':
        activeTab.value = 'devices';
        break;
      case 'nav-logs':
        if (settings.value.showLogs) activeTab.value = 'logs';
        break;
      case 'toggle-sidebar':
        sidebarOpen.value = !sidebarOpen.value;
        break;
      case 'refresh':
        if (activeTab.value === 'purchases') void loadPurchases(purchasesPage.value);
        else if (activeTab.value === 'search' && searchTerm.value.trim()) void runSearch();
        break;
      case 'refresh-account':
        void refreshAccount();
        break;
    }
  });
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown);
  window.removeEventListener('pointerdown', clearKbNav, true);
  window.removeEventListener('blur', clearKbNav);
  window.removeEventListener('resize', handleWindowResize);
  window.removeEventListener('mousedown', handleMouseNavBlock, true);
  window.removeEventListener('mouseup', handleMouseNavBlock, true);
  window.removeEventListener('auxclick', handleMouseNavBlock, true);
  if (resizeTimer) clearTimeout(resizeTimer);
  if (pendingDeleteTimer) clearTimeout(pendingDeleteTimer);
  if (autoUpdateTimer) clearTimeout(autoUpdateTimer);
  unsubUpdateProgress();
  unsubDownloads();
  unsubInstalls();
  unsubDevicesUpdated();
  unsubLogs();
  unsubMenu();
  unsubFilesDropped();
});

watch(
  () => settings.value.showLogs,
  (show) => {
    if (!show && activeTab.value === 'logs') {
      activeTab.value = 'search';
    }
  },
);

watch(
  () => settings.value.glassMode,
  (mode) => {
    const resolved = mode === 'liquid' || mode === 'frosted' || mode === 'solid' ? mode : 'solid';
    document.documentElement.dataset.glassMode = resolved;
  },
  { immediate: true },
);

function handleGlassPointerMove(e: PointerEvent) {
  if (settings.value.glassMode === 'solid') return;
  const el = e.currentTarget as HTMLElement | null;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) return;
  const x = ((e.clientX - rect.left) / rect.width) * 100;
  const y = ((e.clientY - rect.top) / rect.height) * 100;
  el.style.setProperty('--glass-mx', `${x.toFixed(1)}%`);
  el.style.setProperty('--glass-my', `${y.toFixed(1)}%`);
}

function handleGlassPointerLeave(e: PointerEvent) {
  const el = e.currentTarget as HTMLElement | null;
  if (!el) return;
  el.style.removeProperty('--glass-mx');
  el.style.removeProperty('--glass-my');
}

watch(locale, (nextLocale) => {
  void wailsBridge.setUILocale(nextLocale);
});

watch(activeTab, (next) => {
  contentScrolled.value = false;
  if (contentScrollRef.value) {
    contentScrollRef.value.scrollTop = 0;
  }
  if (next === 'purchases' && purchases.value.length === 0) {
    void loadPurchases(1);
  } else if (next === 'bookmarks' && isNative) {
    void hydrateBookmarkSizesIfNeeded();
  } else if (next === 'downloads' && isNative) {
    void refreshLocalPackages();
  } else if (next === 'devices' && isNative) {
    void refreshDevices();
  }
});

watch(platform, () => {
  if (activeTab.value === 'purchases') {
    void loadPurchases(1);
  } else if (activeTab.value === 'search' && hasSearched.value) {
    const q = searchTerm.value.trim() || lastSearchedTerm.value.trim();
    if (q) void runSearch(q);
  }
});
</script>

<template>
  <LiquidGlassFilter v-if="settings.glassMode === 'liquid'" />
  <div
    class="shell"
    data-file-drop-target
    :class="[
      `platform-${hostPlatform}`,
      { 'shell--native': isNative },
      { 'shell--sidebar-hidden': !sidebarOpen },
    ]"
  >
    <!-- Functional Layer: Floating Liquid Glass Sidebar -->
    <aside
      class="sidebar glass"
      :aria-label="t('nav.primary')"
      @pointermove="handleGlassPointerMove"
      @pointerleave="handleGlassPointerLeave"
    >
      <div class="sidebar__drag">
        <div class="sidebar__brand">
          <img :src="appIconUrl" alt="" class="sidebar__brand-mark" aria-hidden="true" />
          <span>ipaVault</span>
        </div>
      </div>

      <nav class="sidebar__nav">
        <div class="sidebar__section">
          <div class="sidebar__section-title">{{ t('nav.store') }}</div>
          <button
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'search' ? 'page' : undefined"
            @click="activeTab = 'search'"
          >
            <span class="sidebar__item-left">
              <Search :size="16" />
              <span>{{ t('nav.search') }}</span>
            </span>
          </button>

          <button
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'purchases' ? 'page' : undefined"
            @click="activeTab = 'purchases'"
          >
            <span class="sidebar__item-left">
              <ShoppingBag :size="16" />
              <span>{{ t('nav.purchases') }}</span>
            </span>
          </button>

          <button
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'bookmarks' ? 'page' : undefined"
            @click="activeTab = 'bookmarks'"
          >
            <span class="sidebar__item-left">
              <Bookmark :size="16" />
              <span>{{ t('nav.bookmarks') }}</span>
            </span>
          </button>
        </div>

        <div class="sidebar__section">
          <div class="sidebar__section-title">{{ t('nav.activity') }}</div>
          <button
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'downloads' ? 'page' : undefined"
            @click="activeTab = 'downloads'"
          >
            <span class="sidebar__item-left">
              <Download :size="16" />
              <span>{{ t('nav.downloads') }}</span>
            </span>
            <span v-if="activeDownloadCount > 0" class="sidebar__badge">
              {{ activeDownloadCount }}
            </span>
          </button>

          <button
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'devices' ? 'page' : undefined"
            @click="activeTab = 'devices'"
          >
            <span class="sidebar__item-left">
              <Smartphone :size="16" />
              <span>{{ t('nav.devices') }}</span>
            </span>
            <span v-if="activeInstallProgress !== null" class="sidebar__badge">
              {{ activeInstallProgress }}%
            </span>
          </button>

          <button
            v-if="settings.showLogs"
            type="button"
            class="sidebar__item"
            :aria-current="activeTab === 'logs' ? 'page' : undefined"
            @click="activeTab = 'logs'"
          >
            <span class="sidebar__item-left">
              <ScrollText :size="16" />
              <span>{{ t('nav.logs') }}</span>
            </span>
          </button>
        </div>
      </nav>

      <div class="sidebar__account">
        <button type="button" class="account-pill" @click="showSignIn = true">
          <span
            class="account-pill__avatar"
            :class="{ 'account-pill__avatar--signed-in': Boolean(account) }"
            aria-hidden="true"
          >
            <template v-if="account">{{ accountAvatarText }}</template>
            <User v-else :size="16" />
          </span>
          <span class="account-pill__meta">
            <div class="account-pill__name" style="display: flex; align-items: center; gap: 6px">
              <span style="overflow: hidden; text-overflow: ellipsis">{{ accountPrimaryLabel }}</span>
              <span
                v-if="account?.country && !settings.privacyMode"
                class="status-pill"
                style="padding: 1px 6px; font-size: var(--text-caption)"
              >
                {{ account.country }}
              </span>
            </div>
            <div class="account-pill__sub">
              {{ accountSecondaryLabel }}
            </div>
          </span>
        </button>
      </div>
    </aside>

    <!-- Content Pane -->
    <div class="main">
      <!-- Scroll Edge Effect (Apple HIG liquid-glass.md: soft feather beneath floating toolbar) -->
      <div class="scroll-edge-top" aria-hidden="true" />

      <!-- Functional Layer: Floating Liquid Glass Top Toolbar -->
      <header class="toolbar" @dblclick="handleToolbarDblClick">
        <div
          class="toolbar__left glass-pill"
          :class="{ 'toolbar__left--compact': !contentScrolled }"
          @pointermove="handleGlassPointerMove"
          @pointerleave="handleGlassPointerLeave"
        >
          <button
            type="button"
            class="icon-btn icon-btn--pill toolbar__sidebar-toggle"
            :aria-label="t('nav.toggleSidebar')"
            :title="t('nav.toggleSidebarTip')"
            @click="sidebarOpen = !sidebarOpen"
          >
            <PanelLeft :size="17" />
          </button>
          <h1 class="toolbar__title" :class="{ 'toolbar__title--hidden': !contentScrolled }">
            {{ viewTitle }}
          </h1>
        </div>

        <div class="toolbar__right">
          <form
            class="toolbar__search glass-pill"
            @submit.prevent="runSearch()"
            @pointermove="handleGlassPointerMove"
            @pointerleave="handleGlassPointerLeave"
          >
            <Search :size="14" class="toolbar__search-icon" />
            <input
              ref="searchInputRef"
              v-model="searchTerm"
              type="search"
              class="toolbar__search-input"
              :placeholder="t('search.placeholder')"
              :aria-label="t('search.title')"
              @focus="searchFocused = true"
              @blur="searchFocused = false; searchComposing = false"
              @compositionstart="searchComposing = true"
              @compositionend="searchComposing = false"
              @keydown.esc="searchFocused = false; searchInputRef?.blur()"
            />
            <button
              v-if="searchTerm"
              type="button"
              class="toolbar__search-clear"
              :aria-label="t('search.clear')"
              @click="searchTerm = ''"
            >
              <X :size="13" />
            </button>

            <div
              v-if="showSearchPopover"
              class="search-popover glass-panel"
              @mousedown.prevent
            >
              <div class="search-popover__header">
                <span>{{ t('search.recentTitle') }}</span>
                <button
                  type="button"
                  class="btn btn--plain"
                  style="min-height: 20px; font-size: var(--text-caption); padding: 0 4px"
                  @click="clearSearchHistory"
                >
                  {{ t('search.clearHistory') }}
                </button>
              </div>
              <div
                v-for="item in filteredSearchHistory"
                :key="item"
                class="search-popover__item"
                @click="runSearch(item)"
              >
                <span style="display: inline-flex; align-items: center; gap: 8px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap">
                  <Clock :size="13" style="color: var(--label-2); flex-shrink: 0" />
                  <span>{{ item }}</span>
                </span>
                <button
                  type="button"
                  class="history-chip__del"
                  :aria-label="t('search.removeHistoryItem')"
                  @click.stop="removeSearchHistoryItem(item)"
                >
                  <X :size="12" />
                </button>
              </div>
            </div>
          </form>

          <button
            type="button"
            class="icon-btn glass-pill glass-pill--icon"
            :aria-label="t('nav.settings')"
            :title="t('nav.settingsTip')"
            @click="showSettings = true"
            @pointermove="handleGlassPointerMove"
            @pointerleave="handleGlassPointerLeave"
          >
            <Settings :size="17" />
          </button>

          <div
            v-if="hostPlatform === 'windows' && isNative"
            class="window-controls glass-pill"
            @pointermove="handleGlassPointerMove"
            @pointerleave="handleGlassPointerLeave"
          >
            <button
              type="button"
              class="win-btn"
              :aria-label="t('window.minimise')"
              :title="t('window.minimise')"
              @click="wailsBridge.windowMinimise()"
            >
              <Minus :size="14" />
            </button>
            <button
              type="button"
              class="win-btn"
              :aria-label="isMaximised ? t('window.restore') : t('window.maximise')"
              :title="isMaximised ? t('window.restore') : t('window.maximise')"
              @click="handleToggleMaximise"
            >
              <Minimize2 v-if="isMaximised" :size="13" />
              <Maximize2 v-else :size="13" />
            </button>
            <button
              type="button"
              class="win-btn win-btn--close"
              :aria-label="t('window.close')"
              :title="t('window.close')"
              @click="wailsBridge.windowClose()"
            >
              <X :size="15" />
            </button>
          </div>
        </div>
      </header>

      <!-- Opaque Content Layer -->
      <main ref="contentScrollRef" class="content" @scroll.passive="handleContentScroll">
        <div class="content__inner">
          <!-- Non-intrusive In-App Update Banner -->
          <div
            v-if="updateInfo && updateInfo.hasUpdate && !updateBannerDismissed"
            class="banner"
            style="border-color: var(--accent); margin-bottom: 14px"
          >
            <div class="banner__left">
              <Download :size="18" class="banner__icon" />
              <div>
                <div class="banner__title">
                  {{ t('settings.updateAvailableTitle', { version: updateInfo.latestVersion }) }}
                </div>
                <div class="banner__desc">
                  <template v-if="applyingUpdate && updateProgress">
                    {{
                      updateProgress.stage === 'installing'
                        ? t('settings.updateInstalling')
                        : t('settings.updateDownloadingPct', { pct: Math.round(updateProgress.progress) })
                    }}
                  </template>
                  <template v-else>
                    {{
                      t('settings.updateAvailableDesc', {
                        current: appVersion,
                        latest: updateInfo.latestVersion,
                      })
                    }}
                  </template>
                </div>
              </div>
            </div>
            <div class="banner__actions">
              <button
                v-if="updateInfo.canAutoUpdate"
                type="button"
                class="btn btn--prominent"
                :disabled="applyingUpdate"
                @click="handleApplyUpdate"
              >
                <Loader2 v-if="applyingUpdate" :size="14" class="spin" />
                {{ t('settings.updateNowBtn') }}
              </button>
              <button
                v-else
                type="button"
                class="btn btn--prominent"
                @click="handleOpenReleasePage"
              >
                {{ t('settings.updateDownloadBtn') }}
              </button>
              <button
                v-if="updateInfo.releaseUrl"
                type="button"
                class="btn btn--tinted"
                @click="handleOpenReleasePage"
              >
                {{ t('settings.viewReleaseNotes') }}
              </button>
              <button
                v-if="!applyingUpdate"
                type="button"
                class="btn btn--plain"
                @click="updateBannerDismissed = true"
              >
                {{ t('settings.updateDismiss') }}
              </button>
            </div>
          </div>

          <!-- Preview Mode / Sign-In Inline Banner -->
          <div v-if="settings.demoMode" class="banner">
            <div class="banner__left">
              <Sparkles :size="18" class="banner__icon" />
              <div>
                <div class="banner__title">{{ t('banner.previewTitle') }}</div>
                <div class="banner__desc">
                  {{ isNative ? t('banner.previewNativeDesc') : t('banner.previewWebDesc') }}
                </div>
              </div>
            </div>
            <div class="banner__actions">
              <button
                v-if="isNative"
                type="button"
                class="btn btn--tinted"
                @click="handleUpdateSettings({ demoMode: false })"
              >
                {{ t('banner.useLive') }}
              </button>
              <button type="button" class="btn btn--plain" @click="showSettings = true">
                {{ t('nav.settings') }}
              </button>
            </div>
          </div>

          <div v-else-if="!account" class="banner">
            <div class="banner__left">
              <AlertCircle :size="18" class="banner__icon banner__icon--warn" />
              <div>
                <div class="banner__title">{{ t('banner.signInRequiredTitle') }}</div>
                <div class="banner__desc">{{ t('banner.signInRequiredDesc') }}</div>
              </div>
            </div>
            <div class="banner__actions">
              <button type="button" class="btn btn--prominent" @click="showSignIn = true">
                {{ t('account.signIn') }}
              </button>
            </div>
          </div>

          <!-- VIEW 1: SEARCH -->
          <section v-if="activeTab === 'search'" :aria-label="t('search.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('search.title') }}</h2>
                <p class="view-header__subtitle">{{ t('search.subtitle') }}</p>
              </div>
              <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                <div class="segmented" role="group" :aria-label="t('search.targetPlatform')">
                  <button
                    v-for="opt in PLATFORM_OPTIONS"
                    :key="opt.value"
                    type="button"
                    :aria-pressed="platform === opt.value"
                    @click="platform = opt.value"
                  >
                    {{ opt.shortLabel }}
                  </button>
                </div>
                <button type="button" class="btn btn--tinted" @click="showDirectDownload = true">
                  <Hash :size="14" />
                  {{ t('direct.btn') }}
                </button>
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--tinted"
                  @click="showBatchDownload = true"
                >
                  <ListChecks :size="14" />
                  {{ t('batch.btn') }}
                </button>
              </div>
            </div>

            <div v-if="searching" class="empty-state">
              <Loader2 :size="28" class="spin" style="color: var(--accent-text); margin-bottom: 12px" />
              <h3 class="empty-state__title">{{ t('search.searchingTitle') }}</h3>
              <p class="empty-state__desc">
                {{ t('search.searchingDesc', { platform: formatPlatformLabel(platform) }) }}
              </p>
            </div>

            <div v-else-if="searchError" class="empty-state">
              <div class="empty-state__icon">
                <AlertCircle :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('search.unavailableTitle') }}</h3>
              <p class="empty-state__desc">{{ searchError }}</p>
              <button type="button" class="btn btn--prominent btn--lg" @click="runSearch()">
                {{ t('search.tryAgain') }}
              </button>
            </div>

            <template v-else-if="!hasSearched">
              <!-- Returning user with search history: show clean Recent Searches directly without redundant onboarding card -->
              <div v-if="searchHistory.length > 0">
                <div class="list-section-bar" style="margin-top: 0">
                  <div class="list-section-header">{{ t('search.recentTitle') }}</div>
                  <button type="button" class="btn btn--plain" @click="clearSearchHistory">
                    {{ t('search.clearHistory') }}
                  </button>
                </div>
                <div class="list" style="padding: 16px">
                  <div class="quick-chips" style="justify-content: flex-start">
                    <span v-for="term in searchHistory" :key="term" class="history-chip">
                      <button type="button" class="history-chip__btn" @click="runSearch(term)">
                        <Clock :size="12" style="color: var(--label-2)" />
                        <span>{{ term }}</span>
                      </button>
                      <button
                        type="button"
                        class="history-chip__del"
                        :aria-label="t('search.removeHistoryItem')"
                        @click="removeSearchHistoryItem(term)"
                      >
                        <X :size="12" />
                      </button>
                    </span>
                  </div>
                </div>
              </div>

              <!-- First-time user (no search history): show onboarding empty state & quick suggestions -->
              <div v-else class="empty-state">
                <div class="empty-state__icon">
                  <Search :size="24" />
                </div>
                <h3 class="empty-state__title">{{ t('search.emptyTitle') }}</h3>
                <p class="empty-state__desc">{{ t('search.emptyDesc') }}</p>
                <div class="quick-chips">
                  <button
                    v-for="term in quickSuggestions"
                    :key="term"
                    type="button"
                    class="chip"
                    @click="runSearch(term)"
                  >
                    {{ term }}
                  </button>
                </div>
              </div>
            </template>

            <div v-else-if="searchResults.length === 0" class="empty-state">
              <div class="empty-state__icon">
                <Search :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('search.noResultsTitle') }}</h3>
              <p class="empty-state__desc">
                {{ t('search.noResultsDesc', { term: searchTerm, platform: formatPlatformLabel(platform) }) }}
              </p>
            </div>

            <div v-else class="app-grid">
              <article
                v-for="item in searchResults"
                :key="`${item.id}-${item.bundleID}`"
                class="app-card"
                tabindex="0"
                @click="selectedApp = item"
                @keydown.enter.prevent="selectedApp = item"
              >
                <AppIcon
                  :name="item.name"
                  :artwork-url="item.artworkUrl"
                  :size="54"
                  :mac-icon="platform === 'macos'"
                />
                <div class="app-card__body">
                  <div class="app-card__title">{{ item.name }}</div>
                  <div class="app-card__meta">
                    {{ item.developer || item.bundleID }}
                  </div>
                  <div class="app-card__sub">
                    <span>v{{ item.version || '—' }}</span>
                    <span>·</span>
                    <span class="app-card__bundle">{{ item.bundleID }}</span>
                  </div>
                </div>
                <div class="app-card__actions" @click.stop>
                  <button
                    type="button"
                    class="btn btn--tinted"
                    @click="handleStartDownload({ app: item })"
                  >
                    {{ t('search.get') }}
                  </button>
                  <span class="price-tag">{{ localizedPrice(item) }}</span>
                </div>
              </article>
            </div>
          </section>

          <!-- VIEW 2: PURCHASES -->
          <section v-else-if="activeTab === 'purchases'" :aria-label="t('purchases.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('purchases.title') }}</h2>
                <p class="view-header__subtitle">
                  {{
                    t('purchases.subtitle', {
                      account: purchasesOwnerLabel,
                    })
                  }}
                  <span v-if="purchasesTotal > 0">
                    · {{ t('purchases.total', { count: purchasesTotal }) }}
                  </span>
                </p>
              </div>
              <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                <div class="segmented" role="group" :aria-label="t('purchases.filterPlatform')">
                  <button
                    v-for="opt in PLATFORM_OPTIONS.filter((p) => p.value !== 'watchos')"
                    :key="opt.value"
                    type="button"
                    :aria-pressed="platform === opt.value"
                    @click="platform = opt.value"
                  >
                    {{ opt.shortLabel }}
                  </button>
                </div>
                <button
                  type="button"
                  class="icon-btn icon-btn--surface"
                  :aria-label="t('purchases.refresh')"
                  :title="t('purchases.refresh')"
                  :disabled="loadingPurchases"
                  @click="loadPurchases(1, true)"
                >
                  <RefreshCw :size="15" :class="{ spin: loadingPurchases }" />
                </button>
              </div>
            </div>

            <div style="margin-bottom: 16px">
              <div class="inline-search">
                <Search :size="15" class="toolbar__search-icon" style="top: 50%; transform: translateY(-50%)" />
                <input
                  v-model="purchasesQuery"
                  type="search"
                  class="inline-search__input"
                  :placeholder="t('purchases.searchPlaceholder')"
                  :aria-label="t('purchases.searchPlaceholder')"
                  @input="handlePurchasesQueryInput"
                  @keydown.enter.prevent="loadPurchases(1, false)"
                />
                <button
                  v-if="purchasesQuery"
                  type="button"
                  class="toolbar__search-clear"
                  style="top: 50%; transform: translateY(-50%)"
                  :aria-label="t('search.clear')"
                  @click="clearPurchasesQuery"
                >
                  <X :size="13" />
                </button>
              </div>
            </div>

            <div v-if="loadingPurchases" class="empty-state">
              <Loader2 :size="28" class="spin" style="color: var(--accent-text); margin-bottom: 12px" />
              <h3 class="empty-state__title">{{ t('purchases.loadingTitle') }}</h3>
              <p class="empty-state__desc">{{ t('purchases.loadingDesc') }}</p>
            </div>

            <div v-else-if="purchasesError" class="empty-state">
              <div class="empty-state__icon">
                <AlertCircle :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('purchases.errorTitle') }}</h3>
              <p class="empty-state__desc">{{ purchasesError }}</p>
              <button type="button" class="btn btn--prominent btn--lg" @click="loadPurchases(1)">
                {{ t('search.tryAgain') }}
              </button>
            </div>

            <div v-else-if="purchases.length === 0" class="empty-state">
              <div class="empty-state__icon">
                <ShoppingBag :size="24" />
              </div>
              <h3 class="empty-state__title">
                {{ purchasesQuery.trim() ? t('purchases.noMatches') : t('purchases.emptyTitle') }}
              </h3>
              <p class="empty-state__desc">
                {{
                  purchasesQuery.trim()
                    ? t('purchases.noMatchesDesc', { term: purchasesQuery.trim() })
                    : t('purchases.emptyDesc')
                }}
              </p>
            </div>

            <template v-else>
              <div class="app-grid">
                <article
                  v-for="item in purchases"
                  :key="`${item.id}-${item.bundleID}`"
                  class="app-card"
                  tabindex="0"
                  @click="selectedApp = item"
                  @keydown.enter.prevent="selectedApp = item"
                >
                  <AppIcon
                    :name="item.name"
                    :artwork-url="item.artworkUrl"
                    :size="54"
                    :mac-icon="platform === 'macos'"
                  />
                  <div class="app-card__body">
                    <div class="app-card__title">{{ item.name }}</div>
                    <div class="app-card__meta">
                      {{ item.developer || item.bundleID }}
                    </div>
                    <div class="app-card__sub">
                      <span v-if="item.purchaseDate">{{ formatDate(item.purchaseDate) }}</span>
                      <span v-else class="app-card__bundle">{{ item.bundleID }}</span>
                    </div>
                  </div>
                  <div class="app-card__actions" @click.stop>
                    <button
                      type="button"
                      class="btn btn--tinted"
                      @click="handleStartDownload({ app: item })"
                    >
                      <Download :size="14" />
                      {{ t('search.get') }}
                    </button>
                    <button
                      type="button"
                      class="btn btn--plain"
                      style="min-height: 24px; font-size: var(--text-caption)"
                      @click="selectedApp = item"
                    >
                      <History :size="12" />
                      {{ t('purchases.versions') }}
                    </button>
                  </div>
                </article>
              </div>

              <div
                v-if="purchasesTotal > 25"
                style="display: flex; align-items: center; justify-content: center; gap: 12px; margin-top: 24px"
              >
                <button
                  type="button"
                  class="btn btn--tinted"
                  :disabled="purchasesPage <= 1"
                  @click="loadPurchases(purchasesPage - 1)"
                >
                  <ChevronLeft :size="15" />
                  {{ t('purchases.prev') }}
                </button>
                <span style="font-size: var(--text-footnote); color: var(--label-2)">
                  {{ t('purchases.page', { page: purchasesPage }) }}
                </span>
                <button
                  type="button"
                  class="btn btn--tinted"
                  :disabled="purchasesPage * 25 >= purchasesTotal"
                  @click="loadPurchases(purchasesPage + 1)"
                >
                  {{ t('purchases.next') }}
                  <ChevronRight :size="15" />
                </button>
              </div>
            </template>
          </section>

          <!-- VIEW 2.5: VERSION BOOKMARKS -->
          <section v-else-if="activeTab === 'bookmarks'" :aria-label="t('bookmarks.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('bookmarks.title') }}</h2>
                <p class="view-header__subtitle">{{ t('bookmarks.subtitle') }}</p>
              </div>
              <div style="display: flex; gap: 8px; flex-wrap: wrap">
                <button
                  v-if="filteredBookmarks.length > 0"
                  type="button"
                  class="btn btn--prominent"
                  @click="handleDownloadAllBookmarks"
                >
                  <Download :size="14" />
                  {{ t('bookmarks.downloadAll') }}
                </button>
                <button type="button" class="btn btn--tinted" @click="openAddBookmark()">
                  <Plus :size="15" />
                  {{ t('bookmarks.add') }}
                </button>
                <button v-if="isNative" type="button" class="btn btn--tinted" @click="handleImportBookmarks">
                  <Upload :size="14" />
                  {{ t('bookmarks.import') }}
                </button>
                <button
                  v-if="isNative && bookmarks.length > 0"
                  type="button"
                  class="btn btn--tinted"
                  @click="handleExportBookmarks"
                >
                  <Download :size="14" />
                  {{ t('bookmarks.export') }}
                </button>
              </div>
            </div>

            <div v-if="bookmarkTags.length > 0" style="margin-bottom: 16px">
              <div class="segmented" role="group">
                <button
                  type="button"
                  :aria-pressed="selectedBookmarkTags.length === 0"
                  @click="selectedBookmarkTags = []"
                >
                  {{ t('bookmarks.allTags') }}
                </button>
                <button
                  v-for="tagName in bookmarkTags"
                  :key="tagName"
                  type="button"
                  :aria-pressed="selectedBookmarkTags.includes(tagName)"
                  @click="toggleBookmarkTagFilter(tagName)"
                >
                  {{ tagName }}
                </button>
              </div>
            </div>

            <div v-if="filteredBookmarks.length === 0" class="empty-state">
              <div class="empty-state__icon">
                <Bookmark :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('bookmarks.emptyTitle') }}</h3>
              <p class="empty-state__desc">{{ t('bookmarks.emptyDesc') }}</p>
              <button type="button" class="btn btn--prominent btn--lg" @click="openAddBookmark()">
                <Plus :size="16" />
                {{ t('bookmarks.add') }}
              </button>
            </div>

            <div v-else class="list">
              <div v-for="bm in filteredBookmarks" :key="bm.id" class="list-row">
                <AppIcon
                  :name="bm.appName"
                  :artwork-url="bm.artworkUrl"
                  :size="52"
                  :mac-icon="bm.platform === 'macos'"
                />
                <div class="list-row__main">
                  <div class="list-row__title" style="font-size: var(--text-headline); font-weight: 600">
                    {{ bm.appName }}
                  </div>
                  <div class="list-row__subtitle">
                    <span>v{{ bm.displayVersion }}</span>
                    <span v-if="bm.note"> · {{ bm.note }}</span>
                    <span v-if="bm.externalVersionID" class="mono"> · #{{ bm.externalVersionID }}</span>
                  </div>
                  <div style="display: flex; align-items: center; gap: 6px; margin-top: 6px; flex-wrap: wrap">
                    <span
                      v-for="tagItem in parseBookmarkTags(bm.tag)"
                      :key="tagItem"
                      class="tag-pill"
                    >
                      {{ tagItem }}
                    </span>
                    <span class="status-pill">{{ formatPlatformLabel(bm.platform) }}</span>
                    <span v-if="bm.sizeBytes" class="status-pill">{{ formatBytes(bm.sizeBytes) }}</span>
                  </div>
                </div>
                <div class="list-row__trailing">
                  <button
                    type="button"
                    class="icon-btn"
                    :aria-label="t('bookmarks.edit')"
                    :title="t('bookmarks.edit')"
                    @click="openAddBookmark(bm)"
                  >
                    <Pencil :size="14" />
                  </button>
                  <button
                    type="button"
                    class="icon-btn"
                    :aria-label="t('bookmarks.delete')"
                    :title="t('bookmarks.delete')"
                    @click="handleDeleteBookmark(bm.id)"
                  >
                    <Trash2 :size="14" />
                  </button>
                  <button
                    type="button"
                    class="btn btn--tinted"
                    @click="handleDownloadBookmark(bm)"
                  >
                    {{ t('bookmarks.download') }}
                  </button>
                </div>
              </div>
            </div>
          </section>

          <!-- VIEW 3: DOWNLOADS -->
          <section v-else-if="activeTab === 'downloads'" :aria-label="t('downloads.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('downloads.title') }}</h2>
                <p class="view-header__subtitle">
                  {{ t('downloads.subtitle') }}<span class="mono">{{ settings.downloadDir }}</span>
                </p>
              </div>
              <div style="display: flex; gap: 8px; flex-wrap: wrap">
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--tinted"
                  :disabled="loadingLocalPackages"
                  @click="refreshLocalPackages"
                >
                  <RefreshCw :size="15" :class="{ spin: loadingLocalPackages }" />
                  {{ t('downloads.refresh') }}
                </button>
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--tinted"
                  @click="wailsBridge.openDownloadsFolder()"
                >
                  <FolderOpen :size="15" />
                  {{ t('downloads.openFolder') }}
                </button>
                <button
                  v-if="finishedDownloadCount > 0"
                  type="button"
                  class="btn btn--plain"
                  @click="handleClearFinished"
                >
                  <Trash2 :size="15" />
                  {{ t('downloads.clearFinished') }}
                </button>
              </div>
            </div>

            <div v-if="downloads.length === 0 && localPackages.length === 0" class="empty-state">
              <div class="empty-state__icon">
                <Download :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('downloads.emptyTitle') }}</h3>
              <p class="empty-state__desc">{{ t('downloads.emptyDesc') }}</p>
              <button type="button" class="btn btn--prominent btn--lg" @click="activeTab = 'search'">
                {{ t('search.title') }}
              </button>
            </div>

            <template v-else>
              <template v-if="downloads.length > 0">
                <div class="list-section-header">{{ t('downloads.activeSection') }}</div>
                <div class="list">
                  <div v-for="task in downloads" :key="task.id" class="list-row">
                    <AppIcon
                      :name="task.app.name"
                      :artwork-url="task.app.artworkUrl"
                      :size="44"
                      :mac-icon="task.platform === 'macos'"
                    />
                    <div class="list-row__main">
                      <div class="list-row__title" style="display: flex; align-items: center; gap: 8px">
                        <span>{{ task.app.name }}</span>
                        <span class="status-pill">{{ task.displayVersion || t('downloads.latest') }}</span>
                        <span class="status-pill">{{ formatPlatformLabel(task.platform) }}</span>
                      </div>
                      <div class="list-row__subtitle" style="font-variant-numeric: tabular-nums">
                        {{ localizedDownloadStatus(task) }}
                        <span v-if="task.outputPath && task.status === 'completed'" class="mono">
                          · {{ displayFileText(task.outputPath) }}
                        </span>
                      </div>
                      <div class="progress-track" aria-hidden="true">
                        <div
                          class="progress-fill"
                          :class="{
                            'progress-fill--indeterminate':
                              (task.status === 'queued' ||
                                task.status === 'acquiring-license' ||
                                task.status === 'downloading') &&
                              task.progress < 0,
                            'progress-fill--done': task.status === 'completed',
                            'progress-fill--error': task.status === 'failed' || task.status === 'cancelled',
                          }"
                          :style="task.progress >= 0 ? { width: `${Math.min(100, task.progress)}%` } : undefined"
                        />
                      </div>
                    </div>
                    <div class="list-row__trailing">
                      <template
                        v-if="
                          task.status === 'queued' ||
                          task.status === 'acquiring-license' ||
                          task.status === 'downloading'
                        "
                      >
                        <button
                          type="button"
                          class="btn btn--plain"
                          @click="handleCancelDownload(task.id)"
                        >
                          {{ t('downloads.cancel') }}
                        </button>
                      </template>
                      <template v-else-if="task.status === 'completed'">
                        <CheckCircle2 :size="16" style="color: var(--green)" aria-hidden="true" />
                        <button
                          v-if="isNative && task.outputPath"
                          type="button"
                          class="icon-btn"
                          :aria-label="t('downloads.inspectPackage')"
                          :title="t('downloads.inspectPackage')"
                          @click="inspectedPackagePath = task.outputPath"
                        >
                          <Info :size="15" />
                        </button>
                        <button
                          v-if="isNative && task.outputPath && task.outputPath.toLowerCase().endsWith('.ipa')"
                          type="button"
                          class="btn btn--prominent"
                          @click="openInstallSheet(task.outputPath, task.app.name)"
                        >
                          <Smartphone :size="14" />
                          {{ t('downloads.installToDevice') }}
                        </button>
                        <button
                          v-if="isNative && task.outputPath"
                          type="button"
                          class="btn btn--tinted"
                          @click="wailsBridge.revealFile(task.outputPath)"
                        >
                          {{ t('downloads.showInFolder') }}
                        </button>
                      </template>
                      <template v-else>
                        <button
                          type="button"
                          class="btn btn--tinted"
                          @click="
                            handleStartDownload({
                              app: task.app,
                              externalVersionID: task.externalVersionID,
                              displayVersion: task.displayVersion,
                            })
                          "
                        >
                          {{ t('downloads.retry') }}
                        </button>
                      </template>
                    </div>
                  </div>
                </div>
              </template>

              <template v-if="localPackages.length > 0">
                <div class="list-section-bar">
                  <div class="list-section-header">
                    {{ t('downloads.localSection') }} ({{ localPackages.length }})
                  </div>
                  <div class="segmented" role="group">
                    <button
                      type="button"
                      :aria-pressed="downloadsGrouped"
                      @click="setDownloadsGrouped(true)"
                    >
                      {{ t('downloads.viewGrouped') }}
                    </button>
                    <button
                      type="button"
                      :aria-pressed="!downloadsGrouped"
                      @click="setDownloadsGrouped(false)"
                    >
                      {{ t('downloads.viewList') }}
                    </button>
                  </div>
                </div>

                <!-- Grouped by App view -->
                <div v-if="downloadsGrouped" class="list">
                  <template v-for="grp in groupedLocalPackages" :key="grp.key">
                    <!-- Single-version app: render directly without extra nesting -->
                    <div
                      v-if="grp.packages.length === 1"
                      class="list-row list-row--interactive"
                      @click="inspectedPackagePath = grp.packages[0].path"
                    >
                      <AppIcon
                        :name="grp.packages[0].appName"
                        :artwork-url="grp.packages[0].artworkUrl"
                        :size="44"
                        :mac-icon="grp.macIcon"
                      />
                      <div class="list-row__main">
                        <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                          <span>{{ grp.packages[0].appName }}</span>
                          <span v-if="grp.packages[0].version" class="status-pill">v{{ grp.packages[0].version }}</span>
                          <span class="status-pill">{{ formatBytes(grp.packages[0].sizeBytes) }}</span>
                          <span
                            v-if="grp.packages[0].ext === '.ipa' && grp.packages[0].hasStoreMetadata === false"
                            class="tag-pill"
                          >
                            {{ t('downloads.noUpdatesBadge') }}
                          </span>
                        </div>
                        <div class="list-row__subtitle">
                          <div class="mono">{{ displayFileText(grp.packages[0].fileName) }}</div>
                          <div style="margin-top: 2px">
                            <span v-if="grp.packages[0].bundleID" class="mono">{{ grp.packages[0].bundleID }}</span>
                            <span v-if="grp.packages[0].bundleID"> · </span>
                            <span>{{ formatDate(grp.packages[0].modifiedAt) }}</span>
                          </div>
                        </div>
                      </div>
                      <div class="list-row__trailing">
                        <button
                          type="button"
                          class="icon-btn"
                          :aria-label="t('downloads.inspectPackage')"
                          :title="t('downloads.inspectPackage')"
                          @click.stop="inspectedPackagePath = grp.packages[0].path"
                        >
                          <Info :size="15" />
                        </button>
                        <button
                          v-if="grp.packages[0].ext === '.ipa'"
                          type="button"
                          class="btn btn--prominent"
                          @click.stop="openInstallSheet(grp.packages[0].path, grp.packages[0].appName)"
                        >
                          <Smartphone :size="14" />
                          {{ t('downloads.installToDevice') }}
                        </button>
                        <button
                          type="button"
                          class="btn btn--tinted"
                          @click.stop="wailsBridge.revealFile(grp.packages[0].path)"
                        >
                          {{ t('downloads.showInFolder') }}
                        </button>
                        <button
                          v-if="pendingDeletePkgPath === grp.packages[0].path"
                          type="button"
                          class="btn btn--destructive"
                          @click.stop="handleDeleteLocalPackage(grp.packages[0])"
                        >
                          {{ t('downloads.confirmDelete') }}
                        </button>
                        <button
                          v-else
                          type="button"
                          class="icon-btn"
                          :aria-label="t('downloads.deletePackage')"
                          :title="t('downloads.deletePackage')"
                          @click.stop="handleDeleteLocalPackage(grp.packages[0])"
                        >
                          <Trash2 :size="14" />
                        </button>
                      </div>
                    </div>

                    <!-- Multi-version app group: expandable header + version sub-rows -->
                    <template v-else>
                      <div
                        class="list-row list-row--interactive"
                        @click="togglePackageGroup(grp.key)"
                      >
                        <AppIcon
                          :name="grp.appName"
                          :artwork-url="grp.artworkUrl"
                          :size="44"
                          :mac-icon="grp.macIcon"
                        />
                        <div class="list-row__main">
                          <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                            <span>{{ grp.appName }}</span>
                            <span class="tag-pill">{{ t('downloads.versionsCount', { count: grp.packages.length }) }}</span>
                            <span class="status-pill">{{ formatBytes(grp.totalSizeBytes) }}</span>
                          </div>
                          <div class="list-row__subtitle">
                            <div>
                              {{
                                grp.packages
                                  .slice(0, 4)
                                  .map((p) => (p.version ? `v${p.version}` : displayFileText(p.fileName)))
                                  .join(' · ')
                              }}
                            </div>
                            <div v-if="grp.bundleID" class="mono" style="margin-top: 2px">{{ grp.bundleID }}</div>
                          </div>
                        </div>
                        <div class="list-row__trailing">
                          <ChevronDown
                            :size="16"
                            style="color: var(--label-2); transition: transform 0.16s ease"
                            :style="{ transform: expandedPackageGroups[grp.key] ? 'rotate(180deg)' : 'rotate(0deg)' }"
                          />
                        </div>
                      </div>

                      <div
                        v-for="pkg in expandedPackageGroups[grp.key] ? grp.packages : []"
                        :key="pkg.path"
                        class="list-row list-row--interactive"
                        style="padding-left: 44px; background: var(--fill-2)"
                        @click="inspectedPackagePath = pkg.path"
                      >
                        <div class="list-row__main">
                          <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                            <span v-if="pkg.version" class="status-pill">v{{ pkg.version }}</span>
                            <span class="status-pill">{{ formatBytes(pkg.sizeBytes) }}</span>
                            <span
                              v-if="pkg.ext === '.ipa' && pkg.hasStoreMetadata === false"
                              class="tag-pill"
                            >
                              {{ t('downloads.noUpdatesBadge') }}
                            </span>
                          </div>
                          <div class="list-row__subtitle">
                            <span class="mono">{{ displayFileText(pkg.fileName) }}</span>
                            <span> · {{ formatDate(pkg.modifiedAt) }}</span>
                          </div>
                        </div>
                        <div class="list-row__trailing">
                          <button
                            type="button"
                            class="icon-btn"
                            :aria-label="t('downloads.inspectPackage')"
                            :title="t('downloads.inspectPackage')"
                            @click.stop="inspectedPackagePath = pkg.path"
                          >
                            <Info :size="15" />
                          </button>
                          <button
                            v-if="pkg.ext === '.ipa'"
                            type="button"
                            class="btn btn--prominent"
                            @click.stop="openInstallSheet(pkg.path, pkg.appName)"
                          >
                            <Smartphone :size="14" />
                            {{ t('downloads.installToDevice') }}
                          </button>
                          <button
                            type="button"
                            class="btn btn--tinted"
                            @click.stop="wailsBridge.revealFile(pkg.path)"
                          >
                            {{ t('downloads.showInFolder') }}
                          </button>
                          <button
                            v-if="pendingDeletePkgPath === pkg.path"
                            type="button"
                            class="btn btn--destructive"
                            @click.stop="handleDeleteLocalPackage(pkg)"
                          >
                            {{ t('downloads.confirmDelete') }}
                          </button>
                          <button
                            v-else
                            type="button"
                            class="icon-btn"
                            :aria-label="t('downloads.deletePackage')"
                            :title="t('downloads.deletePackage')"
                            @click.stop="handleDeleteLocalPackage(pkg)"
                          >
                            <Trash2 :size="14" />
                          </button>
                        </div>
                      </div>
                    </template>
                  </template>
                </div>

                <!-- Flat list view -->
                <div v-else class="list">
                  <div
                    v-for="pkg in localPackages"
                    :key="pkg.path"
                    class="list-row list-row--interactive"
                    @click="inspectedPackagePath = pkg.path"
                  >
                    <AppIcon
                      :name="pkg.appName"
                      :artwork-url="pkg.artworkUrl"
                      :size="44"
                      :mac-icon="pkg.ext === '.pkg' || pkg.platform === 'macos'"
                    />
                    <div class="list-row__main">
                      <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                        <span>{{ pkg.appName }}</span>
                        <span v-if="pkg.version" class="status-pill">v{{ pkg.version }}</span>
                        <span class="status-pill">{{ formatBytes(pkg.sizeBytes) }}</span>
                        <span
                          v-if="pkg.ext === '.ipa' && pkg.hasStoreMetadata === false"
                          class="tag-pill"
                        >
                          {{ t('downloads.noUpdatesBadge') }}
                        </span>
                      </div>
                      <div class="list-row__subtitle">
                        <div class="mono">{{ displayFileText(pkg.fileName) }}</div>
                        <div style="margin-top: 2px">
                          <span v-if="pkg.bundleID" class="mono">{{ pkg.bundleID }}</span>
                          <span v-if="pkg.bundleID"> · </span>
                          <span>{{ formatDate(pkg.modifiedAt) }}</span>
                        </div>
                      </div>
                    </div>
                    <div class="list-row__trailing">
                      <button
                        type="button"
                        class="icon-btn"
                        :aria-label="t('downloads.inspectPackage')"
                        :title="t('downloads.inspectPackage')"
                        @click.stop="inspectedPackagePath = pkg.path"
                      >
                        <Info :size="15" />
                      </button>
                      <button
                        v-if="pkg.ext === '.ipa'"
                        type="button"
                        class="btn btn--prominent"
                        @click.stop="openInstallSheet(pkg.path, pkg.appName)"
                      >
                        <Smartphone :size="14" />
                        {{ t('downloads.installToDevice') }}
                      </button>
                      <button
                        type="button"
                        class="btn btn--tinted"
                        @click.stop="wailsBridge.revealFile(pkg.path)"
                      >
                        {{ t('downloads.showInFolder') }}
                      </button>
                      <button
                        v-if="pendingDeletePkgPath === pkg.path"
                        type="button"
                        class="btn btn--destructive"
                        @click.stop="handleDeleteLocalPackage(pkg)"
                      >
                        {{ t('downloads.confirmDelete') }}
                      </button>
                      <button
                        v-else
                        type="button"
                        class="icon-btn"
                        :aria-label="t('downloads.deletePackage')"
                        :title="t('downloads.deletePackage')"
                        @click.stop="handleDeleteLocalPackage(pkg)"
                      >
                        <Trash2 :size="14" />
                      </button>
                    </div>
                  </div>
                </div>
              </template>
            </template>
          </section>

          <!-- VIEW 4: DEVICES & NATIVE INSTALL -->
          <section v-else-if="activeTab === 'devices'" :aria-label="t('devices.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('devices.title') }}</h2>
                <p class="view-header__subtitle">{{ t('devices.subtitle') }}</p>
              </div>
              <div style="display: flex; gap: 8px; flex-wrap: wrap">
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--prominent"
                  @click="handlePickLocalIPA()"
                >
                  <Upload :size="15" />
                  {{ t('devices.installLocal') }}
                </button>
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--tinted"
                  @click="showWirelessPairing = true"
                >
                  <Wifi :size="15" />
                  {{ t('devices.wirelessPairing') }}
                </button>
                <button
                  type="button"
                  class="btn btn--tinted"
                  :disabled="loadingDevices"
                  @click="refreshDevices"
                >
                  <RefreshCw :size="15" :class="{ spin: loadingDevices }" />
                  {{ t('devices.refresh') }}
                </button>
              </div>
            </div>

            <div class="list-section-header">{{ t('devices.connectedSection') }}</div>

            <div v-if="loadingDevices && devices.length === 0" class="empty-state" style="margin-bottom: 24px">
              <Loader2 :size="26" class="spin" style="color: var(--accent-text); margin-bottom: 10px" />
              <h3 class="empty-state__title">{{ t('devices.refresh') }}…</h3>
            </div>

            <div v-else-if="devices.length === 0" class="empty-state" style="margin-bottom: 24px">
              <div class="empty-state__icon">
                <Smartphone :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('devices.emptyTitle') }}</h3>
              <p class="empty-state__desc">{{ devicesError || t('devices.emptyDesc') }}</p>
              <div style="display: flex; align-items: center; justify-content: center; gap: 10px; flex-wrap: wrap">
                <button
                  v-if="isNative"
                  type="button"
                  class="btn btn--prominent btn--lg"
                  @click="showWirelessPairing = true"
                >
                  <Wifi :size="15" />
                  {{ t('devices.wirelessPairing') }}
                </button>
                <button type="button" class="btn btn--tinted btn--lg" @click="refreshDevices">
                  <RefreshCw :size="15" />
                  {{ t('devices.refresh') }}
                </button>
                <button
                  v-if="hostPlatform === 'windows'"
                  type="button"
                  class="btn btn--tinted btn--lg"
                  :title="t('devices.downloadAppleDevicesTip')"
                  @click="openAppleDevicesStore"
                >
                  <ExternalLink :size="15" />
                  {{ t('devices.downloadAppleDevices') }}
                </button>
              </div>
            </div>

            <div v-else class="list">
              <div
                v-for="dev in devices"
                :key="dev.udid"
                class="list-row"
                :class="{ 'list-row--offline': !isDeviceOnline(dev) }"
              >
                <Tablet
                  v-if="dev.deviceClass === 'iPad'"
                  :size="22"
                  :style="{ color: isDeviceOnline(dev) ? 'var(--accent-text)' : 'var(--gray)', flexShrink: 0 }"
                />
                <Smartphone
                  v-else
                  :size="22"
                  :style="{ color: isDeviceOnline(dev) ? 'var(--accent-text)' : 'var(--gray)', flexShrink: 0 }"
                />
                <div class="list-row__main">
                  <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                    <span>{{ dev.name }}</span>
                    <span class="status-pill">
                      <WifiOff v-if="dev.connectionType === 'Wireless' && !isDeviceOnline(dev)" :size="11" />
                      <Wifi v-else-if="dev.connectionType === 'Wireless'" :size="11" style="color: var(--green)" />
                      <span v-else class="status-dot status-dot--ok" />
                      {{
                        dev.connectionType === 'Wireless'
                          ? isDeviceOnline(dev)
                            ? t('devices.connectionWifi')
                            : t('devices.connectionWifiOffline')
                          : dev.connectionType || 'USB'
                      }}
                    </span>
                  </div>
                  <div class="list-row__subtitle">
                    <template v-if="!isDeviceOnline(dev)">
                      {{ t('devices.offlineHint') }}
                      <span v-if="!settings.privacyMode && dev.udid" class="mono"> · {{ dev.udid }}</span>
                    </template>
                    <template v-else>
                      {{ formatDeviceMetaLine(dev) }}
                      <span v-if="!settings.privacyMode && dev.udid" class="mono"> · {{ dev.udid }}</span>
                    </template>
                  </div>
                </div>
                <div class="list-row__trailing" style="gap: 8px">
                  <button
                    v-if="isNative && (dev.connectionType === 'Wireless' || dev.paired)"
                    type="button"
                    class="btn"
                    :class="confirmingRemoveDeviceUdid === dev.udid ? 'btn--destructive' : 'btn--plain'"
                    :disabled="removingDeviceUdid === dev.udid"
                    @click="handleRemoveWirelessDevice(dev)"
                  >
                    <Trash2 :size="13" />
                    {{
                      confirmingRemoveDeviceUdid === dev.udid
                        ? t('devices.confirmRemovePairing')
                        : t('devices.removePairing')
                    }}
                  </button>
                  <button
                    v-if="isNative"
                    type="button"
                    class="btn btn--tinted"
                    :disabled="!isDeviceOnline(dev)"
                    :title="!isDeviceOnline(dev) ? t('devices.offlineHint') : undefined"
                    @click="handlePickLocalIPA(dev.udid)"
                  >
                    <Upload :size="14" />
                    {{ t('downloads.installToDevice') }}
                  </button>
                </div>
              </div>
            </div>

            <div style="display: flex; align-items: center; justify-content: space-between">
              <div class="list-section-header">{{ t('devices.installSection') }}</div>
              <button
                v-if="finishedInstallCount > 0"
                type="button"
                class="btn btn--plain"
                @click="handleClearFinishedInstalls"
              >
                <Trash2 :size="14" />
                {{ t('downloads.clearFinished') }}
              </button>
            </div>

            <div
              v-if="installs.length === 0"
              class="list"
              style="padding: 28px 18px; text-align: center; color: var(--label-2); font-size: var(--text-subhead)"
            >
              {{ t('devices.noInstalls') }}
            </div>

            <div v-else class="list">
              <div v-for="task in installs" :key="task.id" class="list-row">
                <div class="list-row__main">
                  <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                    <span>{{ displayFileText(task.appName) }}</span>
                    <span class="status-pill">{{ task.deviceName }}</span>
                    <span class="status-pill">
                      {{ task.blockUpdates ? t('devices.blockUpdatesBadge') : t('devices.allowUpdatesBadge') }}
                    </span>
                  </div>
                  <div class="list-row__subtitle">
                    {{ localizedInstallStatus(task) }}
                  </div>
                  <div class="progress-track" aria-hidden="true">
                    <div
                      class="progress-fill"
                      :class="{
                        'progress-fill--done': task.status === 'completed',
                        'progress-fill--error': task.status === 'failed',
                      }"
                      :style="{ width: `${Math.min(100, Math.max(4, task.progress))}%` }"
                    />
                  </div>
                </div>
                <div class="list-row__trailing">
                  <CheckCircle2 v-if="task.status === 'completed'" :size="16" style="color: var(--green)" aria-hidden="true" />
                  <Loader2
                    v-else-if="task.status !== 'failed'"
                    :size="16"
                    class="spin"
                    style="color: var(--accent-text)"
                    aria-hidden="true"
                  />
                  <AlertCircle v-else :size="16" style="color: var(--red)" aria-hidden="true" />
                </div>
              </div>
            </div>
          </section>

          <!-- VIEW 5: ACTIVITY LOGS -->
          <section v-else :aria-label="t('logs.title')">
            <div class="view-header">
              <div>
                <h2 class="view-header__title">{{ t('logs.title') }}</h2>
                <p class="view-header__subtitle">{{ t('logs.subtitle') }}</p>
              </div>
              <div style="display: flex; gap: 8px; flex-wrap: wrap">
                <button v-if="isNative" type="button" class="btn btn--tinted" @click="handleExportLogs">
                  <Download :size="14" />
                  {{ t('logs.export') }}
                </button>
                <button v-if="isNative" type="button" class="btn btn--tinted" @click="wailsBridge.revealLogFile()">
                  <FileText :size="14" />
                  {{ t('logs.openFile') }}
                </button>
                <button v-if="logs.length > 0" type="button" class="btn btn--plain" @click="handleClearLogs">
                  <Trash2 :size="14" />
                  {{ t('logs.clear') }}
                </button>
              </div>
            </div>

            <div style="margin-bottom: 16px">
              <div class="segmented" role="group">
                <button type="button" :aria-pressed="logFilter === 'all'" @click="logFilter = 'all'">
                  {{ t('logs.all') }}
                </button>
                <button type="button" :aria-pressed="logFilter === 'auth'" @click="logFilter = 'auth'">
                  {{ t('logs.auth') }}
                </button>
                <button type="button" :aria-pressed="logFilter === 'download'" @click="logFilter = 'download'">
                  {{ t('logs.download') }}
                </button>
                <button type="button" :aria-pressed="logFilter === 'install'" @click="logFilter = 'install'">
                  {{ t('logs.install') }}
                </button>
              </div>
            </div>

            <div v-if="filteredLogs.length === 0" class="empty-state">
              <div class="empty-state__icon">
                <ScrollText :size="24" />
              </div>
              <h3 class="empty-state__title">{{ t('logs.emptyTitle') }}</h3>
              <p class="empty-state__desc">{{ t('logs.emptyDesc') }}</p>
            </div>

            <div v-else class="list">
              <div v-for="entry in filteredLogs" :key="entry.id" class="log-row">
                <span class="log-row__time">{{ formatLogTime(entry.timestamp) }}</span>
                <span class="status-pill">
                  <span
                    class="status-dot"
                    :class="{
                      'status-dot--ok': entry.level === 'success',
                      'status-dot--warn': entry.level === 'warn',
                      'status-dot--err': entry.level === 'error',
                    }"
                  />
                  {{ entry.category }}
                </span>
                <div class="log-row__body">
                  <div class="log-row__msg">{{ entry.message }}</div>
                  <div v-if="entry.detail" class="log-row__detail selectable">{{ entry.detail }}</div>
                </div>
              </div>
            </div>
          </section>
        </div>
      </main>
    </div>

    <!-- Compact Window Floating Liquid Glass Tab Bar (< 820px) -->
    <nav
      class="tabbar glass-pill"
      :class="{ 'tabbar--wide': Boolean(settings.showLogs) }"
      :aria-label="t('nav.compact')"
    >
      <button
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'search' ? 'page' : undefined"
        @click="activeTab = 'search'"
      >
        <Search :size="18" />
        <span>{{ t('nav.search') }}</span>
      </button>
      <button
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'purchases' ? 'page' : undefined"
        @click="activeTab = 'purchases'"
      >
        <ShoppingBag :size="18" />
        <span>{{ t('nav.purchases') }}</span>
      </button>
      <button
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'bookmarks' ? 'page' : undefined"
        @click="activeTab = 'bookmarks'"
      >
        <Bookmark :size="18" />
        <span>{{ t('nav.bookmarks') }}</span>
      </button>
      <button
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'downloads' ? 'page' : undefined"
        @click="activeTab = 'downloads'"
      >
        <Download :size="18" />
        <span>{{ t('nav.downloads') }}</span>
      </button>
      <button
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'devices' ? 'page' : undefined"
        @click="activeTab = 'devices'"
      >
        <Smartphone :size="18" />
        <span>{{ t('nav.devices') }}</span>
      </button>
      <button
        v-if="settings.showLogs"
        type="button"
        class="tabbar__tab"
        :aria-current="activeTab === 'logs' ? 'page' : undefined"
        @click="activeTab = 'logs'"
      >
        <ScrollText :size="18" />
        <span>{{ t('nav.logs') }}</span>
      </button>
    </nav>

    <!-- Install to Apple Device Sheet -->
    <InstallSheet
      v-if="installTarget"
      :ipa-path="installTarget.ipaPath"
      :app-name="installTarget.appName"
      :devices="devices"
      :loading-devices="loadingDevices"
      :privacy-mode="settings.privacyMode"
      :account-email="account?.email"
      :host-platform="hostPlatform"
      :initial-device-udid="installTarget.deviceUdid"
      @close="installTarget = null"
      @refresh-devices="refreshDevices"
      @open-wireless-pairing="openWirelessPairingFromInstall"
      @confirm="handleConfirmInstall"
    />

    <!-- Wireless Pairing Sheet (iOS 27+ Pairable-Host & Legacy Compatible) -->
    <WirelessPairingSheet
      v-if="showWirelessPairing"
      :privacy-mode="settings.privacyMode"
      @close="handleWirelessPairingClose"
      @paired="handleWirelessPaired"
      @changed="() => refreshDevices()"
      @notify="notify"
    />

    <!-- Slide-over Inspector Sheet -->
    <AppDetailSheet
      v-if="selectedApp"
      :app="selectedApp"
      :platform="platform"
      :demo-mode="settings.demoMode"
      :auto-load-versions="settings.autoLoadVersionMetadata"
      :account-country="account?.country"
      :version-sources="settings.versionSources"
      :bookmarks="bookmarks"
      @close="selectedApp = null"
      @download="handleStartDownload"
      @purchase="handlePurchase"
      @bookmark="handleBookmarkFromDetail"
      @switch-account="
        () => {
          selectedApp = null;
          showSignIn = true;
        }
      "
      @notify="notify"
    />

    <!-- Add / Edit Version Bookmark Sheet -->
    <BookmarkSheet
      v-if="showBookmarkSheet"
      :initial="bookmarkDraft"
      @close="
        showBookmarkSheet = false;
        bookmarkDraft = null;
      "
      @save="handleSaveBookmark"
    />

    <!-- Sign-In / Multi-Account Switcher Sheet -->
    <SignInSheet
      v-if="showSignIn"
      :account="account"
      :demo-mode="settings.demoMode"
      :keychain-passphrase="keychainPassphrase"
      :privacy-mode="settings.privacyMode"
      @close="showSignIn = false"
      @signed-in="
        (acc) => {
          account = acc;
          purchases = [];
          notify(t('account.signedInAs', { name: displayAccountToastName(acc) }));
        }
      "
      @switched="handleAccountSwitched"
      @signed-out="
        () => {
          account = null;
          purchases = [];
          notify(t('account.signedOut'));
        }
      "
    />

    <!-- Direct App ID / Bundle ID Download Sheet (Supports Delisted Apps) -->
    <DirectDownloadSheet
      v-if="showDirectDownload"
      :default-platform="platform"
      @close="showDirectDownload = false"
      @inspect="handleDirectInspect"
      @download="handleDirectDownload"
    />

    <!-- Batch List Download Sheet -->
    <BatchDownloadSheet
      v-if="showBatchDownload"
      :default-platform="platform"
      @close="showBatchDownload = false"
      @enqueue="handleBatchEnqueue"
    />

    <!-- Package Inspector Sheet -->
    <PackageDetailSheet
      v-if="inspectedPackagePath"
      :file-path="inspectedPackagePath"
      :privacy-mode="settings.privacyMode"
      @close="inspectedPackagePath = null"
      @install="
        (payload) => {
          inspectedPackagePath = null;
          openInstallSheet(payload.ipaPath, payload.appName);
        }
      "
      @view-app="handleViewAppFromPackage"
      @updated="refreshLocalPackages"
      @notify="notify"
    />

    <!-- Settings Sheet -->
    <SettingsSheet
      v-if="showSettings"
      :settings="settings"
      :keychain-passphrase="keychainPassphrase"
      :is-native="isNative"
      :app-version="appVersion"
      :update-info="updateInfo"
      :update-progress="updateProgress"
      :checking-update="checkingUpdate"
      :applying-update="applyingUpdate"
      :update-error="updateError"
      @close="showSettings = false"
      @update-settings="handleUpdateSettings"
      @update-keychain-passphrase="handleUpdateKeychainPassphrase"
      @backup-restored="handleBackupRestored"
      @check-updates="handleCheckForUpdates(false)"
      @apply-update="handleApplyUpdate"
      @open-release-page="handleOpenReleasePage"
      @notify="notify"
    />

    <!-- Native Drag-and-Drop Overlay (Wails v3 EnableFileDrop) -->
    <div class="drop-overlay" aria-hidden="true">
      <div class="drop-overlay__card">
        <div class="drop-overlay__icon">
          <Upload :size="26" />
        </div>
        <h2 class="drop-overlay__title">{{ t('drop.title') }}</h2>
        <p class="drop-overlay__subtitle">{{ t('drop.subtitle') }}</p>
      </div>
    </div>

    <!-- Non-intrusive Liquid Glass Toast -->
    <div v-if="toastMessage" class="toast glass-pill" role="status" aria-live="polite">
      <CheckCircle2 :size="16" style="color: var(--accent-text); flex-shrink: 0" />
      <span>{{ toastMessage }}</span>
    </div>
  </div>
</template>
