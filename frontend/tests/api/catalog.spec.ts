import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { api } from '@/api/client'
import { connectionLabel, mcpApi, type Connection, type McpTool } from '@/api/mcp'
import { listSkills, skillsApi, type Skill } from '@/api/skills'

const tool: McpTool = {
  id: '21', name: 'find', description: '', input_schema: {}, version_id: '201',
  policy: 'confirm', effect: 'read', enabled: true,
}
const builtin: Connection = {
  id: '11', scope: 'builtin', name: '日历', endpoint: '', auth_mode: 'personal', enabled: true,
  revision: 3, credential_configured: false, tools: [tool],
}

test('内置 MCP 只列出可调用工具，工作空间自建服务保留待审核工具', async t => {
  const disabled = { ...tool, id: '22', enabled: false }
  const denied = { ...tool, id: '23', policy: 'deny' }
  const connections = [
    { ...builtin, tools: [tool, disabled, denied] },
    { ...builtin, id: '12', enabled: false },
    { ...builtin, id: '13', tools: [denied] },
    { ...builtin, id: '14', scope: undefined, tools: [disabled] },
  ]
  t.mock.method(api, 'get', async () => ({ data: { data: { can_manage: true, connections } } }))
  const result = await mcpApi('1').catalog(new AbortController().signal)
  assert.equal(result.can_manage, true)
  assert.deepEqual(result.connections.map(row => [row.id, row.scope, row.tools.map(t => t.id)]),
    [['11', 'builtin', ['21']], ['14', 'workspace', ['22']]])
  assert.notEqual(connectionLabel(result.connections[0]), connectionLabel(result.connections[1]))
})

test('MCP 工具按当前启用状态和策略筛选，不依赖目录版本号', async t => {
  const current = { ...tool, version_id: undefined }
  const tools = [current, { ...current, id: '22', enabled: false }, { ...current, id: '23', policy: 'deny' }]
  t.mock.method(api, 'get', async () => ({ data: { data: { connections: [{ ...builtin, tools }] } } }))
  const catalog = await mcpApi('1').catalog(new AbortController().signal)
  assert.deepEqual(catalog.connections[0].tools, [current])
})

test('保存我的凭据后不得把系统连接降为可编辑的工作空间连接', async t => {
  let saved = { ...builtin, credential_configured: true }
  t.mock.method(api, 'put', async () => ({ data: { data: saved } }))
  const client = mcpApi('1')
  assert.equal((await client.credential(builtin, 'example')).scope, 'builtin')
  saved = { ...saved, scope: 'workspace' }
  await assert.rejects(client.credential(builtin, 'example'), /凭据状态/)
})

test('下架系统资源后允许空目录，不补回固定技能或工具', async t => {
  t.mock.method(api, 'get', async () => ({ data: { data: { can_manage: true, skills: null, connections: null } } }))
  assert.deepEqual((await listSkills('1')).skills, [])
  assert.deepEqual((await mcpApi('1').catalog(new AbortController().signal)).connections, [])
})

test('已发布的内置技能展示工具依赖，后台未发布草稿不得展示', async t => {
  const row: Skill = {
    id: '101', name: '日程', description: '汇总日程', scope: 'builtin', source: 'builtin',
    enabled: true, has_draft: false, version_id: '201', revision: 3, required_tool_ids: [tool.id],
  }
  const content = { name: row.name, description: row.description, body: '汇总', files: {}, required_tool_ids: [tool.id] }
  let data: unknown = { skills: [row, { ...row, id: '102', enabled: false }], can_manage: true }
  t.mock.method(api, 'get', async () => ({ data: { data } }))
  assert.deepEqual((await listSkills('1')).skills, [row])
  const detail = () => skillsApi('1').detail(row, new AbortController().signal)
  data = { skill: row, published: content }
  assert.deepEqual((await detail()).published?.required_tool_ids, [tool.id])
  data = { skill: { ...row, has_draft: true }, published: content, draft: content }
  await assert.rejects(detail(), /版本不完整/)
})
