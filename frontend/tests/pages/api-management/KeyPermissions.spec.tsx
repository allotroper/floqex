import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { apiScopes, type ReleasedAgent } from '@/api/apiManagement'
import KeyPermissions from '@/pages/api-management/KeyPermissions'
import { initialGrants, toggleRows, type GrantDraft } from '@/pages/api-management/keyGrants'

const apps: ReleasedAgent[] = [
  { id: '10', name: '售前咨询', mode: 'harness' },
  { id: '11', name: '合同摘要', mode: 'workflow' },
]

function render(draft: GrantDraft, busy = false, catalog = apps) {
  const html = renderToStaticMarkup(<KeyPermissions apps={catalog} draft={draft} busy={busy} onChange={() => {}} />)
  const body = html.match(/<tbody>(.*?)<\/tbody>/s)?.[1] ?? ''
  const rows = [...body.matchAll(/<tr>(.*?)<\/tr>/gs)].map(m => m[1])
  const checked = rows.map(row => [...row.matchAll(/<input type="checkbox"[^>]*>/g)].map(m => m[0].includes('checked=')))
  return { html, rows, checked }
}

test('全部智能体只显示一行，四项权限均不预选，说明 MCP 确认范围', () => {
  const { html, rows, checked } = render(initialGrants(apps))
  assert.match(html, /<thead>.*agents:read.*agents:run.*runs:read.*确认 MCP 调用.*runs:approve.*操作.*<\/thead>/s)
  assert.equal(rows.length, 1)
  assert.match(rows[0], /全部智能体.*后续发布.*全选/s)
  assert.deepEqual(checked, [[false, false, false, false]])
  assert.match(html, /需同时勾选「调用智能体」.*本 Key.*管理员审批.*工作空间/)
})

test('指定智能体逐行回显各自权限，保存中禁止批量和单项操作', () => {
  const draft = { allApps: false, scopes: [], rows: { '10': ['agents:run', 'runs:approve'], '11': ['agents:read', 'runs:read'] } }
  const { html, rows, checked } = render(draft, true)
  assert.match(rows[0], /售前咨询/)
  assert.match(rows[1], /合同摘要/)
  assert.deepEqual(checked, [[false, true, false, true], [true, false, true]])
  assert.match(rows[1], /工作流不支持 MCP 调用确认/)
  assert.equal(html.match(/type="checkbox"/g)?.length, 11)
  for (const m of html.matchAll(/<(?:input|button)\b[^>]*>/g)) assert.match(m[0], /disabled=/)
})

const catalog: ReleasedAgent[] = Array.from({ length: 11 }, (_, i) => ({
  id: String(100 + i), name: '智能体 ' + (i + 1), mode: i % 2 ? 'harness' : 'workflow',
}))

test('指定智能体每页最多 5 个，单页和空结果显示禁用的分页，仅全部模式隐藏分页', () => {
  const draft = { ...initialGrants(catalog), allApps: false }
  assert.doesNotMatch(render(initialGrants(catalog), false, catalog).html, /智能体分页/)
  for (const size of [0, 1, 5]) {
    const { html } = render(draft, false, catalog.slice(0, size))
    const nav = html.match(/<nav[^>]*aria-label="智能体分页"[^>]*>(.*?)<\/nav>/s)?.[1] ?? ''
    assert.ok(nav.includes('第 1 / 1 页（共 ' + size + ' 条）'))
    assert.match(nav, /<button[^>]*disabled=""[^>]*>上一页<\/button>/)
    assert.match(nav, /<button[^>]*disabled=""[^>]*>下一页<\/button>/)
    assert.doesNotMatch(html, /顶部全选和表头勾选适用于所有页/)
  }
  const { rows, html } = render(draft, false, catalog)
  assert.equal(rows.length, 5)
  assert.match(rows[4], /智能体 5/)
  assert.doesNotMatch(html, /智能体 6/)
  assert.match(html, /<nav class="api-grant-pages" aria-label="智能体分页">/)
  assert.match(html, /pagination--in-card/)
  assert.match(html, /第 1 \/ 3 页（共 11 条）/)
  assert.match(html, /顶部全选和表头勾选适用于所有页/)
})

test('全选与列状态跨页统计，已选总数包含后续页，保存中禁用分页', () => {
  const agents = catalog.slice(0, 6)
  const permissions = apiScopes.map(scope => scope.value)
  const firstPage = toggleRows({}, agents.slice(0, 5), permissions)
  const draft = { allApps: false, scopes: [], rows: firstPage }
  const partial = render(draft, false, agents)
  assert.match(partial.html, /已选 5 \/ 6/)
  assert.match(partial.html, />全选权限<\/button>/)
  assert.doesNotMatch(partial.html.match(/<thead>.*?<\/thead>/s)?.[0] ?? '', /checked=/)
  const all = toggleRows(firstPage, [agents[5]], permissions)
  const complete = render({ ...draft, rows: all }, true, agents)
  assert.match(complete.html, /已选 6 \/ 6/)
  assert.match(complete.html, />取消全选<\/button>/)
  assert.equal(complete.html.match(/<thead>.*?<\/thead>/s)?.[0].match(/checked=/g)?.length, 4)
  assert.match(complete.html, /<fieldset disabled="">.*上一页.*下一页.*<\/fieldset>/s)
})

test('仅工作流时 MCP 确认列禁用，其他权限均勾选后仍可取消全选', () => {
  const onlyWorkflow = [apps[1]]
  const rows = toggleRows({}, onlyWorkflow, apiScopes.map(scope => scope.value))
  const { html, checked } = render({ allApps: false, scopes: [], rows }, false, onlyWorkflow)
  assert.deepEqual(checked, [[true, true, true]])
  assert.match(html, />取消全选<\/button>/)
  const header = html.match(/<thead>.*?<\/thead>/s)?.[0] ?? ''
  assert.equal(header.match(/disabled=""/g)?.length, 1)
  assert.match(header, /disabled="".*确认 MCP 调用.*runs:approve/)
})
