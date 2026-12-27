import type {
  AccountInfo,
  AccountProfile,
  AddProfileLoginPayload,
  AppInfo,
  AppSettings,
  AppleDevice,
  BackupImportResult,
  BatchDownloadItem,
  DownloadRequest,
  DownloadTask,
  InstallRequest,
  InstallTask,
  LocalPackage,
  LogEntry,
  LoginPayload,
  LoginResponse,
  PackageDetail,
  Platform,
  PurchasesResult,
  SearchResult,
  UpdateCheckResult,
  UpdateProgress,
  VersionBookmark,
  VersionListResult,
  VersionMetadata,
  VersionMetadataEvent,
  VersionSourceCheckResult,
  VersionSourceConfig,
} from './types';
import { DEFAULT_VERSION_SOURCES } from './types';

interface WailsAppBindings {
  GetSystemInfo: () => Promise<{ platform: string; arch: string }>;
  WindowMinimise: () => Promise<void>;
  WindowToggleMaximise: () => Promise<void>;
  WindowIsMaximised: () => Promise<boolean>;
  WindowClose: () => Promise<void>;
  GetSettings: () => Promise<AppSettings>;
  UpdateSettings: (next: AppSettings) => Promise<AppSettings>;
  SetKeychainPassphrase: (passphrase: string) => Promise<void>;
  PickDownloadFolder: () => Promise<string>;
  OpenDownloadsFolder: () => Promise<void>;
  RevealFile: (filePath: string) => Promise<void>;
  GetAccountInfo: () => Promise<AccountInfo | null>;
  Login: (req: LoginPayload) => Promise<LoginResponse>;
  Revoke: () => Promise<void>;
  ListAccountProfiles: () => Promise<AccountProfile[]>;
  SwitchAccountProfile: (profileID: string) => Promise<AccountInfo | null>;
  AddAccountProfile: (req: AddProfileLoginPayload) => Promise<LoginResponse>;
  UpdateAccountProfileLabel: (profileID: string, label: string) => Promise<AccountProfile[]>;
  DeleteAccountProfile: (profileID: string) => Promise<AccountProfile[]>;
  LookupApp: (appID: number, bundleID: string, platform: string) => Promise<AppInfo>;
  Search: (term: string, platform: string, limit: number) => Promise<SearchResult>;
  ListPurchases: (page: number, maxResults: number, platform: string) => Promise<PurchasesResult>;
  SearchPurchases: (
    query: string,
    page: number,
    maxResults: number,
    platform: string,
    forceRefresh: boolean,
  ) => Promise<PurchasesResult>;
  ListVersions: (appID: number, bundleID: string, platform: string) => Promise<VersionListResult>;
  ListVersionsFromSource: (
    appID: number,
    bundleID: string,
    platform: string,
    sourceID: string,
  ) => Promise<VersionListResult>;
  CheckVersionSource: (src: VersionSourceConfig) => Promise<VersionSourceCheckResult>;
  TestProxy: (proxyMode: string, proxyURL: string) => Promise<string>;
  GetVersionMetadata: (
    appID: number,
    bundleID: string,
    externalVersionID: string,
    platform: string,
  ) => Promise<VersionMetadata>;
  ResolveVersionMetadataBatch: (
    requestID: string,
    appID: number,
    bundleID: string,
    versionIDs: string[],
    platform: string,
  ) => Promise<Record<string, VersionMetadata>>;
  CancelVersionMetadataResolution: () => Promise<void>;
  Purchase: (appID: number, bundleID: string, platform: string) => Promise<void>;
  ListDownloads: () => Promise<DownloadTask[]>;
  StartDownload: (req: DownloadRequest) => Promise<DownloadTask>;
  StartBatchDownloads: (items: BatchDownloadItem[], defaultPlatform: string) => Promise<DownloadTask[]>;
  CancelDownload: (taskID: string) => Promise<boolean>;
  ClearFinishedDownloads: () => Promise<DownloadTask[]>;
  ListLocalPackages: () => Promise<LocalPackage[]>;
  InspectLocalPackage: (filePath: string) => Promise<PackageDetail>;
  DeleteLocalPackage: (filePath: string) => Promise<void>;
  ListConnectedDevices: () => Promise<AppleDevice[]>;
  PickLocalIPA: () => Promise<string>;
  ListInstalls: () => Promise<InstallTask[]>;
  StartInstall: (req: InstallRequest) => Promise<InstallTask>;
  ClearFinishedInstalls: () => Promise<InstallTask[]>;
  ListBookmarks: () => Promise<VersionBookmark[]>;
  SaveBookmark: (item: VersionBookmark) => Promise<VersionBookmark[]>;
  DeleteBookmark: (id: string) => Promise<VersionBookmark[]>;
  ExportBookmarks: () => Promise<string>;
  ImportBookmarks: () => Promise<VersionBookmark[]>;
  ExportBackup: () => Promise<string>;
  ImportBackup: () => Promise<BackupImportResult>;
  ListLogs: () => Promise<LogEntry[]>;
  ClearLogs: () => Promise<LogEntry[]>;
  ExportLogs: () => Promise<string>;
  RevealLogFile: () => Promise<void>;
  GetAppVersion: () => Promise<string>;
  CheckForUpdates: () => Promise<UpdateCheckResult>;
  ApplyUpdate: (assetURL: string, assetName: string) => Promise<void>;
  OpenExternalURL: (url: string) => Promise<void>;
}

