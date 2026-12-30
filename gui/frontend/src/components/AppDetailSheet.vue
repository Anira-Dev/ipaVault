<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import {
  AlertCircle,
  Bookmark,
  CheckCircle2,
  ChevronDown,
  Clock,
  Copy,
  Download,
  FileText,
  Info,
  Loader2,
  ShoppingBag,
  X,
} from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import AppIcon from './AppIcon.vue';
import {
  DEFAULT_VERSION_SOURCES,
  DEMO_VERSIONS,
  formatBytes,
  formatCountryRegion,
  formatDate,
  formatPrice,
  parseBookmarkTags,
  type AppInfo,
  type Platform,
  type VersionBookmark,
  type VersionMetadata,
  type VersionReleaseNote,
  type VersionSourceConfig,
} from '../types';

const props = defineProps<{
  app: AppInfo;
  platform: Platform;
  demoMode: boolean;
  autoLoadVersions: boolean;
  accountCountry?: string;
  versionSources?: VersionSourceConfig[];
  bookmarks?: VersionBookmark[];
}>();

const emit = defineEmits<{
  close: [];
  download: [payload: { app: AppInfo; externalVersionID?: string; displayVersion?: string }];
  purchase: [app: AppInfo];
  bookmark: [
    payload: {
      app: AppInfo;
      externalVersionID?: string;
      displayVersion?: string;
      sizeBytes?: number;
      artworkUrl?: string;
      existing?: VersionBookmark;
    },
  ];
  switchAccount: [];
  notify: [message: string];
}>();

const { t, locale } = useI18n();
const backdropDown = ref(false);

const versionIds = ref<string[]>([]);
const versionSourceName = ref('');
const selectedSourceId = ref('auto');
const visibleCount = ref(20);
const loadingVersions = ref(false);
const versionsError = ref('');
const purchasing = ref(false);

const availableSources = computed<VersionSourceConfig[]>(() => {
  const list =
    props.versionSources && props.versionSources.length > 0
      ? props.versionSources
      : DEFAULT_VERSION_SOURCES;
  if (props.platform === 'macos') {
    return list.filter((s) => s.type === 'apple');
  }
  return list;
});

const metadataMap = reactive<Record<string, VersionMetadata>>({});
const loadingMeta = reactive<Record<string, boolean>>({});
const failedAppleMeta = reactive<Record<string, boolean>>({});
const rateLimitPaused = ref(false);
const releaseNotesMap = reactive<Record<string, VersionReleaseNote>>({});
const expandedNotes = reactive<Record<string, boolean>>({});
let activeRunToken = 0;
let activeNotesToken = 0;
let activeRequestId = '';
let unsubVersionMeta = () => {};
let unsubVersionMetaBatch = () => {};
let unsubVersionMetaDone = () => {};

const visibleVersionIds = computed(() => versionIds.value.slice(0, visibleCount.value));
const remainingVersionCount = computed(() => Math.max(0, versionIds.value.length - visibleCount.value));

const appBookmarks = computed<VersionBookmark[]>(() => {
  const list = props.bookmarks || [];
  const bundleLower = (props.app.bundleID || '').toLowerCase();
  return list.filter((bm) => {
    if (props.app.id > 0 && bm.appId > 0 && bm.appId === props.app.id) return true;
    if (bundleLower && bm.bundleID && bm.bundleID.toLowerCase() === bundleLower) return true;
    return false;
  });
});

function bookmarkForVersion(vid: string): VersionBookmark | undefined {
  const exact = appBookmarks.value.find((bm) => bm.externalVersionID && bm.externalVersionID === vid);
  if (exact) return exact;
  const displayVer = metadataMap[vid]?.displayVersion;
  if (displayVer) {
    return appBookmarks.value.find(
      (bm) => !bm.externalVersionID && bm.displayVersion === displayVer,
    );
  }
  return undefined;
}

