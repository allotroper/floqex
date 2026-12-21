import { debugRequest, type DebugEndpoint, type DebugParams } from '@/api/apiDebug'
import type { ApiKey, ReleasedAgent } from '@/api/apiManagement'

export const emptyParams: DebugParams = { appId: '', query: '', conversationId: '', requestId: '', runId: '' }

export const operations = [
  { id: 'workflow', title: '运行工作流', scope: 'agents:run', summary: '同步执行已发布的工作流，返回回答和会话 ID。' },
  { id: 'harness', title: '提交 Harness 任务', scope: 'agents:run', summary: '异步启动智能体任务，返回用于查询进度和结果的任务 ID。' },
  { id: 'result', title: '查询任务结果', scope: 'runs:read', summary: '使用提交任务的同一个 Key 和智能体，查询 Harness 任务状态及回答。' },
  { id: 'list', title: '列出智能体', scope: 'agents:read', summary: '列出当前 API Key 获准访问且仍在发布中的智能体。' },
] as const
export type Operation = typeof operations[number]

export function agentsFor(id: DebugEndpoint, apps: ReleasedAgent[], key?: ApiKey) {
  const mode = id === 'workflow' ? 'workflow' : 'harness'
  return apps.filter(app => app.mode === mode && (!key || key.app_ids.includes(app.id)))
}

export function operationsFor(apps: ReleasedAgent[], key?: ApiKey) {
  if (!key) return operations
  if (!key.enabled || !key.issuer_valid) return []
  return operations.filter(op => key.scopes.includes(op.scope) && (op.id === 'list' || agentsFor(op.id, apps, key).length))
}

export const sampleQuestion = {
  workflow: '请用一句话介绍你的主要能力。',
  harness: '请列出组织一次产品评审会的准备事项。',
}

export function exampleCode(base: string, id: DebugEndpoint, params: DebugParams) {
  const { method, path, body } = debugRequest(id, {
    ...params,
    query: params.query.trim() ? params.query : (id === 'harness' ? sampleQuestion.harness : sampleQuestion.workflow),
  })
  const url = base + path.replace('{app_id}', '$AGENT_ID').replace('{run_id}', '$RUN_ID')
  const parts = ['curl -sS "' + url + '"', '-H "Authorization: Bearer $FLOQEX_API_KEY"']
  const headers = ['    Authorization: "Bearer " + process.env.FLOQEX_API_KEY,']
  if (body) {
    parts.push("-H 'Content-Type: application/json'", "-d '" + JSON.stringify(body).replace(/'/g, "'\\''") + "'")
    headers.push('    "Content-Type": "application/json",')
  }
  const target = JSON.stringify(url)
    .replace('$AGENT_ID', '" + process.env.AGENT_ID + "')
    .replace('$RUN_ID"', '" + process.env.RUN_ID')
  const node = [
    'const response = await fetch(' + target + ', {',
    '  method: "' + method + '",', '  headers: {', ...headers, '  },',
    ...(body ? ['  body: JSON.stringify(' + JSON.stringify(body, null, 2).replace(/\n/g, '\n  ') + '),'] : []),
    '})',
    'console.log(response.status, await response.json())',
  ].join('\n')
  return { curl: parts.join(' \\\n  '), node }
}
