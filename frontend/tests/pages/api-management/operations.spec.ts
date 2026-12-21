import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { ApiKey, ReleasedAgent } from '@/api/apiManagement'
import { agentsFor, emptyParams, exampleCode, operationsFor } from '@/pages/api-management/operations'

const apps: ReleasedAgent[] = [
  { id: '1700000000000000001', mode: 'workflow', name: '工作流' },
  { id: '1700000000000000002', mode: 'harness', name: '协作' },
  { id: '1700000000000000003', mode: 'workflow', name: '其他' },
]
const grant: ApiKey = {
  id: '123', name: '测试', masked_key: 'flq_demo••••demo', enabled: true, issuer_valid: true,
  revision: 2, created_at: '', app_ids: [apps[0].id], scopes: ['agents:run', 'runs:read'],
}
const base = 'https://gateway.example.com:8443/gateway/api/v1/external'

test('按 Key 的接口权限和应用类型共同筛选，失效或下架时不扩大授权', () => {
  const available = (key?: ApiKey) => operationsFor(apps, key).map(op => op.id)
  assert.deepEqual(available(), ['workflow', 'harness', 'result', 'list'])
  assert.deepEqual(available(grant), ['workflow'])
  assert.deepEqual(agentsFor('workflow', apps, grant), [apps[0]])
  assert.deepEqual(agentsFor('harness', apps, grant), [])
  const harness = { ...grant, app_ids: [apps[1].id] }
  assert.deepEqual(available(harness), ['harness', 'result'])
  assert.deepEqual(available({ ...harness, scopes: ['runs:read'] }), ['result'])
  assert.deepEqual(available({ ...harness, scopes: ['agents:read'] }), ['list'])
  for (const changes of [{ app_ids: ['100'] }, { enabled: false }, { issuer_valid: false }]) {
    assert.deepEqual(available({ ...grant, ...changes }), [])
  }
})

test('代码示例使用实际路径和原始问题，单引号转义，密钥从环境变量读取', () => {
  const params = { ...emptyParams, appId: apps[1].id, query: "  Bob's\n反馈  ", requestId: 'meeting-01' }
  const { curl, node } = exampleCode(base, 'harness', params)
  for (const code of [curl, node]) {
    assert.ok(code.includes(base + '/agents/' + apps[1].id + '/runs'))
    assert.match(code, /FLOQEX_API_KEY/)
    assert.ok(code.includes('meeting-01'))
    assert.doesNotMatch(code, /conversation_id/)
  }
  assert.ok(curl.includes("  Bob'\\''s\\n反馈  "))
  assert.ok(node.includes(JSON.stringify(params.query)))
  assert.ok(!exampleCode(base, 'list', params).curl.includes(' -d '))
})

test('调试参数缺失或任务 ID 不是数字时，代码示例只使用安全的路径占位符', () => {
  const { curl, node } = exampleCode(base, 'result', { ...emptyParams, runId: 'bad/path?value' })
  assert.ok(curl.includes('/agents/$AGENT_ID/runs/$RUN_ID'))
  assert.ok(node.includes('process.env.AGENT_ID'))
  assert.ok(node.includes('process.env.RUN_ID'))
  assert.ok(!curl.includes('bad/path') && !node.includes('bad/path'))
})
