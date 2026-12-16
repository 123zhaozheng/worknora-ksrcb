<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { formatFileSize } from '@/utils/files';
import KnowledgeTagPopover from './KnowledgeTagPopover.vue';
import DocumentFileIcon from './DocumentFileIcon.vue';
import DocumentActionMenu from './DocumentActionMenu.vue';
import FolderPickerMenu, { type FolderOption } from './FolderPickerMenu.vue';
import { shownStall } from '@/utils/knowledgeProcessingStall';
import type { FolderEntry } from '../folderTree';
import { documentStatus, type Controlled } from '../documentPolicy';
import StatusBadge from '@/components/bank/StatusBadge.vue'
import DocumentNotices from '@/components/bank/DocumentNotices.vue'

interface Tag {
  id: string;
  name: string;
  color?: string;
}

interface KnowledgeItem extends Controlled {
  id: string;
  file_name: string;
  original_file_name?: string;
  folder_path?: string;
  file_type?: string;
  file_size?: number | string;
  type?: string;
  tags?: Tag[];
  parse_status?: string;
  summary_status?: string;
  updated_at?: string;
  source?: string;
  description?: string;
  channel?: string;
  isMore?: boolean;
  stalled_minutes?: number;
  stall_state?: string;
}

const props = defineProps<{
  items: KnowledgeItem[];
  kbId: string;
  selectedIds: Set<string>;
  canEdit: boolean;
  canDownload: boolean;
  canMutateKnowledge: boolean;
  traceVisibleIds: Record<string, boolean>;
  loading?: boolean;
  /** Every folder of the knowledge base, for the "move to folder" picker. */
  folderOptions?: FolderOption[];
  /**
   * Direct sub-folders of the folder being browsed. They sit in their own
   * group above the document table. Filtering searches the subtree for
   * documents, so the caller passes an empty list.
   */
  subFolders?: FolderEntry[];
  /**
   * Show each row's folder under its name. Only useful when the list spans
   * several folders, i.e. while filtering; inside one folder the path would be
   * identical on every row.
   */
  showFolderPath?: boolean;
  // Move sub-flow state
  moveMenuMode: 'normal' | 'targets' | 'confirm';
  moveTargetKbs: any[];
  moveTargetsLoading: boolean;
  moveSelectedTargetName: string;
  moveMode: 'reuse_vectors' | 'reparse';
  moveSubmitting: boolean;
}>();

const emit = defineEmits<{
  (e: 'open', item: KnowledgeItem): void;
  (e: 'toggle-row', id: string, checked: boolean, shiftKey: boolean): void;
  (e: 'toggle-all', checked: boolean): void;
  (e: 'action', action: 'download' | 'edit' | 'reparse' | 'cancel-parse' | 'move' | 'move-folder' | 'delete' | 'view-trace' | 'batch-manage', item: KnowledgeItem): void;
  (e: 'probe-trace', item: KnowledgeItem): void;
  (e: 'tags-changed', payload?: { deletedTagId?: string }): void;
  (e: 'open-folder', path: string): void;
  (e: 'move-to-folder', item: KnowledgeItem, folderPath: string): void;
  // Move sub-flow emits
  (e: 'move-select-target', kb: any): void;
  (e: 'move-back'): void;
  (e: 'move-confirm'): void;
  (e: 'update:moveMode', mode: 'reuse_vectors' | 'reparse'): void;
  (e: 'reset-move-state'): void;
}>();

const { t } = useI18n();
const tagEditorId = ref<string | null>(null);
const subFolderRows = computed(() => props.subFolders || []);
const openFolder = (folder: FolderEntry) => emit('open-folder', folder.path);

