<script setup lang="ts">
import { useId } from 'vue'

// The mobile header and its navigation drawer can both be mounted.
const id = useId()
</script>

<template>
  <svg class="brand-mark" viewBox="0 0 377 377" width="28" height="28" fill="currentColor"
    aria-hidden="true" focusable="false">
    <defs>
      <!-- Keep the brush from revealing the other side of the crossing early. -->
      <clipPath :id="id + '-turn'"><path d="M0 136H95L99 147L110 206L268 286V377H0Z" /></clipPath>
      <clipPath :id="id + '-cross'"><path d="M0 122L98 147Q120 149 148 162H377V377H0Z" /></clipPath>
      <!-- Guides overlap by one brush radius. Each starts at its distance
           along the centreline. A single silhouette keeps the joins crisp. -->
      <mask :id="id + '-draw'" class="ink">
        <path :clip-path="'url(#' + id + '-turn)'" style="--start:0px"
          d="M212 249C169 287 124 314 91 314C20 314 11 180 95 180" />
        <path :clip-path="'url(#' + id + '-cross)'" style="--start:284px"
          d="M48 202C58 189 73 180 95 180C164 180 266 267 300 256C326 248 332 213 332 184" />
        <path style="--start:588px"
          d="M321 238C330 224 332 203 332 184C332 111 298 72 242 72C188 72 138 106 119 166" />
      </mask>
    </defs>
    <g class="ribbon">
      <path :mask="'url(#' + id + '-draw)'" fill-rule="evenodd"
        d="M219 269C176 308 126 341 88 341C37 341 8 286 8 236C8 182 48 141 99 147C118 88 179 36 253 36C328 36 369 105 369 184C369 244 346 287 299 287C249 287 157 214 103 214C57 214 60 285 100 285C123 285 152 267 181 249ZM147 162C192 181 257 218 288 226Q294 209 294 184C294 136 272 108 230 108C190 108 160 132 147 162Z" />
      <path class="glint" pathLength="100"
        d="M187 272C154 297 116 314 91 314C20 314 11 180 95 180C164 180 266 267 300 256C326 248 332 213 332 184C332 111 298 72 242 72C188 72 146 102 128 145" />
    </g>
  </svg>
</template>

<style scoped>
.brand-mark { display:block; flex:none; color:var(--app-ink); overflow:visible }
.ink { fill:none; stroke:white; stroke-width:96; stroke-linecap:round }
.glint { fill:none; stroke:var(--app-sidebar); stroke-width:31; stroke-linecap:round; opacity:0 }
.ribbon { transform-origin:50% 55% }

@media (prefers-reduced-motion:no-preference) {
  .brand-mark { --unfold:calc(4 * var(--app-motion-slow)); --pass:calc(3 * var(--app-motion-slow)) }
  .ink path {
    stroke-dasharray:1000;
    animation:unfold var(--unfold) cubic-bezier(.34,.1,.33,1) backwards;
  }
  .ribbon { animation:settle var(--unfold) }
  .brand-mark:hover .glint,
  a:is(:hover,:focus-visible) .brand-mark .glint {
    stroke-dasharray:.1 110;
    animation:pass var(--pass) cubic-bezier(.35,0,.3,1);
  }
}

@keyframes unfold {
  from { stroke-dashoffset:calc(1000px + var(--start)) }
  to { stroke-dashoffset:var(--start) }
}
@keyframes settle {
  0% { transform:translateY(4%) rotate(-10deg) scale(.86) }
  40% { transform:translateY(-1%) rotate(2deg) scale(1.02) }
  72% { transform:rotate(-1deg) scale(.995) }
  100% { transform:none }
}
@keyframes pass {
  from { stroke-dashoffset:0; stroke-width:0; opacity:0 }
  14%, 78% { stroke-width:31; opacity:1 }
  to { stroke-dashoffset:-100; stroke-width:0; opacity:0 }
}
</style>
