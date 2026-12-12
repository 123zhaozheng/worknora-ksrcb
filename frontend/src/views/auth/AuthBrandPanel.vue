<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BrandMark from '@/components/BrandMark.vue'
import WaterTown from '@/components/bank/WaterTown.vue'
const { t } = useI18n()
</script>

<template>
  <aside class="auth-brand" aria-labelledby="auth-brand-headline">
    <div class="auth-brand__mark"><BrandMark />{{ t('bankAdmin.brand.name') }}</div>
    <div class="auth-brand__body app-enter">
      <h2 id="auth-brand-headline">{{ t('bankAdmin.brand.headline') }}</h2>
      <p>{{ t('bankAdmin.brand.lede') }}</p>
      <div class="town" aria-hidden="true">
        <WaterTown variant="canal" />
        <WaterTown variant="bridge" />
        <WaterTown variant="rice" />
      </div>
    </div>
    <p class="auth-brand__foot">{{ t('bankAdmin.brand.foot') }}</p>
  </aside>
</template>

<style scoped>
.auth-brand{box-sizing:border-box;display:flex;flex-direction:column;min-height:100%;padding:var(--app-space-6) clamp(var(--app-space-8),4.4vw,80px);background:var(--app-sidebar);border-right:1px solid var(--app-line);color:var(--app-ink)}
.auth-brand{position:relative;isolation:isolate}
.auth-brand::before{content:"";position:absolute;inset:0;z-index:-1;pointer-events:none;opacity:.025;background-image:url("data:image/svg+xml,%3Csvg viewBox='0 0 144 144' xmlns='http://www.w3.org/2000/svg' width='144' height='144'%3E%3Cfilter id='paper'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.86' numOctaves='3' stitchTiles='stitch'/%3E%3CfeColorMatrix type='saturate' values='0'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23paper)'/%3E%3C/svg%3E")}
.auth-brand__mark{display:flex;align-items:center;gap:var(--app-space-2);height:40px;font-size:var(--app-text-lg);font-weight:600}
.auth-brand__body{margin:auto 0;max-width:460px;padding:var(--app-space-8) 0}
h2{margin:0;font:600 var(--app-text-4xl)/1.4 var(--app-font-serif);letter-spacing:.03em}
p{margin:var(--app-space-3) 0 0;color:var(--app-ink-2);font-size:var(--app-text-base);line-height:1.7}
.town{display:flex;align-items:end;margin-top:var(--app-space-10);color:var(--app-ink-3)}
.town svg{width:33.33%;stroke-width:.8}
.auth-brand__foot{margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
@media(max-width:768px){
  .auth-brand{min-height:0;border-right:0;border-bottom:1px solid var(--app-line);padding:var(--app-space-3) var(--app-space-4) var(--app-space-5)}
  .auth-brand__body{margin:0;padding:var(--app-space-4) 0 0}
  h2{font-size:var(--app-text-3xl)}
  .town,.auth-brand__foot{display:none}
}
</style>
