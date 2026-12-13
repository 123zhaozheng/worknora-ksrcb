<script setup lang="ts">
import { computed, ref } from 'vue'
import openai from '@lobehub/icons-static-svg/icons/openai.svg'
import anthropic from '@lobehub/icons-static-svg/icons/anthropic.svg'
import claude from '@lobehub/icons-static-svg/icons/claude.svg'
import gemini from '@lobehub/icons-static-svg/icons/gemini.svg'
import deepseek from '@lobehub/icons-static-svg/icons/deepseek.svg'
import zhipu from '@lobehub/icons-static-svg/icons/zhipu.svg'
import aliyun from '@lobehub/icons-static-svg/icons/alibabacloud.svg'
import qwen from '@lobehub/icons-static-svg/icons/qwen.svg'
import azure from '@lobehub/icons-static-svg/icons/azure.svg'
import moonshot from '@lobehub/icons-static-svg/icons/moonshot.svg'
import ollama from '@lobehub/icons-static-svg/icons/ollama.svg'
import openrouter from '@lobehub/icons-static-svg/icons/openrouter.svg'
import siliconflow from '@lobehub/icons-static-svg/icons/siliconcloud.svg'
import volcengine from '@lobehub/icons-static-svg/icons/volcengine.svg'
import jina from '@lobehub/icons-static-svg/icons/jina.svg'
import cohere from '@lobehub/icons-static-svg/icons/cohere.svg'

const props = withDefaults(defineProps<{ provider?: string; model?: string; size?: number }>(), { size: 18 })
const brands = new Map(Object.entries({
  openai, anthropic, claude, google: gemini, gemini, deepseek, zhipu, glm: zhipu, aliyun,
  alibaba: aliyun, qwen, azure, azureopenai: azure, moonshot, kimi: moonshot, ollama, openrouter,
  siliconflow, volcengine, jina, cohere, gpt: openai,
}))
const failed = ref('')
const logo = computed(() => {
  const vendor = props.provider?.trim().toLowerCase().replace(/[-_]/g, '')
  if (vendor) return brands.get(vendor)
  const family = props.model?.trim().toLowerCase().split('/').pop()?.match(/^[a-z]+/)?.[0]
  return family ? brands.get(family) : undefined
})
</script>

<template>
  <img v-if="logo && logo !== failed" class="bank-brand" alt="" :width="size" :height="size" :src="logo"
    @error="failed = logo || ''" />
  <svg v-else class="bank-brand" aria-hidden="true" :width="size" :height="size" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round">
    <rect x="3" y="4" width="18" height="7" rx="2" />
    <rect x="3" y="13" width="18" height="7" rx="2" />
    <path d="M7 7.5h1m-1 9h1" />
  </svg>
</template>

<style scoped>
.bank-brand{flex:none;vertical-align:middle;object-fit:contain}
</style>
