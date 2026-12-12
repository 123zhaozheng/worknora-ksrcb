// Shell-level library creation, so the sidebar and the list pages share one flow.
import { ref } from 'vue'
import { useUIStore } from '@/stores/ui'

const departmentDialog = ref(false)
/** Bumped after a library is created; list pages watch it to reload. */
const libraryRevision = ref(0)

export function useLibraryActions() {
  const ui = useUIStore()
  return {
    departmentDialog,
    libraryRevision,
    /** Personal libraries keep the native create flow (BankLibraryEditor). */
    createPersonal: () => ui.openCreateKB('document'),
    createDepartment: () => { departmentDialog.value = true },
    librariesChanged: () => { libraryRevision.value++ },
  }
}