const topBookmark = computed<VersionBookmark | undefined>(() => {
  if (versionIds.value.length > 0) {
    const latestBm = bookmarkForVersion(versionIds.value[0]);
    if (latestBm) return latestBm;
  }
  if (props.app.version) {
    return appBookmarks.value.find((bm) => bm.displayVersion === props.app.version);
  }
  return undefined;
});
const regionLabel = computed(() => formatCountryRegion(props.accountCountry, locale.value));
const showRegionUnavailable = computed(
  () => Boolean(props.app.notAvailableInStorefront) && !loadingVersions.value && versionIds.value.length === 0,
);
const showAssetsCarIconHint = computed(() => {
  if (
    !props.autoLoadVersions ||
    props.demoMode ||
    props.platform === 'macos' ||
    showRegionUnavailable.value ||
    (versionSourceName.value && versionSourceName.value !== 'Apple App Store')
  ) {
    return false;
  }
  const appleResolved = visibleVersionIds.value
    .map((id) => metadataMap[id])
    .filter((m): m is VersionMetadata => Boolean(m && m.fromApple));
  if (appleResolved.length === 0) return false;
  return !appleResolved.some((m) => Boolean(m.artworkUrl && m.artworkUrl.startsWith('data:')));
});

const failedAppleCount = computed(() => {
  if (!isAppleOfficialSource.value || showRegionUnavailable.value) return 0;
  return visibleVersionIds.value.filter(
    (id) => Boolean(failedAppleMeta[id]) && !metadataMap[id]?.fromApple && !loadingMeta[id],
  ).length;
});

async function resolveVisibleMetadata(ids: string[], token: number) {
  if (!props.autoLoadVersions || props.demoMode || !wailsBridge.isNative()) return;
  // When viewing a third-party source directly (not Apple official), preloaded metadata is already complete.
  if (versionSourceName.value && versionSourceName.value !== 'Apple App Store') return;
  if (ids.length === 0) return;

  // Pass the entire current page slice (including already-cached Apple rows on this page)
  // so the backend can evaluate per-page Assets.car telemetry accurately without re-probing
  // cached pages, while still probing newly expanded older pages independently.
  const unresolved = ids.filter((id) => !metadataMap[id]?.fromApple && !failedAppleMeta[id]);
  if (unresolved.length === 0) return;

  // Clear any in-flight spinners from a superseded batch (e.g. rapid "Load More" clicks)
  // so cancelled rows never remain stuck in a loading state.
  rateLimitPaused.value = false;
  for (const key of Object.keys(loadingMeta)) {
    if (loadingMeta[key]) {
      loadingMeta[key] = false;
    }
  }

  const reqId = `vm-${token}-${Date.now()}`;
  activeRequestId = reqId;
  for (const vid of unresolved) {
    loadingMeta[vid] = true;
  }

  try {
    const cached = await wailsBridge.resolveVersionMetadataBatch(
      reqId,
      props.app,
      ids,
      props.platform,
    );
    if (token !== activeRunToken) return;
    for (const [vid, meta] of Object.entries(cached)) {
      metadataMap[vid] = meta;
      if (meta.fromApple) {
        loadingMeta[vid] = false;
      }
    }
    if (unresolved.every((vid) => metadataMap[vid]?.fromApple)) {
      for (const vid of unresolved) {
        loadingMeta[vid] = false;
      }
    }
  } catch {
    for (const vid of unresolved) {
      loadingMeta[vid] = false;
    }
  }
}

function loadMoreVersions() {
  const prevCount = visibleCount.value;
  visibleCount.value += 20;
  const token = activeRunToken;
  void resolveVisibleMetadata(versionIds.value.slice(prevCount, visibleCount.value), token);
}

function localizedPrice(app: AppInfo): string {
  const raw = formatPrice(app);
  return raw === 'Free' ? t('search.free') : raw;
}

function releaseNoteForVersion(vid: string, idx: number): VersionReleaseNote | undefined {
  const candidates: string[] = [];
  const metaVer = metadataMap[vid]?.displayVersion?.trim();
  if (metaVer) candidates.push(metaVer);
  if (idx === 0 && props.app.version?.trim()) {
    candidates.push(props.app.version.trim());
  }
  for (const raw of candidates) {
    if (releaseNotesMap[raw]?.notes) return releaseNotesMap[raw];
    // Handle minor trailing ".0" differences between Info.plist and App Store page (e.g. 9.5.0 vs 9.5)
    const stripped = raw.replace(/(?:\.0)+$/, '');
    if (stripped && stripped !== raw && releaseNotesMap[stripped]?.notes) {
      return releaseNotesMap[stripped];
    }
    const withZero = `${raw}.0`;
    if (releaseNotesMap[withZero]?.notes) {
      return releaseNotesMap[withZero];
    }
  }
  return undefined;
}

