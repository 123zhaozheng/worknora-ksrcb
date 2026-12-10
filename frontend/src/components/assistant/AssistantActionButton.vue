<template>
  <AssistantButton v-if="!libraryWorkspace && assistant.pageAccess" :label="label" :disabled="disabled" :icon-only="iconOnly"
    :title="iconOnly ? label : assistant.displayName || t('assistant.title')" @click.stop="askAssistant" />
</template>

<script setup lang="ts">
import { inject, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAssistantStore, type AssistantPageSelection } from '@/stores/assistant'
import AssistantButton from './AssistantButton.vue'

const { t } = useI18n()
const libraryWorkspace = inject<Readonly<Ref<boolean>> | null>('library:workspace', null)
const assistant = useAssistantStore()
const props = defineProps<{
  label: string
  query: string
  iconOnly?: boolean
  selection?: AssistantPageSelection
  disabled?: boolean
}>()

function askAssistant() {
  assistant.setPageSelection(props.selection?.text.trim() ? { ...props.selection } : null)
  assistant.restorePageContext()
  assistant.ask(props.query)
}
</script>
