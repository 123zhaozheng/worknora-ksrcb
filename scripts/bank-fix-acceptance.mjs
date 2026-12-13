import { readFileSync } from 'node:fs'

const [frontendPath, ...backendPaths] = process.argv.slice(2)
if (!backendPaths.length) {
  console.error('用法  node scripts/bank-fix-acceptance.mjs <npm test 日志> <go test -v 日志> [补测日志…]')
  process.exit(2)
}

const read = path => readFileSync(path, 'utf8').replace(/\r\n/g, '\n')
const frontend = read(frontendPath)
const errors = []
const counts = Object.fromEntries([...frontend.matchAll(/^ℹ (\w+) (\d+)$/gm)].map(match => [match[1], Number(match[2])]))
if (!counts.tests || counts.pass !== counts.tests || counts.fail !== 0 || counts.skipped !== 0 || counts.cancelled !== 0) {
  errors.push('前端测试汇总不完整，或有失败、取消、跳过')
}

const passed = new Set()
const metrics = new Set()
for (const path of backendPaths) {
  const log = read(path)
  if (!/^ok\s+\S+/m.test(log) || /^(?:FAIL\b|\s*--- (?:FAIL|SKIP):)/m.test(log)) {
    errors.push('后端日志缺少成功汇总，或有失败、跳过')
  }
  for (const match of log.matchAll(/^\s*--- PASS: (\S+) /gm)) passed.add(match[1])
  let engine
  for (const line of log.split('\n')) {
    if (line.startsWith('=== RUN')) engine = line.match(/^=== RUN\s+TestBankAnswerEvaluation\/(sqlite|postgres)$/)?.[1]
    if (!line.includes('bank-50 recall@5=')) continue
    if (!engine || !line.includes('recall@5=30/30 vector@5=30/30 citations=30/30 rejected=20/20 unsupported=0 false_rejections=0 exposures=0 ')) {
      errors.push('50 题评测结果不达标，或无法识别数据库')
    } else {
      metrics.add(engine)
    }
  }
}

const required = [
  'TestBankRegressionHybridSearch/postgres/native_postgres',
  'TestBankConfigRouteBoundary', 'TestBankConfigBankAdminNotNativeOwner',
  'TestDepartmentLibraryGetsDefaultEmbedding', 'TestUpdateBuiltinModel_RequiresSystemAdmin',
  'TestSensitiveNumbers', 'TestSensitiveScopeAndStatus', 'TestSensitiveManualAndErrors',
  'TestSharedPersonalReadOnly/postgres', 'TestConnectorRechecksSharingBeforeCommit/postgres',
  'TestResolveKBPermissionMatrix', 'TestKeywordScoreCatalogCompatibility',
]
for (const engine of ['sqlite', 'postgres']) {
  if (!metrics.has(engine)) errors.push(`缺少 ${engine} 的 50 题结果`)
  for (const suite of ['AnswerEvaluation', 'AnswerAudit', 'AnswerFailures', 'AnswerVariants', 'RegistrationRoundTrip', 'Governance', 'RegressionHybridSearch']) {
    required.push(`TestBank${suite}/${engine}`)
  }
}
for (const name of required) if (!passed.has(name)) errors.push(`未通过 ${name}`)
if (errors.length) {
  console.error(errors.join('\n'))
  process.exit(1)
}
console.log(`前端 ${counts.tests} 项通过，后端 ${required.length} 个指定检查点通过，双库各 50 题通过。空库首装和页面证据需另核。`)
