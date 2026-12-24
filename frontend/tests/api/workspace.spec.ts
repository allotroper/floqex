import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { AxiosRequestConfig } from 'axios'
import { api } from '@/api/client'
import { workspaceApi } from '@/api/workspace'

test('智能体列表翻页保留分类、名称、排序和取消信号，工作台使用默认请求', async t => {
  const requests: AxiosRequestConfig[] = []
  t.mock.method(api, 'get', async (url: string, config: AxiosRequestConfig) => {
    requests.push({ url, ...config })
    return { data: { data: { apps: [] } } }
  })
  const { signal } = new AbortController()
  for (const mode of ['harness', 'workflow', undefined] as const) {
    await workspaceApi.getApps('123', 2, 15, { mode, q: '  方案 A&B%_!  ', sort: 'updated_at', signal })
    const request = requests.pop()!
    const query = new URL(api.getUri(request), 'http://localhost').searchParams
    assert.equal(query.get('mode'), mode ?? null)
    assert.equal(query.get('q'), '方案 A&B%_!')
    assert.equal(query.get('sort'), 'updated_at')
    assert.equal(query.get('page'), '2')
    assert.equal(request.signal, signal)
  }
  await workspaceApi.getApps('123', 1, 15, { q: '  ', sort: 'created_at' })
  const byCreation = new URL(api.getUri(requests.pop()!), 'http://localhost').searchParams
  assert.equal(byCreation.get('sort'), 'created_at')
  assert.equal(byCreation.has('q'), false)

  await workspaceApi.getApps('123')
  const dashboard = new URL(api.getUri(requests[0]), 'http://localhost').searchParams
  for (const key of ['mode', 'sort', 'q']) assert.equal(dashboard.has(key), false)
})

test('知识库列表按就绪状态、名称和时间翻页，其他入口保留默认排序和全部状态', async t => {
  const requests: AxiosRequestConfig[] = []
  t.mock.method(api, 'get', async (url: string, config: AxiosRequestConfig) => {
    requests.push({ url, ...config })
    return { data: { data: { datasets: [] } } }
  })
  const { signal } = new AbortController()
  for (const status of ['ready', 'unready', undefined] as const) {
    await workspaceApi.getDatasets('123', 2, 10, { status, q: '  资料 A&B%_!  ', sort: 'updated_at', signal })
    const request = requests.pop()!
    const query = new URL(api.getUri(request), 'http://localhost').searchParams
    assert.equal(request.url, '/v1/workspace/123/datasets')
    assert.equal(query.get('status'), status ?? null)
    assert.equal(query.get('q'), '资料 A&B%_!')
    assert.equal(query.get('sort'), 'updated_at')
    assert.equal(query.get('page'), '2')
    assert.equal(query.get('per_page'), '10')
    assert.equal(request.signal, signal)
    assert.equal(request.skipErrorToast, true)
  }
  await workspaceApi.getDatasets('123', 1, 10, { q: '  ', sort: 'created_at' })
  const byCreation = new URL(api.getUri(requests.pop()!), 'http://localhost').searchParams
  assert.equal(byCreation.get('sort'), 'created_at')
  assert.equal(byCreation.has('q'), false)

  await workspaceApi.getDatasets('123')
  const defaults = new URL(api.getUri(requests[0]), 'http://localhost').searchParams
  for (const key of ['status', 'sort', 'q']) assert.equal(defaults.has(key), false)
  assert.ok(!requests[0].skipErrorToast)
})