function toggleReleaseNote(vid: string) {
  expandedNotes[vid] = !expandedNotes[vid];
}

function firstLinePreview(notes: string): string {
  const line = notes
    .split(/\r?\n/)
    .map((s) => s.trim())
    .find((s) => s.length > 0);
  return line || '';
}

async function loadReleaseNotes() {
  activeNotesToken++;
  const token = activeNotesToken;
  for (const key of Object.keys(releaseNotesMap)) {
    delete releaseNotesMap[key];
  }
  for (const key of Object.keys(expandedNotes)) {
    delete expandedNotes[key];
  }

  if (props.demoMode || !wailsBridge.isNative()) {
    for (const item of DEMO_VERSIONS.default) {
      if (item.notes) {
        releaseNotesMap[item.display] = {
          version: item.display,
          releaseDate: item.date,
          notes: item.notes,
        };
      }
    }
    return;
  }

  if (!props.app.id || props.app.id <= 0) return;
  try {
    const notes = await wailsBridge.getVersionReleaseNotes(
      props.app.id,
      props.accountCountry || '',
      locale.value,
    );
    if (token !== activeNotesToken) return;
    if (notes) {
      for (const [ver, entry] of Object.entries(notes)) {
        if (entry?.notes) {
          releaseNotesMap[ver] = entry;
        }
      }
    }
  } catch {
    // Release notes are supplementary; fail silently if App Store web page is unreachable.
  }
}

async function loadVersions() {
  activeRunToken++;
  activeRequestId = '';
  const token = activeRunToken;
  void wailsBridge.cancelVersionMetadataResolution();
  loadingVersions.value = true;
  versionsError.value = '';
  rateLimitPaused.value = false;
  versionIds.value = [];
  versionSourceName.value = '';
  visibleCount.value = 20;
  for (const key of Object.keys(metadataMap)) {
    delete metadataMap[key];
  }
  for (const key of Object.keys(loadingMeta)) {
    delete loadingMeta[key];
  }
  for (const key of Object.keys(failedAppleMeta)) {
    delete failedAppleMeta[key];
  }

  try {
    if (props.demoMode || !wailsBridge.isNative()) {
      const demo = DEMO_VERSIONS.default;
      versionIds.value = demo.map((d) => d.id);
      versionSourceName.value = 'Demo';
      for (const item of demo) {
        metadataMap[item.id] = {
          externalVersionID: item.id,
          displayVersion: item.display,
          releaseDate: item.date,
          sizeBytes: item.sizeBytes,
        };
      }
      return;
    }

    const res = await wailsBridge.listVersions(
      props.app,
      props.platform,
      selectedSourceId.value === 'auto' ? '' : selectedSourceId.value,
    );
    if (token !== activeRunToken) return;
    versionIds.value = [...res.externalVersionIdentifiers].reverse();
    versionSourceName.value = res.sourceName || '';
    if (res.preloadedMetadata) {
      for (const [vid, meta] of Object.entries(res.preloadedMetadata)) {
        metadataMap[vid] = meta;
      }
    }
    if (props.autoLoadVersions) {
      void resolveVisibleMetadata(versionIds.value.slice(0, visibleCount.value), token);
    }
  } catch (err) {
    if (token !== activeRunToken) return;
    versionsError.value = err instanceof Error ? err.message : t('detail.noVersions');
  } finally {
    if (token === activeRunToken) {
      loadingVersions.value = false;
    }
  }
}

async function inspectVersion(versionId: string) {
  if (metadataMap[versionId]?.fromApple || loadingMeta[versionId]) return;
  loadingMeta[versionId] = true;
  delete failedAppleMeta[versionId];
  try {
    const meta = await wailsBridge.getVersionMetadata(props.app, versionId, props.platform);
    metadataMap[versionId] = meta;
    if (
      rateLimitPaused.value &&
      visibleVersionIds.value.every((id) => metadataMap[id]?.fromApple)
    ) {
      rateLimitPaused.value = false;
    }
  } catch (err) {
    failedAppleMeta[versionId] = true;
    emit('notify', err instanceof Error ? err.message : t('detail.noVersions'));
  } finally {
    loadingMeta[versionId] = false;
  }
}

