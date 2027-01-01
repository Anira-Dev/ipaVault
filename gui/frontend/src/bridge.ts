import { Call, Events } from '@wailsio/runtime';
import type {
  AccountInfo,
  AccountProfile,
  AddProfileLoginPayload,
  AppInfo,
  AppSettings,
  AppleDevice,
  BackupImportResult,
  BatchDownloadItem,
  DevicesUpdatedEvent,
  DownloadRequest,
  DownloadTask,
  DroppedFilesEvent,
  FileAssociationStatus,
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
  VersionMetadataBatchEvent,
  VersionMetadataDoneEvent,
  VersionMetadataEvent,
  VersionReleaseNote,
  VersionSourceCheckResult,
  VersionSourceConfig,
  WirelessCandidate,
  WirelessPairEvent,
} from './types';
import { DEFAULT_VERSION_SOURCES } from './types';

const SERVICE_PREFIX = 'main.App.';

export function isWailsRuntime(): boolean {
  if (typeof window === 'undefined') return false;
  const w = window as unknown as {
    _wails?: { environment?: { OS?: string } };
    chrome?: { webview?: unknown };
    webkit?: { messageHandlers?: { external?: unknown } };
  };
  if (w._wails?.environment?.OS) return true;
  if (w.chrome?.webview) return true;
  if (w.webkit?.messageHandlers?.external) return true;
  const { protocol, hostname } = window.location;
  return (
    protocol === 'wails:' ||
    hostname === 'wails.localhost' ||
    hostname.endsWith('.wails.localhost')
  );
}

