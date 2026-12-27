<script setup lang="ts">
import { ref } from 'vue';
import { FolderOpen, X } from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import {
  PLATFORM_OPTIONS,
  type AppSettings,
  type LanguagePreference,
  type Platform,
} from '../types';

defineProps<{
  settings: AppSettings;
  keychainPassphrase: string;
  isNative: boolean;
}>();

const emit = defineEmits<{
  close: [];
  updateSettings: [patch: Partial<AppSettings>];
  updateKeychainPassphrase: [value: string];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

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
          <div class="segmented" role="group" :aria-label="t('settings.languageSection')">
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
