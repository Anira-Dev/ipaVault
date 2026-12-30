<script setup lang="ts">
import { onMounted, ref } from 'vue';

const pillMapUrl = ref('');
const panelMapUrl = ref('');

/**
 * Generates a smooth convex-bezel optical normal map (R = dX, G = dY) for SVG feDisplacementMap.
 * Center stays neutral (128, 128) so text/icons inside controls never distort;
 * only the perimeter rim refracts scrolling background content like a curved glass lens.
 */
function buildBezelDisplacementMap(
  width: number,
  height: number,
  cornerRadius: number,
  bezelPx: number,
): string {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) return '';

  const img = ctx.createImageData(width, height);
  const data = img.data;
  const halfW = width * 0.5;
  const halfH = height * 0.5;
  const innerHalfW = Math.max(1, halfW - cornerRadius);
  const innerHalfH = Math.max(1, halfH - cornerRadius);

  for (let y = 0; y < height; y++) {
    const py = y + 0.5 - halfH;
    const ay = Math.abs(py);
    for (let x = 0; x < width; x++) {
      const px = x + 0.5 - halfW;
      const ax = Math.abs(px);

      // Signed distance to rounded-rectangle perimeter (negative inside)
      const qx = ax - innerHalfW;
      const qy = ay - innerHalfH;
      const ox = Math.max(qx, 0);
      const oy = Math.max(qy, 0);
      const outsideDist = Math.hypot(ox, oy);
      const insideDist = Math.min(Math.max(qx, qy), 0);
      const sdf = outsideDist + insideDist - cornerRadius;
      const distFromEdge = -sdf; // >= 0 inside shape

      let r = 128;
      let g = 128;

      if (distFromEdge >= 0 && distFromEdge < bezelPx) {
        // Outward unit normal toward nearest edge/corner
        let nx = 0;
        let ny = 0;
        if (qx > 0 && qy > 0) {
          const len = Math.hypot(qx, qy) || 1;
          nx = (px >= 0 ? 1 : -1) * (qx / len);
          ny = (py >= 0 ? 1 : -1) * (qy / len);
        } else if (qx > qy) {
          nx = px >= 0 ? 1 : -1;
        } else {
          ny = py >= 0 ? 1 : -1;
        }

        // Smooth C1 convex bezel slope (Snell-inspired refraction profile)
        const u = 1 - distFromEdge / bezelPx; // 0 at flat interior -> 1 at outer rim
        const mag = Math.pow(u, 2.15) * Math.sin(u * Math.PI * 0.5);

        // Refract sample inward across the curved rim
        r = Math.max(0, Math.min(255, Math.round(128 - nx * mag * 127)));
        g = Math.max(0, Math.min(255, Math.round(128 - ny * mag * 127)));
      }

      const idx = (y * width + x) * 4;
      data[idx] = r;
      data[idx + 1] = g;
      data[idx + 2] = 128;
      data[idx + 3] = 255;
    }
  }

  ctx.putImageData(img, 0, 0);
  return canvas.toDataURL('image/png');
}

function supportsChromiumSvgBackdrop(): boolean {
  if (typeof window === 'undefined' || typeof CSS === 'undefined') return false;
  const ua = navigator.userAgent || '';
  const isChromium = /Chrome\/|Edg\/|Chromium\//i.test(ua);
  if (!isChromium) return false;
  return CSS.supports('backdrop-filter', 'blur(10px)');
}

onMounted(() => {
  const supported = supportsChromiumSvgBackdrop();
  document.documentElement.dataset.liquidRefract = supported ? 'true' : 'false';
  if (!supported) return;

  // Compact precomputed normal maps (fast startup < 3ms, zero runtime per-frame JS cost)
  pillMapUrl.value = buildBezelDisplacementMap(256, 64, 30, 14);
  panelMapUrl.value = buildBezelDisplacementMap(256, 256, 24, 14);
});
</script>

<template>
  <svg
    v-if="pillMapUrl"
    class="liquid-glass-svg-defs"
    width="0"
    height="0"
    aria-hidden="true"
    focusable="false"
  >
    <defs>
      <!-- Pill / Capsule Liquid Glass Filter: subtle curved-edge optical refraction + micro dispersion -->
      <filter
        id="liquid-glass-pill"
        x="0%"
        y="0%"
        width="100%"
        height="100%"
        color-interpolation-filters="sRGB"
      >
        <feImage
          x="0%"
          y="0%"
          width="100%"
          height="100%"
          preserveAspectRatio="none"
          :href="pillMapUrl"
          result="dispMap"
        />
        <feDisplacementMap
          in="SourceGraphic"
          in2="dispMap"
          scale="16"
          xChannelSelector="R"
          yChannelSelector="G"
          result="dispR"
        />
        <feColorMatrix
          in="dispR"
          type="matrix"
          values="1 0 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 0 1 0"
          result="red"
        />
        <feDisplacementMap
          in="SourceGraphic"
          in2="dispMap"
          scale="14"
          xChannelSelector="R"
          yChannelSelector="G"
          result="dispG"
        />
        <feColorMatrix
          in="dispG"
          type="matrix"
          values="0 0 0 0 0  0 1 0 0 0  0 0 0 0 0  0 0 0 1 0"
          result="green"
        />
        <feDisplacementMap
          in="SourceGraphic"
          in2="dispMap"
          scale="12"
          xChannelSelector="R"
          yChannelSelector="G"
          result="dispB"
        />
        <feColorMatrix
          in="dispB"
          type="matrix"
          values="0 0 0 0 0  0 0 0 0 0  0 0 1 0 0  0 0 0 1 0"
          result="blue"
        />
        <feBlend in="red" in2="green" mode="screen" result="rg" />
        <feBlend in="rg" in2="blue" mode="screen" />
      </filter>

      <!-- Panel Liquid Glass Filter: lighter single-pass rim refraction for toast/popover -->
      <filter
        id="liquid-glass-panel"
        x="0%"
        y="0%"
        width="100%"
        height="100%"
        color-interpolation-filters="sRGB"
      >
        <feImage
          x="0%"
          y="0%"
          width="100%"
          height="100%"
          preserveAspectRatio="none"
          :href="panelMapUrl"
          result="panelMap"
        />
        <feDisplacementMap
          in="SourceGraphic"
          in2="panelMap"
          scale="10"
          xChannelSelector="R"
          yChannelSelector="G"
        />
      </filter>
    </defs>
  </svg>
</template>