function callApp<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!isWailsRuntime()) {
    return Promise.reject(new Error('Wails v3 runtime is not available in browser preview mode.'));
  }
  return Call.ByName(`${SERVICE_PREFIX}${method}`, ...args) as Promise<T>;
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
    return callApp<{ platform: string; arch: string }>('GetSystemInfo');
  },

  async getWindowBackdropMode(): Promise<'solid' | 'translucent'> {
    if (!isWailsRuntime()) return 'translucent';
    const mode = await callApp<string>('GetWindowBackdropMode');
    return mode === 'solid' ? 'solid' : 'translucent';
  },

  async restartApp(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('RestartApp');
  },

  async setUILocale(locale: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('SetUILocale', locale);
  },

  async windowMinimise(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('WindowMinimise');
  },

  async windowToggleMaximise(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('WindowToggleMaximise');
  },

  async windowIsMaximised(): Promise<boolean> {
    if (!isWailsRuntime()) return false;
    return callApp<boolean>('WindowIsMaximised');
  },

  async windowClose(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('WindowClose');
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
        closeToTray: false,
        proxyMode: 'direct',
        proxyUrl: '',
        versionSources: DEFAULT_VERSION_SOURCES,
      };
    }
    const loaded = await callApp<AppSettings>('GetSettings');
    return {
      ...loaded,
      language: loaded.language || 'auto',
      includeAccountInFilename: Boolean(loaded.includeAccountInFilename),
      autoLoadVersionMetadata: loaded.autoLoadVersionMetadata ?? true,
      maxConcurrentDownloads: loaded.maxConcurrentDownloads || 2,
      privacyMode: Boolean(loaded.privacyMode),
      stripMetadataOnDownload: Boolean(loaded.stripMetadataOnDownload),
      autoCheckUpdates: loaded.autoCheckUpdates ?? true,
      closeToTray: Boolean(loaded.closeToTray),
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
    return callApp<AppSettings>('UpdateSettings', next);
  },

  async setKeychainPassphrase(passphrase: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('SetKeychainPassphrase', passphrase);
  },

  async pickDownloadFolder(): Promise<string | null> {
    if (!isWailsRuntime()) return null;
    const picked = await callApp<string>('PickDownloadFolder');
    return picked || null;
  },

  async openDownloadsFolder(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('OpenDownloadsFolder');
  },

  async revealFile(filePath: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('RevealFile', filePath);
  },

  async getAccountInfo(): Promise<AccountInfo | null> {
    if (!isWailsRuntime()) return null;
    return callApp<AccountInfo | null>('GetAccountInfo');
  },

  async login(payload: LoginPayload): Promise<LoginResponse> {
    return callApp<LoginResponse>('Login', payload);
  },

  async revoke(): Promise<void> {
    return callApp<void>('Revoke');
  },

  async listAccountProfiles(): Promise<AccountProfile[]> {
    if (!isWailsRuntime()) return [];
    return callApp<AccountProfile[]>('ListAccountProfiles');
  },

  async switchAccountProfile(profileID: string): Promise<AccountInfo | null> {
    return callApp<AccountInfo | null>('SwitchAccountProfile', profileID);
  },

  async addAccountProfile(req: AddProfileLoginPayload): Promise<LoginResponse> {
    return callApp<LoginResponse>('AddAccountProfile', req);
  },

  async updateAccountProfileLabel(profileID: string, label: string): Promise<AccountProfile[]> {
    return callApp<AccountProfile[]>('UpdateAccountProfileLabel', profileID, label);
  },

  async deleteAccountProfile(profileID: string): Promise<AccountProfile[]> {
    return callApp<AccountProfile[]>('DeleteAccountProfile', profileID);
  },

  async lookupApp(appID: number, bundleID: string, platform: Platform): Promise<AppInfo> {
    return callApp<AppInfo>('LookupApp', appID, bundleID, platform);
  },

  async search(term: string, platform: Platform, limit: number): Promise<SearchResult> {
    return callApp<SearchResult>('Search', term, platform, limit);
  },

  async listPurchases(
    page: number,
    maxResults: number,
    platform: Platform,
  ): Promise<PurchasesResult> {
    return callApp<PurchasesResult>('ListPurchases', page, maxResults, platform);
  },

  async searchPurchases(
    query: string,
    page: number,
    maxResults: number,
    platform: Platform,
    forceRefresh = false,
  ): Promise<PurchasesResult> {
    return callApp<PurchasesResult>(
      'SearchPurchases',
      query,
      page,
      maxResults,
      platform,
      forceRefresh,
    );
  },

  async listVersions(
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    platform: Platform,
    sourceID = '',
  ): Promise<VersionListResult> {
    if (sourceID) {
      return callApp<VersionListResult>(
        'ListVersionsFromSource',
        app.id,
        app.bundleID,
        platform,
        sourceID,
      );
    }
    return callApp<VersionListResult>('ListVersions', app.id, app.bundleID, platform);
  },

  async checkVersionSource(src: VersionSourceConfig): Promise<VersionSourceCheckResult> {
    return callApp<VersionSourceCheckResult>('CheckVersionSource', src);
  },

  async testProxy(proxyMode: string, proxyURL: string): Promise<string> {
    if (!isWailsRuntime()) return '24 ms';
    return callApp<string>('TestProxy', proxyMode, proxyURL);
  },

  async getVersionMetadata(
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    externalVersionID: string,
    platform: Platform,
  ): Promise<VersionMetadata> {
    return callApp<VersionMetadata>(
      'GetVersionMetadata',
      app.id,
      app.bundleID,
      externalVersionID,
      platform,
    );
  },

  async getVersionReleaseNotes(
    appID: number,
    country = '',
    language = '',
  ): Promise<Record<string, VersionReleaseNote>> {
    if (!isWailsRuntime() || !appID) return {};
    return callApp<Record<string, VersionReleaseNote>>(
      'GetVersionReleaseNotes',
      appID,
      country,
      language,
    );
  },

  async resolveVersionMetadataBatch(
    requestID: string,
    app: Pick<AppInfo, 'id' | 'bundleID'>,
    versionIDs: string[],
    platform: Platform,
  ): Promise<Record<string, VersionMetadata>> {
    if (!isWailsRuntime()) return {};
    return callApp<Record<string, VersionMetadata>>(
      'ResolveVersionMetadataBatch',
      requestID,
      app.id,
      app.bundleID,
      versionIDs,
      platform,
    );
  },

  async cancelVersionMetadataResolution(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('CancelVersionMetadataResolution');
  },

  onVersionMetadata(cb: (evt: VersionMetadataEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('version:meta', (ev) => {
      cb(ev.data as VersionMetadataEvent);
    });
  },

  onVersionMetadataBatch(cb: (evt: VersionMetadataBatchEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('version:meta:batch', (ev) => {
      cb(ev.data as VersionMetadataBatchEvent);
    });
  },

  onVersionMetadataDone(cb: (evt: VersionMetadataDoneEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('version:meta:done', (ev) => {
      cb(ev.data as VersionMetadataDoneEvent);
    });
  },

  async purchase(app: Pick<AppInfo, 'id' | 'bundleID'>, platform: Platform): Promise<void> {
    return callApp<void>('Purchase', app.id, app.bundleID, platform);
  },

  async listDownloads(): Promise<DownloadTask[]> {
    if (!isWailsRuntime()) return [];
    return callApp<DownloadTask[]>('ListDownloads');
  },

  async startDownload(req: DownloadRequest): Promise<DownloadTask> {
    return callApp<DownloadTask>('StartDownload', req);
  },

  async startBatchDownloads(
    items: BatchDownloadItem[],
    defaultPlatform: Platform,
  ): Promise<DownloadTask[]> {
    return callApp<DownloadTask[]>('StartBatchDownloads', items, defaultPlatform);
  },

  async cancelDownload(taskID: string): Promise<boolean> {
    if (!isWailsRuntime()) return false;
    return callApp<boolean>('CancelDownload', taskID);
  },

  async clearFinishedDownloads(): Promise<DownloadTask[]> {
    if (!isWailsRuntime()) return [];
    return callApp<DownloadTask[]>('ClearFinishedDownloads');
  },

  async listLocalPackages(): Promise<LocalPackage[]> {
    if (!isWailsRuntime()) return [];
    return callApp<LocalPackage[]>('ListLocalPackages');
  },

  async inspectLocalPackage(filePath: string): Promise<PackageDetail> {
    return callApp<PackageDetail>('InspectLocalPackage', filePath);
  },

  async stripLocalPackageMetadata(filePath: string): Promise<PackageDetail> {
    return callApp<PackageDetail>('StripLocalPackageMetadata', filePath);
  },

  async deleteLocalPackage(filePath: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('DeleteLocalPackage', filePath);
  },

  async listConnectedDevices(): Promise<AppleDevice[]> {
    if (!isWailsRuntime()) return [];
    return callApp<AppleDevice[]>('ListConnectedDevices');
  },

  async scanWirelessDevices(): Promise<WirelessCandidate[]> {
    if (!isWailsRuntime()) return [];
    return callApp<WirelessCandidate[]>('ScanWirelessDevices');
  },

  async startWirelessPairing(deviceID = 'pairable-host'): Promise<string> {
    return callApp<string>('StartWirelessPairing', deviceID);
  },

  async submitWirelessPairingPIN(sessionID: string, pin: string): Promise<void> {
    return callApp<void>('SubmitWirelessPairingPIN', sessionID, pin);
  },

  async cancelWirelessPairing(sessionID: string): Promise<void> {
    if (!isWailsRuntime() || !sessionID) return;
    return callApp<void>('CancelWirelessPairing', sessionID);
  },

  async removeWirelessPairing(udid: string): Promise<void> {
    if (!isWailsRuntime() || !udid) return;
    return callApp<void>('RemoveWirelessPairing', udid);
  },

  async resetWirelessPairings(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('ResetWirelessPairings');
  },

  onWirelessPairState(cb: (evt: WirelessPairEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('wireless:pairing-state', (ev) => {
      cb(ev.data as WirelessPairEvent);
    });
  },

  onDevicesUpdated(cb: (evt: DevicesUpdatedEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('devices:updated', (ev) => {
      cb((ev.data || {}) as DevicesUpdatedEvent);
    });
  },

  async pickLocalIPA(): Promise<string | null> {
    if (!isWailsRuntime()) return null;
    const picked = await callApp<string>('PickLocalIPA');
    return picked || null;
  },

  async listInstalls(): Promise<InstallTask[]> {
    if (!isWailsRuntime()) return [];
    return callApp<InstallTask[]>('ListInstalls');
  },

  async startInstall(req: InstallRequest): Promise<InstallTask> {
    return callApp<InstallTask>('StartInstall', req);
  },

  async clearFinishedInstalls(): Promise<InstallTask[]> {
    if (!isWailsRuntime()) return [];
    return callApp<InstallTask[]>('ClearFinishedInstalls');
  },

  async listBookmarks(): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return callApp<VersionBookmark[]>('ListBookmarks');
  },

  async saveBookmark(item: VersionBookmark): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [item];
    return callApp<VersionBookmark[]>('SaveBookmark', item);
  },

  async deleteBookmark(id: string): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return callApp<VersionBookmark[]>('DeleteBookmark', id);
  },

  async exportBookmarks(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return callApp<string>('ExportBookmarks');
  },

  async importBookmarks(): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return callApp<VersionBookmark[]>('ImportBookmarks');
  },

  async hydrateBookmarkSizes(): Promise<VersionBookmark[]> {
    if (!isWailsRuntime()) return [];
    return callApp<VersionBookmark[]>('HydrateBookmarkSizes');
  },

  async exportBackup(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return callApp<string>('ExportBackup');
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
    return callApp<BackupImportResult>('ImportBackup');
  },

  async listLogs(): Promise<LogEntry[]> {
    if (!isWailsRuntime()) return [];
    return callApp<LogEntry[]>('ListLogs');
  },

  async clearLogs(): Promise<LogEntry[]> {
    if (!isWailsRuntime()) return [];
    return callApp<LogEntry[]>('ClearLogs');
  },

  async exportLogs(): Promise<string> {
    if (!isWailsRuntime()) return '';
    return callApp<string>('ExportLogs');
  },

  async revealLogFile(): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('RevealLogFile');
  },

  async getAppVersion(): Promise<string> {
    if (!isWailsRuntime()) return '1.2.0';
    return callApp<string>('GetAppVersion');
  },

  async checkForUpdates(): Promise<UpdateCheckResult> {
    if (!isWailsRuntime()) {
      return {
        currentVersion: '1.2.0',
        latestVersion: '1.2.0',
        tagName: 'gui-v1.2.0',
        hasUpdate: false,
        canAutoUpdate: false,
      };
    }
    return callApp<UpdateCheckResult>('CheckForUpdates');
  },

  async applyUpdate(assetURL: string, assetName: string): Promise<void> {
    if (!isWailsRuntime()) return;
    return callApp<void>('ApplyUpdate', assetURL, assetName);
  },

  async openExternalURL(targetURL: string): Promise<void> {
    if (!isWailsRuntime()) {
      const storeMatch = targetURL.match(/^ms-windows-store:\/\/pdp\/\?productid=([A-Za-z0-9]{8,16})$/i);
      const webURL = storeMatch
        ? `https://apps.microsoft.com/detail/${storeMatch[1].toLowerCase()}`
        : targetURL;
      window.open(webURL, '_blank', 'noopener');
      return;
    }
    return callApp<void>('OpenExternalURL', targetURL);
  },

  onUpdateProgress(cb: (progress: UpdateProgress) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('update:progress', (ev) => {
      cb(ev.data as UpdateProgress);
    });
  },

  onLogEntry(cb: (entry: LogEntry) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('log:entry', (ev) => {
      cb(ev.data as LogEntry);
    });
  },

  onDownloadUpdated(cb: (task: DownloadTask) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('download:updated', (ev) => {
      cb(ev.data as DownloadTask);
    });
  },

  onInstallUpdated(cb: (task: InstallTask) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('install:updated', (ev) => {
      cb(ev.data as InstallTask);
    });
  },

  onMenuAction(cb: (action: string) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('menu:action', (ev) => {
      cb(String(ev.data));
    });
  },

  onFilesDropped(cb: (evt: DroppedFilesEvent) => void): () => void {
    if (!isWailsRuntime()) return () => {};
    return Events.On('app:files-dropped', (ev) => {
      cb(ev.data as DroppedFilesEvent);
    });
  },

  async consumePendingFiles(): Promise<DroppedFilesEvent | null> {
    if (!isWailsRuntime()) return null;
    return callApp<DroppedFilesEvent | null>('ConsumePendingFiles');
  },

  async getIPAFileAssociation(): Promise<FileAssociationStatus> {
    if (!isWailsRuntime()) return { supported: false, associated: false };
    return callApp<FileAssociationStatus>('GetIPAFileAssociation');
  },

  async setIPAFileAssociation(enabled: boolean): Promise<FileAssociationStatus> {
    if (!isWailsRuntime()) return { supported: false, associated: false };
    return callApp<FileAssociationStatus>('SetIPAFileAssociation', enabled);
  },
};
