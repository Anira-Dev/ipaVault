<script setup lang="ts">
import { computed, ref } from 'vue';
import { Download, X } from 'lucide-vue-next';
import { useI18n } from '../i18n';
import { PLATFORM_OPTIONS, type BatchDownloadItem, type Platform } from '../types';

const props = defineProps<{
  defaultPlatform: Platform;
}>();

const emit = defineEmits<{
  close: [];
  enqueue: [payload: { items: BatchDownloadItem[]; platform: Platform }];
}>();

const { t } = useI18n();
const backdropDown = ref(false);

const rawText = ref('');
const platform = ref<Platform>(props.defaultPlatform || 'iphone');

const parsedItems = computed<BatchDownloadItem[]>(() => {
  const result: BatchDownloadItem[] = [];
  for (const rawLine of rawText.value.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;

    const [idPart, extVer] = line.split('@').map((s) => s.trim());
    if (!idPart) continue;

    if (/^\d+$/.test(idPart)) {
      result.push({
        appId: Number(idPart),
        externalVersionID: extVer || undefined,
        platform: platform.value,
      });
    } else {
      result.push({
        bundleID: idPart,
        externalVersionID: extVer || undefined,
        platform: platform.value,
      });
    }
  }
  return result;
});

function handleEnqueue() {
  if (parsedItems.value.length === 0) return;
  emit('enqueue', { items: parsedItems.value, platform: platform.value });
  emit('close');
}
</script>

<template>
  <div
    class="sheet-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="batch-title"
    @mousedown="backdropDown = $event.target === $event.currentTarget"
    @click.self="backdropDown && emit('close')"
  >
    <div class="sheet">
      <div class="sheet__header glass">
        <h2 id="batch-title" class="sheet__title">{{ t('batch.title') }}</h2>
        <button type="button" class="icon-btn" :aria-label="t('signin.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="sheet__body">
        <p style="margin-top: 0; color: var(--label-2); font-size: var(--text-subhead)">
          {{ t('batch.hint') }}
        </p>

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

        <div class="field-group" style="margin-bottom: 6px">
          <textarea
            v-model="rawText"
            rows="7"
            class="field mono"
            style="padding: 10px 12px; resize: vertical; line-height: 1.5; min-height: 150px"
            :placeholder="t('batch.placeholder')"
            autofocus
          />
        </div>

        <div style="font-size: var(--text-footnote); color: var(--label-2)">
          {{ t('batch.parsedCount', { count: parsedItems.length }) }}
        </div>
      </div>

      <div class="sheet__footer">
        <button type="button" class="btn btn--plain" @click="emit('close')">
          {{ t('signin.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn--prominent btn--lg"
          :disabled="parsedItems.length === 0"
          @click="handleEnqueue"
        >
          <Download :size="15" />
          {{ t('batch.enqueueBtn') }}
        </button>
      </div>
    </div>
  </div>
</template>
