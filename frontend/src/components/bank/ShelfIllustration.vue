<script setup lang="ts">
defineProps<{ search?: boolean }>()
</script>

<template>
  <svg width="132" height="88" viewBox="0 0 132 88" fill="none" aria-hidden="true"
    stroke-linecap="round" stroke-linejoin="round" stroke-width="1.6" stroke="var(--kx-jade)">
    <path stroke="var(--kx-edge)" d="M7 67h118M24 75h71m8 0h5M13 32h12m75 0h17M20 26h14m72 0h6" />
    <path fill="var(--kx-on)" d="M31 67V23h12v44zm12 0V14h14v53zm14 0V28h11v39zM80 67 68 22l12-3 12 45z" />
    <path d="M34 29h6m-6 5h6m7-14h6m-6 4h6m-6 32h6m-6 4h6m14-27h-9m18 8 9-2m-5 19 10-2" />
    <g transform="translate(96 52)" fill="var(--kx-paper)">
      <template v-if="search">
        <circle r="13" />
        <path stroke-width="3" d="m9 9 9 9" />
      </template>
      <path v-else d="M-12 15V-9l12-8 12 8v24Zm7 0V4H5v11M-3-6h6" />
    </g>
  </svg>
</template>
