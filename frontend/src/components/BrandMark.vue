<template>
  <svg class="brand-mark" viewBox="0 0 377 377" width="28" height="28" fill="currentColor"
    aria-hidden="true" focusable="false">
    <path fill-rule="evenodd"
      d="M219 269C176 308 126 341 88 341C37 341 8 286 8 236C8 182 48 141 99 147C118 88 179 36 253 36C328 36 369 105 369 184C369 244 346 287 299 287C249 287 157 214 103 214C57 214 60 285 100 285C123 285 152 267 181 249ZM147 162C192 181 257 218 288 226Q294 209 294 184C294 136 272 108 230 108C190 108 160 132 147 162Z" />
  </svg>
</template>

<style scoped>
.brand-mark { display: block; flex: none; color: var(--app-ink); }
@media (prefers-reduced-motion: no-preference) {
  .brand-mark { animation: ink-in var(--app-motion-base) var(--app-ease-out) backwards; }
}
@keyframes ink-in { from { opacity: .72; } to { opacity: 1; } }
</style>
