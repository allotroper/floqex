import { readdirSync } from 'node:fs'
import { join } from 'node:path'

const skipDirs = new Set(['.git', 'node_modules', 'vendor', 'dist', 'coverage', 'tmp', '.tmp'])
const runtimeDirs = new Set(['api/storage', 'microservice/storage', 'docker/volumes'])
const testFile = /(?:_test\.go|\.(?:spec|test|e2e)\.[cm]?[jt]sx?)$/
const modules = ['api', 'microservice', 'frontend', 'admin', 'scripts/harness']

// Walk the working tree so an untracked test is checked before staging, too.
export function checkTestLayout(root) {
  const selfTests = []
  const violations = []
  function visit(dir) {
    for (const entry of readdirSync(join(root, dir), { withFileTypes: true })) {
      const file = dir ? `${dir}/${entry.name}` : entry.name
      if (entry.isDirectory()) {
        if (!skipDirs.has(entry.name) && !runtimeDirs.has(file)) visit(file)
        continue
      }
      if (!testFile.test(entry.name)) continue
      const owner = modules.find(name => file.startsWith(name + '/'))
      if (!owner || !file.startsWith(`${owner}/tests/`)) {
        violations.push(`${file} 应放在 ${owner ? owner + '/tests/' : '所属模块的 tests/'}`)
      } else if (owner === 'scripts/harness') {
        if (file.endsWith('.test.mjs')) selfTests.push(file)
        else violations.push(`${file} 未接入 Harness 自测，请使用 *.test.mjs`)
      }
    }
  }
  visit('')
  if (violations.length) throw new Error(violations.join('\n'))
  if (!selfTests.length) throw new Error('scripts/harness/tests/ 未发现检查器自测')
  return selfTests.sort()
}
