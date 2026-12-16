<template>
  <div class="parser-engine-settings">
    <header class="section-header">
      <h2>{{ $t('bankAdmin.settings.navParser') }}</h2>
      <p class="section-description">
        {{ $t('settings.parser.description') }}
      </p>
    </header>

    <div v-if="loading" class="loading-state" role="status" :aria-label="$t('settings.parser.loading')">
      <span v-for="n in 4" :key="n" />
    </div>
    <div v-else-if="error" class="error-inline" role="alert">
      {{ error }}
      <t-button variant="text" @click="loadAll">{{ $t('settings.parser.retry') }}</t-button>
    </div>
    <div v-else-if="!engines.length" class="empty-state">
      <span class="empty-icon"><KxzIcon name="file-search" size="26px" /></span>
      <strong>{{ $t('settings.parser.noEngineDetected') }}</strong>
      <t-button variant="outline" theme="default" @click="loadAll">{{ $t('settings.parser.retry') }}</t-button>
    </div>
    <div v-else class="engine-cards">
      <button
        v-for="engine in displayEngines" :key="engine.Name"
        type="button" class="engine-card"
        :class="{ 'engine-card--active': drawerVisible && currentEngine?.Name === engine.Name }"
        :aria-describedby="!engine.Available && engine.UnavailableReason ? 'engine-reason-' + engine.Name : undefined"
        @click="openDrawer(engine)"
      >
        <span class="engine-card__badge"><KxzIcon :name="engineIcon[engine.Name]" size="20px" /></span>
        <span class="engine-card__body">
          <strong>{{ getEngineDisplayName(engine.Name) }}</strong>
          <span>{{ getEngineDisplayDesc(engine.Name, engine.Description) }}</span>
        </span>
        <span class="engine-card__status" :class="{ 'is-on': engine.Available }">
          <template v-if="engine.Name === 'builtin' && !hasBuiltinEngine">
            {{ engine.Available ? $t('settings.parser.connected') : $t('settings.parser.disconnected') }}
          </template>
          <template v-else>{{ engine.Available ? $t('settings.parser.available') : $t('settings.parser.unavailable') }}</template>
        </span>
        <KxzIcon name="chevron-right" class="engine-arrow" size="16px" />
        <span v-if="!engine.Available && engine.UnavailableReason" :id="'engine-reason-' + engine.Name"
          class="engine-reason" role="tooltip">{{ engine.UnavailableReason }}</span>
      </button>
    </div>

    <SettingDrawer
      v-model:visible="drawerVisible"
      :title="drawerTitle"
      class="bank-config-drawer parser-engine-drawer"
      :confirm-loading="saving"
      @confirm="onSave"
      @cancel="drawerVisible = false"
    >
      <template v-if="currentEngine" #headerIcon>
        <KxzIcon :name="engineIcon[currentEngine.Name]" size="20px" />
      </template>
      <template v-if="currentEngine" #subtitle>
        <span>{{ getEngineDisplayDesc(currentEngine.Name, currentEngine.Description) }}</span>
        <a
          v-if="engineDocLink(currentEngine.Name)"
          :href="engineDocLink(currentEngine.Name)"
          target="_blank"
          rel="noopener noreferrer"
          class="doc-link doc-link--inline"
        >
          {{ engineDocLabel(currentEngine.Name) }}
          <KxzIcon name="link" class="link-icon" />
        </a>
      </template>
      <template v-if="saveMessage && !saveSuccess" #footer-extra>
        <div class="error-inline" role="alert">{{ saveMessage }}</div>
      </template>
      <template v-if="!currentEngine || !hasConfigFields(currentEngine.Name) || !authStore.hasRole('admin')" #footer-right>
        <t-button theme="default" variant="outline" @click="drawerVisible = false">{{ $t('common.close') }}</t-button>
      </template>
      <template v-if="needsTestButton" #footer-left>
        <t-button variant="outline" :loading="checking" @click="onCheck">
          <template #icon>
            <KxzIcon v-if="!checking && saveSuccess && checkMessage" name="check-circle-filled"
              class="status-icon available" />
            <KxzIcon v-else-if="!checking && checkMessage && !saveSuccess" name="close-circle-filled"
              class="status-icon unavailable" />
          </template>
          {{ checking ? $t('settings.parser.checking', $t('settings.parser.testConnection')) : $t('settings.parser.testConnection') }}
        </t-button>
        <span v-if="checkMessage" :class="['footer-test-message', saveSuccess ? 'success' : 'error']" :title="checkMessage">
          {{ checkMessage }}
        </span>
      </template>

      <div v-if="currentEngine" class="engine-details">
        <section
          v-if="currentEngine.FileTypes && currentEngine.FileTypes.length"
          class="setting-drawer__section"
        >
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.supportedFileTypes', '支持文件类型') }}</h4>
          <div class="file-types">
            <span v-for="ft in currentEngine.FileTypes" :key="ft" class="file-type-chip">
              {{ ft }}
            </span>
          </div>
        </section>

        <section v-if="currentEngine.Name === 'builtin'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.statusSection', '状态信息') }}</h4>
          <dl class="docreader-block">
            <dt>{{ docreaderTransport === 'http' ? 'HTTP' : 'gRPC' }}</dt>
            <dd class="engine-card__status" :class="{ 'is-on': connected }">
              {{ connected ? $t('settings.parser.connected') : $t('settings.parser.disconnected') }}
            </dd>
            <template v-if="docreaderAddrEnv">
              <dt>{{ $t('settings.parser.currentAddr') }}</dt><dd>{{ docreaderAddrEnv }}</dd>
            </template>
          </dl>
          <p class="form-desc env-hint">{{ $t('settings.parser.envVarHint') }}</p>
        </section>

        <!-- Section 3 — mineru 自建配置 -->
        <section v-if="currentEngine.Name === 'mineru'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label">{{ t('settings.parser.selfHostedEndpoint') }}</label>
            <t-input
              v-model="config.mineru_endpoint"
              :placeholder="$t('settings.parser.mineruEndpointPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.mineruEndpointHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">API Key</label>
            <t-input
              v-model="config.mineru_server_api_key"
              type="password"
              :placeholder="$t('settings.parser.mineruServerApiKeyPlaceholder')"
              clearable
            >
              <template #prefix-icon><KxzIcon name="lock-on" /></template>
            </t-input>
            <p class="form-desc">{{ $t('settings.parser.mineruServerApiKeyHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.mineruTierLabel') }}</label>
            <t-select :popup-props="parserPopup" v-model="config.mineru_tier" :placeholder="$t('settings.parser.mineruTierDefault')" clearable>
              <t-option value="flash" :label="$t('settings.parser.mineruTierFlash')" />
              <t-option value="basic" :label="$t('settings.parser.mineruTierBasic')" />
              <t-option value="standard" :label="$t('settings.parser.mineruTierStandard')" />
              <t-option value="advanced" :label="$t('settings.parser.mineruTierAdvanced')" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.mineruTierHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.parseMethodLabel') }}</label>
            <t-select :popup-props="parserPopup" v-model="config.mineru_parse_method">
              <t-option value="auto" :label="$t('settings.parser.parseMethodAuto')" />
              <t-option value="ocr" :label="$t('settings.parser.parseMethodOCR')" />
              <t-option value="txt" :label="$t('settings.parser.parseMethodText')" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.parseMethodHint') }}</p>
          </div>
        </section>

        <details v-if="currentEngine.Name === 'mineru'" class="setting-drawer__section legacy">
          <summary>{{ $t('settings.parser.mineruLegacySection') }}</summary>
          <p class="form-desc">{{ $t('settings.parser.mineruLegacySectionHint') }}</p>

          <div class="form-item">
            <label class="form-label">Backend</label>
            <t-select :popup-props="parserPopup" v-model="config.mineru_model" :placeholder="$t('settings.parser.defaultPipeline')" clearable>
              <t-option value="pipeline" label="pipeline" />
              <t-option value="vlm-auto-engine" label="vlm-auto-engine" />
              <t-option value="vlm-http-client" label="vlm-http-client" />
              <t-option value="hybrid-auto-engine" label="hybrid-auto-engine" />
              <t-option value="hybrid-http-client" label="hybrid-http-client" />
            </t-select>
          </div>
          <div class="form-item" v-if="config.mineru_model?.startsWith('hybrid-')">
            <label class="form-label">{{ $t('settings.parser.mineruEffortLabel') }}</label>
            <t-select :popup-props="parserPopup" v-model="config.mineru_effort" :placeholder="$t('settings.parser.mineruEffortDefault')" clearable>
              <t-option value="medium" label="medium" />
              <t-option value="high" label="high" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.mineruEffortHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">vLLM {{ $t('settings.parser.serverUrl') }}</label>
            <t-input
              v-model="config.mineru_vlm_server_url"
              :placeholder="$t('settings.parser.vlmServerUrlPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.vlmServerUrlHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="form-toggles">
              <t-checkbox v-model="config.mineru_enable_formula">{{ $t('settings.parser.formulaRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.mineru_enable_table">{{ $t('settings.parser.tableRecognition') }}</t-checkbox>
            </div>
          </div>
          <div class="form-item">
            <label class="form-label">{{ t('settings.parser.language') }}</label>
            <t-input
              v-model="config.mineru_language"
              :placeholder="$t('settings.parser.languagePlaceholder')"
              clearable
            />
          </div>
        </details>
        <section v-if="currentEngine.Name === 'paddleocr_vl'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label required">{{ t('settings.parser.selfHostedEndpoint') }}</label>
            <t-input
              v-model="config.paddleocr_vl_endpoint"
              :placeholder="$t('settings.parser.paddleocrVlEndpointPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.paddleocrVlEndpointHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="switch-list">
              <label class="switch-line">
                {{ $t('settings.parser.sealRecognition') }}
                <input v-model="config.paddleocr_vl_use_seal_recognition" class="config-switch" type="checkbox" role="switch" />
              </label>
              <label class="switch-line">
                {{ $t('settings.parser.chartRecognition') }}
                <input v-model="config.paddleocr_vl_use_chart_recognition" class="config-switch" type="checkbox" role="switch" />
              </label>
            </div>
          </div>
        </section>

      </div>
    </SettingDrawer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { MessagePlugin } from 'tdesign-vue-next'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import {
  getParserEngines,
  getParserEngineConfig,
  updateParserEngineConfig,
  checkParserEngines,
  type ParserEngineInfo,
  type ParserEngineConfig,
} from '@/api/system'

const { t } = useI18n()
const authStore = useAuthStore()

const CONFIGURABLE_ENGINES = new Set(['mineru','paddleocr_vl'])

/** 各解析引擎的项目/官方文档地址 */
const ENGINE_DOC_LINKS: Record<string, string> = {
  markitdown: 'https://github.com/microsoft/markitdown',
  mineru: 'https://github.com/opendatalab/MinerU',
  paddleocr_vl: 'https://github.com/PaddlePaddle/PaddleOCR',
  paddleocr_vl_cloud: 'https://aistudio.baidu.com/paddleocr',
}

/** 解析引擎配置默认值（与 DocReader/Python 侧一致） */
const DEFAULT_PARSER_CONFIG: ParserEngineConfig = {
  docreader_addr: '',
  docreader_transport: 'grpc',
  mineru_endpoint: '',
  mineru_api_key: '',
  mineru_server_api_key: '',
  mineru_tier: '',
  mineru_model: 'pipeline',
  mineru_effort: '',
  mineru_vlm_server_url: '',
  mineru_enable_formula: true,
  mineru_enable_table: true,
  mineru_parse_method: 'auto',
  mineru_enable_ocr: true,
  mineru_language: 'ch',
  mineru_cloud_model: 'pipeline',
  mineru_cloud_enable_formula: true,
  mineru_cloud_enable_table: true,
  mineru_cloud_enable_ocr: true,
  mineru_cloud_language: 'ch',
  paddleocr_vl_endpoint: '',
  paddleocr_vl_use_seal_recognition: true,
  paddleocr_vl_use_chart_recognition: false,
  paddleocr_vl_cloud_token: '',
  paddleocr_vl_cloud_model: 'PaddleOCR-VL-1.6',
  paddleocr_vl_cloud_use_seal_recognition: true,
  paddleocr_vl_cloud_use_chart_recognition: false,
}

const engines = ref<ParserEngineInfo[]>([])
const docreaderAddrEnv = ref('')
const docreaderTransport = ref<'grpc' | 'http'>('grpc')
const connected = ref(false)
const loading = ref(true)
const error = ref('')

const config = ref<ParserEngineConfig>({ ...DEFAULT_PARSER_CONFIG })
const saving = ref(false)
const saveMessage = ref('')
const saveSuccess = ref(false)
const checking = ref(false)
const checkMessage = ref('')

const hasBuiltinEngine = computed(() => engines.value.some(e => e.Name === 'builtin'))

const drawerVisible = ref(false)
const currentEngine = ref<ParserEngineInfo | null>(null)
const drawerTitle = computed(() => {
  return currentEngine.value ? getEngineDisplayName(currentEngine.value.Name) : ''
})

const parserPopup = { overlayClassName: 'parser-options' }
const engineIcon: Record<string, string> = {
  builtin: 'document', simple: 'view-list', anydoc: 'view-module',
  markitdown: 'swap', mineru: 'layers', paddleocr_vl: 'file-search',
}

// Whether the footer test-connection button should appear. Engines without
// configurable fields and that aren't the builtin DocReader (whose connection
// status is the whole point of the drawer) skip the test affordance — for
// e.g. simple/markitdown there's nothing to validate beyond presence.
const needsTestButton = computed(() => {
  if (!currentEngine.value) return false
  return hasConfigFields(currentEngine.value.Name) || currentEngine.value.Name === 'builtin'
})

/** 固定展示顺序，未列出的引擎排在末尾按名称排序 */
const ENGINE_ORDER: Record<string, number> = {
  builtin: 0,
  simple: 2,
  anydoc: 3,
  markitdown: 4,
  mineru: 5,
  paddleocr_vl: 7,
}

const sortedEngines = computed(() => {
  return engines.value.filter(e => Object.prototype.hasOwnProperty.call(ENGINE_ORDER,e.Name)).sort((a, b) => {
    const oa = ENGINE_ORDER[a.Name] ?? 100
    const ob = ENGINE_ORDER[b.Name] ?? 100
    if (oa !== ob) return oa - ob
    return a.Name.localeCompare(b.Name)
  })
})

function hasConfigFields(engineName: string): boolean {
  return CONFIGURABLE_ENGINES.has(engineName)
}

function engineDocLink(name: string): string | undefined {
  return ENGINE_DOC_LINKS[name]
}

function engineDocLabel(_name: string): string {
  return t('settings.parser.docs')
}

// 没有独立 builtin 条目时沿用 DocReader 的连接状态，不代填支持格式。
const displayEngines = computed<ParserEngineInfo[]>(() => hasBuiltinEngine.value ? sortedEngines.value : [
  { Name: 'builtin', FileTypes: [], Available: connected.value, Description: t('settings.parser.builtinDesc') },
  ...sortedEngines.value,
])

function getEngineDisplayName(engineName: string): string {
  const key = `kbSettings.parser.engines.${engineName}.name`
  const translated = t(key)
  return translated !== key ? translated : engineName
}

function getEngineDisplayDesc(engineName: string, fallback: string): string {
  const key = `kbSettings.parser.engines.${engineName}.desc`
  const translated = t(key)
  return translated !== key ? translated : fallback
}

function openDrawer(engine: ParserEngineInfo) {
  currentEngine.value = engine
  drawerVisible.value = true
  saveMessage.value = ''
  checkMessage.value = ''
}

async function loadEngines() {
  try {
    const res = await getParserEngines()
    engines.value = res?.data ?? []
    docreaderAddrEnv.value = res?.docreader_addr ?? ''
    const transport = (res?.docreader_transport ?? 'grpc').toLowerCase()
    docreaderTransport.value = transport === 'http' ? 'http' : 'grpc'
    connected.value = res?.connected ?? (engines.value.length > 0)
  } catch (e: any) {
    error.value = e?.message || t('settings.parser.loadFailed')
    engines.value = []
    connected.value = false
  }
}

async function loadConfig() {
  try {
    const res = await getParserEngineConfig()
    const data = res?.data
    config.value = {
      docreader_addr: data?.docreader_addr ?? DEFAULT_PARSER_CONFIG.docreader_addr ?? '',
      docreader_transport: data?.docreader_transport ?? DEFAULT_PARSER_CONFIG.docreader_transport ?? 'grpc',
      mineru_endpoint: data?.mineru_endpoint ?? DEFAULT_PARSER_CONFIG.mineru_endpoint ?? '',
      mineru_api_key: data?.mineru_api_key ?? DEFAULT_PARSER_CONFIG.mineru_api_key ?? '',
      mineru_server_api_key: data?.mineru_server_api_key ?? DEFAULT_PARSER_CONFIG.mineru_server_api_key ?? '',
      mineru_tier: data?.mineru_tier ?? DEFAULT_PARSER_CONFIG.mineru_tier ?? '',
      mineru_model: data?.mineru_model ?? DEFAULT_PARSER_CONFIG.mineru_model ?? '',
      mineru_effort: data?.mineru_effort ?? DEFAULT_PARSER_CONFIG.mineru_effort ?? '',
      mineru_vlm_server_url: data?.mineru_vlm_server_url ?? DEFAULT_PARSER_CONFIG.mineru_vlm_server_url ?? '',
      mineru_enable_formula: data?.mineru_enable_formula ?? DEFAULT_PARSER_CONFIG.mineru_enable_formula ?? true,
      mineru_enable_table: data?.mineru_enable_table ?? DEFAULT_PARSER_CONFIG.mineru_enable_table ?? true,
      mineru_parse_method: data?.mineru_parse_method ?? (data?.mineru_enable_ocr === false ? 'txt' : 'auto'),
      mineru_enable_ocr: data?.mineru_enable_ocr ?? DEFAULT_PARSER_CONFIG.mineru_enable_ocr ?? true,
      mineru_language: data?.mineru_language ?? DEFAULT_PARSER_CONFIG.mineru_language ?? 'ch',
      mineru_cloud_model: data?.mineru_cloud_model ?? DEFAULT_PARSER_CONFIG.mineru_cloud_model ?? '',
      mineru_cloud_enable_formula: data?.mineru_cloud_enable_formula ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_formula ?? true,
      mineru_cloud_enable_table: data?.mineru_cloud_enable_table ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_table ?? true,
      mineru_cloud_enable_ocr: data?.mineru_cloud_enable_ocr ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_ocr ?? true,
      mineru_cloud_language: data?.mineru_cloud_language ?? DEFAULT_PARSER_CONFIG.mineru_cloud_language ?? 'ch',
      paddleocr_vl_endpoint: data?.paddleocr_vl_endpoint ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_endpoint ?? '',
      paddleocr_vl_use_seal_recognition: data?.paddleocr_vl_use_seal_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_use_seal_recognition ?? true,
      paddleocr_vl_use_chart_recognition: data?.paddleocr_vl_use_chart_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_use_chart_recognition ?? false,
      paddleocr_vl_cloud_token: data?.paddleocr_vl_cloud_token ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_token ?? '',
      paddleocr_vl_cloud_model: data?.paddleocr_vl_cloud_model ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_model ?? 'PaddleOCR-VL-1.6',
      paddleocr_vl_cloud_use_seal_recognition: data?.paddleocr_vl_cloud_use_seal_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_use_seal_recognition ?? true,
      paddleocr_vl_cloud_use_chart_recognition: data?.paddleocr_vl_cloud_use_chart_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_use_chart_recognition ?? false,
    }
  } catch {
    error.value = t('settings.parser.loadFailed')
  }
}

async function loadAll() {
  loading.value = true
  error.value = ''
  await Promise.all([loadEngines(), loadConfig()])
  loading.value = false
}

function buildConfigPayload(): ParserEngineConfig {
  return {
    docreader_addr: config.value.docreader_addr?.trim() ?? '',
    docreader_transport: (config.value.docreader_transport ?? 'grpc').trim() || 'grpc',
    mineru_endpoint: config.value.mineru_endpoint?.trim() ?? '',
    mineru_api_key: config.value.mineru_api_key?.trim() ?? '',
    mineru_server_api_key: config.value.mineru_server_api_key?.trim() ?? '',
    mineru_tier: config.value.mineru_tier?.trim() ?? '',
    mineru_model: config.value.mineru_model?.trim() ?? '',
    mineru_effort: config.value.mineru_effort ?? '',
    mineru_vlm_server_url: config.value.mineru_vlm_server_url?.trim() ?? '',
    mineru_enable_formula: config.value.mineru_enable_formula,
    mineru_enable_table: config.value.mineru_enable_table,
    mineru_parse_method: config.value.mineru_parse_method ?? 'auto',
    // Keep the legacy toggle during rolling upgrades. New servers prefer parse_method.
    mineru_enable_ocr: config.value.mineru_parse_method !== 'txt',
    mineru_language: config.value.mineru_language?.trim() ?? '',
    mineru_cloud_model: config.value.mineru_cloud_model?.trim() ?? '',
    mineru_cloud_enable_formula: config.value.mineru_cloud_enable_formula,
    mineru_cloud_enable_table: config.value.mineru_cloud_enable_table,
    mineru_cloud_enable_ocr: config.value.mineru_cloud_enable_ocr,
    mineru_cloud_language: config.value.mineru_cloud_language?.trim() ?? '',
    paddleocr_vl_endpoint: config.value.paddleocr_vl_endpoint?.trim() ?? '',
    paddleocr_vl_use_seal_recognition: config.value.paddleocr_vl_use_seal_recognition,
    paddleocr_vl_use_chart_recognition: config.value.paddleocr_vl_use_chart_recognition,
    paddleocr_vl_cloud_token: config.value.paddleocr_vl_cloud_token?.trim() ?? '',
    paddleocr_vl_cloud_model: config.value.paddleocr_vl_cloud_model?.trim() ?? '',
    paddleocr_vl_cloud_use_seal_recognition: config.value.paddleocr_vl_cloud_use_seal_recognition,
    paddleocr_vl_cloud_use_chart_recognition: config.value.paddleocr_vl_cloud_use_chart_recognition,
  }
}

async function onCheck() {
  checking.value = true
  checkMessage.value = ''
  saveMessage.value = ''
  try {
    const res = await checkParserEngines(buildConfigPayload())
    engines.value = res?.data ?? []
    if (res?.connected !== undefined) {
      connected.value = res.connected
    }

    if (currentEngine.value) {
      if (currentEngine.value.Name === 'builtin') {
        if (connected.value) {
          checkMessage.value = t('settings.parser.checkSuccess', '测试连接成功')
          saveSuccess.value = true
        } else {
          checkMessage.value = t('settings.parser.checkFailed', '测试连接失败')
          saveSuccess.value = false
        }
      } else {
        const updatedEngine = engines.value.find(e => e.Name === currentEngine.value!.Name)
        if (updatedEngine) {
          if (updatedEngine.Available) {
            checkMessage.value = t('settings.parser.checkSuccess', '测试连接成功')
            saveSuccess.value = true
          } else {
            checkMessage.value = updatedEngine.UnavailableReason || t('settings.parser.checkFailed', '测试连接失败')
            saveSuccess.value = false
          }
        } else {
          checkMessage.value = t('settings.parser.checkFailed', '引擎状态未知')
          saveSuccess.value = false
        }
      }
    } else {
      checkMessage.value = t('settings.parser.checkDoneStatusUpdated', '检测已完成，状态已更新')
      saveSuccess.value = true
    }

    if (saveSuccess.value) {
      const message = checkMessage.value
      setTimeout(() => { if (checkMessage.value === message && saveSuccess.value) checkMessage.value = '' }, 3000)
    }
  } catch (e: any) {
    checkMessage.value = e?.message || t('settings.parser.checkFailed', '测试连接失败')
    saveSuccess.value = false
  } finally {
    checking.value = false
  }
}

async function onSave() {
  saving.value = true
  saveMessage.value = ''
  try {
    await updateParserEngineConfig(buildConfigPayload())
    saveSuccess.value = true
    saveMessage.value = t('settings.parser.saveSuccess')
    drawerVisible.value = false
    loadEngines()
  } catch (e: any) {
    saveSuccess.value = false
    saveMessage.value = e?.message || t('settings.parser.saveFailed')
  } finally {
    saving.value = false
  }
}

onMounted(loadAll)
</script>

<style scoped src="./bank/configSwitch.css"></style>
<style scoped>
.parser-engine-settings, .engine-details { color:var(--kx-ink); font:400 14px/22px var(--kx-font); }
.section-header { margin-bottom:24px; }
.section-header h2 { margin:0 0 4px; font:600 20px/28px var(--kx-font); letter-spacing:-.25px; }
.section-description { margin:0; color:var(--kx-sub); }
.engine-cards { background:var(--kx-paper); border:1px solid var(--kx-line); border-radius:var(--app-radius-xl); }
.engine-card {
  display:grid; grid-template-columns:36px minmax(0,1fr) minmax(72px,auto) 16px; gap:16px; align-items:center;
  position:relative; width:100%; min-height:72px; box-sizing:border-box; padding:12px 16px;
  border:0; background:transparent; color:inherit; font:inherit; text-align:left;
  cursor:pointer; transition:background-color var(--app-motion-instant) var(--kx-ease);
}
.engine-card:first-child { border-top-left-radius:calc(var(--app-radius-xl) - 1px); border-top-right-radius:calc(var(--app-radius-xl) - 1px); }
.engine-card:last-child { border-bottom-left-radius:calc(var(--app-radius-xl) - 1px); border-bottom-right-radius:calc(var(--app-radius-xl) - 1px); }
.engine-card + .engine-card { box-shadow:inset 0 1px var(--kx-line); }
.engine-card:is(:hover,:focus-visible,.engine-card--active) { background:var(--kx-hover); }
.engine-card:focus-visible { outline:2px solid var(--kx-key); outline-offset:-4px; }
.engine-card__badge, .empty-icon { display:grid; place-items:center; width:36px; height:36px; border-radius:var(--app-radius-lg); background:var(--kx-bg); }
.engine-card__badge :deep(svg) { stroke-width:1.6; }
.engine-card__body { display:grid; gap:2px; overflow-wrap:anywhere; }
.engine-card__body strong { font-weight:500; }
.engine-card__body > span, .form-desc, dt { color:var(--kx-sub); font:400 13px/20px var(--kx-font); margin:0; }
.engine-card__status { display:flex; align-items:center; gap:6px; color:var(--kx-bad); font:500 12px/18px var(--kx-font); }
.engine-card__status::before { content:''; width:6px; height:6px; border-radius:50%; background:currentColor; }
.engine-card__status.is-on, .available, .success { color:var(--kx-ok); }
.engine-arrow { color:var(--kx-note); transition:transform var(--app-motion-instant) var(--kx-ease); }
.engine-card:hover .engine-arrow { transform:translateX(3px); }
.engine-reason {
  position:absolute; z-index:1; right:48px; bottom:calc(100% - 6px); pointer-events:none; visibility:hidden; opacity:0;
  max-width:min(320px,calc(100% - 48px)); box-sizing:border-box; padding:8px 12px; border-radius:var(--app-radius-lg); overflow-wrap:anywhere;
  font:400 13px/20px var(--kx-font); color:var(--kx-paper); background:var(--kx-ink); transition:opacity var(--app-motion-instant) var(--kx-ease);
}
.engine-card:first-child .engine-reason { top:calc(100% - 6px); bottom:auto; }
.engine-card:is(:hover,:focus-visible) .engine-reason { visibility:visible; opacity:1; }
.empty-state { display:grid; justify-items:start; align-content:center; gap:12px; min-height:240px; padding:32px; background:var(--kx-bg); border-radius:var(--app-radius-xl); }
.empty-icon { width:48px; height:48px; background:var(--kx-paper); border-radius:var(--app-radius-xl); }
.loading-state { display:grid; gap:40px; }
.loading-state span { height:14px; background:var(--kx-side); border-radius:var(--app-radius-xs); }
.error-inline { display:flex; justify-content:space-between; align-items:center; gap:12px; padding:10px 12px; border-radius:var(--app-radius-lg); background:#fff0ec; color:var(--kx-bad); overflow-wrap:anywhere; }
[theme-mode=dark] .error-inline { background:#432b2b; }
.unavailable, .error, .required::after { color:var(--kx-bad); }
.required::after { content:' *'; }
.doc-link { display:inline-flex; align-items:center; gap:4px; margin-left:8px; color:var(--kx-key); }
.footer-test-message { font:400 13px/20px var(--kx-font); overflow-wrap:anywhere; }
.engine-details .setting-drawer__section { padding:16px 0 20px; gap:16px; }
.engine-details .setting-drawer__section:first-child { padding-top:0; gap:8px; }
.engine-details .setting-drawer__section-title { margin:0; padding:0; }
.file-types, .form-toggles { display:flex; flex-wrap:wrap; gap:8px; }
.file-type-chip { display:flex; align-items:center; padding:0 8px; background:var(--kx-side); height:22px; border-radius:var(--app-radius-xs); font:500 12px/18px var(--kx-font); }
.docreader-block { display:grid; grid-template-columns:104px minmax(0,1fr); gap:14px 16px; align-items:baseline; margin:0; }
dd { margin:0; overflow-wrap:anywhere; }
.env-hint { padding:10px 12px; background:var(--kx-bg); border-radius:var(--app-radius-lg); }
.form-item { display:grid; gap:6px; min-width:0; grid-template-columns:minmax(0,1fr); }
.form-label, .legacy summary { font-weight:500; }
.form-item :deep(.t-input) { height:36px; border-radius:var(--app-radius-lg); padding-inline:12px; }
.legacy summary { cursor:pointer; }
.legacy > :not(summary) { margin-top:16px; }
.legacy summary + p { margin-top:6px; }
.switch-line { display:flex; min-height:36px; align-items:center; justify-content:space-between; gap:16px; cursor:pointer; }
@media(max-width:720px) {
  .engine-card { grid-template-columns:32px minmax(0,1fr) 16px; gap:6px 12px; padding:12px; }
  .engine-card__badge { width:32px; height:32px; }
  .engine-card__body, .engine-arrow { grid-row:1/3; }
  .engine-card__body { grid-column:2; }
  .engine-arrow { grid-column:3; }
  .engine-card .engine-card__status { grid-column:1; font-size:calc(var(--app-text-xs) - 1px); text-align:center; }
  .engine-card .engine-card__status::before { display:none; }
  .switch-line { min-height:44px; }
  .docreader-block { grid-template-columns:minmax(0,1fr); gap:4px; }
}
</style>

<style>
.parser-options .t-popup__content { border-radius:var(--app-radius-lg); }
.parser-options .t-select__list { max-height:240px; }
.parser-options .t-select-option { min-height:36px; }
</style>
