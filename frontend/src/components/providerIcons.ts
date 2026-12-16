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
import ppio from '@lobehub/icons-static-svg/icons/ppio.svg'
import vllm from '@lobehub/icons-static-svg/icons/vllm.svg'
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
import gemma from '@lobehub/icons-static-svg/icons/gemma.svg'
import chatglm from '@lobehub/icons-static-svg/icons/chatglm.svg'
import codegeex from '@lobehub/icons-static-svg/icons/codegeex.svg'
import kimi from '@lobehub/icons-static-svg/icons/kimi.svg'
import grok from '@lobehub/icons-static-svg/icons/grok.svg'
import xai from '@lobehub/icons-static-svg/icons/xai.svg'
import baichuan from '@lobehub/icons-static-svg/icons/baichuan.svg'
import internlm from '@lobehub/icons-static-svg/icons/internlm.svg'
import stepfun from '@lobehub/icons-static-svg/icons/stepfun.svg'
import yi from '@lobehub/icons-static-svg/icons/yi.svg'
import spark from '@lobehub/icons-static-svg/icons/spark.svg'
import sensenova from '@lobehub/icons-static-svg/icons/sensenova.svg'
import voyage from '@lobehub/icons-static-svg/icons/voyage.svg'
import perplexity from '@lobehub/icons-static-svg/icons/perplexity.svg'
import baai from '@lobehub/icons-static-svg/icons/baai.svg'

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
  // Endpoints, not model families: never infer these from model names.
  if (id === 'ppio') return ppio
  if (id === 'vllm') return vllm
  return id ? BRANDS.get(id) : undefined
}

const MODEL_FAMILY_MARKS = new Map<string, string>([
  ['openai', openai],
  ['gpt', openai],
  ['anthropic', anthropic],
  ['claude', claude],
  ['google', gemini],
  ['gemini', gemini],
  ['gemma', gemma],
  ['deepseek', deepseek],
  ['qwen', qwen],
  ['qwq', qwen],
  ['tongyi', qwen],
  ['zhipu', zhipu],
  ['glm', zhipu],
  ['chatglm', chatglm],
  ['codegeex', codegeex],
  ['moonshot', moonshot],
  ['kimi', kimi],
  ['jina', jina],
  ['cohere', cohere],
  ['command', cohere],
  ['hunyuan', hunyuan],
  ['minimax', minimax],
  ['abab', minimax],
  ['wenxin', wenxin],
  ['ernie', wenxin],
  ['mimo', xiaomimimo],
  ['xiaomimimo', xiaomimimo],
  ['doubao', doubao],
  ['meta', meta],
  ['llama', meta],
  ['codellama', meta],
  ['mistral', mistral],
  ['mixtral', mistral],
  ['codestral', mistral],
  ['pixtral', mistral],
  ['ministral', mistral],
  ['magistral', mistral],
  ['devstral', mistral],
  ['grok', grok],
  ['xai', xai],
  ['baichuan', baichuan],
  ['internlm', internlm],
  ['stepfun', stepfun],
  ['yi', yi],
  ['spark', spark],
  ['sensenova', sensenova],
  ['longcat', longcat],
  ['nvidia', nvidia],
  ['nemotron', nvidia],
  ['voyage', voyage],
  ['perplexity', perplexity],
  ['baai', baai],
  ['bge', baai],
])

const EXACT_MODEL_MARKS = new Map<string, string>([
  ['text-embedding-v1', qwen],
  ['text-embedding-v2', qwen],
  ['text-embedding-v3', qwen],
  ['text-embedding-v4', qwen],
  ['text-embedding-ada-002', openai],
  ['text-embedding-3-small', openai],
  ['text-embedding-3-large', openai],
])

/**
 * Model-family mark inferred from the real model id, not the provider.
 * Namespaces (`vendor/model`, `Pro/vendor/model`) and case are ignored.
 * Ambiguous or unknown ids return undefined so callers keep a safe fallback.
 */
export function modelFamilyIcon(model?: string | null): string | undefined {
  const base = String(model ?? '').trim().toLowerCase().split('/').pop()?.trim()
  if (!base) return undefined

  // Embeddings only match explicit, known model ids. A broad
  // `text-embedding-*` prefix must not assign one vendor to every embedding.
  const exact = EXACT_MODEL_MARKS.get(base)
  if (exact) return exact

  // o1 / o3 / o4 are one-letter prefixes plus a digit, so the generic
  // leading-letters extraction below cannot identify them.
  if (/^o[134](?:$|[^a-z0-9])/.test(base)) return openai

  // NVIDIA Nemotron derivatives can start with `llama-`; the Nemotron family
  // brand wins over the upstream base-model prefix.
  if (/(?:^|[-_.])nemotron(?:$|[-_.])/.test(base)) return MODEL_FAMILY_MARKS.get('nemotron')

  const family = base.match(/^[a-z]+/)?.[0]
  return family ? MODEL_FAMILY_MARKS.get(family) : undefined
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
 * caller-supplied remote URLs) before rendering an SVG image.
 */
export function validBackendIcon(icon?: string | null): string {
  return typeof icon === 'string' && icon.startsWith('data:image/') ? icon : ''
}
