import { ref, reactive } from "vue";
import { storeToRefs } from "pinia";
import { formatStringDate } from "../utils/index";
import {
  listKnowledgeFiles,
  getKnowledgeDetails,
  getKnowledgeDetailsCon,
  type ListKnowledgeFilesParams,
} from "@/api/knowledge-base/index";
import { knowledgeStore } from "@/stores/knowledge";
import { useRoute } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { documentStatus } from '@/views/knowledge/documentPolicy'

export default function (knowledgeBaseId?: string) {
  const usemenuStore = knowledgeStore();
  const route = useRoute();
  const { t } = useI18n();
  const { cardList, total } = storeToRefs(usemenuStore);
  let moreIndex = ref(-1);
  const details = reactive({
    title: "",
    documentLabel: "",
    documentInfo: {} as Record<string, unknown>,
    updated_at: "",
    time: "",
    md: [] as any[],
    id: "",
    total: 0,
    type: "",
    source: "",
    channel: "",
    file_type: "",
    description: "",
    summary_status: "",
    parse_status: "",
    error_message: "",
	custom_metadata: {} as Record<string, unknown>,
    detailLoading: false,
    detailLoadError: false,
    chunkLoading: false,
    chunkLoadError: "",
    tags: [] as Array<{ id: string; name: string; color?: string }>,
  });
  let knowledgeListGeneration = 0;
  let detailRequestGeneration = 0;
  let chunkRequestGeneration = 0;
  let activeKnowledgeId = '';
  const getKnowled = (
    query: ListKnowledgeFilesParams = { page: 1, page_size: 35 },
    kbId?: string,
  ): Promise<void> => {
    const targetKbId = kbId || knowledgeBaseId;
    if (!targetKbId) return Promise.resolve();
    const requestGeneration = query.page === 1 ? ++knowledgeListGeneration : knowledgeListGeneration;

    return listKnowledgeFiles(targetKbId, query)
      .then((result: any) => {
        if (requestGeneration !== knowledgeListGeneration) return;

        const currentRouteKbId = (route.params as any)?.kbId as string | undefined;
        if (currentRouteKbId && currentRouteKbId !== targetKbId) return;

        const { data, total: totalResult } = result;
    const cardList_ = data.map((item: any) => {
      const rawName = item.file_name || item.title || item.source || t('knowledgeBase.untitledDocument')
      const dotIndex = rawName.lastIndexOf('.')
      const displayName = dotIndex > 0 ? rawName.substring(0, dotIndex) : rawName
      const fileTypeSource = item.file_type || (item.type === 'manual' ? 'MANUAL' : '')
      return {
        ...item,
        original_file_name: item.file_name,
        display_name: displayName,
        file_name: displayName,
        folder_path: item.folder_path || '',
        updated_at: formatStringDate(new Date(item.updated_at)),
        isMore: false,
        file_type: fileTypeSource ? String(fileTypeSource).toLocaleUpperCase() : '',
      }
    });
        
        if (query.page === 1) {
          cardList.value = cardList_;
        } else {
          cardList.value.push(...cardList_);
        }
        total.value = totalResult;
      })
      .catch(() => {});
  };
  const openMore = (index: number) => {
    moreIndex.value = index;
  };
  const onVisibleChange = (visible: boolean) => {
    if (!visible) {
      moreIndex.value = -1;
    }
  };
  const getCardDetails = (item: any) => {
    const requestGeneration = ++detailRequestGeneration;
    activeKnowledgeId = item.id;
    chunkRequestGeneration++;
    Object.assign(details, {
      detailLoading: true,
      detailLoadError: false,
      documentLabel: "",
      documentInfo: {},
      updated_at: "",
      total: 0,
      title: "",
      time: "",
      md: [],
      id: "",
      type: "",
      source: "",
      channel: "",
      file_type: "",
      description: "",
      summary_status: "",
      parse_status: "",
      error_message: "",
	  custom_metadata: {},
      chunkLoadError: "",
      tags: item?.tags ? [...item.tags] : [],
    });
    getKnowledgeDetails(item.id)
      .then((result: any) => {
        if (requestGeneration !== detailRequestGeneration || activeKnowledgeId !== item.id) return;
        if (result.success && result.data) {
          const { data } = result;
          const currentKB = route.params?.kbId
          if (currentKB && data.knowledge_base_id && data.knowledge_base_id !== currentKB) {
            chunkRequestGeneration++
            details.md = []
            details.chunkLoading = false
            details.total = 0
            details.detailLoadError = true
            return
          }
          Object.assign(details, {
            title: data.file_name || data.title || data.source || t('knowledgeBase.untitledDocument'),
            time: formatStringDate(new Date(data.updated_at)),
            updated_at: data.updated_at,
            documentInfo: {
              ...data.custom_metadata,
              document_state: data.document_state, document_features: data.document_features,
              effective_from: data.effective_from, valid_through: data.valid_through,
              document_term: data.document_term, replaced_on: data.replaced_on,
              document_number: data.document_number || data.custom_metadata?.document_number,
              document_version: data.document_version || data.custom_metadata?.document_version,
              document_issuer: data.document_issuer || data.custom_metadata?.document_issuer,
            },
            documentLabel: data.document_state ? [
              documentStatus(data), data.document_version, data.document_issuer, data.document_number,
              data.effective_from && (data.effective_from + ' 生效'),
              data.valid_through ? ('有效至 ' + data.valid_through) : data.document_term === 'long' ? '长期有效' : data.document_term === 'unknown' ? '有效期未明确' : '',
              data.replaced_on && (data.replaced_on + ' 被替代'), data.withdrawn_on && (data.withdrawn_on + ' 废止'),
            ].filter(Boolean).join(' · ') : '',
            id: data.id,
            type: data.type || 'file',
            source: data.source || '',
            channel: data.channel || '',
            file_type: data.file_type || '',
            description: data.description || '',
            summary_status: data.summary_status || '',
            parse_status: data.parse_status || '',
            error_message: data.error_message || '',
			custom_metadata: data.custom_metadata || {},
            tags: data.tags?.length ? data.tags : (item?.tags || []),
          });
        } else {
          details.detailLoadError = true;
        }
      })
      .catch(() => {
        if (requestGeneration === detailRequestGeneration) details.detailLoadError = true;
      })
      .finally(() => {
        if (requestGeneration === detailRequestGeneration) details.detailLoading = false;
      });
    getfDetails(item.id, 1);
  };
  
  const getfDetails = (id: string, page: number) => {
    const requestGeneration = ++chunkRequestGeneration;
    details.chunkLoading = true;
    details.chunkLoadError = "";
    getKnowledgeDetailsCon(id, page)
      .then((result: any) => {
        if (requestGeneration !== chunkRequestGeneration || activeKnowledgeId !== id) return;
        if (result.success && result.data) {
          const { data, total: totalResult } = result;
          details.md = data;
          details.total = totalResult;
        } else {
          details.chunkLoadError = result?.message || result?.error?.message || t('knowledgeBase.chunkLoadFailed');
        }
      })
      .catch((err: any) => {
        if (requestGeneration !== chunkRequestGeneration || activeKnowledgeId !== id) return;
        details.chunkLoadError = err?.message || t('knowledgeBase.chunkLoadFailed');
        console.error("[ChunkLoad] failed", {
          knowledgeId: id,
          page,
          error: err,
        });
      })
      .finally(() => {
        if (requestGeneration === chunkRequestGeneration) {
          details.chunkLoading = false;
        }
      });
  };
  return {
    cardList,
    moreIndex,
    getKnowled,
    details,
    openMore,
    onVisibleChange,
    getCardDetails,
    total,
    getfDetails,
  };
}
