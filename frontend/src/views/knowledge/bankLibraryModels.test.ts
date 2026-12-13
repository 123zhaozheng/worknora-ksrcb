import test from 'node:test'
import assert from 'node:assert/strict'
import { libraryModelId } from './bankLibraryModels'

test('新库尊重工作区明确设置，不把个人模型自动选为全行默认项', () => {
  const shared = { id: 'shared', type: 'Embedding', status: 'active', is_builtin: true }
  const personal = { ...shared, id: 'personal', is_builtin: false, is_default: true }
  assert.equal(libraryModelId([personal], 'Embedding'), null)
  assert.equal(libraryModelId([personal, shared], 'Embedding'), 'shared')
  assert.equal(libraryModelId([shared, { ...personal, default_for: ['Embedding'] }], 'Embedding'), 'personal')
  assert.equal(libraryModelId([shared], 'KnowledgeQA'), null)
})

test('缺少、失效和冲突的默认模型不按列表顺序猜测', () => {
  const first = { id: 'one', type: 'KnowledgeQA', status: 'active', is_builtin: true }
  const second = { ...first, id: 'two' }
  assert.equal(libraryModelId([], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, second], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, { ...second, is_default: true }], 'KnowledgeQA'), 'two')
  assert.equal(libraryModelId([{ ...first, is_default: true }, { ...second, is_default: true }], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, { ...second, is_default: true, status: 'download_failed' }], 'KnowledgeQA'), null)
})
