<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  AlertCircle,
  CheckCircle2,
  Loader2,
  Radio,
  RefreshCw,
  ShieldCheck,
  Smartphone,
  Trash2,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import type { WirelessCandidate, WirelessPairEvent, WirelessPairState } from '../types';

const props = defineProps<{
  privacyMode: boolean;
}>();

const emit = defineEmits<{
  close: [];
  paired: [udid?: string];
  changed: [];
  notify: [message: string];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const candidates = ref<WirelessCandidate[]>([]);
const scanning = ref(false);
const scanError = ref('');
const isMacOS = ref(false);

// Active pairing session state
const activeSessionId = ref('');
const activeTargetId = ref('pairable-host');
const pendingStart = ref(false);
const pairEvent = ref<WirelessPairEvent | null>(null);
const pinInput = ref('');
const submittingPin = ref(false);
const pinInputRef = ref<HTMLInputElement | null>(null);

// 2-step destructive confirmation states
const confirmingRemoveUdid = ref('');
const confirmingResetAll = ref(false);
const busyAction = ref(false);

let unsubPairState: (() => void) | null = null;

const ACTIVE_STATES: ReadonlySet<WirelessPairState> = new Set([
  'connecting',
  'advertising',
  'display_pin',
  'awaiting_pin',
  'awaiting_trust',
  'verifying',
]);

const inPairingFlow = computed(() => Boolean(activeSessionId.value || pendingStart.value || pairEvent.value));
const currentState = computed<WirelessPairState | null>(() => pairEvent.value?.state ?? (pendingStart.value ? 'connecting' : null));
const isSessionActive = computed(() => Boolean(currentState.value && ACTIVE_STATES.has(currentState.value)));

const pinDigits = computed(() => {
  const raw = (pairEvent.value?.pin || '').replace(/\D+/g, '');
  if (!raw) return [];
  return raw.split('');
});

const pairedCount = computed(() => candidates.value.filter((c) => c.paired).length);

function handlePairEvent(evt: WirelessPairEvent) {
  if (!evt || !evt.state) return;

  // Adopt sessionId immediately if backend emits before StartWirelessPairing promise resolves
  if (pendingStart.value && !activeSessionId.value && evt.sessionId) {
    activeSessionId.value = evt.sessionId;
  }
  if (activeSessionId.value && evt.sessionId && evt.sessionId !== activeSessionId.value) {
    return;
  }

  pairEvent.value = evt;

  if (evt.state === 'awaiting_pin') {
    pinInput.value = '';
    void nextTick(() => pinInputRef.value?.focus());
  } else if (evt.state === 'paired') {
    pendingStart.value = false;
    emit('paired', evt.udid);
    void scanDevices();
  } else if (evt.state === 'failed' || evt.state === 'cancelled') {
    pendingStart.value = false;
  }
}

async function scanDevices() {
  if (scanning.value) return;
  scanning.value = true;
  scanError.value = '';
  try {
    candidates.value = await wailsBridge.scanWirelessDevices();
  } catch (err) {
    scanError.value = err instanceof Error ? err.message : String(err);
  } finally {
    scanning.value = false;
  }
}

async function startPairing(deviceID = 'pairable-host') {
  confirmingRemoveUdid.value = '';
  confirmingResetAll.value = false;
  activeTargetId.value = deviceID || 'pairable-host';
  activeSessionId.value = '';
  pinInput.value = '';
  pendingStart.value = true;
  pairEvent.value = {
    sessionId: '',
    deviceId: activeTargetId.value,
    state: 'connecting',
  };

  try {
    const sid = await wailsBridge.startWirelessPairing(activeTargetId.value);
    if (sid) {
      activeSessionId.value = sid;
    }
    pendingStart.value = false;
  } catch (err) {
    pendingStart.value = false;
    pairEvent.value = {
      sessionId: activeSessionId.value,
      deviceId: activeTargetId.value,
      state: 'failed',
      error: err instanceof Error ? err.message : String(err),
    };
  }
}

async function submitPin() {
  const cleaned = pinInput.value.replace(/\D+/g, '');
  if (!activeSessionId.value || cleaned.length < 4 || submittingPin.value) return;
  submittingPin.value = true;
  try {
    await wailsBridge.submitWirelessPairingPIN(activeSessionId.value, cleaned);
  } catch (err) {
    pairEvent.value = {
      sessionId: activeSessionId.value,
      deviceId: activeTargetId.value,
      state: 'failed',
      error: err instanceof Error ? err.message : String(err),
    };
  } finally {
    submittingPin.value = false;
  }
}

async function cancelActivePairing() {
  const sid = activeSessionId.value;
  pendingStart.value = false;
  if (sid && isSessionActive.value) {
    try {
      await wailsBridge.cancelWirelessPairing(sid);
    } catch {
      // Ignore cancel errors on already-finished sessions
    }
  }
  activeSessionId.value = '';
  pairEvent.value = null;
}

async function handleClose() {
  if (activeSessionId.value && isSessionActive.value) {
    try {
      await wailsBridge.cancelWirelessPairing(activeSessionId.value);
    } catch {
      // Ignore cancel errors on close
    }
  }
  emit('close');
}

async function handleRemovePairing(item: WirelessCandidate) {
  const udid = item.udid || item.id;
  if (!udid) return;
  if (confirmingRemoveUdid.value !== udid) {
    confirmingRemoveUdid.value = udid;
    confirmingResetAll.value = false;
    return;
  }
  busyAction.value = true;
  try {
    await wailsBridge.removeWirelessPairing(udid);
    confirmingRemoveUdid.value = '';
    emit('notify', t('devices.pairingRemoved', { name: item.name }));
    emit('changed');
    await scanDevices();
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : String(err));
  } finally {
    busyAction.value = false;
  }
}