interface WailsRuntime {
  EventsOn: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBindings;
      };
    };
    runtime?: WailsRuntime;
  }
}

export function isWailsRuntime(): boolean {
  return Boolean(window.go?.main?.App);
}

function getApp(): WailsAppBindings {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error('Wails runtime is not available in browser preview mode.');
  }
  return app;
}

export const wailsBridge = {
  isNative: isWailsRuntime,

  async getSystemInfo(): Promise<{ platform: string; arch: string }> {
    if (!isWailsRuntime()) {
      const ua = navigator.userAgent.toLowerCase();
      return {
        platform: ua.includes('mac') ? 'darwin' : ua.includes('win') ? 'windows' : 'linux',
        arch: 'web-preview',
      };
    }
    return getApp().GetSystemInfo();
  },

  async windowMinimise(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().WindowMinimise();
  },

  async windowToggleMaximise(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().WindowToggleMaximise();
  },

  async windowIsMaximised(): Promise<boolean> {
    if (!isWailsRuntime()) return false;
    return getApp().WindowIsMaximised();
  },

  async windowClose(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().WindowClose();
  },

  async getSettings(): Promise<AppSettings> {
    if (!isWailsRuntime()) {
      return {
        ipatoolPath: '',
        downloadDir: '~/Downloads',
        defaultPlatform: 'iphone',
        autoPurchase: true,
        demoMode: true,
        language: 'auto',
        includeAccountInFilename: false,
        autoLoadVersionMetadata: true,
        maxConcurrentDownloads: 2,
        privacyMode: false,
        stripMetadataOnDownload: false,
        autoCheckUpdates: true,
        proxyMode: 'direct',
        proxyUrl: '',
        versionSources: DEFAULT_VERSION_SOURCES,
      };
    }
    const loaded = await getApp().GetSettings();
    return {
      ...loaded,
      language: loaded.language || 'auto',
      includeAccountInFilename: Boolean(loaded.includeAccountInFilename),
      autoLoadVersionMetadata: loaded.autoLoadVersionMetadata ?? true,
      maxConcurrentDownloads: loaded.maxConcurrentDownloads || 2,
      privacyMode: Boolean(loaded.privacyMode),
      stripMetadataOnDownload: Boolean(loaded.stripMetadataOnDownload),
      autoCheckUpdates: loaded.autoCheckUpdates ?? true,
      proxyMode: loaded.proxyMode || (loaded.proxyUrl ? 'custom' : 'direct'),
      proxyUrl: loaded.proxyUrl || '',
      versionSources:
        loaded.versionSources && loaded.versionSources.length > 0
          ? loaded.versionSources
          : DEFAULT_VERSION_SOURCES,
    };
  },

  async updateSettings(next: AppSettings): Promise<AppSettings> {
    if (!isWailsRuntime()) return next;
    return getApp().UpdateSettings(next);
  },

  async setKeychainPassphrase(passphrase: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().SetKeychainPassphrase(passphrase);
  },

  async pickDownloadFolder(): Promise<string | null> {
    if (!isWailsRuntime()) return null;
    const picked = await getApp().PickDownloadFolder();
    return picked || null;
  },

  async openDownloadsFolder(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().OpenDownloadsFolder();
  },

  async revealFile(filePath: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().RevealFile(filePath);
  },

  async getAccountInfo(): Promise<AccountInfo | null> {
    if (!isWailsRuntime()) return null;
    return getApp().GetAccountInfo();
  },

  async login(payload: LoginPayload): Promise<LoginResponse> {
    return getApp().Login(payload);
  },

  async revoke(): Promise<void> {
    return getApp().Revoke();
  },

  async listAccountProfiles(): Promise<AccountProfile[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListAccountProfiles();
  },

  async switchAccountProfile(profileID: string): Promise<AccountInfo | null> {
    return getApp().SwitchAccountProfile(profileID);
  },

  async addAccountProfile(req: AddProfileLoginPayload): Promise<LoginResponse> {
    return getApp().AddAccountProfile(req);
  },

  async updateAccountProfileLabel(profileID: string, label: string): Promise<AccountProfile[]> {
    return getApp().UpdateAccountProfileLabel(profileID, label);
  },

  async deleteAccountProfile(profileID: string): Promise<AccountProfile[]> {
    return getApp().DeleteAccountProfile(profileID);
  },

  async lookupApp(appID: number, bundleID: string, platform: Platform): Promise<AppInfo> {
    return getApp().LookupApp(appID, bundleID, platform);
  },

  async search(term: string, platform: Platform, limit: number): Promise<SearchResult> {
    return getApp().Search(term, platform, limit);
  },

  async listPurchases(page: number, maxResults: number, platform: Platform): Promise<PurchasesResult> {
    return getApp().ListPurchases(page, maxResults, platform);
  },

  async searchPurchases(
    query: string,
    page: number,
    maxResults: number,
    platform: Platform,
    forceRefresh = false,
  ): Promise<PurchasesResult> {
    return getApp().SearchPurchases(query, page, maxResults, platform, forceRefresh);
  },

  async listVersions(
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    platform: Platform,
    sourceID = '',
  ): Promise<VersionListResult> {
    if (sourceID && getApp().ListVersionsFromSource) {
      return getApp().ListVersionsFromSource(app.id, app.bundleID, platform, sourceID);
    }
    return getApp().ListVersions(app.id, app.bundleID, platform);
  },

  async checkVersionSource(src: VersionSourceConfig): Promise<VersionSourceCheckResult> {
    return getApp().CheckVersionSource(src);
  },

  async testProxy(proxyMode: string, proxyURL: string): Promise<string> {
    if (!isWailsRuntime()) return '24 ms';
    return getApp().TestProxy(proxyMode, proxyURL);
  },

  async getVersionMetadata(
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    externalVersionID: string,
    platform: Platform,
  ): Promise<VersionMetadata> {
    return getApp().GetVersionMetadata(app.id, app.bundleID, externalVersionID, platform);
  },

  async resolveVersionMetadataBatch(
    requestID: string,
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    versionIDs: string[],
    platform: Platform,
  ): Promise<Record<string, VersionMetadata>> {
    if (!isWailsRuntime()) return {};
    return getApp().ResolveVersionMetadataBatch(requestID, app.id, app.bundleID, versionIDs, platform);
  },

  async cancelVersionMetadataResolution(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().CancelVersionMetadataResolution();
  },

  onVersionMetadata(cb: (evt: VersionMetadataEvent) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('version:meta', (data) => {
      cb(data as VersionMetadataEvent);
    });
  },

  async purchase(app: Pick<AppInfo, 'id' | 'bundleID'>, platform: Platform): Promise<void> {
    return getApp().Purchase(app.id, app.bundleID, platform);
  },

  async listDownloads(): Promise<DownloadTask[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListDownloads();
  },

  async startDownload(req: DownloadRequest): Promise<DownloadTask> {
    return getApp().StartDownload(req);
  },

  async startBatchDownloads(
    items: BatchDownloadItem[],
    defaultPlatform: Platform,
  ): Promise<DownloadTask[]> {
    return getApp().StartBatchDownloads(items, defaultPlatform);
  },

  async cancelDownload(taskID: string): Promise<boolean> {
    if (!isWailsRuntime()) return false;
    return getApp().CancelDownload(taskID);
  },

  async clearFinishedDownloads(): Promise<DownloadTask[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ClearFinishedDownloads();
  },

  async listLocalPackages(): Promise<LocalPackage[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListLocalPackages();
  },

  async inspectLocalPackage(filePath: string): Promise<PackageDetail> {
    return getApp().InspectLocalPackage(filePath);
  },

  async deleteLocalPackage(filePath: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().DeleteLocalPackage(filePath);
  },

  async listConnectedDevices(): Promise<AppleDevice[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListConnectedDevices();
  },

  async pickLocalIPA(): Promise<string | null> {
    if (!isWailsRuntime()) return null;
    const picked = await getApp().PickLocalIPA();
    return picked || null;
  },

  async listInstalls(): Promise<InstallTask[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListInstalls();
  },

  async startInstall(req: InstallRequest): Promise<InstallTask> {
    return getApp().StartInstall(req);
  },

  async clearFinishedInstalls(): Promise<InstallTask[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ClearFinishedInstalls();
  },

  async listBookmarks(): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListBookmarks();
  },

  async saveBookmark(item: VersionBookmark): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [item];
    return getApp().SaveBookmark(item);
  },

  async deleteBookmark(id: string): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return getApp().DeleteBookmark(id);
  },

  async exportBookmarks(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return getApp().ExportBookmarks();
  },

  async importBookmarks(): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ImportBookmarks();
  },

  async exportBackup(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return getApp().ExportBackup();
  },

  async importBackup(): Promise<BackupImportResult> {
    if (!isWailsRuntime()) {
      return {
        settings: await this.getSettings(),
        bookmarks: [],
        addedBookmarks: 0,
        restored: false,
      };
    }
    return getApp().ImportBackup();
  },

  async listLogs(): Promise<LogEntry[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ListLogs();
  },

  async clearLogs(): Promise<LogEntry[]> {
    if (!isWailsRuntime()) return [];
    return getApp().ClearLogs();
  },

  async exportLogs(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return getApp().ExportLogs();
  },

  async revealLogFile(): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().RevealLogFile();
  },

  async getAppVersion(): Promise<string> {
    if (!isWailsRuntime()) return '1.1.0';
    return getApp().GetAppVersion();
  },

  async checkForUpdates(): Promise<UpdateCheckResult> {
    if (!isWailsRuntime()) {
      return {
        currentVersion: '1.1.0',
        latestVersion: '1.1.0',
        tagName: 'gui-v1.1.0',
        hasUpdate: false,
        canAutoUpdate: false,
      };
    }
    return getApp().CheckForUpdates();
  },

  async applyUpdate(assetURL: string, assetName: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return getApp().ApplyUpdate(assetURL, assetName);
  },

  async openExternalURL(targetURL: string): Promise<void> {
    if (!isWailsRuntime()) {
      window.open(targetURL, '_blank', 'noopener');
      return;
    }
    return getApp().OpenExternalURL(targetURL);
  },

  onUpdateProgress(cb: (progress: UpdateProgress) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('update:progress', (data) => {
      cb(data as UpdateProgress);
    });
  },

  onLogEntry(cb: (entry: LogEntry) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('log:entry', (data) => {
      cb(data as LogEntry);
    });
  },

  onDownloadUpdated(cb: (task: DownloadTask) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('download:updated', (data) => {
      cb(data as DownloadTask);
    });
  },

  onInstallUpdated(cb: (task: InstallTask) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('install:updated', (data) => {
      cb(data as InstallTask);
    });
  },

  onMenuAction(cb: (action: string) => void): () => void {
    if (!window.runtime?.EventsOn) return () => {};
    return window.runtime.EventsOn('menu:action', (action) => {
      cb(String(action));
    });
  },
};