const formatTime = (time?: string) => {
  if (!time) return '--';
  const d = new Date(time);
  if (Number.isNaN(d.getTime())) return '--';
  const yy = String(d.getFullYear()).slice(2);
  const MM = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${yy}-${MM}-${dd} ${hh}:${mm}`;
};

const getSourceInfo = (item: KnowledgeItem): { icon: string; label: string } => {
  const ch = item.channel;
  if (ch === 'feishu') return { icon: 'cloud-download', label: t('knowledgeBase.channelFeishu') };
  // Drive (云盘) connectors use their own channel so Drive docs show
  // "飞书云盘" / "Lark 云盘", distinct from the wiki connector's "飞书".
  if (ch === 'feishu_drive') return { icon: 'cloud-download', label: t('knowledgeBase.channelFeishuDrive') };
  if (ch === 'lark_drive') return { icon: 'cloud-download', label: t('knowledgeBase.channelLarkDrive') };
  if (ch === 'notion') return { icon: 'cloud-download', label: t('knowledgeBase.channelNotion') };
  if (ch === 'yuque') return { icon: 'cloud-download', label: t('knowledgeBase.channelYuque') };
  if (ch === 'confluence') return { icon: 'cloud-download', label: t('knowledgeBase.channelConfluence') };
  if (ch === 'gitlab') return { icon: 'cloud-download', label: t('knowledgeBase.channelGitLab') };
  if (ch === 'seafile') return { icon: 'cloud-download', label: t('knowledgeBase.channelSeafile') };
  if (ch === 'nextcloud') return { icon: 'cloud-download', label: t('knowledgeBase.channelNextcloud') };
  if (ch === 'ima') return { icon: 'cloud-download', label: t('knowledgeBase.channelIma') };
  if (ch === 'wechat') return { icon: 'cloud-download', label: t('knowledgeBase.channelWechat') };
  if (ch === 'wecom') return { icon: 'cloud-download', label: t('knowledgeBase.channelWecom') };
  if (ch === 'dingtalk') return { icon: 'cloud-download', label: t('knowledgeBase.channelDingtalk') };
  if (ch === 'slack') return { icon: 'cloud-download', label: t('knowledgeBase.channelSlack') };
  if (ch === 'im') return { icon: 'cloud-download', label: t('knowledgeBase.channelIm') };
  if (item.type === 'url') return { icon: 'link', label: t('knowledgeBase.channelUrl') };
  if (item.type === 'manual') return { icon: 'edit', label: t('knowledgeBase.channelManual') };
  return { icon: 'upload', label: t('knowledgeBase.channelUpload') };
};

interface StatusInfo {
  label: string;
  theme: 'success' | 'warning' | 'danger' | 'primary' | 'default';
  icon?: string;
  spin?: boolean;
  hint?: string;
}
const computeStatus = (item: KnowledgeItem): StatusInfo => {
  const stall = shownStall(item.stall_state, item.stalled_minutes);
  if (stall === 'queued') {
    return {
      label: t('knowledgeBase.statusQueued'),
      theme: 'default',
      icon: 'time',
      hint: t('knowledgeBase.queuedHint', { minutes: item.stalled_minutes }),
    };
  }
  if (stall === 'stalled') {
    return {
      label: t('knowledgeBase.statusStalled'),
      theme: 'warning',
      icon: 'time',
      hint: t('knowledgeBase.stalledHint', { minutes: item.stalled_minutes }),
    };
  }
  if (item.parse_status === 'pending' || item.parse_status === 'processing') {
    return { label: t('knowledgeBase.statusProcessing'), theme: 'primary', icon: 'loading', spin: true };
  }
  // finalizing = primary parse done, enrichment subtasks still running.
  // While in this phase, prefer the specific "summary generating" copy
  // when summary is what's actually outstanding (preserves the old UX
  // where this label was tied to completed+summary_pending). Otherwise
  // fall back to the generic "finalizing" label — covers question gen
  // and graph extract, which the user historically had no visibility on.
  if (item.parse_status === 'finalizing') {
    if (item.summary_status === 'pending' || item.summary_status === 'processing') {
      return { label: t('knowledgeBase.generatingSummary'), theme: 'primary', icon: 'loading', spin: true };
    }
    return { label: t('knowledgeBase.statusFinalizing'), theme: 'primary', icon: 'loading', spin: true };
  }
  if (item.parse_status === 'failed') {
    return { label: t('knowledgeBase.statusFailed'), theme: 'danger', icon: 'close-circle' };
  }
  if (item.parse_status === 'cancelled') {
    return { label: t('knowledgeBase.statusCancelled'), theme: 'default', icon: 'stop-circle' };
  }
  if (item.parse_status === 'draft') {
    return { label: t('knowledgeBase.statusDraft'), theme: 'warning' };
  }
  // Legacy completed+summary_pending path: kept as a defensive fallback
  // for rows that bypassed finalizing (no enrichment configured, or
  // upgraded mid-flight from a pre-finalizing build).
  if (
    item.parse_status === 'completed' &&
    (item.summary_status === 'pending' || item.summary_status === 'processing')
  ) {
    return { label: t('knowledgeBase.generatingSummary'), theme: 'primary', icon: 'loading', spin: true };
  }
  if (item.parse_status === 'completed') {
    const state = documentStatus(item)
    if (state) return { label: state, theme: ['即将到期','待复核','待确认'].includes(state) ? 'warning' : 'default' }
    return { label: t('knowledgeBase.statusCompleted'), theme: 'success' };
  }
  return { label: '--', theme: 'default' };
};

// UI tones only; keep all existing parsing labels and state precedence.
function parseBadgeTone(item: KnowledgeItem, status: StatusInfo) {
  if (item.parse_status === 'draft') return 'idle'
  if (status.theme === 'success') return 'ok'
  if (status.theme === 'danger') return 'danger'
  if (status.theme === 'warning' || status.theme === 'primary' || status.icon === 'time') return 'pending'
  return 'idle'
}
const statusByRow = computed(() => {
  const map = new Map<string, StatusInfo>();
  for (const item of props.items) map.set(item.id, computeStatus(item));
  return map;
});

const allSelected = computed(() => {
  return props.items.length > 0 && props.items.every(i => props.selectedIds.has(i.id));
});
const someSelected = computed(() => {
  return props.items.some(i => props.selectedIds.has(i.id)) && !allSelected.value;
});

const onHeaderCheckboxChange = (checked: boolean) => {
  emit('toggle-all', checked);
};

const onRowCheckboxChange = (item: KnowledgeItem, checked: boolean, ctx?: { e?: Event }) => {
  const me = ctx?.e as MouseEvent | undefined;
  emit('toggle-row', item.id, checked, !!me?.shiftKey);
};

const moreOpen = ref<string | null>(null);
const onMoreVisible = (id: string, visible: boolean) => {
  if (!visible && moreOpen.value !== id) return;
  if (visible && moreOpen.value !== id) folderPickerItemId.value = null;
  moreOpen.value = visible ? id : null;
  if (visible) {
    const it = props.items.find(i => i.id === id);
    if (it) emit('probe-trace', it);
  } else {
    folderPickerItemId.value = null;
    // Reset move state when popup closes naturally
    emit('reset-move-state');
  }
};

// 吸顶检测：哨兵离开视口说明 header 已吸附在滚动容器顶部
const stickySentinel = ref<HTMLElement | null>(null);
const headerStuck = ref(false);
let stickyObserver: IntersectionObserver | null = null;
onMounted(() => {
  if (!stickySentinel.value || typeof IntersectionObserver === 'undefined') return;
  stickyObserver = new IntersectionObserver(
    (entries) => {
      headerStuck.value = !entries[0].isIntersecting;
    },
    { threshold: 0 },
  );
  stickyObserver.observe(stickySentinel.value);
});
onBeforeUnmount(() => {
  stickyObserver?.disconnect();
  stickyObserver = null;
});

// Which row's action popup is currently showing the folder picker. Kept local so
// picking a folder stays inside the menu the user already opened, exactly like
// the "move to knowledge base" sub-menu next to it.
const folderPickerItemId = ref<string | null>(null);

watch([() => props.canEdit, () => props.canMutateKnowledge], ([canEdit, canMutateKnowledge]) => {
  if (!canEdit) {
    moreOpen.value = null;
    folderPickerItemId.value = null;
    tagEditorId.value = null;
  } else if (!canMutateKnowledge) {
    folderPickerItemId.value = null;
  }
});

const onFolderPicked = (item: KnowledgeItem, path: string) => {
  folderPickerItemId.value = null;
  moreOpen.value = null;
  item.isMore = false;
  emit('move-to-folder', item, path);
};

const handleAction = (action: 'download' | 'edit' | 'reparse' | 'cancel-parse' | 'move' | 'move-folder' | 'delete' | 'view-trace' | 'batch-manage', item: KnowledgeItem) => {
  // The folder picker opens inside this same popup, so keep the menu open.
  if (action === 'move-folder') {
    folderPickerItemId.value = item.id;
    return;
  }
  // Don't close popup for move — it triggers the move sub-flow
  if (action !== 'move') {
    moreOpen.value = null;
  }
  item.isMore = false;
  emit('action', action, item);
};

</script>

<template>
  <div class="doc-list-view" :class="{ 'is-loading': loading, 'is-readonly': !canEdit, 'no-selection': !canEdit && !canDownload }" :aria-busy="!!loading">
    <section v-if="subFolderRows.length" class="doc-section doc-folder-section">
      <h3 class="doc-section-header">
        <span>{{ t('knowledgeBase.folderTree.folderSection') }}</span>
        <span class="doc-section-count">{{ subFolderRows.length }}</span>
      </h3>
      <nav class="doc-folder-strip" :aria-label="t('knowledgeBase.folderTree.folderSection')">
        <button
          v-for="folder in subFolderRows"
          :key="`folder:${folder.path}`"
          type="button"
          class="doc-folder-tile"
          :data-folder-path="folder.path"
          :title="folder.path"
          @click="openFolder(folder)"
        >
          <KxzIcon name="folder" class="doc-folder-tile__icon" size="20px" />
          <span class="doc-folder-tile__name">{{ folder.name }}</span>
          <span class="doc-folder-tile__count"
            :title="t('knowledgeBase.folderTree.countHint', { direct: folder.document_count, total: folder.total_count })">
            {{ t('knowledgeBase.folderTree.folderCardCount', { count: folder.total_count }) }}
          </span>
        </button>
      </nav>
    </section>

    <section v-if="items.length" class="doc-section" role="table" :aria-label="t('knowledgeEditor.document.title')">
      <h3 v-if="subFolderRows.length" class="doc-section-header">
        <span>{{ t('knowledgeBase.folderTree.documentSection') }}</span>
        <span class="doc-section-count">{{ items.length }}</span>
      </h3>
      <div ref="stickySentinel" class="doc-list-sticky-sentinel" aria-hidden="true"></div>
      <div class="doc-list-header" :class="{ 'is-stuck': headerStuck }" role="row">
      <div class="cell cell-check" role="columnheader" @click.stop>
        <t-checkbox v-if="canEdit || canDownload" class="doc-list-check" size="small" :checked="allSelected" :indeterminate="someSelected"
          :disabled="!items.length" :label="t('knowledgeBase.selectAll')" :title="t('knowledgeBase.selectAll')" @change="onHeaderCheckboxChange" />
      </div>
      <div class="cell cell-name" role="columnheader">{{ t('knowledgeBase.columnName') }}</div>
      <div class="cell cell-tags" role="columnheader">{{ t('knowledgeBase.columnTag') }}</div>
      <div class="cell cell-status" role="columnheader">{{ t('knowledgeBase.columnStatus') }}</div>
      <div class="cell cell-updated" role="columnheader">{{ t('knowledgeBase.columnUpdatedAt') }}</div>
      <div class="cell cell-actions" role="columnheader" v-if="canEdit">{{ t('knowledgeBase.columnActions') }}</div>
    </div>

    <div class="doc-list-body" role="rowgroup">
      <div v-for="item in items" :key="item.id" class="doc-list-row"
        :class="{ selected: selectedIds.has(item.id), 'menu-open': moreOpen === item.id }" :data-select-id="item.id"
        role="row" @click="emit('open', item)">
        <div class="cell cell-check" role="cell" @click.stop>
          <t-checkbox v-if="canEdit || canDownload" class="doc-list-check" size="small" :checked="selectedIds.has(item.id)" :label="item.file_name" :title="item.file_name"
            @change="(c: boolean, ctx?: { e?: Event }) => onRowCheckboxChange(item, c, ctx)" />
        </div>

        <div class="cell cell-name" role="cell">
          <DocumentFileIcon :source-type="item.type"
            :file-name="item.file_type ? `document.${item.file_type.toLowerCase()}` : (item.original_file_name || item.file_name)" />
          <div class="row-file-text">
            <div class="row-title-line">
              <button type="button" class="row-file-name" :title="item.description ? `${item.file_name}\n${item.description}` : item.file_name"
                @click.stop="emit('open', item)">{{ item.file_name }}</button>
            </div>
            <span class="row-file-meta">
              <span class="row-source"><KxzIcon :name="getSourceInfo(item).icon" />{{ getSourceInfo(item).label }}</span>
              <template v-if="formatFileSize(item.file_size)">
                <span class="meta-sep" aria-hidden="true">·</span>
                <span>{{ formatFileSize(item.file_size) }}</span>
              </template>
            </span>
            <DocumentNotices :id="item.id" />
            <button v-if="showFolderPath && item.folder_path" type="button" class="row-file-folder"
              :title="item.folder_path" @click.stop="emit('open-folder', item.folder_path)">
              <KxzIcon name="folder" />
              <span>{{ item.folder_path }}</span>
            </button>
          </div>
        </div>

        <div class="cell cell-tags" role="cell">
          <KnowledgeTagPopover :kb-id="kbId" :knowledge-id="item.id" :tags="item.tags || []" :disabled="!canEdit"
            :visible="tagEditorId === item.id"
            @update:visible="(visible: boolean) => { if (visible) tagEditorId = item.id; else if (tagEditorId === item.id) tagEditorId = null }"
            @changed="emit('tags-changed', $event)">
            <div class="row-tag-trigger">
              <div v-if="item.tags?.length" class="row-tags">
                <button v-for="tag in item.tags.slice(0, 5)" :key="tag.id" type="button" class="row-tag"
                  :disabled="!canEdit" :title="tag.name">{{ tag.name }}</button>
                <button v-if="item.tags.length > 5" type="button" class="row-tag row-tag--overflow"
                  :disabled="!canEdit" :title="item.tags.slice(5).map(tag => tag.name).join(', ')">+{{ item.tags.length - 5 }}</button>
              </div>
              <button v-else-if="canEdit" type="button" class="row-tag-add"
                :aria-label="t('knowledgeBase.tagAddAction')" :title="t('knowledgeBase.tagAddAction')">
                <KxzIcon name="tag" size="14px" aria-hidden="true" /><KxzIcon name="add" size="10px" aria-hidden="true" />
              </button>
            </div>
          </KnowledgeTagPopover>
        </div>

        <div class="cell cell-status" role="cell">
          <StatusBadge v-if="item.parse_status === 'completed' && documentStatus(item)" :label="documentStatus(item)" :title="item.valid_through ? '有效至 ' + item.valid_through : undefined" />
          <template v-else-if="statusByRow.get(item.id) as StatusInfo | undefined">
            <StatusBadge v-if="statusByRow.get(item.id)!.label !== '--'"
              :label="statusByRow.get(item.id)!.label" :tone="parseBadgeTone(item, statusByRow.get(item.id)!)"
              :title="statusByRow.get(item.id)!.hint" />
            <span v-else class="row-muted">--</span>
          </template>
        </div>

        <div class="cell cell-updated" role="cell">
          <time v-if="item.updated_at" :datetime="item.updated_at">{{ formatTime(item.updated_at) }}</time>
          <span v-else class="row-muted">—</span>
        </div>

        <div class="cell cell-actions" role="cell" v-if="canEdit" @click.stop>
          <t-popup :visible="moreOpen === item.id" placement="bottom-right" trigger="click" destroy-on-close overlay-class-name="card-more"
            :on-visible-change="(v: boolean) => onMoreVisible(item.id, v)">
            <button class="row-more-btn" :class="{ active: moreOpen === item.id }" type="button"
              :aria-label="`${item.file_name} · ${t('knowledgeBase.columnActions')}`" :aria-expanded="moreOpen === item.id">
              <KxzIcon name="more" size="16px" />
            </button>
            <template #content>
              <!-- Move: folder picker (must win over the normal menu while open) -->
              <div v-if="folderPickerItemId === item.id" class="card-menu move-menu">
                <FolderPickerMenu
                  :options="folderOptions || []"
                  :current-path="item.folder_path || ''"
                  show-back
                  @back="folderPickerItemId = null"
                  @confirm="(path: string) => onFolderPicked(item, path)"
                />
              </div>

              <!-- Normal menu -->
              <div v-else-if="moveMenuMode === 'normal'" class="card-menu">
                <button type="button" class="card-menu-item row-tag-menu-action" @click.stop="moreOpen = null; tagEditorId = item.id">
                  <KxzIcon name="discount" class="icon" />
                  <span>{{ t('knowledgeBase.tagEditDialogHeading') }}</span>
                </button>
                <DocumentActionMenu
                  :item="item"
                  :can-download="canDownload"
                  :can-mutate-knowledge="canMutateKnowledge"
                  :trace-visible="!!traceVisibleIds[item.id] || (item.parse_status === 'pending' || item.parse_status === 'processing' || item.parse_status === 'finalizing')"
                  @download="handleAction('download', item)"
                  @edit="handleAction('edit', item)"
                  @view-trace="handleAction('view-trace', item)"
                  @reparse="handleAction('reparse', item)"
                  @cancel-parse="handleAction('cancel-parse', item)"
                  @move="handleAction('move', item)"
                  @move-folder="handleAction('move-folder', item)"
                  @batch-manage="handleAction('batch-manage', item)"
                  @delete="handleAction('delete', item)"
                />
              </div>

              <!-- Move: target KB list -->
              <div v-else-if="moveMenuMode === 'targets'" class="card-menu move-menu">
                <div class="move-menu-header" @click.stop="emit('move-back')">
                  <KxzIcon name="chevron-left" size="16px" />
                  <span>{{ $t('knowledgeBase.moveToKnowledgeBase') }}</span>
                </div>
                <div v-if="moveTargetsLoading" class="move-menu-loading">
                  <t-loading size="small" />
                </div>
                <div v-else-if="moveTargetKbs.length === 0" class="move-menu-empty">
                  {{ $t('knowledgeBase.moveNoTargets') }}
                </div>
                <template v-else>
                  <div v-for="kb in moveTargetKbs" :key="kb.id" class="card-menu-item"
                    @click.stop="emit('move-select-target', kb)">
                    <KxzIcon class="icon" name="root-list" />
                    <span class="move-target-name">{{ kb.name }}</span>
                    <span v-if="kb.knowledge_count !== undefined" class="move-target-count">{{ kb.knowledge_count }}</span>
                  </div>
                </template>
              </div>

              <!-- Move: confirm with mode selection -->
              <div v-else-if="moveMenuMode === 'confirm'" class="card-menu move-menu">
                <div class="move-menu-header" @click.stop="emit('move-back')">
                  <KxzIcon name="chevron-left" size="16px" />
                  <span>{{ $t('knowledgeBase.moveConfirmTitle') }}</span>
                </div>
                <div class="move-confirm-body">
                  <div class="move-target-info">
                    <KxzIcon name="arrow-right" size="14px" />
                    <span>{{ moveSelectedTargetName }}</span>
                  </div>
                  <div class="move-mode-item" :class="{ active: moveMode === 'reuse_vectors' }"
                    @click.stop="emit('update:moveMode', 'reuse_vectors')">
                    <t-radio :checked="moveMode === 'reuse_vectors'" />
                    <div class="move-mode-text">
                      <span class="move-mode-label">{{ $t('knowledgeBase.moveModeReuseVectors') }}</span>
                      <span class="move-mode-desc">{{ $t('knowledgeBase.moveModeReuseVectorsDesc') }}</span>
                    </div>
                  </div>
                  <div class="move-mode-item" :class="{ active: moveMode === 'reparse' }"
                    @click.stop="emit('update:moveMode', 'reparse')">
                    <t-radio :checked="moveMode === 'reparse'" />
                    <div class="move-mode-text">
                      <span class="move-mode-label">{{ $t('knowledgeBase.moveModeReparse') }}</span>
                      <span class="move-mode-desc">{{ $t('knowledgeBase.moveModeReparseDesc') }}</span>
                    </div>
                  </div>
                  <div class="move-confirm-actions">
                    <t-button size="small" variant="outline" @click.stop="emit('move-back')">{{
                      $t('common.cancel') }}</t-button>
                    <t-button size="small" theme="primary" :loading="moveSubmitting"
                      @click.stop="emit('move-confirm')">{{
                        $t('knowledgeBase.moveConfirm') }}</t-button>
                  </div>
                </div>
              </div>
            </template>
          </t-popup>
        </div>
      </div>
    </div>
    </section>
  </div>
</template>

<style scoped lang="less">
.doc-list-view {
  display: flex;
  flex-direction: column;
  width: 100%;
  --document-check-col: 24px;
  --document-action-col: 36px;
  min-width: 0;
  background: var(--app-surface);
  /* 不能用 overflow:hidden，否则表头 position:sticky 相对外层滚动区失效 */
  overflow: visible;
}

.doc-list-header,
.doc-list-row {
  display: grid;
  grid-template-columns: var(--document-check-col) minmax(0, 1fr) minmax(72px, 16%) minmax(92px, 14%) 112px var(--document-action-col);
  align-items: center;
  column-gap: var(--app-space-2);
  padding-inline: var(--app-space-4);
}

.doc-list-sticky-sentinel {
  height: 0;
  margin:0;
  padding:0;
  border: 0;
  pointer-events: none;
}

.doc-list-header {
  position: sticky;
  top: 0;
  z-index: 3;
  min-height: 36px;
  font-size: var(--app-text-sm);
  font-weight: 500;
  font-family: var(--app-font-family);
  color: var(--td-text-color-secondary);
  background: var(--app-sidebar);
  border-bottom: 1px solid var(--app-line);
  &.is-stuck { border-bottom-color: var(--app-line-strong); }
}
.doc-list-body {
  display: flex;
  flex-direction: column;
}
.doc-section + .doc-section {
  margin-top: var(--app-space-3);
}
.doc-section-header {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin: 0 0 var(--app-space-2);
  padding-inline: var(--app-space-4);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-weight: 600;
  line-height: 20px;
}
.doc-folder-section {
  padding-block-start: var(--app-space-3);
}

.doc-section-count {
  color: var(--td-text-color-placeholder);
  font-variant-numeric: tabular-nums;
}

.doc-folder-strip {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(260px, 100%), 1fr));
  gap: var(--app-space-2);
  padding-inline: var(--app-space-4);
}

.doc-folder-tile {
  display: flex;
  align-items: center;
  gap:var(--app-space-3);
  min-width: 0;
  min-height: 40px;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: background-color var(--app-motion-base) ease;

  &:hover {
    background: var(--app-hover);
  }

  &:hover .doc-folder-tile__icon {
    color: var(--td-text-color-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--app-focus-border);
    outline-offset: 2px;
  }
}

.doc-folder-tile__icon {
  flex-shrink: 0;
  color: var(--td-text-color-secondary);
  transition: color var(--app-motion-base) ease;
}

.doc-folder-tile__name {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);
  font-weight: 500;
  line-height: 22px;
}

.doc-folder-tile__count {
  flex-shrink: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
  line-height: 16px;
  font-variant-numeric: tabular-nums;
}

.doc-list-row {
  position: relative;
  min-height: 56px;
  padding-block: var(--app-space-2);
  box-sizing: border-box;
  border-bottom: 1px solid var(--app-line);
  font-size: var(--app-text-base);
  color: var(--app-ink);
  cursor: pointer;

  &:hover:not(.selected),
  &.menu-open:not(.selected) {
    background: var(--td-bg-color-secondarycontainer);
  }

  &:focus-within .row-more-btn,
  &:hover .row-more-btn,
  &.menu-open .row-more-btn,
  &.selected .row-more-btn {
    opacity: 1;
  }
}

.cell {
  display: flex;
  align-items: center;
  min-width: 0;
  padding:0;

  &:first-child {
    padding-left:0;
  }

  &:last-child {
    padding-right:0;
  }
}

.cell-check {
  justify-content: center;
  padding:0;
}

.cell-name {
  gap:var(--app-space-3);
  font-family: var(--app-font-family);
}

.cell-actions {
  justify-content: flex-end;
}

/* Visually hide the native label without removing its accessible name. */
.doc-list-check {
  margin:0;

  :deep(.t-checkbox) {
    align-items: center;
  }

  :deep(.t-checkbox__label) {
    position:absolute; width:1px; height:1px; overflow:hidden; clip-path:inset(50%);
    white-space:nowrap; margin:0; padding:0;
  }

  :deep(.t-checkbox__input) {
    margin:0;
  }

  :deep(.t-checkbox__input-wrapper) {
    margin:0;
  }
}

.row-file-icon-wrap {
  flex-shrink: 0;
  width: 32px;
  height: 38px;
  border-radius: var(--app-radius-sm);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 26px;
  background: transparent;
  color: var(--td-text-color-secondary);
}

.row-file-text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap:var(--app-space-1);
}

.row-file-name {
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 1.4;
  text-align: left;
  border: 0;
  padding:0;
  background: transparent;
  font-family: inherit;
  cursor: pointer;
  color: var(--td-text-color-primary);
}

.row-file-meta {
  display: flex;
  align-items: center;
  gap:var(--app-space-2);
  font-variant-numeric: tabular-nums;
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.row-file-folder {
  display: inline-flex;
  align-items: center;
  align-self: flex-start;
  gap:var(--app-space-1);
  max-width: 100%;
  padding:0;
  border: 0;
  background: transparent;
  color: var(--td-text-color-placeholder);
  font-family: var(--app-font-family);
  font-size: var(--app-text-sm);
  cursor: pointer;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-brand-color);
  }

  span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .t-icon {
    flex: 0 0 auto;
    font-size: var(--app-text-md);
  }
}

.row-muted {
  color: var(--td-text-color-disabled);
}

.row-title-line { display: flex; align-items: center; min-width: 0; }
.row-tag-trigger { display: inline-flex; min-width: 0; max-width: 100%; }
.row-tags { display: flex; flex-wrap: wrap; align-items: center; gap:var(--app-space-1); min-width: 0; max-width: 100%; }
.row-tag {
  flex: 0 0 auto;
  max-width: min(180px, 100%);
  box-sizing: border-box;
  padding:2px var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font: inherit;
  font-size: var(--app-text-sm);
  line-height: 18px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
  &:disabled { cursor: default; }
  &:not(:disabled):hover { color: var(--td-text-color-primary); background: var(--td-bg-color-container-hover); }
  &--overflow { background: transparent; color: var(--td-text-color-placeholder); }
}
.row-tag-add {
  display: inline-flex;
  align-items: center;
  gap:var(--app-space-1);
  padding:2px var(--app-space-2);
  border: 1px dashed var(--td-component-stroke);
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: var(--td-text-color-placeholder);
  font: inherit;
  font-size: var(--app-text-sm);
  line-height: 18px;
  white-space: nowrap;
  cursor: pointer;
  transition: color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease, background var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-secondary);
    border-color: var(--td-component-stroke);
    background: var(--td-bg-color-container-hover);
  }
}
.row-tag-menu-action {
  width: 100%; border: 0; background: transparent; text-align: left; font-family: inherit; cursor: pointer;
  &:hover { background: var(--td-bg-color-container-hover); }
}
.row-more-btn {
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  background: transparent;
  border-radius: var(--app-radius-xs);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  opacity: 1;

  &:hover {
    background: var(--td-component-stroke);
    color: var(--td-text-color-primary);
  }

  &.active {
    opacity: 1;
    background: var(--td-component-stroke);
    color: var(--td-text-color-primary);
  }
}

.row-source {
  display: inline-flex;
  align-items: center;
  gap:var(--app-space-1);
}
.meta-sep { opacity: 0.6; }
.doc-list-row.selected { background: var(--app-selection-bg); }
.row-file-name:focus-visible,
.row-file-folder:focus-visible,
.row-more-btn:focus-visible,
.row-tag:focus-visible,
.row-tag-add:focus-visible {
  outline: 2px solid var(--app-focus-border);
  outline-offset: 3px;
  border-radius: var(--app-radius-xs);
}
.doc-list-header,.doc-list-row { box-sizing: border-box; }
.doc-list-row:hover:not(.selected),.doc-list-row.menu-open:not(.selected) { background: var(--app-hover); }
.doc-list-header { color: var(--app-ink-2); }
.row-file-name { color: var(--app-ink); }
.row-file-meta,.row-muted,.row-tag-add { color: var(--app-ink-2); }
.row-file-name:hover { color: var(--app-ink); text-decoration: underline; text-underline-offset: 2px; }
.cell-updated {
  justify-content: flex-end;
  font-size: var(--app-text-sm);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  color: var(--app-ink-2);
}
.doc-list-row.selected::before {
  content: '';
  position: absolute;
  inset-block: 0;
  inset-inline-start: 0;
  width: 2px;
  background: var(--app-focus-border);
}
.is-readonly { --document-action-col: 0px; }
.no-selection { --document-check-col: 0px; }
@container doc-card-area (max-width: 735px) {
  .doc-list-header,.doc-list-row {
    grid-template-columns: var(--document-check-col) minmax(0,1fr) minmax(92px,max-content) var(--document-action-col);
    gap: var(--app-space-1) var(--app-space-2);
    padding-inline: var(--app-space-3);
  }
  .doc-list-header .cell-tags, .doc-list-header .cell-updated { display: none; }
  .doc-list-row .cell-check { grid-column: 1; grid-row: 1; }
  .doc-list-row .cell-name { grid-column: 2; grid-row: 1; align-items: flex-start; }
  .doc-list-row .cell-tags { grid-column: 2; grid-row: 2; }
  .doc-list-row .cell-tags:empty { display: none; }
  .cell-status { grid-column: 3; grid-row: 1; }
  .doc-list-row .cell-updated { grid-column: 3; grid-row: 2; }
  .cell-actions { grid-column: 4; grid-row: 1; }
  .row-file-meta { flex-wrap: wrap; white-space: normal; }
}
@container doc-card-area (max-width: 480px) {
  .doc-list-header,.doc-list-row {
    grid-template-columns: var(--document-check-col) minmax(0, 1fr) var(--document-action-col);
    padding-inline: var(--app-space-2);
  }
  .doc-list-header .cell-status { display: none; }
  .doc-list-row .cell-status { grid-column: 2; grid-row: 2; }
  .doc-list-row .cell-tags { grid-column: 2 / -1; grid-row: 3; }
  .doc-list-row .cell-updated { grid-column: 2 / -1; grid-row: 4; justify-content: flex-start; }
  .cell-actions { grid-column: 3; }
  .row-file-name { white-space: normal; overflow-wrap: anywhere; }
  .row-file-meta { gap: var(--app-space-1); }
}
@media (prefers-reduced-motion: reduce) {
  .doc-folder-tile,.doc-folder-tile__icon,.row-file-folder,.row-tag-add { transition: none; }
}
</style>
