<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  FolderOpen,
  FolderTree,
  History,
  Loader2,
  Search,
  Smartphone,
  X,
} from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import AppIcon from './AppIcon.vue';
import { formatBytes, maskEmailsInText, type PackageDetail } from '../types';

const props = defineProps<{
  filePath: string;
  privacyMode: boolean;
}>();

const emit = defineEmits<{
  close: [];
  install: [payload: { ipaPath: string; appName: string }];
  viewApp: [payload: { appId?: number; bundleID?: string; platform?: string }];
  updated: [];
  notify: [message: string];
}>();

const { t, locale } = useI18n();
const backdropDown = ref(false);

const loading = ref(true);
const stripping = ref(false);
const confirmingStrip = ref(false);
const error = ref('');
const detail = ref<PackageDetail | null>(null);
const showContents = ref(false);
const entrySearch = ref('');

async function loadPackage() {
  loading.value = true;
  confirmingStrip.value = false;
  error.value = '';
  detail.value = null;
  showContents.value = false;
  entrySearch.value = '';

  try {
    detail.value = await wailsBridge.inspectLocalPackage(props.filePath);
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('pkg.loadFailed');
  } finally {
    loading.value = false;
  }
}

const displayVersion = computed(() => {
  if (!detail.value) return '';
  const shortVer = (detail.value.bundleVersion || detail.value.storeVersion || '').trim();
  const buildVer = (detail.value.buildNumber || '').trim();
  if (/^\d+$/.test(shortVer) && /^\d+(\.\d+)+$/.test(buildVer)) {
    return buildVer;
  }
  return shortVer || buildVer;
});

const displayedAppleID = computed(() => {
  if (!detail.value) return '';
  return props.privacyMode
    ? detail.value.appleIdMasked || detail.value.appleId || ''
    : detail.value.appleId || detail.value.appleIdMasked || '';
});

const supportedDevicesText = computed(() => {
  const list = detail.value?.supportedDevices;
  if (!list || list.length === 0) return '';
  return list.join(t('pkg.andJoiner'));
});

const filteredEntries = computed(() => {
  const list = detail.value?.entries || [];
  const q = entrySearch.value.trim().toLowerCase();
  if (!q) return list;
  return list.filter((e) => e.path.toLowerCase().includes(q));
});

function formatDateTime(iso?: string): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString(locale.value === 'zh-CN' ? 'zh-CN' : undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

async function copyValue(label: string, value?: string) {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    emit('notify', t('detail.copied', { label }));
  } catch {
    emit('notify', t('detail.copyFailed', { label }));
  }
}

const isUpdatesBlocked = computed(() => {
  if (!detail.value || detail.value.ext !== '.ipa') return false;
  return !detail.value.hasStoreMetadata || detail.value.externalVersionID === '2000000000';
});

async function handleStripUpdates() {
  if (!detail.value || stripping.value || isUpdatesBlocked.value) return;
  stripping.value = true;
  try {
    detail.value = await wailsBridge.stripLocalPackageMetadata(detail.value.path);
    confirmingStrip.value = false;
    emit('updated');
    emit('notify', t('pkg.stripUpdatesSuccess'));
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : t('downloads.failed'));
  } finally {
    stripping.value = false;
  }
}

