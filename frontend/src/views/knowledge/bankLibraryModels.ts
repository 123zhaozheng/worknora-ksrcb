import { selectInitialModelId, type ModelDefaultCandidate } from '../../utils/modelDefaults'

type LibraryModel = ModelDefaultCandidate & { is_builtin?: boolean }

export function libraryModelId(models: readonly LibraryModel[], type: 'Embedding' | 'KnowledgeQA') {
  const matching = models.filter(model => model.type === type)
  const workspace = matching.filter(model => model.default_for?.includes(type))
  const shared = matching.filter(model => model.is_builtin)
  const defaults = shared.filter(model => model.is_default)
  const candidates = workspace.length ? workspace : defaults.length ? defaults : shared.filter(model => model.status === 'active')
  if (candidates.length !== 1 || candidates[0].status !== 'active') return null
  return selectInitialModelId(candidates, type)
}
