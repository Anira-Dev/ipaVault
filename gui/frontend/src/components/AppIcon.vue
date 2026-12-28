<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { wailsBridge } from '../bridge';

const props = withDefaults(
  defineProps<{
    name: string;
    artworkUrl?: string;
    size?: number;
    macIcon?: boolean;
  }>(),
  {
    artworkUrl: '',
    size: 52,
    macIcon: false,
  },
);

const failed = ref(false);
const useDirectFallback = ref(false);

watch(
  () => props.artworkUrl,
  () => {
    failed.value = false;
    useDirectFallback.value = false;
  },
);

function isAllowedArtworkUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw);
    const host = parsed.hostname.toLowerCase();
    return parsed.protocol === 'https:' && (host === 'mzstatic.com' || host.endsWith('.mzstatic.com'));
  } catch {
    return false;
  }
}

const resolvedSrc = computed(() => {
  const url = props.artworkUrl;
  if (!url) return '';
  if (!useDirectFallback.value && wailsBridge.isNative() && isAllowedArtworkUrl(url)) {
    return `/_icon?u=${encodeURIComponent(url)}`;
  }
  return url;
});

const hasImage = computed(() => Boolean(resolvedSrc.value) && !failed.value);
const initial = computed(() => (props.name.trim()[0] || '?').toUpperCase());
const fontSize = computed(() => `${Math.round(props.size * 0.42)}px`);

function handleError() {
  if (!useDirectFallback.value && resolvedSrc.value.startsWith('/_icon')) {
    useDirectFallback.value = true;
    return;
  }
  failed.value = true;
}
</script>

<template>
  <div
    class="app-icon"
    :class="{ 'app-icon--image': hasImage }"
    :style="{ width: `${size}px`, height: `${size}px`, fontSize }"
    aria-hidden="true"
  >
    <img
      v-if="hasImage"
      :src="resolvedSrc"
      alt=""
      loading="lazy"
      @error="handleError"
    />
    <span v-else>{{ initial }}</span>
  </div>
</template>
