import assert from 'node:assert/strict'
import test from 'node:test'
import { validCandidateID } from './bankModelCandidates.ts'

test('候选模型 ID 接受厂商前缀等合法字符，并限制长度和非法路径', () => {
  for (const name of [
    'gpt-4o-mini',
    'vendor/name-v2',
    'qwen2.5:32b',
    '模型_2026/v1',
    'a/b.c_d-e:f@g+h',
    'a'.repeat(100),
  ]) {
    assert.equal(validCandidateID(name), true, name)
  }

  for (const name of [
    '',
    'a'.repeat(101),
    'model name',
    '.hidden',
    '-leading-dash',
    '/leading-slash',
    'trailing-slash/',
    'vendor//name',
    'vendor/./name',
    'vendor/../name',
    'https://example.org/id',
    'model?version=1',
    'model#fragment',
    'model\\name',
  ]) {
    assert.equal(validCandidateID(name), false, name)
  }
})
