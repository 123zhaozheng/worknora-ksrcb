import { h } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { useEditorResourcesStore } from '@/stores/editorResources'
import { useUIStore } from '@/stores/ui'
import { kbFileTypeVerification } from '@/utils'
import { missingParserTypes } from './parserAvailability'

export const UPLOAD_VIDEO_EXTENSIONS = ['mp4', 'mov', 'avi', 'mkv', 'webm', 'wmv', 'flv']

export function getUploadFileExt(file: File): string {
  const dot = file.name.lastIndexOf('.')
  if (dot < 0) return ''
  return file.name.substring(dot + 1).toLowerCase()
}

export function getUploadFileKey(file: File): string {
  const path = (file as File & { webkitRelativePath?: string }).webkitRelativePath || ''
  return `${path || file.name}\0${file.size}`
}

export interface FilterUploadFilesOptions {
  supportedFileTypes?: Set<string> | string[]
  missingTypes?: Set<string>
  fromFolder?: boolean
  multiFile?: boolean
}

export interface FilterUploadFilesResult {
  validFiles: File[]
  missingExtensions: string[]
  skippedCount: number
  videoFilteredCount: number
  hiddenFileCount: number
}

export function filterUploadFiles(
  files: FileList | File[],
  options: FilterUploadFilesOptions = {},
): FilterUploadFilesResult {
  const list = Array.from(files)
  const dynamicTypesRaw = options.supportedFileTypes
    ? options.supportedFileTypes instanceof Set
      ? options.supportedFileTypes
      : new Set(options.supportedFileTypes)
    : undefined
  // An empty set means the parser-engine list hasn't loaded yet (race with the
  // async fetch on mount). Treat it as "unknown" and fall back to the default
  // whitelist instead of rejecting every file as unsupported.
  const dynamicTypes = dynamicTypesRaw && dynamicTypesRaw.size > 0 ? dynamicTypesRaw : undefined

  const validFiles: File[] = []
  const missingExtensions: string[] = []
  let skippedCount = 0
  let videoFilteredCount = 0
  let hiddenFileCount = 0
  const multiFile = options.multiFile ?? list.length > 1

  for (const file of list) {
    if (options.fromFolder) {
      const relativePath = (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name
      if (relativePath.split('/').some(part => part.startsWith('.'))) {
        hiddenFileCount++
        continue
      }
    }

    const fileExt = getUploadFileExt(file)
    if (UPLOAD_VIDEO_EXTENSIONS.includes(fileExt)) {
      videoFilteredCount++
      continue
    }

    if (options.missingTypes?.has(fileExt)) {
      missingExtensions.push(fileExt)
      continue
    }

    if (kbFileTypeVerification(file, multiFile, dynamicTypes)) {
      skippedCount++
      continue
    }

    validFiles.push(file)
  }

  return { validFiles, missingExtensions, skippedCount, videoFilteredCount, hiddenFileCount }
}

export function useUploadFileSelection() {
  const { t } = useI18n()
  const auth = useAuthStore()
  const ui = useUIStore()
  const resources = useEditorResourcesStore()

  return (files: FileList | File[], supported: Set<string> | string[], fromFolder = false) => {
    const missingTypes = new Set(missingParserTypes(resources.parserEngines, new Set(supported)))
    const { validFiles, missingExtensions, skippedCount, videoFilteredCount } = filterUploadFiles(files, {
      supportedFileTypes: supported, missingTypes, fromFolder,
    })
    if (missingExtensions.length) {
      const extensions = [...new Set(missingExtensions)].map(ext => `.${ext}`).join('、')
      const message = t('knowledgeBase.filesSkippedNoEngine', { count: missingExtensions.length })
      MessagePlugin.warning({
        duration: 8000,
        closeBtn: true,
        content: () => h('span', [
          `${message}（${extensions}）。`,
          auth.isSystemAdmin
            ? h('button', {
                type: 'button',
                style: { color: 'var(--td-brand-color)', cursor: 'pointer', background: 'none', border: 0, padding: 0 },
                onClick: () => { if (auth.isSystemAdmin) ui.openSettings('parser') },
              }, t('knowledgeBase.goToParserSettings'))
            : '请联系系统管理员配置解析引擎。',
        ]),
      })
    }
    if (videoFilteredCount) {
      MessagePlugin.warning(t('knowledgeBase.videosFilteredNoVLM', { count: videoFilteredCount }))
    }
    if (skippedCount && files.length > 1) {
      MessagePlugin.warning(`已跳过 ${skippedCount} 个文件，请检查文件格式和大小。`)
    }
    return validFiles
  }
}
