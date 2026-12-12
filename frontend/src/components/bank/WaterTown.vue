<script setup lang="ts">
defineProps<{ variant?: 'bridge' | 'rice' | 'canal' }>()
</script>
<template>
  <svg viewBox="0 0 96 44" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M3 33h22m6 0h9m19 0h31M12 38h27m6 0h12m10 0h15M31 42h8m13 0h17" />
    <g v-if="variant === 'rice'">
      <path d="M47 35C46 18 37 10 24 9M50 34Q54 11 70 8M43 34Q36 22 22 22Q34 27 36 33M55 34Q66 21 79 23Q68 25 64 33" />
      <path d="M22 9q4 9 11 5q-5-9-11-5M29 5q6 8 11 6q-3-8-11-6M32 16q2 8 9 7q-2-9-9-7M70 8q-2 9-10 8q3-9 10-8M63 4q-8 0-9 9q8-2 9-9M64 16q0 6-9 8q1-7 9-8" />
    </g>
    <g v-else-if="variant === 'canal'">
      <path d="M9 33V18l11-8 11 8v10M6 19l14-12 14 12M24 13h14l6 6H31m9 0v8m-26 6V23h6v10m7-11v3M52 29h34l-5 4H58l-8-6M59 29q5-17 15 0M76 29l8-14M45 37h19"/>
      <path d="M55 9q4 0 6 3q2-3 6-3M72 5q2 0 4 2q2-2 4-2" />
    </g>
    <g v-else>
      <path d="M7 29Q26 28 35 16Q47 5 61 16Q70 28 89 29M10 25Q22 25 33 12Q47 1 63 12Q74 25 86 25M30 33C36 10 60 10 66 33M35 33C40 16 56 16 61 33" />
      <path d="M16 28v-7m10 4v-8m10-2V8m12 4V4m12 11V8m10 17v-8m10 11v-7M21 8q3 0 5 2q2-2 5-2M68 6q3 0 5 2q2-2 5-2" />
    </g>
  </svg>
</template>
