import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { StaticRouter } from 'react-router-dom/server'
import { api } from '@/api/client'
import { harnessApi, type HarnessDraft, type Role } from '@/api/harness'
import McpBindings from '@/pages/harness/McpBindings'
import { sameSettings } from '@/pages/harness/RoleSettings'

const binding = { connection_id: '2000000000000000101', tool_id: '2000000000000000102' }
const pinned = { ...binding, tool_version_id: '999', follow_latest: false }
const latest = { ...binding, tool_version_id: '', follow_latest: true }
const role: Role = {
  id: 'root', name: '主智能体', prompt: '', provider_id: '', model_id: '', required: true,
  mcp_bindings: [pinned], skill_bindings: [{ skill_id: '31', version_id: '32', mode: 'always' }],
  workflows: { pre: [{ id: 'check', app_id: '41', version_id: '42', follow_latest: false }] },
}

test('MCP 编排读取历史绑定时只展示工具，提示自动采用最新策略', () => {
  for (const row of [pinned, latest, binding]) {
    const html = renderToStaticMarkup(<StaticRouter location="/workspaces/10/apps/20/harness">
      <McpBindings workspace="10" value={[row]} onChange={() => assert.fail()} />
    </StaticRouter>)
    assert.match(html, /移除工具/)
    assert.match(html, /最新策略/)
    assert.doesNotMatch(html, /固定版本|跟随最新|更新到最新|旧版本|999|checkbox/)
  }
})

test('MCP 保存核对服务和工具 ID，忽略历史版本标记和顺序', () => {
  for (const row of [latest, binding, { ...pinned, tool_version_id: '1000' }]) {
    assert.equal(sameSettings(role, { ...role, mcp_bindings: [row] }), true)
  }
  const other = { ...pinned, connection_id: 'second' }
  const pair = { ...role, mcp_bindings: [pinned, other] }
  assert.equal(sameSettings(pair, { ...role, mcp_bindings: [other, latest] }), true)
  for (const rows of [[], [other], [{ ...pinned, tool_id: 'changed' }]]) {
    assert.equal(sameSettings(role, { ...role, mcp_bindings: rows }), false)
  }
  assert.equal(sameSettings(pair, { ...role, mcp_bindings: [latest, latest] }), false)
})

test('主角色和子角色保存时统一请求最新 MCP 策略，不改动技能、工作流和引用智能体的版本', async t => {
  const draft: HarnessDraft = {
    revision: 1, root_role: role, roles: [
      { ...role, id: 'child', mcp_bindings: [binding] },
      { ...role, id: 'reference', app_id: '51', version_id: '52', follow_latest: false, mcp_bindings: [] },
    ],
    layout: {}, delegations: [], limits: { max_steps: 12, max_children: 2, max_depth: 3 }, failure_policy: 'required',
  }
  const before = structuredClone(draft)
  let saved: HarnessDraft | undefined
  t.mock.method(api, 'put', async (_url: string, body: HarnessDraft) => {
    saved = body
    return { data: { data: body, status: 0 } }
  })
  await harnessApi('10', '20').save(draft)
  assert.deepEqual(draft, before)
  assert.deepEqual(saved, {
    ...before, include_steps: false, root_role: { ...before.root_role, mcp_bindings: [latest] },
    roles: [{ ...before.roles[0], mcp_bindings: [latest] }, before.roles[1]],
  })
})
