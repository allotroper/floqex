import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { apiKeys, apiResponseMode, apiResponseOptions, apiScopes, documentationBaseURL, keyInputError, sameGrants, sameResponseMode, type ApiKey } from '@/api/apiManagement'
import { api } from '@/api/client'
import { migrateLegacyStartNodeFields } from '@/api/workflow'
import { getCurrentPage, matchesNavigation, pages } from '@/layouts/navigation'

const app = { id: '1700000000000000123', mode: 'workflow', name: '助手' }
const input = { name: '官网', app_ids: [app.id], scopes: ['agents:run', 'agents:read'], enabled: true }
const row: ApiKey = {
  ...input, id: '81', revision: 3, masked_key: 'flq_test••••demo', issuer_valid: true,
  created_at: '2026-01-01T00:00:00Z', last_used_at: null,
}
const apiPath = '/v1/workspace/21/api-keys'
const client = apiKeys('21')
const external = 'https://gateway.example.com:8443/team/api/v1/external'

test('API 管理独立分组，密钥和文档深链分别选中对应入口', () => {
  assert.deepEqual(pages.map(page => page.group).filter(Boolean), ['开发', 'API 管理', '团队'])
  const start = pages.findIndex(page => page.group === 'API 管理')
  const end = pages.findIndex(page => page.group === '团队')
  assert.deepEqual(pages.slice(start, end).map(page => page.to), ['/api-management', '/api-management/docs'])
  for (const suffix of ['', '/']) {
    const title = (path: string) => pages.find(page => page.to === getCurrentPage(path + suffix))?.title
    assert.equal(title('/api-management'), 'API Keys')
    assert.equal(title('/api-management/docs'), '文档与调试')
  }
})

test('全局搜索按标题和别名查找 API 管理的两个入口', () => {
  const search = (query: string) => pages.filter(item => matchesNavigation(item, query)).map(item => item.to)
  assert.deepEqual(search('API管理'), ['/api-management', '/api-management/docs'])
  for (const term of ['API Key', 'apikey', '密钥']) assert.deepEqual(search(term), ['/api-management'])
  for (const term of ['API文档', '请求文档', '调试', 'api 请求文档']) {
    assert.deepEqual(search(term), ['/api-management/docs'])
  }
  assert.deepEqual(search('skills'), ['/skills'])
})

test('文档优先使用后台配置，仅在未配置时根据前台 API 地址生成示例', () => {
  const origin = 'https://app.example.com'
  assert.equal(documentationBaseURL(external, origin, '/api'), external)
  const direct = 'http://[::1]:8080/v1/external'
  assert.equal(documentationBaseURL(direct, origin, '/api'), direct)
  assert.equal(documentationBaseURL(undefined, origin, '/api/'), origin + '/api/v1/external')
  assert.equal(documentationBaseURL('', origin, '/'), origin + '/v1/external')
  assert.equal(documentationBaseURL('', origin, 'https://proxy.example.com/gw/'), 'https://proxy.example.com/gw/v1/external')
  for (const invalid of ['//other.example.com', 'ftp://example.com', 'https://user@example.com',
    origin + '/$HOME', origin + '/api?query=', origin + '/api#']) {
    assert.equal(documentationBaseURL(invalid + '/v1/external', origin), '')
  }
})

test('创建和编辑按 Unicode 字符数限制名称，必须显式选择接口和已发布智能体', () => {
  assert.equal(keyInputError({ ...input, name: ' ' + '📝'.repeat(64) + ' ' }), '')
  for (const name of [' ', '📝'.repeat(65), '网页\t助手']) assert.match(keyInputError({ ...input, name }), /名称/)
  assert.match(keyInputError({ ...input, scopes: [] }), /接口权限/)
  assert.match(keyInputError({ ...input, app_ids: [] }), /智能体/)
})

test('工作空间 Key 列表保持长 ID 和失效状态，普通成员只能读取应用信息和文档地址', async t => {
  const signal = new AbortController().signal
  const key = { ...row, issuer_valid: false }
  const data = { can_manage: true, keys: [key], apps: [app], external_api_base_url: external }
  t.mock.method(api, 'get', async (path: string, opts: { signal: AbortSignal }) => {
    assert.equal(path, apiPath)
    assert.equal(opts.signal, signal)
    return { data: { status: 0, data } }
  })
  assert.deepEqual(await client.list(signal), data)
  data.can_manage = false
  assert.deepEqual(await client.list(signal), { ...data, keys: [] })
  data.can_manage = true
  key.masked_key = 'flq_' + 'x'.repeat(43)
  await assert.rejects(client.list(signal), /核对/)
  key.masked_key = row.masked_key
  Object.assign(key, { secret: 'unexpected' })
  await assert.rejects(client.list(signal), /核对/)
})

