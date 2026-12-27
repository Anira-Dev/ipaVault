<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { Check, KeyRound, Loader2, Pencil, Plus, ShieldCheck, Trash2, X } from 'lucide-vue-next';
import { wailsBridge } from '../bridge';
import { useI18n } from '../i18n';
import { formatCountryRegion, maskEmail, type AccountInfo, type AccountProfile } from '../types';

const props = defineProps<{
  account: AccountInfo | null;
  demoMode: boolean;
  keychainPassphrase: string;
  privacyMode: boolean;
}>();

const emit = defineEmits<{
  close: [];
  signedIn: [account: AccountInfo];
  switched: [account: AccountInfo | null];
  signedOut: [];
}>();

const { t, locale } = useI18n();
const backdropDown = ref(false);

const profiles = ref<AccountProfile[]>([]);
const loadingProfiles = ref(false);
const mode = ref<'list' | 'add'>('list');

// Inline profile label editing
const editingProfileId = ref<string | null>(null);
const editingLabel = ref('');

function startEditLabel(profile: AccountProfile) {
  editingProfileId.value = profile.id;
  editingLabel.value = profile.label || '';
  error.value = '';
}

function cancelEditLabel() {
  editingProfileId.value = null;
  editingLabel.value = '';
}

async function saveEditLabel(profile: AccountProfile) {
  if (busy.value) return;
  const nextLabel = editingLabel.value.trim();
  if (props.demoMode || !wailsBridge.isNative()) {
    profiles.value = profiles.value.map((p) =>
      p.id === profile.id ? { ...p, label: nextLabel } : p,
    );
    cancelEditLabel();
    return;
  }
  busy.value = true;
  error.value = '';
  try {
    profiles.value = await wailsBridge.updateAccountProfileLabel(profile.id, nextLabel);
    cancelEditLabel();
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('signin.authFailed');
  } finally {
    busy.value = false;
  }
}

// Add / Login form state
const label = ref('');
const email = ref('');
const password = ref('');
const authCode = ref('');
const pendingProfileId = ref('');
const needs2FA = ref(false);
const busy = ref(false);
const error = ref('');

async function loadProfiles() {
  if (props.demoMode || !wailsBridge.isNative()) {
    profiles.value = props.account
      ? [
          {
            id: 'default',
            label: 'Demo',
            email: props.account.email,
            name: props.account.name,
            country: props.account.country || 'US',
            active: true,
          },
        ]
      : [];
    mode.value = profiles.value.length > 0 ? 'list' : 'add';
    return;
  }

  loadingProfiles.value = true;
  try {
    profiles.value = await wailsBridge.listAccountProfiles();
    mode.value = profiles.value.length > 0 ? 'list' : 'add';
  } finally {
    loadingProfiles.value = false;
  }
}

function startAddAccount() {
  mode.value = 'add';
  label.value = '';
  email.value = '';
  password.value = '';
  authCode.value = '';
  pendingProfileId.value = '';
  needs2FA.value = false;
  error.value = '';
}

async function handleSwitch(profile: AccountProfile) {
  if (profile.active || busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const acc = await wailsBridge.switchAccountProfile(profile.id);
    profiles.value = await wailsBridge.listAccountProfiles();
    emit('switched', acc);
    emit('close');
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('signin.authFailed');
  } finally {
    busy.value = false;
  }
}

async function handleDelete(profile: AccountProfile) {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    if (!props.demoMode && wailsBridge.isNative()) {
      profiles.value = await wailsBridge.deleteAccountProfile(profile.id);
      const nextAcc = await wailsBridge.getAccountInfo();
      if (nextAcc) {
        emit('switched', nextAcc);
      } else {
        emit('signedOut');
      }
      if (profiles.value.length === 0) {
        mode.value = 'add';
      }
    } else {
      profiles.value = [];
      emit('signedOut');
      emit('close');
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('signin.authFailed');
  } finally {
    busy.value = false;
  }
}

