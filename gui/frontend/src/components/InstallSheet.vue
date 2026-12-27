<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { Check, RefreshCw, Smartphone, Tablet, X } from 'lucide-vue-next';
import { useI18n } from '../i18n';
import type { AppleDevice } from '../types';

const props = defineProps<{
  ipaPath: string;
  appName: string;
  devices: AppleDevice[];
  loadingDevices: boolean;
}>();

const emit = defineEmits<{
  close: [];
  refreshDevices: [];
  confirm: [payload: { udid: string; deviceName: string; blockUpdates: boolean }];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const selectedUdid = ref('');
const blockUpdates = ref(false);

const selectedDevice = computed(() =>
  props.devices.find((d) => d.udid === selectedUdid.value) || props.devices[0] || null,
);

onMounted(() => {
  if (props.devices.length > 0) {
    selectedUdid.value = props.devices[0].udid;
  } else {
    emit('refreshDevices');
  }
});

function handleConfirm() {
  const target = selectedDevice.value;
  if (!target) return;
  emit('confirm', {
    udid: target.udid,
    deviceName: target.name,
    blockUpdates: blockUpdates.value,
  });
}
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="install-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="install-title" class="sheet__title">{{ t('install.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('install.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <div class="list-section-header">{{ t('install.packageLabel') }}</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ appName }}</div>
              <div class="list-row__subtitle mono">{{ ipaPath }}</div>
            </div>
          </div>
        </div>

        <div style="display: flex; align-items: center; justify-content: space-between">
          <div class="list-section-header">{{ t('install.selectDevice') }}</div>
          <button
            type="button"
            class="btn btn--plain"
            :disabled="loadingDevices"
            @click="emit('refreshDevices')"
          >
            <RefreshCw :size="13" :class="{ spin: loadingDevices }" />
            {{ t('devices.refresh') }}
          </button>
        </div>

        <div v-if="devices.length === 0" class="list" style="padding: 16px; color: var(--label-2); font-size: var(--text-footnote)">
          {{ t('install.noDeviceHint') }}
        </div>

        <div v-else class="list">
          <button
            v-for="dev in devices"
            :key="dev.udid"
            type="button"
            class="list-row"
            style="cursor: pointer"
            @click="selectedUdid = dev.udid"
          >
            <Tablet v-if="dev.deviceClass === 'iPad'" :size="18" style="color: var(--accent-text); flex-shrink: 0" />
            <Smartphone v-else :size="18" style="color: var(--accent-text); flex-shrink: 0" />
            <div class="list-row__main">
              <div class="list-row__title">{{ dev.name }}</div>
              <div class="list-row__subtitle">
                {{ dev.deviceClass }} · {{ dev.deviceClass === 'iPad' ? 'iPadOS' : 'iOS' }} {{ dev.osVersion || '—' }} · {{ dev.connectionType || 'USB' }}
              </div>
            </div>
            <div class="list-row__trailing">
              <Check
                v-if="selectedDevice?.udid === dev.udid"
                :size="17"
                style="color: var(--accent-text)"
              />
            </div>
          </button>
        </div>

        <div class="list-section-header">App Store</div>
        <div class="list">
          <div class="list-row">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('install.blockUpdatesTitle') }}</div>
              <div class="list-row__subtitle">
                {{ blockUpdates ? t('install.blockUpdatesOnDesc') : t('install.blockUpdatesOffDesc') }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :aria-checked="blockUpdates"
                :aria-label="t('install.blockUpdatesTitle')"
                @click="blockUpdates = !blockUpdates"
              />
            </div>
          </div>
        </div>
      </div>

      <div class="sheet__footer">
        <button type="button" class="btn btn--plain" @click="emit('close')">
          {{ t('signin.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn--prominent btn--lg"
          :disabled="!selectedDevice"
          @click="handleConfirm"
        >
          {{ t('install.startBtn') }}
        </button>
      </div>
    </div>
  </div>
</template>
