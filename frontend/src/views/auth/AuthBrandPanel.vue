<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BrandMark from '@/components/BrandMark.vue'
import KunshanPaperArt from './KunshanPaperArt.vue'
const { t } = useI18n()
</script>

<template>
  <header class="auth-brand">
    <div class="institution"><strong>昆山农商银行</strong><span>行内知识库</span></div>
    <div class="identity">
      <BrandMark />
      <strong>{{ t('bankAdmin.brand.name') }}</strong>
      <span>{{ t('bankAdmin.brand.headline') }}</span>
    </div>
    <KunshanPaperArt class="canals" />
  </header>
</template>

<style scoped>
.auth-brand {
  --shore: #879c8a;
  --gutter: clamp(40px, 5vw, 80px);
  position: relative;
  min-height: 100vh;
  overflow: hidden;
  background: #e3ebe3;
  color: #285347;
  isolation: isolate;
}
:root[theme-mode="dark"] .auth-brand { background: #192820; color: #cae5d5; --shore: #8aab93; }
.institution {
  position: absolute;
  top: 48px;
  left: var(--gutter);
  display: flex;
  gap: 12px;
  align-items: center;
  line-height: 1;
}
.institution strong { font-size: var(--app-text-lg); font-weight: 600; letter-spacing: .04em; }
.institution span { font-size: var(--app-text-sm); padding-left: 12px; border-left: 1px solid var(--shore); }
.identity {
  position: absolute;
  top: 26%;
  left: var(--gutter);
  display: grid;
  align-items: center;
  grid-template-columns: 56px 1fr;
  gap: 12px 18px;
}
.identity .brand-mark { width: 56px; height: 56px; color: inherit; animation: none; }
.identity strong { font: 600 50px/64px "Songti SC", "Noto Serif CJK SC", serif; letter-spacing: .09em; }
.identity span { grid-column: 2; font: 400 17px/28px var(--kx-font); letter-spacing: .13em; }
.canals { position: absolute; z-index: -1; left: 0; bottom: 7%; width: 100%; display: block; }
@media (min-width: 1080px) and (max-height: 800px) {
  .identity { top: 21%; }
  .canals { bottom: 3%; }
}
@media (max-width: 960px) {
  .auth-brand { display: flex; align-items: center; justify-content: space-between; min-height: 0; height: 120px; padding: 0 5%; }
  .institution, .identity { position: static; }
  .identity { display: flex; gap: 8px; }
  .identity .brand-mark { width: 28px; height: 28px; }
  .identity strong { font-size: var(--kx-initial); line-height: 28px; letter-spacing: 0; }
  .identity span { display: none; }
  .canals { width: 46%; left: 30%; bottom: -20%; opacity: .35; }
}
@media (max-width: 720px) {
  .auth-brand { height: 84px; }
  .canals, .institution span { display: none; }
}
</style>