async function handleSubmit() {
  if (!email.value.trim() || !password.value) {
    error.value = t('signin.missingCreds');
    return;
  }

  busy.value = true;
  error.value = '';

  try {
    if (props.demoMode || !wailsBridge.isNative()) {
      const trimmed = email.value.trim();
      emit('signedIn', { name: trimmed.split('@')[0] || 'Demo User', email: trimmed });
      emit('close');
      return;
    }

    const res = await wailsBridge.addAccountProfile({
      profileId: pendingProfileId.value || undefined,
      label: label.value.trim() || undefined,
      email: email.value.trim(),
      password: password.value,
      authCode: needs2FA.value ? authCode.value.trim() : undefined,
      keychainPassphrase: props.keychainPassphrase || undefined,
    });

    if (res.profileId) {
      pendingProfileId.value = res.profileId;
    }

    if (res.requires2FA) {
      needs2FA.value = true;
      return;
    }

    if (res.success && res.account) {
      emit('signedIn', res.account);
      emit('close');
    } else {
      error.value = res.error || t('signin.authFailed');
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('signin.authFailed');
  } finally {
    busy.value = false;
  }
}

onMounted(loadProfiles);
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="signin-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="signin-title" class="sheet__title">
          {{
            mode === 'list'
              ? t('signin.accountTitle')
              : needs2FA
                ? t('signin.twoFactorTitle')
                : t('signin.title')
          }}
        </h2>
        <button type="button" class="icon-btn" :aria-label="t('signin.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <div v-if="loadingProfiles" style="padding: 24px; text-align: center">
          <Loader2 :size="20" class="spin" style="color: var(--accent-text)" />
        </div>

        <template v-else-if="mode === 'list'">
          <div class="list-section-bar">
            <div class="list-section-header">
              {{ t('account.savedAccounts') }}
            </div>
            <button type="button" class="btn btn--tinted" :disabled="busy" @click="startAddAccount">
              <Plus :size="14" />
              {{ t('account.addAccount') }}
            </button>
          </div>

          <div class="list">
            <div v-for="profile in profiles" :key="profile.id" class="list-row">
              <div class="list-row__main">
                <div class="list-row__title" style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
                  <span>
                    {{
                      privacyMode
                        ? formatCountryRegion(profile.country, locale)
                        : profile.name || profile.email
                    }}
                  </span>
                  <span v-if="profile.label && editingProfileId !== profile.id" class="tag-pill">
                    {{ profile.label }}
                  </span>
                  <span v-else-if="!privacyMode && profile.country && editingProfileId !== profile.id" class="status-pill">
                    {{ profile.country }}
                  </span>
                  <span v-if="profile.active" class="status-pill">
                    <Check :size="11" style="color: var(--green)" />
                    {{ t('account.activeBadge') }}
                  </span>
                </div>
                <div v-if="editingProfileId === profile.id" style="display: flex; align-items: center; gap: 6px; margin-top: 6px">
                  <input
                    v-model="editingLabel"
                    type="text"
                    class="field"
                    style="min-height: 30px; padding: 4px 10px; font-size: var(--text-footnote); flex: 1"
                    :placeholder="t('account.labelPlaceholder')"
                    :disabled="busy"
                    autofocus
                    @keydown.enter.prevent="saveEditLabel(profile)"
                    @keydown.escape.stop="cancelEditLabel"
                  />
                  <button
                    type="button"
                    class="btn btn--prominent"
                    style="min-height: 30px; padding: 0 10px"
                    :disabled="busy"
                    :aria-label="t('account.saveLabel')"
                    @click="saveEditLabel(profile)"
                  >
                    <Check :size="13" />
                  </button>
                  <button
                    type="button"
                    class="icon-btn"
                    :disabled="busy"
                    :aria-label="t('signin.cancel')"
                    @click="cancelEditLabel"
                  >
                    <X :size="14" />
                  </button>
                </div>
                <div v-else class="list-row__subtitle">
                  {{ privacyMode ? maskEmail(profile.email) : profile.email }}
                </div>
              </div>
              <div v-if="editingProfileId !== profile.id" class="list-row__trailing">
                <button
                  v-if="!profile.active"
                  type="button"
                  class="btn btn--tinted"
                  :disabled="busy"
                  @click="handleSwitch(profile)"
                >
                  {{ t('account.switchBtn') }}
                </button>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="t('account.editLabel')"
                  :title="t('account.editLabel')"
                  :disabled="busy"
                  @click="startEditLabel(profile)"
                >
                  <Pencil :size="14" />
                </button>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="t('account.removeBtn')"
                  :title="t('account.removeBtn')"
                  :disabled="busy"
                  @click="handleDelete(profile)"
                >
                  <Trash2 :size="14" />
                </button>
              </div>
            </div>
          </div>

          <p
            v-if="error"
            role="alert"
            style="color: var(--red-fill); font-size: var(--text-footnote); margin-top: 0"
          >
            {{ error }}
          </p>
        </template>

        <form v-else id="signin-form" @submit.prevent="handleSubmit">
          <p style="margin-top: 0; color: var(--label-2); font-size: var(--text-subhead)">
            {{ needs2FA ? t('signin.twoFactorHint') : t('signin.credentialsHint') }}
          </p>

          <template v-if="!needs2FA">
            <div class="field-group">
              <label for="apple-label" class="field-label">{{ t('account.labelField') }}</label>
              <input
                id="apple-label"
                v-model="label"
                type="text"
                class="field"
                :placeholder="t('account.labelPlaceholder')"
                :disabled="busy"
              />
            </div>

            <div class="field-group">
              <label for="apple-id" class="field-label">{{ t('signin.appleIdLabel') }}</label>
              <input
                id="apple-id"
                v-model="email"
                type="text"
                class="field"
                :placeholder="t('signin.appleIdPlaceholder')"
                autocomplete="username"
                autofocus
                :disabled="busy"
              />
            </div>

            <div class="field-group">
              <label for="apple-password" class="field-label">{{ t('signin.passwordLabel') }}</label>
              <input
                id="apple-password"
                v-model="password"
                type="password"
                class="field"
                :placeholder="t('signin.passwordPlaceholder')"
                autocomplete="current-password"
                :disabled="busy"
              />
            </div>
          </template>

          <div v-else class="field-group">
            <label for="apple-2fa" class="field-label">{{ t('signin.codeLabel') }}</label>
            <input
              id="apple-2fa"
              v-model="authCode"
              type="text"
              inputmode="numeric"
              class="field mono"
              placeholder="123456"
              autofocus
              :disabled="busy"
            />
          </div>

          <p
            v-if="error"
            role="alert"
            style="color: var(--red-fill); font-size: var(--text-footnote); margin: 8px 0 0"
          >
            {{ error }}
          </p>
        </form>
      </div>

      <div v-if="mode === 'add'" class="sheet__footer">
        <button
          v-if="profiles.length > 0"
          type="button"
          class="btn btn--plain"
          :disabled="busy"
          @click="mode = 'list'"
        >
          {{ t('account.backToList') }}
        </button>
        <button v-else type="button" class="btn btn--plain" :disabled="busy" @click="emit('close')">
          {{ t('signin.cancel') }}
        </button>
        <button
          type="submit"
          form="signin-form"
          class="btn btn--prominent btn--lg"
          :disabled="busy"
        >
          <Loader2 v-if="busy" :size="16" class="spin" />
          <ShieldCheck v-else-if="needs2FA" :size="16" />
          <KeyRound v-else :size="16" />
          {{ needs2FA ? t('signin.verifyCode') : t('signin.submit') }}
        </button>
      </div>
    </div>
  </div>
</template>
