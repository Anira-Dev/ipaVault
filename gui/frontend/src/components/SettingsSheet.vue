<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { ArrowDown, ArrowUp, Download, FolderOpen, Loader2, Plus, RefreshCw, RotateCcw, Trash2, Upload, X } from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import {
  DEFAULT_VERSION_SOURCES,
  PLATFORM_OPTIONS,
  formatBytes,
  type AppSettings,
  type BackupImportResult,
  type FileAssociationStatus,
  type GlassMode,
  type LanguagePreference,
  type Platform,
  type ProxyMode,
  type UpdateCheckResult,
  type UpdateProgress,
  type VersionSourceCheckResult,
  type VersionSourceConfig,
} from '../types';

const props = defineProps<{
  settings: AppSettings;
  keychainPassphrase: string;
  isNative: boolean;
  appVersion: string;
  updateInfo: UpdateCheckResult | null;
  updateProgress: UpdateProgress | null;
  checkingUpdate: boolean;
  applyingUpdate: boolean;
  updateError: string;
}>();

const emit = defineEmits<{
  close: [];
  updateSettings: [patch: Partial<AppSettings>];
  updateKeychainPassphrase: [value: string];
  backupRestored: [result: BackupImportResult];
  checkUpdates: [];
  applyUpdate: [];
  openReleasePage: [];
  notify: [message: string];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const versionSources = computed<VersionSourceConfig[]>(() =>
  props.settings.versionSources && props.settings.versionSources.length > 0
    ? props.settings.versionSources
    : DEFAULT_VERSION_SOURCES,
);

const checkResults = reactive<Record<string, VersionSourceCheckResult>>({});
const checkingAll = ref(false);
const exportingBackup = ref(false);
const importingBackup = ref(false);
const fileAssoc = ref<FileAssociationStatus>({ supported: false, associated: false });
const togglingFileAssoc = ref(false);
const showAddSource = ref(false);
const windowBackdropMode = ref<'solid' | 'translucent' | null>(null);
const restartingApp = ref(false);

onMounted(async () => {
  if (props.isNative) {
    try {
      fileAssoc.value = await wailsBridge.getIPAFileAssociation();
    } catch {
      fileAssoc.value = { supported: false, associated: false };
    }
    try {
      windowBackdropMode.value = await wailsBridge.getWindowBackdropMode();
    } catch {
      windowBackdropMode.value = null;
    }
  }
});

async function handleToggleFileAssoc() {
  if (!props.isNative || togglingFileAssoc.value) return;
  togglingFileAssoc.value = true;
  try {
    const next = !fileAssoc.value.associated;
    fileAssoc.value = await wailsBridge.setIPAFileAssociation(next);
    emit(
      'notify',
      fileAssoc.value.associated
        ? t('settings.ipaFileAssocEnabled')
        : t('settings.ipaFileAssocDisabled'),
    );
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : String(err));
  } finally {
    togglingFileAssoc.value = false;
  }
}
const newSourceName = ref('');
const newSourceUrl = ref('');

const proxyMode = computed<ProxyMode>(() => props.settings.proxyMode || 'direct');
const glassMode = computed<GlassMode>(() => props.settings.glassMode || 'solid');
const glassModeOptions: Array<{
  value: GlassMode;
  labelKey: 'settings.glassModeSolid' | 'settings.glassModeFrosted' | 'settings.glassModeLiquid';
}> = [
  { value: 'solid', labelKey: 'settings.glassModeSolid' },
  { value: 'frosted', labelKey: 'settings.glassModeFrosted' },
  { value: 'liquid', labelKey: 'settings.glassModeLiquid' },
];
const glassModeDesc = computed(() => {
  if (glassMode.value === 'frosted') return t('settings.glassModeFrostedDesc');
  if (glassMode.value === 'solid') return t('settings.glassModeSolidDesc');
  return t('settings.glassModeLiquidDesc');
});
const needsBackdropRestart = computed(() => {
  if (!props.isNative || windowBackdropMode.value === null) return false;
  return (glassMode.value === 'solid') !== (windowBackdropMode.value === 'solid');
});

