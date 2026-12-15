import type { ModelConfig } from '@/api/model'

export type ModelPolicy = {
  defaults: {
    embedding: string
    rerank: string
  }
}

export function modelName(model: ModelConfig) {
  return model.display_name?.trim() || model.name
}
