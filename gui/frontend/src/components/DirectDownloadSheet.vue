<script setup lang="ts">
import { ref } from 'vue';
import { Download, History, Loader2, X } from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import { PLATFORM_OPTIONS, type AppInfo, type Platform } from '../types';

const props = defineProps<{
  defaultPlatform: Platform;
}>();

const emit = defineEmits<{
  close: [];
  inspect: [payload: { app: AppInfo; platform: Platform }];
  download: [payload: { app: AppInfo; platform: Platform; externalVersionID?: string }];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const appIdText = ref('');
const bundleID = ref('');
const externalVersionID = ref('');
const platform = ref<Platform>(props.defaultPlatform || 'iphone');
const busy = ref(false);
const error = ref('');

function parseInputs(): { id: number; bundle: string } | null {
  const id = Number(appIdText.value.trim());
  const validId = Number.isFinite(id) && id > 0 ? Math.floor(id) : 0;
  const bundle = bundleID.value.trim();
  if (validId <= 0 && !bundle) {
    error.value = t('direct.missingId');
    return null;
  }
  error.value = '';
  return { id: validId, bundle };
}

async function resolveTarget(): Promise<AppInfo | null> {
  const parsed = parseInputs();
  if (!parsed) return null;

  busy.value = true;
  try {
    if (!wailsBridge.isNative()) {
      return {
        id: parsed.id,
        bundleID: parsed.bundle,
        name: parsed.bundle || `App #${parsed.id}`,
        version: '',
        price: 0,
      };
    }
    return await wailsBridge.lookupApp(parsed.id, parsed.bundle, platform.value);
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('search.unavailableTitle');
    return null;
  } finally {
    busy.value = false;
  }
}

async function handleInspect() {
  const app = await resolveTarget();
  if (!app) return;
  emit('inspect', { app, platform: platform.value });
  emit('close');
}

async function handleDownload() {
  const app = await resolveTarget();
  if (!app) return;
  emit('download', {
    app,
    platform: platform.value,
    externalVersionID: externalVersionID.value.trim() || undefined,
  });
  emit('close');
}
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="direct-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="direct-title" class="sheet__title">{{ t('direct.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('signin.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <p style="margin-top: 0; color: var(--label-2); font-size: var(--text-subhead)">
          {{ t('direct.hint') }}
        </p>

        <div class="field-group">
          <label for="direct-appid" class="field-label">{{ t('direct.appIdLabel') }}</label>
          <input
            id="direct-appid"
            v-model="appIdText"
            type="text"
            inputmode="numeric"
            class="field mono"
            placeholder="414478124"
            autofocus
            :disabled="busy"
          />
        </div>

        <div class="field-group">
          <label for="direct-bundle" class="field-label">{{ t('direct.bundleIdLabel') }}</label>
          <input
            id="direct-bundle"
            v-model="bundleID"
            type="text"
            class="field mono"
            placeholder="com.tencent.xin"
            :disabled="busy"
          />
        </div>

        <div class="field-group">
          <span class="field-label">{{ t('search.targetPlatform') }}</span>
          <div class="segmented" role="group">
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
        </div>

        <div class="field-group" style="margin-bottom: 0">
          <label for="direct-extver" class="field-label">{{ t('direct.extVerLabel') }}</label>
          <input
            id="direct-extver"
            v-model="externalVersionID"
            type="text"
            inputmode="numeric"
            class="field mono"
            placeholder="893607403"
            :disabled="busy"
          />
        </div>

        <p
          v-if="error"
          role="alert"
          style="color: var(--red-fill); font-size: var(--text-footnote); margin: 10px 0 0"
        >
          {{ error }}
        </p>
      </div>

      <div class="sheet__footer">
        <button type="button" class="btn btn--tinted btn--lg" :disabled="busy" @click="handleInspect">
          <Loader2 v-if="busy" :size="15" class="spin" />
          <History v-else :size="15" />
          {{ t('direct.inspectBtn') }}
        </button>
        <button type="button" class="btn btn--prominent btn--lg" :disabled="busy" @click="handleDownload">
          <Download :size="15" />
          {{ t('direct.downloadBtn') }}
        </button>
      </div>
    </div>
  </div>
</template>