function handleSelectGlassMode(mode: GlassMode) {
  emit('updateSettings', { glassMode: mode });
  if (
    props.isNative &&
    windowBackdropMode.value !== null &&
    (mode === 'solid') !== (windowBackdropMode.value === 'solid')
  ) {
    emit('notify', t('settings.restartRequiredToast'));
  }
}

async function handleRestartApp() {
  if (!props.isNative || restartingApp.value) return;
  restartingApp.value = true;
  try {
    await wailsBridge.restartApp();
  } catch (err) {
    restartingApp.value = false;
    emit('notify', err instanceof Error ? err.message : String(err));
  }
}
const proxyModeOptions: Array<{
  value: ProxyMode;
  labelKey: 'settings.proxyModeDirect' | 'settings.proxyModeSystem' | 'settings.proxyModeCustom';
}> = [
  { value: 'direct', labelKey: 'settings.proxyModeDirect' },
  { value: 'system', labelKey: 'settings.proxyModeSystem' },
  { value: 'custom', labelKey: 'settings.proxyModeCustom' },
];
const proxyModeDesc = computed(() => {
  if (proxyMode.value === 'system') return t('settings.proxyModeSystemDesc');
  if (proxyMode.value === 'custom') return t('settings.proxyModeCustomDesc');
  return t('settings.proxyModeDirectDesc');
});

const proxyInput = ref(props.settings.proxyUrl || '');
const testingProxy = ref(false);
const proxyTestResult = ref<{ ok: boolean; text: string } | null>(null);

watch(
  () => props.settings.proxyUrl,
  (next) => {
    proxyInput.value = next || '';
  },
);

function handleSelectProxyMode(mode: ProxyMode) {
  proxyTestResult.value = null;
  if (mode === 'custom') {
    const val = proxyInput.value.trim();
    if (val && /^(https?|socks5h?):\/\/.+/i.test(val)) {
      emit('updateSettings', { proxyMode: 'custom', proxyUrl: val });
    } else {
      emit('updateSettings', { proxyMode: 'custom' });
    }
    return;
  }
  emit('updateSettings', { proxyMode: mode });
}

function handleSaveProxy() {
  proxyTestResult.value = null;
  const val = proxyInput.value.trim();
  if (!val || !/^(https?|socks5h?):\/\/.+/i.test(val)) {
    proxyTestResult.value = {
      ok: false,
      text: t('settings.proxyTestFail', { error: 'http:// / https:// / socks5://' }),
    };
    return;
  }
  emit('updateSettings', { proxyMode: 'custom', proxyUrl: val });
  emit('notify', t('settings.proxySaved'));
}

async function handleTestProxy() {
  if (testingProxy.value) return;
  testingProxy.value = true;
  proxyTestResult.value = null;
  try {
    const ms = await wailsBridge.testProxy(proxyMode.value, proxyInput.value.trim());
    proxyTestResult.value = { ok: true, text: t('settings.proxyTestOk', { ms }) };
  } catch (err) {
    proxyTestResult.value = {
      ok: false,
      text: t('settings.proxyTestFail', {
        error: err instanceof Error ? err.message : String(err),
      }),
    };
  } finally {
    testingProxy.value = false;
  }
}

function commitSources(next: VersionSourceConfig[]) {
  emit('updateSettings', { versionSources: next });
}

function moveSource(index: number, delta: -1 | 1) {
  const target = index + delta;
  const list = [...versionSources.value];
  if (target < 0 || target >= list.length) return;
  const [item] = list.splice(index, 1);
  list.splice(target, 0, item);
  commitSources(list);
}

function toggleSource(id: string) {
  const list = versionSources.value.map((s) =>
    s.id === id ? { ...s, enabled: !s.enabled } : s,
  );
  commitSources(list);
}

function removeSource(id: string) {
  const list = versionSources.value.filter((s) => s.id !== id || s.type === 'apple');
  commitSources(list);
}

function resetSources() {
  for (const key of Object.keys(checkResults)) delete checkResults[key];
  commitSources(DEFAULT_VERSION_SOURCES.map((s) => ({ ...s })));
}

