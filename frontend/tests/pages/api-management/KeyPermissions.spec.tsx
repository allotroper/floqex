import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ReleasedAgent } from '@/api/apiManagement'
import KeyPermissions from '@/pages/api-management/KeyPermissions'
import { initialGrants, type GrantDraft } from '@/pages/api-management/keyGrants'

const apps: ReleasedAgent[] = [
  { id: '10', name: '售前咨询', mode: 'harness' },
  { id: '11', name: '合同摘要', mode: 'workflow' },
]

function render(draft: GrantDraft, busy = false) {
  const html = renderToStaticMarkup(<KeyPermissions apps={apps} draft={draft} busy={busy} onChange={() => {}} />)
  const body = html.match(/<tbody>(.*?)<\/tbody>/s)?.[1] ?? ''
  const rows = [...body.matchAll(/<tr>(.*?)<\/tr>/gs)].map(m => m[1])
  const checked = rows.map(row => [...row.matchAll(/<input type="checkbox"[^>]*>/g)].map(m => m[0].includes('checked=')))
  return { html, rows, checked }
}

test('全部智能体只显示一行，三项接口权限同列呈现，支持一键全选', () => {
  const { html, rows, checked } = render(initialGrants(apps))
  assert.match(html, /<thead>.*agents:read.*agents:run.*runs:read.*操作.*<\/thead>/s)
  assert.equal(rows.length, 1)
  assert.match(rows[0], /全部智能体.*后续发布.*全选/s)
  assert.deepEqual(checked, [[false, false, false]])
})

test('指定智能体逐行回显各自权限，保存中禁止批量和单项操作', () => {
  const draft = { allApps: false, scopes: [], rows: { '10': ['agents:run'], '11': ['agents:read', 'runs:read'] } }
  const { html, rows, checked } = render(draft, true)
  assert.match(rows[0], /售前咨询/)
  assert.match(rows[1], /合同摘要/)
  assert.deepEqual(checked, [[false, true, false], [true, false, true]])
  assert.equal(html.match(/type="checkbox"/g)?.length, 9)
  for (const m of html.matchAll(/<(?:input|button)\b[^>]*>/g)) assert.match(m[0], /disabled=/)
})