onMounted(loadPackage);
watch(() => props.filePath, loadPackage);
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="pkg-inspector-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet sheet--detail">
      <div class="sheet__header glass">
        <h2 id="pkg-inspector-title" class="sheet__title">{{ t('pkg.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('pkg.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <div v-if="loading" class="list" style="padding: 32px; text-align: center">
          <Loader2 :size="22" class="spin" style="color: var(--accent-text)" />
          <div style="font-size: var(--text-footnote); color: var(--label-2); margin-top: 10px">
            {{ t('pkg.loading') }}
          </div>
        </div>

        <div
          v-else-if="error || !detail"
          class="list"
          style="padding: 24px; color: var(--label-2); font-size: var(--text-subhead)"
        >
          {{ error || t('pkg.loadFailed') }}
        </div>

        <template v-else>
          <!-- Summary Card -->
          <div class="list" style="padding: 16px; margin-bottom: 18px">
            <div style="display: flex; align-items: center; gap: 14px">
              <AppIcon
                :name="detail.appName"
                :artwork-url="detail.artworkUrl"
                :size="64"
                :mac-icon="detail.ext === '.pkg' || detail.platform === 'macos'"
              />
              <div style="min-width: 0; flex: 1">
                <h3 style="margin: 0; font-size: var(--text-title-2); font-weight: 700">
                  {{ maskEmailsInText(detail.appName, privacyMode) }}
                </h3>
                <div style="color: var(--label-2); font-size: var(--text-subhead); margin-top: 2px">
                  <span v-if="displayVersion">v{{ displayVersion }}</span>
                  <span v-if="displayVersion && detail.sizeBytes"> · </span>
                  <span>{{ formatBytes(detail.sizeBytes) }}</span>
                  <span v-if="detail.artistName"> · {{ detail.artistName }}</span>
                </div>
                <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 8px">
                  <span
                    style="
                      display: inline-flex;
                      align-items: center;
                      gap: 4px;
                      color: var(--green-text);
                      font-size: var(--text-footnote);
                      font-weight: 600;
                    "
                  >
                    <CheckCircle2 :size="14" />
                    {{ t('downloads.completed') }}
                  </span>
                  <span v-if="detail.clientLabel" class="status-pill">{{ detail.clientLabel }}</span>
                  <span class="status-pill mono">{{ detail.ext.toUpperCase().slice(1) }}</span>
                </div>
              </div>
            </div>

            <div style="display: flex; gap: 8px; flex-wrap: wrap; margin-top: 14px">
              <button
                v-if="detail.ext === '.ipa'"
                type="button"
                class="btn btn--prominent"
                style="flex: 1"
                @click="emit('install', { ipaPath: detail.path, appName: detail.appName })"
              >
                <Smartphone :size="15" />
                {{ t('downloads.installToDevice') }}
              </button>
              <button
                v-if="detail.appId || detail.bundleID"
                type="button"
                class="btn btn--tinted"
                style="flex: 1"
                @click="
                  emit('viewApp', {
                    appId: detail.appId,
                    bundleID: detail.bundleID,
                    platform: detail.platform,
                  })
                "
              >
                <History :size="15" />
                {{ t('pkg.viewAppDetail') }}
              </button>
              <button
                type="button"
                class="btn btn--tinted"
                @click="wailsBridge.revealFile(detail.path)"
              >
                <FolderOpen :size="15" />
                {{ t('downloads.showInFolder') }}
              </button>
            </div>
          </div>

          <!-- Section 1: Package Info -->
          <div class="list-section-header">{{ t('pkg.infoSection') }}</div>
          <div class="list" style="margin-bottom: 18px">
            <div v-if="detail.clientLabel" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.client') }}</span>
              <span class="kv-row__value">{{ detail.clientLabel }}</span>
            </div>
            <div class="kv-row">
              <span class="kv-row__label">{{ t('pkg.modifiedAt') }}</span>
              <span class="kv-row__value">{{ formatDateTime(detail.modifiedAt) }}</span>
            </div>
            <div class="kv-row">
              <span class="kv-row__label">{{ t('pkg.size') }}</span>
              <span class="kv-row__value">{{ formatBytes(detail.sizeBytes) }}</span>
            </div>
            <div v-if="detail.storeVersion" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.storeVersion') }}</span>
              <span class="kv-row__value mono">{{ detail.storeVersion }}</span>
            </div>
            <div v-if="detail.bundleVersion" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.bundleVersion') }}</span>
              <span class="kv-row__value mono">{{ detail.bundleVersion }}</span>
            </div>
            <div v-if="detail.buildNumber" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.buildNumber') }}</span>
              <span class="kv-row__value mono">{{ detail.buildNumber }}</span>
            </div>
            <div v-if="detail.bundleID" class="kv-row">
              <span class="kv-row__label">{{ t('detail.bundleId') }}</span>
              <span class="kv-row__value kv-row__value--copy">
                <span class="mono selectable">{{ detail.bundleID }}</span>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="t('detail.copyBundleId')"
                  @click="copyValue('Bundle ID', detail.bundleID)"
                >
                  <Copy :size="13" />
                </button>
              </span>
            </div>
            <div v-if="detail.externalVersionID" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.externalVersionId') }}</span>
              <span class="kv-row__value kv-row__value--copy">
                <span class="mono selectable">{{ detail.externalVersionID }}</span>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="t('pkg.externalVersionId')"
                  @click="copyValue(t('pkg.externalVersionId'), detail.externalVersionID)"
                >
                  <Copy :size="13" />
                </button>
              </span>
            </div>
            <div v-if="detail.appId" class="kv-row">
              <span class="kv-row__label">{{ t('detail.appId') }}</span>
              <span class="kv-row__value kv-row__value--copy">
                <span class="mono selectable">{{ detail.appId }}</span>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="t('detail.copyAppId')"
                  @click="copyValue('App ID', String(detail.appId))"
                >
                  <Copy :size="13" />
                </button>
              </span>
            </div>
            <div v-if="displayedAppleID" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.appleId') }}</span>
              <span class="kv-row__value mono selectable">{{ displayedAppleID }}</span>
            </div>
            <div v-if="detail.purchaseDate" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.purchaseDate') }}</span>
              <span class="kv-row__value">{{ formatDateTime(detail.purchaseDate) }}</span>
            </div>
          </div>

          <!-- Section 2: Build & Compatibility -->
          <div class="list-section-header">{{ t('pkg.buildSection') }}</div>
          <div class="list" style="margin-bottom: 18px">
            <div v-if="supportedDevicesText" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.supportedDevices') }}</span>
              <span class="kv-row__value">{{ supportedDevicesText }}</span>
            </div>
            <div v-if="detail.minimumOSVersion" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.minOS') }}</span>
              <span class="kv-row__value">{{ detail.minimumOSVersion }}</span>
            </div>
            <div v-if="detail.sdkName" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.sdk') }}</span>
              <span class="kv-row__value mono">{{ detail.sdkName }}</span>
            </div>
            <div v-if="detail.xcodeVersion" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.xcode') }}</span>
              <span class="kv-row__value mono">{{ detail.xcodeVersion }}</span>
            </div>
            <div v-if="detail.ext === '.ipa'" class="kv-row">
              <span class="kv-row__label">{{ t('pkg.encryption') }}</span>
              <span class="kv-row__value">
                {{ detail.hasFairPlaySinf ? t('pkg.encryptedFairPlay') : t('pkg.unencrypted') }}
              </span>
            </div>
            <div
              v-if="detail.ext === '.ipa'"
              class="kv-row"
              style="flex-direction: column; align-items: stretch; gap: 8px"
            >
              <div style="display: flex; align-items: center; justify-content: space-between; gap: 16px">
                <span class="kv-row__label">{{ t('pkg.storeUpdates') }}</span>
                <span class="kv-row__value kv-row__value--copy" style="gap: 10px; flex-wrap: wrap; justify-content: flex-end">
                  <span>
                    {{ isUpdatesBlocked ? t('pkg.storeUpdatesNo') : t('pkg.storeUpdatesYes') }}
                  </span>
                  <button
                    v-if="!isUpdatesBlocked && !confirmingStrip"
                    type="button"
                    class="btn btn--tinted"
                    style="min-height: 28px; padding: 4px 12px; font-size: var(--text-caption)"
                    :disabled="stripping"
                    @click="confirmingStrip = true"
                  >
                    {{ t('pkg.stripUpdatesBtn') }}
                  </button>
                </span>
              </div>

              <div
                v-if="!isUpdatesBlocked"
                style="font-size: var(--text-caption); color: var(--label-2); line-height: 1.45"
              >
                {{ t('pkg.stripUpdatesWarning') }}
              </div>

              <div
                v-if="!isUpdatesBlocked && confirmingStrip"
                style="
                  display: flex;
                  align-items: center;
                  justify-content: space-between;
                  gap: 10px;
                  flex-wrap: wrap;
                  padding: 8px 12px;
                  border-radius: var(--radius-sm);
                  background: var(--fill-2);
                  border: 0.5px solid var(--separator);
                "
              >
                <span style="font-size: var(--text-caption); font-weight: 500; color: var(--label)">
                  {{ t('pkg.stripUpdatesConfirmPrompt') }}
                </span>
                <div style="display: flex; gap: 8px; flex-shrink: 0">
                  <button
                    type="button"
                    class="btn btn--plain"
                    style="min-height: 28px; padding: 4px 10px; font-size: var(--text-caption)"
                    :disabled="stripping"
                    @click="confirmingStrip = false"
                  >
                    {{ t('signin.cancel') }}
                  </button>
                  <button
                    type="button"
                    class="btn btn--destructive"
                    style="min-height: 28px; padding: 4px 12px; font-size: var(--text-caption)"
                    :disabled="stripping"
                    @click="handleStripUpdates"
                  >
                    <Loader2 v-if="stripping" :size="12" class="spin" />
                    {{ stripping ? t('pkg.strippingUpdates') : t('pkg.stripUpdatesConfirmBtn') }}
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- Section 3: Browse Package Contents -->
          <div class="list">
            <button
              type="button"
              class="kv-row kv-row--button"
              :aria-expanded="showContents"
              @click="showContents = !showContents"
            >
              <span class="kv-row__label" style="display: inline-flex; align-items: center; gap: 8px">
                <FolderTree :size="16" style="color: var(--accent-text)" />
                {{ t('pkg.browseContents') }}
              </span>
              <span class="kv-row__value" style="display: inline-flex; align-items: center; gap: 6px">
                <span class="status-pill">{{ t('pkg.entriesCount', { count: detail.entryCount }) }}</span>
                <ChevronDown v-if="showContents" :size="16" />
                <ChevronRight v-else :size="16" />
              </span>
            </button>

            <div v-if="showContents" class="pkg-entries">
              <div class="pkg-entries__search">
                <Search :size="14" style="color: var(--label-3); flex-shrink: 0" />
                <input
                  v-model="entrySearch"
                  type="search"
                  :placeholder="t('pkg.searchEntries')"
                  style="
                    flex: 1;
                    border: none;
                    outline: none;
                    background: transparent;
                    color: var(--label);
                    font-size: var(--text-footnote);
                  "
                />
              </div>

              <div v-if="detail.entryCount > (detail.entries?.length || 0)" class="pkg-entries__note">
                {{ t('pkg.entriesTruncated', { count: detail.entryCount }) }}
              </div>

              <div class="pkg-entries__list">
                <div v-for="entry in filteredEntries" :key="entry.path" class="pkg-entries__item">
                  <span class="mono pkg-entries__path" :title="entry.path">{{ entry.path }}</span>
                  <span v-if="!entry.isDir" class="mono pkg-entries__size">
                    {{ formatBytes(entry.sizeBytes) || '0 B' }}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>