function handleAddSource() {
  const name = newSourceName.value.trim();
  const urlTemplate = newSourceUrl.value.trim();
  if (!name || !urlTemplate) return;
  const id = `custom-${Date.now().toString(36)}`;
  commitSources([
    ...versionSources.value,
    { id, name, type: 'custom', urlTemplate, enabled: true },
  ]);
  newSourceName.value = '';
  newSourceUrl.value = '';
  showAddSource.value = false;
}

async function handleCheckAllSources() {
  if (!props.isNative || checkingAll.value) return;
  checkingAll.value = true;
  try {
    await Promise.all(
      versionSources.value.map(async (src) => {
        checkResults[src.id] = await wailsBridge.checkVersionSource(src);
      }),
    );
  } finally {
    checkingAll.value = false;
  }
}

const languageOptions: Array<{ value: LanguagePreference; labelKey: 'settings.langAuto' | 'settings.langZh' | 'settings.langEn' }> = [
  { value: 'auto', labelKey: 'settings.langAuto' },
  { value: 'zh-CN', labelKey: 'settings.langZh' },
  { value: 'en', labelKey: 'settings.langEn' },
];

async function handlePickFolder() {
  const folder = await wailsBridge.pickDownloadFolder();
  if (folder) {
    emit('updateSettings', { downloadDir: folder });
  }
}

async function handleOpenFolder() {
  await wailsBridge.openDownloadsFolder();
}

async function handleExportBackup() {
  if (!props.isNative || exportingBackup.value) return;
  exportingBackup.value = true;
  try {
    const dest = await wailsBridge.exportBackup();
    if (dest) {
      emit('notify', t('settings.exportBackupSuccess', { path: dest }));
    }
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : t('downloads.failed'));
  } finally {
    exportingBackup.value = false;
  }
}

