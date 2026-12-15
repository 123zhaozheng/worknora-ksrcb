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
import hunyuan from '@lobehub/icons-static-svg/icons/hunyuan.svg'
import minimax from '@lobehub/icons-static-svg/icons/minimax.svg'
import baiducloud from '@lobehub/icons-static-svg/icons/baiducloud.svg'
import wenxin from '@lobehub/icons-static-svg/icons/wenxin.svg'
import xiaomimimo from '@lobehub/icons-static-svg/icons/xiaomimimo.svg'
import modelscope from '@lobehub/icons-static-svg/icons/modelscope.svg'
import qiniu from '@lobehub/icons-static-svg/icons/qiniu.svg'
import longcat from '@lobehub/icons-static-svg/icons/longcat.svg'
import tencentcloud from '@lobehub/icons-static-svg/icons/tencentcloud.svg'
import nvidia from '@lobehub/icons-static-svg/icons/nvidia.svg'
import novita from '@lobehub/icons-static-svg/icons/novita.svg'
import huggingface from '@lobehub/icons-static-svg/icons/huggingface.svg'
import doubao from '@lobehub/icons-static-svg/icons/doubao.svg'
import meta from '@lobehub/icons-static-svg/icons/meta.svg'
import mistral from '@lobehub/icons-static-svg/icons/mistral.svg'

/**
 * Frontend brand marks. Keys are normalized provider ids (lowercase, without
 * `-` / `_`). `qianfan` uses the Baidu Cloud mark and `lkeap` the Tencent
 * Cloud mark; both are the vendor families those providers belong to.
 *
 * Six built-in providers intentionally have no lobe file and resolve through
 * the backend `/models/providers` catalog icon instead: gpustack, litellm,
 * pinecone, requesty, runcrate, weknoracloud.
 */
const BRANDS = new Map(Object.entries({
  openai, anthropic, claude, google: gemini, gemini, deepseek, zhipu, glm: zhipu, aliyun,
  alibaba: aliyun, qwen, azure, azureopenai: azure, moonshot, kimi: moonshot, ollama, openrouter,
  siliconflow, volcengine, jina, cohere, gpt: openai,
  hunyuan, minimax, qianfan: baiducloud, wenxin, ernie: wenxin, mimo: xiaomimimo, modelscope, qiniu, longcat,
  lkeap: tencentcloud, nvidia, novita, huggingfacetei: huggingface,
  doubao, meta, llama: meta, mistral,
}))

/** Provider ids are stored with underscores but lobe keys are alphanumeric. */
export function normalizeProviderId(provider?: string | null): string {
  return String(provider ?? '').trim().toLowerCase().replace(/[-_\s]/g, '')
}

export function isBuiltinGenericProvider(provider?: string | null): boolean {
  return normalizeProviderId(provider) === 'generic'
}

/** Lobe brand mark for a provider id, if the package ships one. */
export function providerLobeIcon(provider?: string | null): string | undefined {
  const id = normalizeProviderId(provider)
  return id ? BRANDS.get(id) : undefined
}

/** Lobe brand mark inferred from a model id; only for a missing provider. */
export function modelLobeIcon(model?: string | null): string | undefined {
  const base = String(model ?? '').trim().toLowerCase().split('/').pop()
  if (!base) return undefined
  // o1 / o3 / o4 are one-letter prefixes plus a digit, so the generic
  // leading-letters extraction below cannot identify them.
  if (/^o[134](?:$|[^a-z0-9])/.test(base)) return openai
  const family = base.match(/^[a-z]+/)?.[0]
  return family ? BRANDS.get(family) : undefined
}

/**
 * Backend catalog icons are data: URIs. Reject anything else (including
 * caller-supplied remote URLs) before handing it to <img src>.
 */
export function validBackendIcon(icon?: string | null): string {
  return typeof icon === 'string' && icon.startsWith('data:image/') ? icon : ''
}
