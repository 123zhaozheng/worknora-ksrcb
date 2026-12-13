import type { ParserEngineInfo } from '@/api/system'

type Engine = Pick<ParserEngineInfo, 'Name' | 'FileTypes' | 'Available'>
type Rule = { file_types: string[]; engine: string }

export function supportedParserTypes(engines: Engine[], rules: Rule[] = []) {
  const selected = new Map<string, string>()
  for (const rule of rules) {
    for (const ext of rule.file_types) selected.set(ext, rule.engine)
  }
  const supported = new Set<string>()
  for (const engine of engines) {
    if (engine.Available === false) continue
    for (const ext of engine.FileTypes || []) {
      if (!selected.get(ext) || selected.get(ext) === engine.Name) supported.add(ext)
    }
  }
  return supported
}

export function missingParserTypes(engines: Engine[], supported: Set<string>) {
  const declared = new Set(engines.flatMap(engine => engine.FileTypes || []))
  return [...declared].filter(ext => ext !== 'url' && !supported.has(ext)).sort()
}