async function handleImportBackup() {
  if (!props.isNative || importingBackup.value) return;
  importingBackup.value = true;
  try {
    const res = await wailsBridge.importBackup();
    if (res.restored) {
      emit('backupRestored', res);
      emit('notify', t('settings.importBackupSuccess', { count: res.addedBookmarks }));
    }
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : t('downloads.failed'));
  } finally {
    importingBackup.value = false;
  }
}
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="settings-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="settings-title" class="sheet__title">{{ t('settings.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('settings.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <div class="list-section-header">{{ t('settings.languageSection') }}</div>
        <div class="list" style="padding: 12px 14px">
          <div class="segmented segmented--full" role="group" :aria-label="t('settings.languageSection')">
            <button
              v-for="opt in languageOptions"
              :key="opt.value"
              type="button"
              :aria-pressed="(settings.language || 'auto') === opt.value"
              @click="emit('updateSettings', { language: opt.value })"
            >
              {{ t(opt.labelKey) }}
            </button>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.glassSection') }}</div>
        <div class="list" style="padding: 12px 14px; display: flex; flex-direction: column; gap: 8px">
          <div class="segmented segmented--full" role="group" :aria-label="t('settings.glassSection')">
            <button
              v-for="opt in glassModeOptions"
              :key="opt.value"
              type="button"
              :aria-pressed="glassMode === opt.value"
              @click="handleSelectGlassMode(opt.value)"
            >
              {{ t(opt.labelKey) }}
            </button>
          </div>
          <div class="list-row__subtitle" style="margin: 0; line-height: 1.45">
            {{ glassModeDesc }}
          </div>
          <div
            v-if="needsBackdropRestart"
            role="status"
            style="
              display: flex;
              align-items: center;
              justify-content: space-between;
              gap: 12px;
              margin-top: 2px;
              padding: 10px 12px;
              border-radius: 10px;
              background: color-mix(in srgb, var(--accent) 10%, transparent);
              border: 1px solid color-mix(in srgb, var(--accent) 26%, transparent);
            "
          >
            <div class="list-row__subtitle" style="margin: 0; color: var(--label); line-height: 1.45">
              {{
                glassMode === 'solid'
                  ? t('settings.glassRestartToSolid')
                  : t('settings.glassRestartToTranslucent')
              }}
            </div>
            <button
              type="button"
              class="btn btn--prominent"
              style="flex-shrink: 0"
              :disabled="restartingApp"
              @click="handleRestartApp"
            >
              <Loader2 v-if="restartingApp" :size="14" class="spin" />
              <RotateCcw v-else :size="14" />
              {{ restartingApp ? t('settings.restartingBtn') : t('settings.restartNowBtn') }}
            </button>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.downloadsSection') }}</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.downloadFolder') }}</div>
              <div class="list-row__subtitle mono selectable">{{ settings.downloadDir }}</div>
            </div>
            <div class="list-row__trailing">
              <button
                v-if="isNative"
                type="button"
                class="btn btn--tinted"
                @click="handlePickFolder"
              >
                {{ t('settings.choose') }}
              </button>
              <button
                v-if="isNative"
                type="button"
                class="icon-btn"
                :aria-label="t('settings.openFolderAria')"
                @click="handleOpenFolder"
              >
                <FolderOpen :size="16" />
              </button>
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.autoPurchase') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.autoPurchaseDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.autoPurchase"
                :aria-label="t('settings.autoPurchase')"
                @click="emit('updateSettings', { autoPurchase: !settings.autoPurchase })"
              />
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.includeAccount') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.includeAccountDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.includeAccountInFilename"
                :aria-label="t('settings.includeAccount')"
                @click="
                  emit('updateSettings', {
                    includeAccountInFilename: !settings.includeAccountInFilename,
                  })
                "
              />
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.autoLoadVersions') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.autoLoadVersionsDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.autoLoadVersionMetadata"
                :aria-label="t('settings.autoLoadVersions')"
                @click="
                  emit('updateSettings', {
                    autoLoadVersionMetadata: !settings.autoLoadVersionMetadata,
                  })
                "
              />
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.maxConcurrent') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.maxConcurrentDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <div class="segmented" role="group" :aria-label="t('settings.maxConcurrent')">
                <button
                  v-for="n in [1, 2, 3, 4, 5]"
                  :key="n"
                  type="button"
                  :aria-pressed="(settings.maxConcurrentDownloads || 2) === n"
                  @click="emit('updateSettings', { maxConcurrentDownloads: n })"
                >
                  {{ n }}
                </button>
              </div>
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.stripOnDownload') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.stripOnDownloadDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.stripMetadataOnDownload"
                :aria-label="t('settings.stripOnDownload')"
                @click="
                  emit('updateSettings', {
                    stripMetadataOnDownload: !settings.stripMetadataOnDownload,
                  })
                "
              />
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.closeToTray') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.closeToTrayDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.closeToTray"
                :aria-label="t('settings.closeToTray')"
                @click="
                  emit('updateSettings', {
                    closeToTray: !settings.closeToTray,
                  })
                "
              />
            </div>
          </div>

          <div v-if="isNative && fileAssoc.supported" class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.ipaFileAssoc') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.ipaFileAssocDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :disabled="togglingFileAssoc"
                :aria-checked="fileAssoc.associated"
                :aria-label="t('settings.ipaFileAssoc')"
                @click="handleToggleFileAssoc"
              />
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.showLogs') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.showLogsDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="Boolean(settings.showLogs)"
                :aria-label="t('settings.showLogs')"
                @click="
                  emit('updateSettings', {
                    showLogs: !settings.showLogs,
                  })
                "
              />
            </div>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.networkSection') }}</div>
        <div class="list" style="margin-bottom: 14px">
          <div class="list-row" style="display: block">
            <div style="display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap">
              <div class="segmented" role="group" :aria-label="t('settings.networkSection')">
                <button
                  v-for="opt in proxyModeOptions"
                  :key="opt.value"
                  type="button"
                  :aria-pressed="proxyMode === opt.value"
                  @click="handleSelectProxyMode(opt.value)"
                >
                  {{ t(opt.labelKey) }}
                </button>
              </div>
              <button
                v-if="isNative"
                type="button"
                class="btn btn--tinted"
                :disabled="testingProxy"
                @click="handleTestProxy"
              >
                <Loader2 v-if="testingProxy" :size="13" class="spin" />
                {{ t('settings.proxyTest') }}
              </button>
            </div>

            <div
              style="
                margin-top: 8px;
                font-size: var(--text-caption);
                color: var(--label-2);
                line-height: 1.45;
              "
            >
              {{ proxyModeDesc }}
            </div>

            <div v-if="proxyMode === 'custom'" class="field-group" style="margin-top: 10px; margin-bottom: 0">
              <label for="proxy-url-input" class="field-label">
                {{ t('settings.proxyLabel') }}
              </label>
              <div style="display: flex; gap: 8px; align-items: center">
                <input
                  id="proxy-url-input"
                  v-model="proxyInput"
                  type="text"
                  class="field mono"
                  style="flex: 1"
                  :placeholder="t('settings.proxyPlaceholder')"
                  @keydown.enter.prevent="handleSaveProxy"
                />
                <button
                  type="button"
                  class="btn btn--prominent"
                  @click="handleSaveProxy"
                >
                  {{ t('settings.proxySave') }}
                </button>
              </div>
            </div>

            <div
              v-if="proxyTestResult"
              style="margin-top: 6px; font-size: var(--text-caption)"
              :style="{ color: proxyTestResult.ok ? 'var(--green)' : 'var(--red)' }"
            >
              {{ proxyTestResult.text }}
            </div>
          </div>
        </div>

        <div class="list-section-bar" style="margin-bottom: var(--space-1)">
          <div class="list-section-header">
            {{ t('settings.versionSourcesSection') }}
          </div>
          <div style="display: flex; gap: 6px; align-items: center">
            <button
              v-if="isNative"
              type="button"
              class="btn btn--plain"
              :disabled="checkingAll"
              @click="handleCheckAllSources"
            >
              <Loader2 v-if="checkingAll" :size="13" class="spin" />
              <RefreshCw v-else :size="13" />
              {{ t('settings.checkSources') }}
            </button>
            <button type="button" class="btn btn--plain" @click="resetSources">
              <RotateCcw :size="13" />
              {{ t('settings.resetSources') }}
            </button>
          </div>
        </div>
        <div
          style="
            margin: 0 var(--space-4) var(--space-2);
            font-size: var(--text-caption);
            color: var(--label-2);
            line-height: 1.45;
          "
        >
          {{ t('settings.versionSourcesDesc') }}
        </div>
        <div class="list" style="margin-bottom: 14px">
          <div v-for="(src, idx) in versionSources" :key="src.id" class="list-row">
            <div class="list-row__main">
              <div class="list-row__title" style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
                <span class="status-pill">{{ idx + 1 }}</span>
                <span>{{ src.name }}</span>
                <span v-if="src.type === 'apple'" class="tag-pill">Official</span>
              </div>
              <div class="list-row__subtitle mono" style="word-break: break-all">
                {{ src.type === 'apple' ? t('settings.versionSourceOfficial') : src.urlTemplate }}
              </div>
              <div
                v-if="checkResults[src.id]"
                style="font-size: var(--text-caption); margin-top: 3px"
                :style="{ color: checkResults[src.id].ok ? 'var(--green)' : 'var(--red)' }"
              >
                {{
                  checkResults[src.id].ok
                    ? t('settings.sourceCheckOk', {
                        count: checkResults[src.id].count,
                        ms: checkResults[src.id].durationMs,
                      })
                    : t('settings.sourceCheckFail', { error: checkResults[src.id].error || 'error' })
                }}
              </div>
            </div>
            <div class="list-row__trailing" style="gap: 4px">
              <button
                type="button"
                class="icon-btn"
                :disabled="idx === 0"
                :aria-label="t('settings.moveUp')"
                :title="t('settings.moveUp')"
                @click="moveSource(idx, -1)"
              >
                <ArrowUp :size="14" />
              </button>
              <button
                type="button"
                class="icon-btn"
                :disabled="idx === versionSources.length - 1"
                :aria-label="t('settings.moveDown')"
                :title="t('settings.moveDown')"
                @click="moveSource(idx, 1)"
              >
                <ArrowDown :size="14" />
              </button>
              <button
                v-if="src.type !== 'apple'"
                type="button"
                class="icon-btn"
                :aria-label="t('account.removeBtn')"
                @click="removeSource(src.id)"
              >
                <Trash2 :size="14" />
              </button>
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="src.enabled"
                :aria-label="src.name"
                @click="toggleSource(src.id)"
              />
            </div>
          </div>

          <div v-if="showAddSource" class="list-row" style="display: block">
            <div style="display: flex; flex-direction: column; gap: 8px">
              <input
                v-model="newSourceName"
                type="text"
                class="field"
                :placeholder="t('settings.sourceNamePlaceholder')"
              />
              <input
                v-model="newSourceUrl"
                type="url"
                class="field mono"
                :placeholder="t('settings.sourceUrlPlaceholder')"
              />
              <div style="display: flex; justify-content: flex-end; gap: 8px">
                <button type="button" class="btn btn--plain" @click="showAddSource = false">
                  {{ t('signin.cancel') }}
                </button>
                <button
                  type="button"
                  class="btn btn--prominent"
                  :disabled="!newSourceName.trim() || !newSourceUrl.trim()"
                  @click="handleAddSource"
                >
                  {{ t('settings.addSource') }}
                </button>
              </div>
            </div>
          </div>

          <button
            v-else
            type="button"
            class="kv-row kv-row--button"
            style="justify-content: center; color: var(--accent-text); font-weight: 500"
            @click="showAddSource = true"
          >
            <Plus :size="14" style="margin-right: 6px" />
            {{ t('settings.addSource') }}
          </button>
        </div>

        <div class="list-section-header">{{ t('settings.defaultPlatformSection') }}</div>
        <div class="list" style="padding: 12px 14px">
          <div class="segmented" role="group" :aria-label="t('settings.defaultPlatformSection')">
            <button
              v-for="opt in PLATFORM_OPTIONS"
              :key="opt.value"
              type="button"
              :aria-pressed="settings.defaultPlatform === opt.value"
              @click="emit('updateSettings', { defaultPlatform: opt.value as Platform })"
            >
              {{ opt.shortLabel }}
            </button>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.securitySection') }}</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.privacyMode') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.privacyModeDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.privacyMode"
                :aria-label="t('settings.privacyMode')"
                @click="emit('updateSettings', { privacyMode: !settings.privacyMode })"
              />
            </div>
          </div>

          <div class="list-row" style="display: block">
            <div class="field-group" style="margin-bottom: 0">
              <label for="keychain-pass" class="field-label">
                {{ t('settings.keychainLabel') }}
              </label>
              <input
                id="keychain-pass"
                type="password"
                class="field"
                :placeholder="t('settings.keychainPlaceholder')"
                :value="keychainPassphrase"
                @input="emit('updateKeychainPassphrase', ($event.target as HTMLInputElement).value)"
              />
            </div>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.backupSection') }}</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.exportBackup') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.exportBackupDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                class="btn btn--tinted"
                :disabled="!isNative || exportingBackup"
                @click="handleExportBackup"
              >
                <Loader2 v-if="exportingBackup" :size="14" class="spin" />
                <Download v-else :size="14" />
                {{ t('settings.exportBackupBtn') }}
              </button>
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.importBackup') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.importBackupDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                class="btn btn--tinted"
                :disabled="!isNative || importingBackup"
                @click="handleImportBackup"
              >
                <Loader2 v-if="importingBackup" :size="14" class="spin" />
                <Upload v-else :size="14" />
                {{ t('settings.importBackupBtn') }}
              </button>
            </div>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.updatesSection') }}</div>
        <div class="list" style="margin-bottom: 14px">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title" style="display: flex; align-items: center; gap: 8px">
                <span>ipaVault</span>
                <span class="status-pill">v{{ appVersion }}</span>
              </div>
              <div
                v-if="updateProgress && (applyingUpdate || updateProgress.stage === 'installing')"
                class="list-row__subtitle"
                style="color: var(--accent-text)"
              >
                {{
                  updateProgress.stage === 'installing'
                    ? t('settings.updateInstalling')
                    : t('settings.updateDownloadingPct', { pct: Math.round(updateProgress.progress) })
                }}
              </div>
              <div
                v-else-if="updateError"
                class="list-row__subtitle"
                style="color: var(--red-text)"
              >
                {{ t('settings.updateCheckFail', { error: updateError }) }}
              </div>
              <div
                v-else-if="updateInfo && updateInfo.hasUpdate"
                class="list-row__subtitle"
                style="color: var(--accent-text)"
              >
                {{ t('settings.updateAvailableTitle', { version: updateInfo.latestVersion }) }}
                <span v-if="updateInfo.assetSize"> · {{ formatBytes(updateInfo.assetSize) }}</span>
              </div>
              <div
                v-else-if="updateInfo && !updateInfo.hasUpdate"
                class="list-row__subtitle"
                style="color: var(--green-text)"
              >
                {{ t('settings.upToDate', { version: appVersion }) }}
              </div>
              <div v-else class="list-row__subtitle">
                {{ t('settings.currentVersion') }} · v{{ appVersion }}
              </div>
              <div
                v-if="updateProgress && applyingUpdate"
                class="progress-track"
                style="margin-top: 8px"
                aria-hidden="true"
              >
                <div
                  class="progress-fill"
                  :style="{ width: `${Math.min(100, Math.max(4, updateProgress.progress))}%` }"
                />
              </div>
            </div>
            <div class="list-row__trailing" style="gap: 6px">
              <button
                v-if="updateInfo && updateInfo.hasUpdate && updateInfo.canAutoUpdate"
                type="button"
                class="btn btn--prominent"
                :disabled="applyingUpdate"
                @click="emit('applyUpdate')"
              >
                <Loader2 v-if="applyingUpdate" :size="14" class="spin" />
                <Download v-else :size="14" />
                {{ t('settings.updateNowBtn') }}
              </button>
              <button
                v-else-if="updateInfo && updateInfo.hasUpdate && updateInfo.releaseUrl"
                type="button"
                class="btn btn--prominent"
                @click="emit('openReleasePage')"
              >
                {{ t('settings.updateDownloadBtn') }}
              </button>
              <button
                type="button"
                class="btn btn--tinted"
                :disabled="checkingUpdate || applyingUpdate"
                @click="emit('checkUpdates')"
              >
                <Loader2 v-if="checkingUpdate" :size="14" class="spin" />
                <RefreshCw v-else :size="14" />
                {{ checkingUpdate ? t('settings.checkingUpdates') : t('settings.checkUpdatesBtn') }}
              </button>
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.autoCheckUpdates') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.autoCheckUpdatesDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.autoCheckUpdates"
                :aria-label="t('settings.autoCheckUpdates')"
                @click="emit('updateSettings', { autoCheckUpdates: !settings.autoCheckUpdates })"
              />
            </div>
          </div>
        </div>

        <div class="list-section-header">{{ t('settings.runtimeSection') }}</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.engineMode') }}</div>
              <div class="list-row__subtitle">
                {{ isNative ? t('settings.engineNative') : t('settings.enginePreview') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <span class="status-pill">
                <span class="status-dot" :class="isNative ? 'status-dot--ok' : 'status-dot--warn'" />
                {{ isNative ? t('settings.nativeBadge') : t('settings.previewBadge') }}
              </span>
            </div>
          </div>

          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('settings.demoMode') }}</div>
              <div class="list-row__subtitle">
                {{ t('settings.demoModeDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="settings.demoMode"
                :aria-label="t('settings.demoMode')"
                @click="emit('updateSettings', { demoMode: !settings.demoMode })"
              />
            </div>
          </div>
        </div>
      </div>

      <div class="sheet__footer">
        <button type="button" class="btn btn--prominent btn--lg" @click="emit('close')">
          {{ t('settings.done') }}
        </button>
      </div>
    </div>
  </div>
</template>