async function handleResetAll() {
  if (!confirmingResetAll.value) {
    confirmingResetAll.value = true;
    confirmingRemoveUdid.value = '';
    return;
  }
  busyAction.value = true;
  try {
    await wailsBridge.resetWirelessPairings();
    confirmingResetAll.value = false;
    emit('notify', t('wireless.resetDone'));
    emit('changed');
    await scanDevices();
  } catch (err) {
    emit('notify', err instanceof Error ? err.message : String(err));
  } finally {
    busyAction.value = false;
  }
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    void handleClose();
  }
}

onMounted(() => {
  // Subscribe BEFORE any pairing action so zero early events (advertising / display_pin) are missed
  unsubPairState = wailsBridge.onWirelessPairState(handlePairEvent);
  window.addEventListener('keydown', handleKeydown);
  void wailsBridge
    .getSystemInfo()
    .then((info) => {
      isMacOS.value = info?.platform === 'darwin';
    })
    .catch(() => {});
  void scanDevices();
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown);
  if (unsubPairState) {
    unsubPairState();
    unsubPairState = null;
  }
  if (activeSessionId.value && isSessionActive.value) {
    void wailsBridge.cancelWirelessPairing(activeSessionId.value);
  }
});

watch(pinInput, (val) => {
  const digits = val.replace(/\D+/g, '').slice(0, 6);
  if (digits !== val) pinInput.value = digits;
});
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="wireless-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && handleClose()"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="wireless-title" class="sheet__title">{{ t('wireless.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('wireless.close')" @click="handleClose">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <!-- ACTIVE PAIRING FLOW -->
        <div v-if="inPairingFlow" class="wireless-stage">
          <!-- connecting -->
          <template v-if="currentState === 'connecting'">
            <div class="wireless-hero-icon">
              <Loader2 :size="28" class="spin" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.connectingTitle') }}</h3>
            <p class="wireless-stage__desc">{{ pairEvent?.message || t('wireless.connectingDesc') }}</p>
          </template>

          <!-- advertising (iOS 27+ main path) -->
          <template v-else-if="currentState === 'advertising'">
            <div class="wireless-beacon" aria-hidden="true">
              <Radio :size="26" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.advertisingTitle') }}</h3>

            <div v-if="pairEvent?.hostName" class="wireless-host-box">
              <span class="wireless-host-box__label">{{ t('wireless.hostNameLabel') }}</span>
              <span class="wireless-host-box__name selectable mono">{{ pairEvent.hostName }}</span>
            </div>

            <ol class="wireless-steps">
              <li>
                <span class="wireless-step-num">1</span>
                <span>{{ t('wireless.advertisingStep1') }}</span>
              </li>
              <li>
                <span class="wireless-step-num">2</span>
                <span>{{ t('wireless.advertisingStep2') }}</span>
              </li>
              <li>
                <span class="wireless-step-num">3</span>
                <span>{{ t('wireless.advertisingStep3') }}</span>
              </li>
            </ol>
          </template>

          <!-- display_pin (iOS 27+ zero-delay 6-digit PIN) -->
          <template v-else-if="currentState === 'display_pin'">
            <div class="wireless-hero-icon wireless-hero-icon--accent">
              <ShieldCheck :size="28" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.displayPinTitle') }}</h3>
            <p class="wireless-stage__desc">{{ t('wireless.displayPinDesc') }}</p>

            <div class="wireless-pin-grid" role="status" aria-live="assertive">
              <template v-for="(digit, idx) in pinDigits" :key="idx">
                <span v-if="idx === 3" class="wireless-pin-sep" aria-hidden="true">·</span>
                <span class="wireless-pin-digit">{{ digit }}</span>
              </template>
            </div>
          </template>

          <!-- awaiting_pin (legacy iOS 17-26 / tvOS compatibility) -->
          <template v-else-if="currentState === 'awaiting_pin'">
            <div class="wireless-hero-icon wireless-hero-icon--accent">
              <Smartphone :size="28" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.awaitingPinTitle') }}</h3>
            <p class="wireless-stage__desc">{{ pairEvent?.message || t('wireless.awaitingPinDesc') }}</p>

            <form class="wireless-pin-form" @submit.prevent="submitPin">
              <input
                ref="pinInputRef"
                v-model="pinInput"
                type="text"
                inputmode="numeric"
                autocomplete="one-time-code"
                maxlength="6"
                class="field wireless-pin-input mono"
                :placeholder="t('wireless.pinPlaceholder')"
              />
              <button
                type="submit"
                class="btn btn--prominent btn--lg"
                :disabled="pinInput.length < 4 || submittingPin"
              >
                <Loader2 v-if="submittingPin" :size="15" class="spin" />
                {{ t('wireless.submitPin') }}
              </button>
            </form>
          </template>

          <!-- awaiting_trust (legacy compatibility) -->
          <template v-else-if="currentState === 'awaiting_trust'">
            <div class="wireless-beacon" aria-hidden="true">
              <Smartphone :size="26" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.awaitingTrustTitle') }}</h3>
            <p class="wireless-stage__desc">{{ pairEvent?.message || t('wireless.awaitingTrustDesc') }}</p>
          </template>

          <!-- verifying -->
          <template v-else-if="currentState === 'verifying'">
            <div class="wireless-hero-icon">
              <Loader2 :size="28" class="spin" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.verifyingTitle') }}</h3>
            <p class="wireless-stage__desc">{{ pairEvent?.message || t('wireless.verifyingDesc') }}</p>
          </template>

          <!-- paired -->
          <template v-else-if="currentState === 'paired'">
            <div class="wireless-hero-icon wireless-hero-icon--ok">
              <CheckCircle2 :size="30" />
            </div>
            <h3 class="wireless-stage__title">{{ t('wireless.pairedTitle') }}</h3>
            <p class="wireless-stage__desc">{{ t('wireless.pairedDesc') }}</p>
            <div v-if="!props.privacyMode && pairEvent?.udid" class="status-pill mono" style="margin-top: 6px">
              {{ pairEvent.udid }}
            </div>
          </template>

          <!-- failed / cancelled -->
          <template v-else>
            <div class="wireless-hero-icon wireless-hero-icon--err">
              <AlertCircle :size="28" />
            </div>
            <h3 class="wireless-stage__title">
              {{ currentState === 'cancelled' ? t('wireless.cancelledTitle') : t('wireless.failedTitle') }}
            </h3>
            <p v-if="pairEvent?.error || pairEvent?.message" class="wireless-stage__desc wireless-stage__desc--err">
              {{ pairEvent?.error || pairEvent?.message }}
            </p>
            <div style="display: flex; gap: 10px; margin-top: 14px">
              <button type="button" class="btn btn--prominent" @click="startPairing(activeTargetId)">
                {{ t('wireless.retryBtn') }}
              </button>
              <button type="button" class="btn btn--tinted" @click="cancelActivePairing">
                {{ t('wireless.backBtn') }}
              </button>
            </div>
          </template>
        </div>

        <!-- OVERVIEW & DEVICE LIST -->
        <template v-else>
          <p class="wireless-intro">{{ t('wireless.intro') }}</p>
          <div
            v-if="isMacOS"
            class="banner"
            role="note"
            style="
              margin: 0 0 12px;
              padding: 10px 12px;
              border-radius: 10px;
              background: rgba(255, 149, 0, 0.12);
              border: 0.5px solid rgba(255, 149, 0, 0.32);
              color: var(--orange-text);
              font-size: var(--text-footnote);
              line-height: 1.45;
            "
          >
            {{ t('wireless.macosExperimental') }}
          </div>

          <!-- Fast Path: Pair New Device (iOS 27+ Pairable-Host Broadcast) -->
          <div class="list">
            <div class="list-row">
              <Wifi :size="20" style="color: var(--accent-text); flex-shrink: 0" />
              <div class="list-row__main">
                <div class="list-row__title">{{ t('wireless.pairNewTitle') }}</div>
                <div class="list-row__subtitle">{{ t('wireless.pairNewDesc') }}</div>
              </div>
              <div class="list-row__trailing">
                <button type="button" class="btn btn--prominent" @click="startPairing('pairable-host')">
                  {{ t('wireless.pairNewBtn') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Discovered & Saved Wireless Devices -->
          <div class="list-section-bar">
            <div class="list-section-header">{{ t('wireless.discoveredSection') }}</div>
            <button type="button" class="btn btn--plain" :disabled="scanning" @click="scanDevices">
              <RefreshCw :size="13" :class="{ spin: scanning }" />
              {{ t('wireless.scanBtn') }}
            </button>
          </div>

          <div v-if="scanning && candidates.length === 0" class="list wireless-empty-card">
            <Loader2 :size="16" class="spin" style="color: var(--accent-text)" />
            <span>{{ t('wireless.scanning') }}</span>
          </div>

          <div v-else-if="scanError && candidates.length === 0" class="list wireless-empty-card" style="color: var(--red-text)">
            <AlertCircle :size="16" />
            <span>{{ scanError }}</span>
          </div>

          <div v-else-if="candidates.length === 0" class="list wireless-empty-card">
            <span>{{ t('wireless.noCandidates') }}</span>
          </div>

          <div v-else class="list">
            <div
              v-for="item in candidates"
              :key="item.udid || item.id"
              class="list-row"
              :class="{ 'list-row--offline': item.paired && !item.online }"
            >
              <WifiOff v-if="item.paired && !item.online" :size="18" style="color: var(--gray); flex-shrink: 0" />
              <Wifi v-else :size="18" style="color: var(--accent-text); flex-shrink: 0" />
              <div class="list-row__main">
                <div class="list-row__title" style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                  <span>{{ item.name }}</span>
                  <span class="status-pill">
                    <span
                      class="status-dot"
                      :class="item.paired ? (item.online ? 'status-dot--ok' : 'status-dot--offline') : ''"
                    />
                    {{
                      item.paired
                        ? item.online
                          ? t('wireless.pairedOnline')
                          : t('wireless.pairedOffline')
                        : t('wireless.unpaired')
                    }}
                  </span>
                </div>
                <div class="list-row__subtitle">
                  <span v-if="item.osVersion">iOS {{ item.osVersion }}</span>
                  <span v-if="!props.privacyMode && item.udid" class="mono">
                    <template v-if="item.osVersion"> · </template>{{ item.udid }}
                  </span>
                </div>
              </div>
              <div class="list-row__trailing" style="gap: 6px">
                <button
                  v-if="!item.paired"
                  type="button"
                  class="btn btn--tinted"
                  @click="startPairing(item.id)"
                >
                  {{ t('wireless.pairBtn') }}
                </button>
                <button
                  v-else
                  type="button"
                  class="btn"
                  :class="confirmingRemoveUdid === (item.udid || item.id) ? 'btn--destructive' : 'btn--plain'"
                  :disabled="busyAction"
                  @click="handleRemovePairing(item)"
                >
                  <Trash2 :size="13" />
                  {{
                    confirmingRemoveUdid === (item.udid || item.id)
                      ? t('devices.confirmRemovePairing')
                      : t('devices.removePairing')
                  }}
                </button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <div class="sheet__footer" style="justify-content: space-between">
        <div>
          <button
            v-if="!inPairingFlow && pairedCount > 0"
            type="button"
            class="btn"
            :class="confirmingResetAll ? 'btn--destructive' : 'btn--plain'"
            :style="!confirmingResetAll ? { color: 'var(--red-text)' } : undefined"
            :disabled="busyAction"
            @click="handleResetAll"
          >
            {{ confirmingResetAll ? t('wireless.confirmResetAll') : t('wireless.resetAll') }}
          </button>
        </div>

        <div style="display: flex; align-items: center; gap: 8px">
          <button
            v-if="inPairingFlow && isSessionActive"
            type="button"
            class="btn btn--tinted"
            @click="cancelActivePairing"
          >
            {{ t('wireless.cancelBtn') }}
          </button>
          <button
            v-else-if="currentState === 'paired'"
            type="button"
            class="btn btn--prominent btn--lg"
            @click="handleClose"
          >
            {{ t('wireless.doneBtn') }}
          </button>
          <button v-else type="button" class="btn btn--plain" @click="handleClose">
            {{ t('wireless.doneBtn') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
