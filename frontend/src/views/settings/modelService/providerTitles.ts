import type { Connection } from '@/api/bankModelService'

type NamedConnection = Pick<Connection, 'id' | 'display_name' | 'provider' | 'base_url'>

// Older deployments can generate display names from the gateway itself.
// Do not write aliases to the connection or use them as request identifiers.
function isEndpoint(name: string, base: string) {
  if (!name || /(?:^|\s)(?:[a-z][a-z\d+.-]*:)?\/\//i.test(name)) return true
  if (/^(?:localhost|(?:\d{1,3}\.){3}\d{1,3}|[\w-]+:\d+|\[?[\da-f:]*:[\da-f:]*:[\da-f:]+\]?)(?::\d+)?(?:[/?#]|$)/i.test(name)) return true
  if (/^(?:[\w-]+\.)+[a-z][a-z\d-]+\.?(?::\d+)?(?:[/?#]|$)/i.test(name)) return true
  if (!base) return false
  try {
    const url = new URL(base)
    const key = name.toLowerCase().replace(/\/+$/, '')
    return key === url.host || key === url.hostname || key === url.hostname.replace(/^\[|\]$/g, '')
  } catch {
    return name === base
  }
}

export function providerTitles(
  connections: readonly NamedConnection[],
  providerLabel: (provider: string) => string,
  fallback: string,
): ReadonlyMap<string, string> {
  const names = new Map<string, string>()
  const aliases = new Map<string, string[]>()
  const reserved = new Set<string>()
  for (const item of connections) {
    const name = item.display_name.trim()
    if (!isEndpoint(name, item.base_url)) {
      names.set(item.id, name)
      reserved.add(name)
      continue
    }
    const label = providerLabel(item.provider).trim()
    const alias = isEndpoint(label, '') ? fallback : label
    const ids = aliases.get(alias) ?? []
    ids.push(item.id)
    aliases.set(alias, ids)
  }
  // Number collisions against the whole inventory, not just a filtered group.
  for (const [alias, ids] of aliases) {
    let serial = 1
    for (const id of ids.sort()) {
      let name = alias
      if (ids.length > 1 || reserved.has(alias)) {
        do { name = alias + ' · ' + serial++ } while (reserved.has(name))
      }
      names.set(id, name)
      reserved.add(name)
    }
  }
  return names
}
