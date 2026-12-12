<script setup lang="ts">
import { useRouter } from 'vue-router'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useLibraryActions } from './libraryActions'
import CreateLibraryDialog from '@/views/knowledge/CreateLibraryDialog.vue'

const router = useRouter()
const resources = useChatResourcesStore()
const { departmentDialog, librariesChanged } = useLibraryActions()
function created(kbId: string) {
  departmentDialog.value = false
  librariesChanged()
  void resources.ensureKnowledgeBases(true).catch(() => {})
  void router.push({ name: 'knowledgeBaseDetail', params: { kbId } })
}
</script>

<template>
  <CreateLibraryDialog v-if="departmentDialog" department @close="departmentDialog=false" @success="created" />
</template>
