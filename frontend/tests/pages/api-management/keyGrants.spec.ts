import assert from 'node:assert/strict'
import test from 'node:test'
import { apiScopes, keyGrantError, sameAppScopes, type ApiKey, type ReleasedAgent } from '@/api/apiManagement'
import { grantFields, initialGrants, toggleRows } from '@/pages/api-management/keyGrants'

const apps: ReleasedAgent[] = [
  { id: '10', name: '客服', mode: 'harness' },
  { id: '11', name: '摘要', mode: 'workflow' },
]
const key: ApiKey = {
  id: '123', name: '测试', masked_key: '****', enabled: true, revision: 1,
  issuer_valid: true, created_at: '2026-12-21', app_ids: ['10', '11'], scopes: ['agents:run'],
}
const all = apiScopes.map(item => item.value)
const mixed = { '10': ['agents:read', 'agents:run'], '11': ['runs:read'] }

test('新建默认全部智能体但不预授接口权限，旧名单包含所有已发布智能体也不会扩权', () => {
  for (const catalog of [[], apps]) {
    assert.deepEqual(initialGrants(catalog), { scopes: [], allApps: true, rows: {} })
    assert.deepEqual(initialGrants(catalog, { ...key, all_apps: true, app_ids: [] }), { scopes: key.scopes, allApps: true, rows: {} })
  }
  const draft = initialGrants(apps, key)
  assert.deepEqual(draft, { scopes: key.scopes, allApps: false, rows: { '10': key.scopes, '11': key.scopes } })
  assert.deepEqual(grantFields(false, all, draft.rows), { all_apps: false, scopes: key.scopes, app_ids: key.app_ids })
  assert.deepEqual(grantFields(true, key.scopes, mixed), { all_apps: true, scopes: key.scopes, app_ids: [] })
  assert.deepEqual(initialGrants([], key), { scopes: key.scopes, allApps: false, rows: {} })
})

test('单元格切换不联动其他行，清空最后一个权限后移除授权，空表不能保存', () => {
  const initial = initialGrants(apps, key).rows
  const changed = toggleRows(initial, ['11'], ['agents:read'])
  assert.deepEqual(changed, { '10': ['agents:run'], '11': ['agents:run', 'agents:read'] })
  assert.deepEqual(key.scopes, ['agents:run'])
  assert.ok(!sameAppScopes(initial, changed))
  assert.ok(sameAppScopes(initial, toggleRows(changed, ['11'], ['agents:read'])))
  const cleared = toggleRows(initial, ['10', '11'], ['agents:run'])
  assert.deepEqual(cleared, {})
  assert.ok(keyGrantError({ ...key, ...grantFields(false, all, cleared) }))
})

test('行、列及筛选批量授权支持部分选中、全选与取消，只修改目标区域', () => {
  const ids = key.app_ids
  const column = toggleRows(mixed, ids, ['agents:read'])
  assert.deepEqual(column, { '10': mixed[10], '11': ['runs:read', 'agents:read'] })
  assert.deepEqual(toggleRows(column, ids, ['agents:read']), { '10': ['agents:run'], '11': ['runs:read'] })
  const result = toggleRows({ ...mixed, '12': ['agents:run'] }, ids, all)
  assert.ok(sameAppScopes(result, { '10': all, '11': all, '12': ['agents:run'] }))
  assert.deepEqual(toggleRows(result, ids, all), { '12': ['agents:run'] })
  assert.deepEqual(toggleRows(result, ['10'], all)['10'], undefined)
  assert.deepEqual(toggleRows(mixed, [], all), mixed)
})

test('逐行权限保存和重开保持对应关系，下架后不会把缺失的权限并入其他行', () => {
  const input = grantFields(false, all, mixed)
  assert.deepEqual(input, { all_apps: false, scopes: [], app_ids: [], app_scopes: mixed })
  const saved = { ...key, ...input }
  assert.equal(keyGrantError(saved), '')
  assert.deepEqual(initialGrants(apps, saved).rows, mixed)
  const visible = initialGrants([apps[1]], saved)
  assert.deepEqual(grantFields(false, [], visible.rows), { all_apps: false, scopes: mixed[11], app_ids: ['11'] })
})
