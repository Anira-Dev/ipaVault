<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import {
  AlertCircle,
  Bookmark,
  CheckCircle2,
  Clock,
  Copy,
  Download,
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
let activeRunToken = 0;
let activeRequestId = '';
let unsubVersionMeta = () => {};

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

async function resolveVisibleMetadata(ids: string[], token: number) {
  if (!props.autoLoadVersions || props.demoMode || !wailsBridge.isNative()) return;
  // When viewing a third-party source directly (not Apple official), preloaded metadata is already complete.
  if (versionSourceName.value && versionSourceName.value !== 'Apple App Store') return;

  // Resolve any row that has not yet been enriched by Apple (including rows that only have
  // fast third-party displayVersion/date/size so their real per-version IPA icon streams in!).
  // Each batch cancels any previous in-flight Go batch cleanly, so re-include all unresolved IDs.
  const pending = ids.filter((id) => !metadataMap[id]?.fromApple && !failedAppleMeta[id]);
  if (pending.length === 0) return;

  for (const key of Object.keys(loadingMeta)) {
    delete loadingMeta[key];
  }
  for (const key of Object.keys(failedAppleMeta)) {
    delete failedAppleMeta[key];
  }

  const reqId = `vm-${token}-${Date.now()}`;
  activeRequestId = reqId;
  for (const vid of pending) {
    if (!metadataMap[vid]) {
      loadingMeta[vid] = true;
    }
  }

  try {
    const cached = await wailsBridge.resolveVersionMetadataBatch(
      reqId,
      props.app,
      pending,
      props.platform,
    );
    if (token !== activeRunToken) return;
    for (const [vid, meta] of Object.entries(cached)) {
      metadataMap[vid] = meta;
      loadingMeta[vid] = false;
    }
  } catch {
    for (const vid of pending) {
      loadingMeta[vid] = false;
    }
  }
}

function loadMoreVersions() {
  visibleCount.value += 20;
  const token = activeRunToken;
  void resolveVisibleMetadata(visibleVersionIds.value, token);
}

function localizedPrice(app: AppInfo): string {
  const raw = formatPrice(app);
  return raw === 'Free' ? t('search.free') : raw;
}

async function loadVersions() {
  activeRunToken++;
  activeRequestId = '';
  const token = activeRunToken;
  void wailsBridge.cancelVersionMetadataResolution();
  loadingVersions.value = true;
  versionsError.value = '';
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
  if (metadataMap[versionId] || loadingMeta[versionId]) return;
  loadingMeta[versionId] = true;
  try {
    const meta = await wailsBridge.getVersionMetadata(props.app, versionId, props.platform);
    metadataMap[versionId] = meta;
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : t('detail.noVersions'));
  } finally {
    loadingMeta[versionId] = false;
  }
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
  void loadVersions();
});
onBeforeUnmount(() => {
  activeRunToken++;
  activeRequestId = '';
  unsubVersionMeta();
  void wailsBridge.cancelVersionMetadataResolution();
});
watch(
  () => [props.app.id, props.app.bundleID, props.platform],
  () => {
    selectedSourceId.value = 'auto';
    void loadVersions();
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

        <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap">
          <div class="list-section-header" style="padding-bottom: 6px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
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
              :aria-label="t('detail.sourceSelectAria')"
              :disabled="loadingVersions"
              style="
                height: 28px;
                padding: 0 8px;
                border-radius: 8px;
                border: 1px solid var(--sep);
                background: var(--bg-2);
                color: var(--label-1);
                font-size: var(--text-caption-1);
                outline: none;
              "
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
          <div
            v-if="showAssetsCarIconHint"
            style="
              display: flex;
              align-items: flex-start;
              gap: 6px;
              margin: 2px 4px 10px;
              color: var(--label-2);
              font-size: var(--text-caption-1);
              line-height: 1.45;
            "
          >
            <Info :size="13" style="flex-shrink: 0; margin-top: 2px; color: var(--label-3)" />
            <span>{{ t('detail.assetsCarIconHint') }}</span>
          </div>

          <div class="list">
            <div v-for="(vid, idx) in visibleVersionIds" :key="vid" class="list-row">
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
                    {{ formatDate(metadataMap[vid].releaseDate) }} ·
                    <span class="mono">{{ vid }}</span>
                  </template>
                  <template v-else>
                    {{ t('detail.externalVersionId') }} · <span class="mono">{{ vid }}</span>
                  </template>
                  <span v-if="bookmarkForVersion(vid)?.note"> · {{ bookmarkForVersion(vid)?.note }}</span>
                </div>
              </div>
              <div class="list-row__trailing">
                <button
                  v-if="!metadataMap[vid] && !loadingMeta[vid]"
                  type="button"
                  class="btn btn--plain"
                  @click="inspectVersion(vid)"
                >
                  <Info :size="14" />
                  {{ t('detail.infoBtn') }}
                </button>
                <CheckCircle2 v-else-if="metadataMap[vid]" :size="14" style="color: var(--green)" aria-hidden="true" />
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
