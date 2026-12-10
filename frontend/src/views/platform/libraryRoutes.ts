// These routes share the knowledge-only frame. Other installations may still
// enable native WeKnora applications; don't mount their tools in this frame.
export function isLibraryRoute(name: unknown) {
  return ['knowledgeBaseList', 'knowledgeBaseDetail', 'departmentWorkspace', 'controlledKnowledgeWorkspace', 'grantedLibraryReader', 'connectors', 'settings'].includes(String(name))
}
