import type { McpEndpoint, McpEndpointToolCatalog, McpEndpointToolGroup } from '@/api/mcp-endpoint'

type EndpointConfig = Pick<McpEndpoint, 'enabled' | 'tools' | 'effective_tools' | 'knowledge_base_ids'>
export type ConfiguredScope = 'selected' | 'workspace'

// Project only publication scope for this tenant. Never keep connection paths, identifiers,
// credential hints, or client activity in the browsing component.
export function summarizeEndpoints(endpoints: readonly EndpointConfig[]): Map<string, ConfiguredScope> {
  const scopes = new Map<string, ConfiguredScope>()
  for (const endpoint of endpoints) {
    if (!endpoint.enabled) continue
    const scope = endpoint.knowledge_base_ids?.length ? 'selected' : 'workspace'
    for (const name of endpoint.effective_tools ?? endpoint.tools ?? []) {
      if (scopes.get(name) !== 'workspace') scopes.set(name, scope)
    }
  }
  return scopes
}

export function groupKnowledgeTools(catalog: McpEndpointToolCatalog, configured: ReadonlyMap<string, ConfiguredScope> | null, configuredOnly: boolean) {
  const knowledgeGroups = new Set<McpEndpointToolGroup>(['retrieve', 'wiki', 'ingest'])
  return catalog.groups.filter(group => knowledgeGroups.has(group)).map(group => ({
    group,
    tools: catalog.tools.filter(tool => tool.group === group &&
      (!configuredOnly || configured?.has(tool.name))),
  })).filter(section => section.tools.length > 0)
}
