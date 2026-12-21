import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ApiKey, ReleasedAgent } from '@/api/apiManagement'
import KeyList from '@/pages/api-management/KeyList'

const apps: ReleasedAgent[] = Array.from({ length: 12 }, (_, i) => ({
  id: String(1000 + i), name: '智能体 ' + (i + 1), mode: 'workflow',
}))
const keys: ApiKey[] = Array.from({ length: 21 }, (_, i) => ({
  id: String(i + 1), name: '服务 ' + (i + 1), revision: 1, masked_key: 'flq_demo1234…',
  issuer_valid: true, enabled: true, created_at: '2026-12-21',
  scopes: ['agents:run'], app_ids: [apps[i % apps.length].id],
}))

function render(page: number, rows = keys, query = '') {
  const html = renderToStaticMarkup(<KeyList catalog={{ apps, keys: rows, can_manage: true }} query={query} page={page}
    createButton={<button>创建 API Key</button>} open={() => {}} readKey={() => {}} onChange={() => {}} />)
  const names = [...html.matchAll(/<strong>(服务 \d+)<\/strong>/g)].map(m => m[1])
  return { html, names }
}

function assertSingleKeyPage(html: string) {
  const nav = html.match(/<nav[^>]*aria-label="API Key 分页"[^>]*>(.*?)<\/nav>/s)?.[1] ?? ''
  assert.match(nav, /第 1 \/ 1 页/)
  assert.match(nav, /<button[^>]*disabled=""[^>]*>上一页<\/button>/)
  assert.match(nav, /<button[^>]*disabled=""[^>]*>下一页<\/button>/)
}

test('API Key 每页 10 条，删除末页最后一条后回到有效页', () => {
  const first = render(1)
  assert.match(first.html, /21 个 API Key/)
  assert.match(first.html, /第 1 \/ 3 页/)
  assert.deepEqual(first.names, keys.slice(0, 10).map(row => row.name))
  assert.deepEqual(render(3).names, ['服务 21'])
  const after = render(3, keys.slice(0, 20))
  assert.match(after.html, /第 2 \/ 2 页/)
  assert.deepEqual(after.names, keys.slice(10, 20).map(row => row.name))
  assertSingleKeyPage(render(1, keys.slice(0, 10)).html)
  const empty = render(1, [])
  assert.match(empty.html, /还没有 API Key.*创建 API Key/)
  assertSingleKeyPage(empty.html)
})

test('先在所有页中匹配名称或授权智能体，再分页，单页和无匹配时保留禁用的翻页按钮', () => {
  assert.deepEqual(render(1, keys, '服务 21').names, ['服务 21'])
  for (const query of [apps[8].name, apps[8].id]) {
    const result = render(1, keys, query)
    assert.deepEqual(result.names, ['服务 9', '服务 21'])
    assertSingleKeyPage(result.html)
  }
  const empty = render(2, keys, '不存在')
  assert.match(empty.html, /没有匹配的 API Key/)
  assertSingleKeyPage(empty.html)
})

test('展开授权智能体明细时单页仍显示页码，上一页和下一页都禁用', () => {
  for (const size of [1, 2, 5]) {
    const app_scopes = Object.fromEntries(apps.slice(0, size).map(app => [app.id, ['agents:read']]))
    const { html } = render(1, [{ ...keys[0], scopes: [], app_ids: [], app_scopes }])
    assertSingleKeyPage(html)
    const nav = html.match(/<nav[^>]*aria-label="[^"]*授权智能体分页"[^>]*>(.*?)<\/nav>/s)?.[1] ?? ''
    assert.match(nav, />1 \/ 1<\/span>/)
    assert.match(nav, /<button[^>]*aria-label="上一页"[^>]*disabled=""/)
    assert.match(nav, /<button[^>]*aria-label="下一页"[^>]*disabled=""/)
  }
})

test('单个 Key 的授权明细每页 5 条，其他页的不可用授权仍触发提醒', () => {
  const app_scopes = Object.fromEntries(apps.map(app => [app.id, ['agents:read']]))
  app_scopes['9999'] = ['agents:run']
  const key = { ...keys[0], all_apps: false, scopes: [], app_ids: [], app_scopes }
  const { html } = render(1, [key])
  assert.match(html, /13 个智能体/)
  assert.match(html, /授权智能体分页/)
  assert.match(html, /1 \/ 3/)
  assert.match(html, /智能体 5<small>agents:read/)
  assert.doesNotMatch(html, /智能体 6/)
  assertSingleKeyPage(html)
  assert.match(html, /含不可用的授权/)
  assert.deepEqual(render(1, [key], apps[11].name).names, [key.name])
})