test('已发布工作流只保留字段定义和默认值标记，拒绝异常类型、重名及内置字段', async t => {
  const signal = new AbortController().signal
  const field = { name: '行业', type: 'string', required: false, has_default: true }
  const agent = { ...app, input_fields: [{ ...field, value: 'private' }] }
  const data = { can_manage: false, apps: [agent], keys: [] }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data } }))
  const catalog = await client.list(signal)
  assert.deepEqual(catalog.apps[0].input_fields, [field])
  for (const fields of [
    null, {}, [null], [field, field], [{ ...field, type: 'any' }], [{ ...field, required: 0 }],
    [{ ...field, has_default: 'false' }], ...['', ' ', 'bad\nname', 'text', 'conversation_id'].map(name => [{ ...field, name }]),
  ]) {
    Object.assign(agent, { input_fields: fields })
    await assert.rejects(client.list(signal), /核对/)
  }
  Object.assign(agent, { mode: 'harness', input_fields: [field] })
  await assert.rejects(client.list(signal), /核对/)
})

test('发布目录兼容缺省同步与显式 false，拒绝流式异步共存或非布尔值', async t => {
  const signal = new AbortController().signal
  const agents = [
    app, { ...app, id: '2', stream: false, async: false }, { ...app, id: '3', mode: 'harness', stream: true },
    { ...app, id: '4', async: true }, { ...app, id: '5', mode: 'harness', stream: false, async: true },
  ]
  const data = { can_manage: true, apps: agents, keys: [] }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data } }))
  assert.deepEqual((await client.list(signal)).apps, agents)
  for (const flags of [{ stream: 'false' }, { async: null }, { async: 1 }, { async: true, stream: true }]) {
    agents[2] = { ...app, id: '3', ...flags }
    await assert.rejects(client.list(signal), /核对/)
  }
})

test('编排切换响应方式时总是成对更新标记，旧开始节点和保存回执可区分同步、异步、SSE', () => {
  assert.equal(apiScopes.find(scope => scope.value === 'runs:read')?.label, '查询本 Key 的运行记录')
  assert.deepEqual(apiResponseOptions.map(option => option.label), ['非流式 · 同步', '非流式 · 异步', '流式 · SSE'])
  assert.equal(apiResponseMode({}).value, 'sync')
  assert.equal(sameResponseMode({}, { stream: false, async: false }), true)
  for (const { value, flags } of apiResponseOptions) {
    assert.deepEqual(flags, { stream: value === 'sse', async: value === 'async' })
    const node = { id: 's', name: '开始', slug: 'start', description: '', ...flags }
    const [saved] = migrateLegacyStartNodeFields({ nodes: [node], edges: [] }).nodes
    assert.equal(apiResponseMode(saved).value, value)
    assert.equal(sameResponseMode(undefined, saved), value === 'sync')
    for (const next of apiResponseOptions) {
      const draft = { ...node, ...next.flags }
      assert.equal(apiResponseMode(draft).value, next.value)
      assert.equal(sameResponseMode(saved, draft), value === next.value)
    }
  }
})

test('创建只提交名称、权限、智能体和状态，密钥只从创建响应取得', async t => {
  const key = { ...row, revision: 1 }
  const data = { key, secret: 'example' }
  t.mock.method(api, 'post', async (path: string, body: unknown) => {
    assert.equal(path, apiPath)
    assert.deepEqual(body, input)
    return { data: { status: 0, data } }
  })
  assert.deepEqual(await client.create({ ...row, name: ' 官网 ' }), data)
  data.secret = ''
  await assert.rejects(client.create(input), /核对/)
})

test('更新保留停用状态和版本，拒绝不匹配的 Key、过期版本和未确认的授权变更', async t => {
  const edited = { ...input, enabled: false, scopes: ['agents:read'] }
  const saved = { ...row, ...edited, revision: 4 }
  let data = saved
  t.mock.method(api, 'put', async (path: string, body: unknown) => {
    assert.equal(path, apiPath + '/81')
    assert.deepEqual(body, { ...edited, revision: row.revision })
    return { data: { status: 0, data } }
  })
  const update = () => client.update(row, { ...row, ...edited })
  assert.deepEqual(await update(), saved)
  for (const invalid of [{ id: '18' }, { revision: 3 }, { enabled: true }, { app_ids: ['12'] }, { scopes: input.scopes }]) {
    data = { ...saved, ...invalid }
    await assert.rejects(update(), /核对/)
  }
  assert.equal(sameGrants(['1', '2'], ['2', '1']), true)
  assert.equal(sameGrants(['1', '2'], ['2', '2']), false)
})

test('撤销携带当前版本，业务失败不可标为成功', async t => {
  let status = 1
  t.mock.method(api, 'delete', async (path: string, opts: { params: object }) => {
    assert.equal(path, apiPath + '/81')
    assert.deepEqual(opts.params, { revision: 3 })
    return { data: { status } }
  })
  await assert.rejects(client.revoke(row), /核对/)
  status = 0
  await client.revoke(row)
})
