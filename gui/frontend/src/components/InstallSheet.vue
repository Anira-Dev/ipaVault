<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { Check, ExternalLink, RefreshCw, Smartphone, Tablet, Wifi, WifiOff, X } from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import { formatDeviceMetaLine, isDeviceOnline, maskEmailsInText, type AppleDevice } from '../types';

const props = defineProps<{
  ipaPath: string;
  appName: string;
  devices: AppleDevice[];
  loadingDevices: boolean;
  privacyMode: boolean;
  accountEmail?: string;
  hostPlatform?: string;
  initialDeviceUdid?: string;
}>();

const emit = defineEmits<{
  close: [];
  refreshDevices: [];
  openWirelessPairing: [];
  confirm: [payload: { udid: string; deviceName: string; blockUpdates: boolean }];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const selectedUdid = ref('');
const blockUpdates = ref(false);
const updatesAlreadyBlocked = ref(false);

const onlineDevices = computed(() => props.devices.filter((d) => isDeviceOnline(d)));

const selectedDevice = computed(() => {
  const picked = props.devices.find((d) => d.udid === selectedUdid.value);
  if (picked && isDeviceOnline(picked)) return picked;
  return onlineDevices.value[0] || null;
});

const displayedAppName = computed(() =>
  maskEmailsInText(
    props.appName,
    props.privacyMode,
    props.accountEmail ? [props.accountEmail] : undefined,
  ),
);

const displayedIpaPath = computed(() =>
  maskEmailsInText(
    props.ipaPath,
    props.privacyMode,
    props.accountEmail ? [props.accountEmail] : undefined,
  ),
);

async function checkPackageMetadata() {
  updatesAlreadyBlocked.value = false;
  if (!wailsBridge.isNative() || !props.ipaPath) return;
  try {
    const info = await wailsBridge.inspectLocalPackage(props.ipaPath);
    if (info.ext === '.ipa' && !info.hasStoreMetadata) {
      updatesAlreadyBlocked.value = true;
      blockUpdates.value = true;
    } else if (info.ext === '.ipa' && info.externalVersionID === '2000000000') {
      blockUpdates.value = true;
    }
  } catch {
    // Non-fatal: keep toggle editable if pre-check fails
  }
}

onMounted(() => {
  if (props.initialDeviceUdid) {
    selectedUdid.value = props.initialDeviceUdid;
  } else if (onlineDevices.value.length > 0) {
    selectedUdid.value = onlineDevices.value[0].udid;
  } else if (props.devices.length === 0) {
    emit('refreshDevices');
  }
  void checkPackageMetadata();
});

watch(
  () => props.devices,
  (next) => {
    if (!selectedDevice.value) {
      const firstOnline = next.find((d) => isDeviceOnline(d));
      if (firstOnline) selectedUdid.value = firstOnline.udid;
    }
  },
);

watch(() => props.ipaPath, () => {
  blockUpdates.value = false;
  void checkPackageMetadata();
});

async function openAppleDevicesStore() {
  try {
    await wailsBridge.openExternalURL('ms-windows-store://pdp/?productid=9NP83LWLPZ9K');
  } catch {
    await wailsBridge.openExternalURL('https://apps.microsoft.com/detail/9np83lwlpz9k');
  }
}

function handleConfirm() {
  const target = selectedDevice.value;
  if (!target) return;
  emit('confirm', {
    udid: target.udid,
    deviceName: target.name,
    blockUpdates: updatesAlreadyBlocked.value ? true : blockUpdates.value,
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
              <div class="list-row__title">{{ displayedAppName }}</div>
              <div class="list-row__subtitle mono">{{ displayedIpaPath }}</div>
            </div>
          </div>
        </div>

        <div class="list-section-bar">
          <div class="list-section-header">{{ t('install.selectDevice') }}</div>
          <div style="display: flex; align-items: center; gap: 6px">
            <button
              type="button"
              class="btn btn--plain"
              @click="emit('openWirelessPairing')"
            >
              <Wifi :size="13" />
              {{ t('devices.wirelessPairing') }}
            </button>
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
        </div>

        <div v-if="devices.length === 0" class="list" style="padding: 16px; color: var(--label-2); font-size: var(--text-footnote)">
          <div>{{ t('install.noDeviceHint') }}</div>
          <div style="display: flex; align-items: center; gap: 14px; flex-wrap: wrap; margin-top: 8px">
            <button
              type="button"
              class="btn btn--plain"
              style="padding-left: 0; padding-right: 0; min-height: 28px"
              @click="emit('openWirelessPairing')"
            >
              <Wifi :size="13" />
              {{ t('devices.wirelessPairing') }}
            </button>
            <button
              v-if="hostPlatform === 'windows'"
              type="button"
              class="btn btn--plain"
              style="padding-left: 0; padding-right: 0; min-height: 28px"
              :title="t('devices.downloadAppleDevicesTip')"
              @click="openAppleDevicesStore"
            >
              <ExternalLink :size="13" />
              {{ t('devices.downloadAppleDevices') }}
            </button>
          </div>
        </div>

        <div v-else class="list">
          <button
            v-for="dev in devices"
            :key="dev.udid"
            type="button"
            class="list-row"
            :class="{ 'list-row--offline': !isDeviceOnline(dev) }"
            :disabled="!isDeviceOnline(dev)"
            :style="{ cursor: isDeviceOnline(dev) ? 'pointer' : 'not-allowed' }"
            @click="isDeviceOnline(dev) && (selectedUdid = dev.udid)"
          >
            <Tablet
              v-if="dev.deviceClass === 'iPad'"
              :size="18"
              :style="{ color: isDeviceOnline(dev) ? 'var(--accent-text)' : 'var(--gray)', flexShrink: 0 }"
            />
            <Smartphone
              v-else
              :size="18"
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
                  {{ t('install.deviceOfflineHint') }}
                </template>
                <template v-else>
                  {{ formatDeviceMetaLine(dev) }}
                </template>
              </div>
            </div>
            <div class="list-row__trailing">
              <Check
                v-if="selectedDevice?.udid === dev.udid && isDeviceOnline(dev)"
                :size="17"
                style="color: var(--accent-text)"
              />
            </div>
          </button>
        </div>

        <div class="list-section-header">App Store</div>
        <div class="list">
          <div class="list-row" :class="{ 'list-row--locked': updatesAlreadyBlocked }">
            <div class="list-row__main">
              <div class="list-row__title">{{ t('install.blockUpdatesTitle') }}</div>
              <div class="list-row__subtitle">
                {{
                  updatesAlreadyBlocked
                    ? t('install.blockUpdatesLockedDesc')
                    : blockUpdates
                      ? t('install.blockUpdatesOnDesc')
                      : t('install.blockUpdatesOffDesc')
                }}
              </div>
            </div>
            <div class="list-row__trailing">
              <button
                type="button"
                role="switch"
                class="switch"
                :disabled="updatesAlreadyBlocked"
                :aria-checked="blockUpdates"
                :aria-label="t('install.blockUpdatesTitle')"
                @click="!updatesAlreadyBlocked && (blockUpdates = !blockUpdates)"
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
