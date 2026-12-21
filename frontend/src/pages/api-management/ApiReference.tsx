import { Fragment, useState } from 'react'
import { Check, Copy, Terminal } from 'lucide-react'
import { debugRequest, type DebugEndpoint, type DebugParams } from '@/api/apiDebug'
import { showToast } from '@/utils/toast'
import { emptyParams, exampleCode, type Operation } from './operations'

export function Address({ url }: { url: string }) {
  const origin = new URL(url).origin
  return <code>{origin}{url.slice(origin.length).split('/').slice(1).map((part, i) =>
    <Fragment key={i}><wbr />/{part}</Fragment>)}</code>
}

export function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(text)
      showToast('已复制' + label, 'success')
    } catch {
      showToast('无法访问剪贴板，请手动复制')
    }
  }
  return <button type="button" className="api-icon" onClick={copy} aria-label={'复制' + label} title={'复制' + label}>
    {text === copied ? <Check size={15} /> : <Copy size={15} />}
  </button>
}

export function CodeBlock({ text, title, label }: { text: string; title: string; label: string }) {
  return <div className="api-code">
    <div><Terminal size={15} />{title}<CopyButton text={text} label={label} /></div>
    <pre tabIndex={0}>{text}</pre>
  </div>
}

const responses = {
  workflow: { run_id: '60a14693-8ef6-4a0b-bb18-57a0d7fbed06', status: 'succeeded', conversation_id: '2100000000000000002', answer: '我可以归纳材料并回答相关问题。' },
  harness: { run_id: '2100000000000000001', status: 'queued' },
  result: { run_id: '2100000000000000001', status: 'succeeded', answer: '准备评审材料、明确议程、邀请参会人。' },
  list: { agents: [{ id: '2100000000000000003', name: '会议纪要', mode: 'harness' }] },
}

const fields = {
  app_id: ['路径', '已发布智能体的 ID。可通过「列出智能体」获取。'],
  query: ['正文', '发给智能体的问题，最多 32 KiB。JSON 请求体上限为 128 KiB。'],
  conversation_id: ['正文', '正整数字符串。传入上次返回的会话 ID 继续对话，留空自动生成。'],
  request_id: ['正文', '最多 128 字节。同一 Key 和智能体下，用相同标识重试同一问题会返回原任务。'],
  run_id: ['路径', '提交 Harness 任务返回的数字字符串，取自 data.run_id。'],
}
const inputs: Record<DebugEndpoint, (keyof typeof fields)[]> = {
  workflow: ['app_id', 'query', 'conversation_id'],
  harness: ['app_id', 'query', 'request_id'],
  result: ['app_id', 'run_id'],
  list: [],
}

const notes = {
  workflow: <>成功时读取 <code>data.answer</code>。工作流需要开始节点和消息输出节点。短期记忆按 Key、智能体和会话隔离，长期记忆按 Key 和智能体共享。暂不支持旧版会话读取和消息写入节点。</>,
  harness: <>HTTP 202 表示已受理。授予同一 Key <code>runs:read</code> 后，用任务 ID 查询最终回答。任务不接续广场会话，暂不支持引用其他智能体、MCP 工具、技能脚本或创建技能草稿。</>,
  result: <>当 <code>data.status</code> 为 queued 或 running 时稍后再查。succeeded 时读取 <code>data.answer</code>，其他状态请停止轮询并检查 <code>error_code</code>。</>,
  list: <>从 <code>data.agents</code> 读取智能体列表。<code>id</code> 用作 app_id，<code>mode</code> 指明应运行工作流还是提交 Harness 任务。</>,
}

export function Documentation({ operation, base }: { operation: Operation; base: string }) {
  const { id, scope } = operation
  const { method, path } = debugRequest(id, emptyParams)
  return <>
    <h3>接口信息</h3>
    <dl className="api-facts">
      <div><dt>基础地址</dt><dd><Address url={base} /><CopyButton text={base} label="基础地址" /></dd></div>
      <div><dt>接口路径</dt><dd><span className="api-method" data-method={method}>{method}</span><code>{path}</code></dd></div>
      <div><dt>所需权限</dt><dd><code>{scope}</code></dd></div>
    </dl>
    <h3>请求参数</h3>
    <table className="api-fields">
      <thead><tr><th>字段</th><th>说明</th></tr></thead>
      <tbody>
        <tr><td><code>Authorization</code><small>请求头 · 必填</small></td>
          <td>使用 <code>{'Bearer <API_KEY>'}</code>，密钥需具备上述权限。</td></tr>
        {method === 'POST' && <tr><td><code>Content-Type</code><small>请求头 · 必填</small></td><td><code>application/json</code></td></tr>}
        {inputs[id].map(field => <tr key={field}>
          <td><code>{field}</code><small>{fields[field][0]} · {field === 'conversation_id' || field === 'request_id' ? '选填' : '必填'}</small></td>
          <td>{fields[field][1]}</td>
        </tr>)}
      </tbody>
    </table>
    <h3>响应说明</h3>
    <p>{notes[id]}</p>
    <CodeBlock title={'响应示例 · HTTP ' + (id === 'harness' ? '202' : '200')} label="响应示例"
      text={JSON.stringify({ status: 0, message: '', data: responses[id] }, null, 2)} />
  </>
}

export function Examples({ id, base, params }: { id: DebugEndpoint; base: string; params: DebugParams }) {
  const { curl, node } = exampleCode(base, id, params)
  return <>
    <h3>调用示例</h3>
    <p>示例随请求参数更新，未填写问题时使用示例文本。请将密钥放入服务端环境变量 <code>FLOQEX_API_KEY</code>，通过 HTTPS 调用。</p>
    {id !== 'list' && !params.appId && <p>将智能体 ID 设为环境变量 <code>AGENT_ID</code>。</p>}
    {id === 'result' && debugRequest(id, params).path.endsWith('/{run_id}') && <p>将任务 ID 设为环境变量 <code>RUN_ID</code>。</p>}
    <CodeBlock text={curl} title="cURL" label="请求示例" />
    <CodeBlock text={node} title="Node.js · ES 模块" label="Node.js 示例" />
  </>
}

const errors = [
  ['400', '检查 JSON 字段、正文大小和 User-Agent 请求头。'],
  ['401', '请使用完整的 API Key，检查 Key 是否已停用、撤销或失效。'],
  ['403', '检查接口权限和智能体授权，确认应用仍在发布中。'],
  ['404', '检查智能体和任务 ID，并使用提交任务的同一个 Key。'],
  ['409', '同一 request_id 已用于其他问题，请更换后再提交。'],
  ['422', '检查参数及已发布版本的节点、模型、技能与工具配置。'],
  ['500 / 502 / 504', '服务异常、工作流运行失败或超时，请先排查服务状态。'],
]

export function ErrorCodes() {
  return <>
    <h3>错误码与排查</h3>
    <p>先检查 HTTP 状态码和顶层 <code>status</code>。请求失败时 status 非零，message 包含说明。任务是否成功取决于 <code>data.status</code>。</p>
    <dl className="api-facts">{errors.map(([code, desc]) => <div key={code}><dt>{code}</dt><dd>{desc}</dd></div>)}</dl>
    <p>若浏览器无法获取响应，请检查服务地址、证书和跨域设置。跨域调用需允许当前前台来源及 Authorization、Content-Type 请求头。</p>
  </>
}