const isAppleOfficialSource = computed(
  () => !props.demoMode && (!versionSourceName.value || versionSourceName.value === 'Apple App Store'),
);

function isRowVerifiedDone(vid: string): boolean {
  const meta = metadataMap[vid];
  if (!meta) return false;
  if (meta.fromApple) return true;
  if (!isAppleOfficialSource.value) return true;
  if (showAssetsCarIconHint.value && !loadingMeta[vid] && !failedAppleMeta[vid]) return true;
  return false;
}

async function handlePurchase() {
  purchasing.value = true;
  try {
    emit('purchase', props.app);
  } finally {
    purchasing.value = false;
  }
}

async function copyValue(label: string, value: string) {
  try {
    await navigator.clipboard.writeText(value);
    emit('notify', t('detail.copied', { label }));
  } catch {
    emit('notify', t('detail.copyFailed', { label }));
  }
}

onMounted(() => {
  unsubVersionMeta = wailsBridge.onVersionMetadata((evt) => {
    if (!evt || evt.requestId !== activeRequestId) return;
    loadingMeta[evt.externalVersionID] = false;
    if (evt.error) {
      failedAppleMeta[evt.externalVersionID] = true;
      return;
    }
    if (evt.metadata && evt.metadata.displayVersion) {
      metadataMap[evt.externalVersionID] = evt.metadata;
    }
  });
  unsubVersionMetaBatch = wailsBridge.onVersionMetadataBatch((evt) => {
    if (!evt || !evt.items) return;
    const isFallbackForApp = evt.requestId === `fallback-${props.app.id}`;
    if (evt.requestId !== activeRequestId && !isFallbackForApp) return;
    for (const [vid, meta] of Object.entries(evt.items)) {
      if (!meta || !meta.displayVersion) continue;
      const existing = metadataMap[vid];
      if (existing?.fromApple && !meta.fromApple) continue;
      metadataMap[vid] = {
        ...existing,
        ...meta,
        sizeBytes: meta.sizeBytes || existing?.sizeBytes,
        releaseDate: meta.releaseDate || existing?.releaseDate || '',
        artworkUrl: meta.artworkUrl || existing?.artworkUrl,
      };
      if (meta.fromApple || isFallbackForApp) {
        loadingMeta[vid] = false;
      }
    }
  });
  unsubVersionMetaDone = wailsBridge.onVersionMetadataDone((evt) => {
    if (!evt || evt.requestId !== activeRequestId) return;
    if (evt.pausedByRateLimit) {
      rateLimitPaused.value = true;
    }
    for (const key of Object.keys(loadingMeta)) {
      if (loadingMeta[key]) {
        loadingMeta[key] = false;
      }
    }
  });
  void loadVersions();
  void loadReleaseNotes();
});
onBeforeUnmount(() => {
  activeRunToken++;
  activeNotesToken++;
  activeRequestId = '';
  unsubVersionMeta();
  unsubVersionMetaBatch();
  unsubVersionMetaDone();
  void wailsBridge.cancelVersionMetadataResolution();
});
watch(
  () => [props.app.id, props.app.bundleID, props.platform],
  () => {
    selectedSourceId.value = 'auto';
    void loadVersions();
    void loadReleaseNotes();
  },
);
watch(
  () => [props.accountCountry, locale.value],
  () => {
    void loadReleaseNotes();
  },
);
watch(
  () => props.autoLoadVersions,
  (enabled) => {
    if (enabled && versionIds.value.length > 0) {
      void resolveVisibleMetadata(visibleVersionIds.value, activeRunToken);
    }
  },
);
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="inspector-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet sheet--detail">
      <div class="sheet__header glass">
        <h2 id="inspector-title" class="sheet__title">{{ t('detail.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('detail.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <div style="display: flex; align-items: center; gap: 16px; margin-bottom: 20px">
          <AppIcon :name="app.name" :artwork-url="app.artworkUrl" :size="72" :mac-icon="platform === 'macos'" />
          <div style="min-width: 0; flex: 1">
            <h3 style="margin: 0; font-size: var(--text-title-2); font-weight: 700">
              {{ app.name }}
            </h3>
            <div style="color: var(--label-2); font-size: var(--text-subhead); margin-top: 2px">
              {{ app.developer || app.bundleID }}
            </div>
            <div style="display: flex; flex-wrap: wrap; gap: 8px; margin-top: 8px">
              <span class="status-pill">{{ localizedPrice(app) }}</span>
              <span v-if="app.version" class="status-pill">v{{ app.version }}</span>
              <span v-if="app.fileSizeBytes" class="status-pill">
                {{ formatBytes(app.fileSizeBytes) }}
              </span>
              <span v-if="app.genre" class="status-pill">{{ app.genre }}</span>
            </div>
          </div>
        </div>

        <div
          v-if="showRegionUnavailable"
          class="banner"
          style="margin-bottom: 16px; border-color: var(--orange); align-items: flex-start"
          role="alert"
        >
          <AlertCircle :size="18" style="color: var(--orange); flex-shrink: 0; margin-top: 2px" />
          <div class="banner__body">
            <div class="banner__title">{{ t('detail.notAvailableTitle') }}</div>
            <div class="banner__desc">
              {{ t('detail.notAvailableDesc', { region: regionLabel }) }}
            </div>
          </div>
          <button
            type="button"
            class="btn btn--tinted"
            style="flex-shrink: 0"
            @click="emit('switchAccount')"
          >
            {{ t('detail.switchAccount') }}
          </button>
        </div>

        <div style="display: flex; gap: 10px; margin-bottom: 24px">
          <button
            type="button"
            class="btn btn--prominent btn--lg"
            style="flex: 1"
            @click="emit('download', { app })"
          >
            <Download :size="16" />
            {{ t('detail.downloadLatest') }}
          </button>
          <button
            type="button"
            class="btn btn--tinted btn--lg"
            :disabled="purchasing"
            @click="handlePurchase"
          >
            <ShoppingBag :size="16" />
            {{ t('detail.acquireLicense') }}
          </button>
          <button
            type="button"
            class="btn btn--tinted btn--lg"
            :aria-label="topBookmark ? t('bookmarks.edit') : t('bookmarks.bookmarkBtn')"
            :title="topBookmark ? t('bookmarks.edit') : t('bookmarks.bookmarkBtn')"
            @click="
              emit('bookmark', {
                app,
                externalVersionID: versionIds[0] || undefined,
                displayVersion: metadataMap[versionIds[0]]?.displayVersion || app.version,
                sizeBytes: metadataMap[versionIds[0]]?.sizeBytes || app.fileSizeBytes || undefined,
                artworkUrl: metadataMap[versionIds[0]]?.artworkUrl || app.artworkUrl,
                existing: topBookmark,
              })
            "
          >
            <Bookmark :size="16" :fill="topBookmark ? 'currentColor' : 'none'" />
          </button>
        </div>

        <div class="list-section-header">{{ t('detail.infoSection') }}</div>
        <div class="info-grid">
          <div class="info-grid__cell">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('detail.bundleId') }}</div>
              <div class="list-row__subtitle mono selectable">{{ app.bundleID || '—' }}</div>
            </div>
            <button
              v-if="app.bundleID"
              type="button"
              class="icon-btn"
              :aria-label="t('detail.copyBundleId')"
              @click="copyValue('Bundle ID', app.bundleID)"
            >
              <Copy :size="15" />
            </button>
          </div>

          <div class="info-grid__cell">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('detail.appId') }}</div>
              <div class="list-row__subtitle mono selectable">{{ app.id }}</div>
            </div>
            <button
              type="button"
              class="icon-btn"
              :aria-label="t('detail.copyAppId')"
              @click="copyValue('App ID', String(app.id))"
            >
              <Copy :size="15" />
            </button>
          </div>

          <div v-if="app.purchaseDate" class="info-grid__cell">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('detail.purchasedAt') }}</div>
              <div class="list-row__subtitle">{{ formatDate(app.purchaseDate) }}</div>
            </div>
          </div>
        </div>

        <template v-if="app.description">
          <div class="list-section-header">{{ t('detail.descriptionSection') }}</div>
          <div class="list" style="padding: 12px 16px; margin-bottom: 16px">
            <p
              style="
                margin: 0;
                font-size: var(--text-subhead);
                color: var(--label-2);
                white-space: pre-line;
                max-height: 76px;
                overflow-y: auto;
              "
            >
              {{ app.description }}
            </p>
          </div>
        </template>

        <div class="list-section-bar">
          <div class="list-section-header" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
            <span>
              {{ t('detail.versionsSection') }}
              <span v-if="versionIds.length > 0">({{ versionIds.length }})</span>
            </span>
            <span
              v-if="versionSourceName && selectedSourceId === 'auto'"
              class="status-pill"
              style="text-transform: none; font-weight: 500"
            >
              {{ t('detail.sourceBadge', { name: versionSourceName }) }}
            </span>
          </div>
          <div style="display: flex; align-items: center; gap: 6px">
            <select
              v-if="!demoMode && availableSources.length > 1"
              v-model="selectedSourceId"
              class="select-pill"
              :aria-label="t('detail.sourceSelectAria')"
              :disabled="loadingVersions"
              @change="loadVersions"
            >
              <option value="auto">{{ t('detail.sourceAuto') }}</option>
              <option v-for="src in availableSources" :key="src.id" :value="src.id">
                {{ src.name }}
              </option>
            </select>
            <button
              type="button"
              class="btn btn--plain"
              :disabled="loadingVersions"
              @click="loadVersions"
            >
              {{ t('detail.refresh') }}
            </button>
          </div>
        </div>

        <div v-if="loadingVersions" class="list" style="padding: 20px; text-align: center">
          <Loader2 :size="18" class="spin" style="color: var(--accent-text)" />
          <div style="font-size: var(--text-footnote); color: var(--label-2); margin-top: 8px">
            {{ t('detail.loadingVersions') }}
          </div>
        </div>

        <div
          v-else-if="showRegionUnavailable"
          class="list"
          style="padding: 16px; color: var(--label-2); font-size: var(--text-footnote)"
        >
          {{ t('detail.notAvailableVersions', { region: regionLabel }) }}
        </div>

        <div
          v-else-if="versionsError"
          class="list"
          style="padding: 16px; color: var(--label-2); font-size: var(--text-footnote)"
        >
          {{ versionsError }}
        </div>

        <div v-else-if="versionIds.length === 0" class="list" style="padding: 16px; color: var(--label-2)">
          {{ t('detail.noVersions') }}
        </div>

        <template v-else>
          <div v-if="rateLimitPaused" class="version-hint-banner" role="status">
            <AlertCircle :size="14" class="version-hint-banner__icon" />
            <span>{{ t('detail.rateLimitPausedHint') }}</span>
          </div>
          <div v-else-if="failedAppleCount > 0" class="version-hint-banner" role="status">
            <AlertCircle :size="14" class="version-hint-banner__icon" />
            <span>{{ t('detail.partialMetaFailedHint', { count: failedAppleCount }) }}</span>
          </div>
          <div v-else-if="showAssetsCarIconHint" class="version-hint-banner" role="note">
            <Info :size="14" class="version-hint-banner__icon" />
            <span>{{ t('detail.assetsCarIconHint') }}</span>
          </div>

          <div class="list">
            <div v-for="(vid, idx) in visibleVersionIds" :key="vid" class="list-row version-row">
              <div class="version-row__top">
                <AppIcon
                  v-if="autoLoadVersions"
                  :name="app.name"
                  :artwork-url="metadataMap[vid]?.artworkUrl || app.artworkUrl"
                  :size="36"
                  :mac-icon="platform === 'macos'"
                />
                <div class="list-row__main">
                  <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                    <span v-if="metadataMap[vid]">v{{ metadataMap[vid].displayVersion }}</span>
                    <span v-else-if="loadingMeta[vid]" style="display: inline-flex; align-items: center; gap: 6px; color: var(--label-2)">
                      <Loader2 :size="13" class="spin" />
                      {{ t('detail.resolvingVersion') }}
                    </span>
                    <span v-else class="mono">{{ vid }}</span>
                    <span v-if="idx === 0" class="status-pill">{{ t('detail.latestBadge') }}</span>
                    <span v-if="metadataMap[vid]?.sizeBytes" class="status-pill">
                      {{ formatBytes(metadataMap[vid].sizeBytes) }}
                    </span>
                    <span
                      v-for="tagItem in parseBookmarkTags(bookmarkForVersion(vid)?.tag)"
                      :key="tagItem"
                      class="tag-pill"
                    >
                      {{ tagItem }}
                    </span>
                  </div>
                  <div class="list-row__subtitle">
                    <template v-if="metadataMap[vid]">
                      <Clock :size="11" style="vertical-align: -1px; margin-right: 4px" />
                      {{ formatDate(metadataMap[vid].releaseDate || releaseNoteForVersion(vid, idx)?.releaseDate || '') }} ·
                      <span class="mono">{{ vid }}</span>
                    </template>
                    <template v-else>
                      {{ t('detail.externalVersionId') }} · <span class="mono">{{ vid }}</span>
                    </template>
                    <span v-if="bookmarkForVersion(vid)?.note"> · {{ bookmarkForVersion(vid)?.note }}</span>
                  </div>
                </div>
                <div class="list-row__trailing">
                  <span
                    v-if="loadingMeta[vid] && metadataMap[vid]"
                    class="version-status-icon"
                    :title="t('detail.enrichingMetaTip')"
                  >
                    <Loader2 :size="14" class="spin" style="color: var(--label-3)" aria-hidden="true" />
                  </span>
                  <span
                    v-else-if="isRowVerifiedDone(vid)"
                    class="version-status-icon"
                    :title="t('detail.verifiedMetaTip')"
                  >
                    <CheckCircle2 :size="14" style="color: var(--green)" aria-hidden="true" />
                  </span>
                  <button
                    v-else-if="!loadingMeta[vid] && isAppleOfficialSource"
                    type="button"
                    class="btn btn--plain"
                    :title="metadataMap[vid] ? t('detail.retryIconTip') : undefined"
                    @click="inspectVersion(vid)"
                  >
                    <Info :size="14" />
                    {{ metadataMap[vid] ? t('detail.retryIconBtn') : t('detail.infoBtn') }}
                  </button>
                  <button
                    type="button"
                    class="icon-btn"
                    :style="bookmarkForVersion(vid) ? { color: 'var(--accent-text)' } : undefined"
                    :aria-label="bookmarkForVersion(vid) ? t('bookmarks.edit') : t('bookmarks.bookmarkBtn')"
                    :title="bookmarkForVersion(vid) ? t('bookmarks.edit') : t('bookmarks.bookmarkBtn')"
                    @click="
                      emit('bookmark', {
                        app,
                        externalVersionID: vid,
                        displayVersion: metadataMap[vid]?.displayVersion || vid,
                        sizeBytes: metadataMap[vid]?.sizeBytes || undefined,
                        artworkUrl: metadataMap[vid]?.artworkUrl || app.artworkUrl,
                        existing: bookmarkForVersion(vid),
                      })
                    "
                  >
                    <Bookmark :size="14" :fill="bookmarkForVersion(vid) ? 'currentColor' : 'none'" />
                  </button>
                  <button
                    type="button"
                    class="btn btn--tinted"
                    @click="
                      emit('download', {
                        app,
                        externalVersionID: vid,
                        displayVersion: metadataMap[vid]?.displayVersion,
                      })
                    "
                  >
                    <Download :size="14" />
                    {{ t('search.get') }}
                  </button>
                </div>
              </div>

              <div v-if="releaseNoteForVersion(vid, idx)" class="version-notes">
                <button
                  type="button"
                  class="version-notes__toggle"
                  :aria-expanded="Boolean(expandedNotes[vid])"
                  @click="toggleReleaseNote(vid)"
                >
                  <FileText :size="12" class="version-notes__icon" />
                  <span class="version-notes__label">
                    {{ expandedNotes[vid] ? t('detail.hideReleaseNotes') : t('detail.releaseNotes') }}
                  </span>
                  <ChevronDown
                    :size="13"
                    class="version-notes__chevron"
                    :class="{ 'is-open': expandedNotes[vid] }"
                  />
                  <span v-if="!expandedNotes[vid]" class="version-notes__preview">
                    {{ firstLinePreview(releaseNoteForVersion(vid, idx)!.notes) }}
                  </span>
                </button>
                <div v-if="expandedNotes[vid]" class="version-notes__body selectable">
                  {{ releaseNoteForVersion(vid, idx)!.notes }}
                </div>
              </div>
            </div>
          </div>

          <button
            v-if="remainingVersionCount > 0"
            type="button"
            class="btn btn--tinted btn--lg btn--block"
            @click="loadMoreVersions"
          >
            {{ t('detail.loadMoreVersions', { count: remainingVersionCount }) }}
          </button>
        </template>
      </div>
    </div>
  </div>
</template>
