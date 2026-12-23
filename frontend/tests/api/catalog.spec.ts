import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { api } from '@/api/client'
import { connectionLabel, mcpApi, validApiKeyHeader, type Connection, type McpTool } from '@/api/mcp'
import { listSkills, skillsApi, type Skill } from '@/api/skills'

const tool: McpTool = {
  id: '21', name: 'find', description: '', input_schema: {}, version_id: '201',
  policy: 'confirm', effect: 'read', enabled: true,
}
const builtin: Connection = {
  id: '11', scope: 'builtin', name: '日历', endpoint: '', auth_mode: 'personal', auth_type: 'bearer', enabled: true,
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

test('MCP 只为旧连接推断认证方式，拒绝不兼容的凭据和请求头', async t => {
  const legacy = { ...builtin, auth_type: undefined }
  const service = { ...legacy, auth_mode: 'service', scope: 'workspace', endpoint: 'https://example.com/mcp' }
  let connections: unknown[] = [legacy, service, { ...service, credential_configured: true }]
  t.mock.method(api, 'get', async () => ({ data: { data: { connections } } }))
  const load = () => mcpApi('1').catalog(new AbortController().signal)
  assert.deepEqual((await load()).connections.map(row => row.auth_type), ['bearer', 'none', 'bearer'])
  for (const invalid of [
    { ...service, auth_type: 'other' },
    { ...service, auth_type: 'api_key', api_key_header: 'x-api-key', token: 'example-only' },
    { ...builtin, auth_type: 'none' },
    { ...service, auth_type: 'none', credential_configured: true },
    { ...service, auth_type: 'api_key', api_key_header: 'Authorization' },
    { ...service, auth_type: 'api_key', api_key_header: 'x-api-key\nHost' },
    { ...service, auth_type: 'bearer', api_key_header: 'x-api-key' },
  ]) {
    connections = [invalid]
    await assert.rejects(load(), /MCP/)
  }
})

test('MCP 自定义请求头支持不同命名，禁止覆盖协议和路由字段或注入换行', () => {
  for (const name of ['X-API-Key', 'X-Project-ID', 'Client-Id', 'Vendor-Version', 'apiKey', 'X-Team-Token', 'App-Secret', 'x-auth', 'x'.repeat(61) + 'key']) {
    assert.equal(validApiKeyHeader(name), true, name)
  }
  for (const name of [
    'Host', 'Authorization', 'Cookie', 'x-api-key\r\nTest', 'x'.repeat(62) + 'key', 'X--Key', 'x_api_key',
    'Accept', 'Accept-Encoding', 'Transfer-Encoding', 'X-Forwarded-For', 'Connection', 'Content-Type', 'Origin',
    'X-Rewrite-URL', 'Sec-WebSocket-Protocol', 'X-Forwarded-Key', 'proxy-secret', 'MCP-Auth', 'Sec-WebSocket-Key', 'x-cache-key', 'idempotency-key', 'lock-token',
  ]) assert.equal(validApiKeyHeader(name), false, name)
})

test('MCP 自定义请求头只写入凭据，编辑保留原值并核对响应中的认证方式和请求头', async t => {
  const config = {
    name: '搜索', endpoint: 'https://example.com/mcp', enabled: true,
    auth_mode: 'service', auth_type: 'api_key', api_key_header: 'x-project-id',
  } as const
  const row: Connection = { ...builtin, ...config, scope: 'workspace', credential_configured: true }
  let response: unknown = row
  const calls: unknown[] = []
  const send = async (_url: string, body?: unknown) => {
    calls.push(body)
    return { data: { data: response } }
  }
  t.mock.method(api, 'post', send)
  t.mock.method(api, 'put', send)
  const client = mcpApi('1')
  const input = { ...config, token: 'example-only' }
  const saved = await client.save(input)
  assert.equal('token' in saved, false)
  await client.save(config, saved)
  assert.deepEqual(calls, [input, { ...config, revision: row.revision }])
  response = { ...row, auth_type: 'bearer', api_key_header: undefined }
  await assert.rejects(client.save(config, saved), /认证/)
  response = { ...row, api_key_header: 'x-other-key' }
  await assert.rejects(client.save(config, saved), /认证/)
})

test('MCP 工具按当前启用状态和策略筛选，不依赖目录版本号', async t => {
  const current = { ...tool, version_id: undefined }
  const tools = [current, { ...current, id: '22', enabled: false }, { ...current, id: '23', policy: 'deny' }]
  t.mock.method(api, 'get', async () => ({ data: { data: { connections: [{ ...builtin, tools }] } } }))
  const catalog = await mcpApi('1').catalog(new AbortController().signal)
  assert.deepEqual(catalog.connections[0].tools, [current])
})

test('MCP 工具开关只修改启用状态，编辑策略不会启用已停用的工具', async t => {
  const client = mcpApi('1')
  const row: Connection = { ...builtin, scope: 'workspace', tools: [{ ...tool, policy: 'admin' }] }
  const calls: unknown[] = []
  let result = { ...row, revision: 4, tools: [{ ...row.tools[0], enabled: false }] }
  t.mock.method(api, 'put', async (url: string, body: unknown) => {
    assert.equal(url, '/v1/workspace/1/mcp/connections/11/tools/21')
    calls.push(body)
    return { data: { data: result } }
  })
  const disabled = await client.configure(row, tool.id, { enabled: false })
  result = { ...result, revision: 5, tools: [{ ...result.tools[0], effect: 'write', policy: 'deny' }] }
  const updated = await client.configure(disabled, tool.id, { policy: 'deny', effect: 'write' })
  result = { ...result, revision: 6, tools: [{ ...result.tools[0], enabled: true }] }
  await client.configure(updated, tool.id, { enabled: true })
  assert.deepEqual(calls, [
    { revision: 3, enabled: false, policy: 'admin', effect: 'read' },
    { revision: 4, enabled: false, policy: 'deny', effect: 'write' },
    { revision: 5, enabled: true, policy: 'deny', effect: 'write' },
  ])
})

test('MCP 工具开关拒绝系统服务和未知工具，回包缺失或状态不符不报成功', async t => {
  const client = mcpApi('1')
  const row: Connection = { ...builtin, scope: 'workspace' }
  let result: unknown
  const put = t.mock.method(api, 'put', async () => ({ data: { data: result } }))
  await assert.rejects(client.configure(builtin, tool.id, { enabled: false }), /工具/)
  await assert.rejects(client.configure(row, 'missing', { enabled: false }), /工具/)
  assert.equal(put.mock.callCount(), 0)
  const disabled = { ...tool, enabled: false }
  const saved = { ...row, revision: 4, tools: [disabled] }
  for (result of [{ ...saved, id: 'wrong' }, { ...saved, revision: 3 }, { ...saved, tools: [] },
    { ...saved, tools: [tool] }, { ...saved, tools: [{ ...disabled, id: 'wrong' }] },
    { ...saved, tools: [{ ...disabled, policy: 'auto' }] }, { ...saved, tools: [{ ...disabled, effect: 'write' }] }]) {
    await assert.rejects(client.configure(row, tool.id, { enabled: false }), /核对/)
  }
})

test('MCP 已同步但停用的工具不算新增，普通同步不发送启用参数', async t => {
  const tools: McpTool[] = ['deny', 'auto', 'confirm', 'admin'].map((policy, i) => ({
    ...tool, id: String(10 + i), name: 'tool_' + i, enabled: false, policy: policy as McpTool['policy'],
  }))
  const row: Connection = { ...builtin, scope: 'workspace', auth_mode: 'service', auth_type: 'none', tools }
  const preview = { preview_id: 'a'.repeat(64), added: [], changed: [], removed: [], unchanged: 4 }
  const calls: unknown[] = []
  t.mock.method(api, 'post', async (url: string, body: unknown) => {
    if (url.endsWith('/preview')) return { data: { data: preview } }
    calls.push(body)
    return { data: { data: { ...row, revision: 4 } } }
  })
  const client = mcpApi('1')
  const current = await client.preview(row)
  assert.deepEqual(current, preview)
  assert.deepEqual((await client.sync(row, current)).tools, tools)
  await assert.rejects(client.sync(row, current, true), /批量/)
  await assert.rejects(client.sync(row, { ...current, changed: ['tool_0'], unchanged: 3 }, true), /批量/)
  assert.deepEqual(calls, [{ revision: 3, preview_id: preview.preview_id }])
})

test('MCP 批量启用只作用于新增，保留原来停用和禁止的工具，变更仍需审核', async t => {
  const existing: McpTool = { ...tool, policy: 'auto', enabled: false }
  const changed: McpTool = { ...tool, id: '22', name: 'update', policy: 'admin' }
  const removed: McpTool = { ...tool, id: '23', name: 'removed', enabled: false }
  const blocked: McpTool = { ...tool, id: '26', name: 'blocked', policy: 'deny' }
  const row: Connection = { ...builtin, scope: 'workspace', credential_configured: true, tools: [existing, changed, removed, blocked] }
  const preview = {
    preview_id: 'd'.repeat(64), added: ['search', 'fetch'], changed: ['update'], removed: ['removed'], unchanged: 2,
  }
  const updated: McpTool = { ...changed, version_id: '202', policy: 'deny', enabled: false, effect: 'write' }
  const first: McpTool = { ...tool, id: '24', name: 'search', effect: 'write' }
  const second: McpTool = { ...first, id: '25', name: 'fetch', policy: 'admin' }
  const tools = [existing, blocked, updated, first, second]
  const calls: unknown[] = []
  let result: unknown = tools
  t.mock.method(api, 'post', async (url: string, body: unknown) => {
    if (url.endsWith('/preview')) return { data: { data: preview } }
    calls.push(body)
    return { data: { data: { ...row, revision: 4, tools: result } } }
  })
  const client = mcpApi('1')
  const current = await client.preview(row)
  await assert.rejects(client.sync({ ...row, enabled: false }, current, true), /批量/)
  await assert.rejects(client.sync({ ...row, scope: 'builtin' }, current, true), /批量/)
  assert.deepEqual((await client.sync(row, current, true)).tools, tools)
  assert.deepEqual(calls, [{ revision: 3, preview_id: preview.preview_id, enable_added: true }])
  for (result of [[], tools.slice(1), [...tools, first], [removed, ...tools.slice(1)],
    [{ ...existing, enabled: true }, ...tools.slice(1)],
    [existing, { ...blocked, policy: 'confirm' }, updated, first, second],
    [existing, blocked, changed, first, second],
    [...tools.slice(0, 4), { ...second, enabled: false }],
    [...tools.slice(0, 4), { ...second, policy: 'auto' }],
    [...tools.slice(0, 4), { ...second, effect: 'read' }]]) {
    await assert.rejects(client.sync(row, current, true), /核对/)
  }
})

test('保存我的凭据后不得把系统连接降为可编辑的工作空间连接', async t => {
  let saved = { ...builtin, credential_configured: true }
  t.mock.method(api, 'put', async () => ({ data: { data: saved } }))
  const client = mcpApi('1')
  assert.equal((await client.credential(builtin, 'example')).scope, 'builtin')
  saved = { ...saved, scope: 'workspace' }
  await assert.rejects(client.credential(builtin, 'example'), /凭据状态/)
  const key: Connection = { ...builtin, auth_type: 'api_key', api_key_header: 'x-api-key' }
  saved = { ...key, credential_configured: true }
  assert.equal((await client.credential(key, 'example')).auth_type, 'api_key')
  saved = { ...saved, api_key_header: 'x-other-token' }
  await assert.rejects(client.credential(key, 'example'), /凭据状态/)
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
