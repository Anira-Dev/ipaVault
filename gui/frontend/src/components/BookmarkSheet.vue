<script setup lang="ts">
import { computed, ref } from 'vue';
import { Bookmark, Check, X } from 'lucide-vue-next';
import { useI18n } from '../i18n';
import {
  PLATFORM_OPTIONS,
  joinBookmarkTags,
  parseBookmarkTags,
  type Platform,
  type VersionBookmark,
} from '../types';

const props = defineProps<{
  initial?: Partial<VersionBookmark> | null;
}>();

const emit = defineEmits<{
  close: [];
  save: [bookmark: VersionBookmark];
}>();

const { t, locale } = useI18n();
const backdropDown = ref(false);

const appName = ref(props.initial?.appName ?? '');
const bundleID = ref(props.initial?.bundleID ?? '');
const appIdText = ref(props.initial?.appId ? String(props.initial.appId) : '');
const platform = ref<Platform>(props.initial?.platform ?? 'iphone');
const displayVersion = ref(props.initial?.displayVersion ?? '');
const externalVersionID = ref(props.initial?.externalVersionID ?? '');
const tag = ref(props.initial?.tag ?? (locale.value === 'zh-CN' ? '养老版' : 'Classic'));
const note = ref(props.initial?.note ?? '');

const presetTags = locale.value === 'zh-CN'
  ? ['养老版', '纯净图标', '无广告', '体积小', '经典版']
  : ['Classic', 'Clean Icon', 'No Ads', 'Lightweight', 'Stable'];

const selectedTags = computed(() => parseBookmarkTags(tag.value));

function togglePresetTag(preset: string) {
  const current = parseBookmarkTags(tag.value);
  if (current.includes(preset)) {
    tag.value = joinBookmarkTags(current.filter((tItem) => tItem !== preset));
  } else {
    tag.value = joinBookmarkTags([...current, preset]);
  }
}

function handleSubmit() {
  if (!appName.value.trim() && !bundleID.value.trim()) return;
  const parsedId = Number(appIdText.value.trim());
  const normalizedTag = joinBookmarkTags(parseBookmarkTags(tag.value));
  emit('save', {
    id: props.initial?.id ?? '',
    appId: Number.isFinite(parsedId) ? parsedId : 0,
    bundleID: bundleID.value.trim(),
    appName: appName.value.trim() || bundleID.value.trim(),
    developer: props.initial?.developer,
    artworkUrl: props.initial?.artworkUrl,
    platform: platform.value,
    externalVersionID: externalVersionID.value.trim() || undefined,
    displayVersion: displayVersion.value.trim() || 'latest',
    sizeBytes: props.initial?.sizeBytes,
    tag: normalizedTag || undefined,
    note: note.value.trim() || undefined,
    createdAt: props.initial?.createdAt ?? '',
  });
}
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="bookmark-sheet-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="bookmark-sheet-title" class="sheet__title">
          {{ initial?.id ? t('bookmarks.sheetEditTitle') : t('bookmarks.sheetAddTitle') }}
        </h2>
        <button type="button" class="icon-btn" :aria-label="t('signin.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <form id="bookmark-form" @submit.prevent="handleSubmit">
          <div class="field-group">
            <label for="bm-name" class="field-label">{{ t('bookmarks.appName') }}</label>
            <input id="bm-name" v-model="appName" type="text" class="field" required />
          </div>

          <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 12px">
            <div class="field-group">
              <label for="bm-bundle" class="field-label">{{ t('bookmarks.bundleId') }}</label>
              <input id="bm-bundle" v-model="bundleID" type="text" class="field mono" />
            </div>
            <div class="field-group">
              <label for="bm-appid" class="field-label">{{ t('bookmarks.appId') }}</label>
              <input id="bm-appid" v-model="appIdText" type="text" inputmode="numeric" class="field mono" />
            </div>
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

          <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 12px">
            <div class="field-group">
              <label for="bm-ver" class="field-label">{{ t('bookmarks.version') }}</label>
              <input id="bm-ver" v-model="displayVersion" type="text" class="field" placeholder="7.65.0" />
            </div>
            <div class="field-group">
              <label for="bm-extver" class="field-label">{{ t('bookmarks.externalVersionId') }}</label>
              <input id="bm-extver" v-model="externalVersionID" type="text" class="field mono" />
            </div>
          </div>

          <div class="field-group">
            <label for="bm-tag" class="field-label">{{ t('bookmarks.tag') }}</label>
            <input id="bm-tag" v-model="tag" type="text" class="field" />
            <div class="quick-chips" style="justify-content: flex-start; margin-top: 6px">
              <button
                v-for="preset in presetTags"
                :key="preset"
                type="button"
                class="chip"
                :class="{ 'chip--selected': selectedTags.includes(preset) }"
                :aria-pressed="selectedTags.includes(preset)"
                @click="togglePresetTag(preset)"
              >
                <Check v-if="selectedTags.includes(preset)" :size="12" style="margin-right: 3px; vertical-align: -1px" />
                {{ preset }}
              </button>
            </div>
          </div>

          <div class="field-group" style="margin-bottom: 0">
            <label for="bm-note" class="field-label">{{ t('bookmarks.note') }}</label>
            <input id="bm-note" v-model="note" type="text" class="field" />
          </div>
        </form>
      </div>

      <div class="sheet__footer">
        <button type="button" class="btn btn--plain" @click="emit('close')">
          {{ t('signin.cancel') }}
        </button>
        <button type="submit" form="bookmark-form" class="btn btn--prominent btn--lg">
          <Bookmark :size="15" />
          {{ t('bookmarks.saveBtn') }}
        </button>
      </div>
    </div>
  </div>
</template>
