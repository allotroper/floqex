import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { checkTestLayout } from '../test-layout.mjs'

function fixture(t, paths) {
  const root = mkdtempSync(join(tmpdir(), 'floqex-layout-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  for (const file of paths) {
    mkdirSync(join(root, dirname(file)), { recursive: true })
    writeFileSync(join(root, file), '')
  }
  return root
}

test('允许模块独立测试目录，递归发现 Harness 自测，忽略依赖和构建输出', t => {
  const tests = ['scripts/harness/tests/docs.test.mjs', 'scripts/harness/tests/nested/go.test.mjs']
  const root = fixture(t, [
    ...tests, 'api/tests/routes/admin_test.go', 'microservice/tests/app/job_test.go',
    'frontend/tests/pages/home.spec.tsx', 'admin/tests/login.spec.ts',
    'frontend/node_modules/lib/index.test.js', 'admin/dist/users.spec.js',
    'api/app/services/dataset/hit_testing.go',
  ])
  assert.deepEqual(checkTestLayout(root), tests)
})

test('拒绝源码目录里的测试，包括把 tests 嵌入业务包的情况', t => {
  const misplaced = [
    'api/routes/admin_test.go', 'microservice/app/tests/job_test.go',
    'frontend/src/App.spec.tsx', 'admin/src/api.test.ts',
    'scripts/harness/go.test.mjs', '.agents/checks/docs.test.mjs',
  ]
  const root = fixture(t, [...misplaced, 'scripts/harness/tests/layout.test.mjs'])
  assert.throws(() => checkTestLayout(root), error => misplaced.every(file => error.message.includes(file)))
})

test('拒绝没有自测或无法被默认命令执行的 Harness 测试', t => {
  assert.throws(() => checkTestLayout(fixture(t, [])), /未发现检查器自测/)
  assert.throws(() => checkTestLayout(fixture(t, ['scripts/harness/tests/go.spec.ts'])), /未接入/)
})
