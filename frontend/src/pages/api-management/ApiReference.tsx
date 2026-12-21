import { Fragment, useRef, useState } from 'react'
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

const exampleAnswer = {
  run_id: '60a14693-8ef6-4a0b-bb18-57a0d7fbed06', status: 'succeeded',
  conversation_id: '2100000000000000002', answer: '我可以归纳材料并回答相关问题。',
}
const exampleReceipt = {
  run_id: '2100000000000000005', status: 'queued', conversation_id: exampleAnswer.conversation_id,
}

const responses = {
  result: { ...exampleAnswer, run_id: exampleReceipt.run_id },
  list: { agents: [
    {
      id: '2100000000000000004', name: '产品推荐', mode: 'workflow', stream: true,
      input_fields: [
        { name: 'category', type: 'string', required: true },
        { name: 'limit', type: 'int', required: false, has_default: true },
      ],
    },
    { id: '2100000000000000003', name: '会议纪要', mode: 'harness', async: true, stream: false },
    { id: '2100000000000000006', name: '客服问答', mode: 'workflow', async: false, stream: false },
  ] },
}

function streamExample() {
  const { run_id, conversation_id, answer } = exampleAnswer
  const started = { run_id, conversation_id }
  return [
    { type: 'run.started', data: started },
    { type: 'message.delta', data: { text: answer.slice(0, 7) } },
    { type: 'message.delta', data: { text: answer.slice(7) } },
    { type: 'run.completed', data: exampleAnswer },
  ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('')
}

function jsonExample(data: unknown) {
  return JSON.stringify({ status: 0, message: '', data }, null, 2)
}

const notes = {
  result: <>使用原 Key 和智能体查询运行记录。工作流仅支持回查异步运行，Harness 支持回查所有响应方式。结果包含 <code>data.conversation_id</code>，旧记录可能缺少会话 ID。核对 <code>data.run_id</code> 和 <code>data.status</code>。queued 或 running 表示尚未结束，可稍后再次查询。succeeded 时读取 <code>data.answer</code>，failed 时检查 <code>data.error_code</code>。</>,
  list: <>从 <code>data.agents</code> 读取智能体列表。<code>id</code> 用作 app_id，<code>mode</code> 表示工作流或 Harness。<code>stream</code> 为 true 表示流式 SSE，<code>async</code> 为 true 表示异步 JSON。两项互斥，都为 false 或缺省时返回同步 JSON。
    工作流的 <code>input_fields</code> 列出开始节点的自定义参数。按 <code>name</code> 和 <code>type</code> 构造请求中的 <code>inputs</code> 对象。
    <code>required</code> 表示是否必填，<code>has_default</code> 为 true 表示已配置默认值，具体值不会返回。</>,
}

function RequestFields({ id }: { id: DebugEndpoint }) {
  return <>
    <h3>请求参数</h3>
    <table className="api-fields">
      <thead><tr><th>字段</th><th>说明</th></tr></thead>
      <tbody>
        <tr><td><code>Authorization</code><small>请求头 · 必填</small></td>
          <td>使用 <code>{'Bearer <API_KEY>'}</code>，密钥需具备上述权限。</td></tr>
        {id === 'run' && <tr><td><code>Content-Type</code><small>请求头 · 必填</small></td><td><code>application/json</code></td></tr>}
        {id !== 'list' && <tr><td><code>app_id</code><small>路径 · 必填</small></td>
          <td>已发布智能体的 ID。密钥须对该智能体拥有上述权限。拥有 <code>agents:read</code> 权限时，可通过「列出智能体」获取 ID。</td></tr>}
        {id === 'result' && <tr><td><code>run_id</code><small>路径 · 必填</small></td>
          <td>原调用返回的正整数字符串，取自 <code>data.run_id</code>。</td></tr>}
        {id === 'run' && <>
          <tr><td><code>query</code><small>正文 · 必填</small></td>
            <td>发给智能体的问题，最多 32 KiB。JSON 请求体上限为 128 KiB。</td></tr>
          <tr><td><code>conversation_id</code><small>正文 · 选填</small></td>
            <td>正整数字符串。首次调用时省略，服务端会自动分配。追问时传入上一轮返回的 <code>data.conversation_id</code>。</td></tr>
          <tr><td><code>request_id</code><small>正文 · 选填</small></td>
            <td>单次请求的幂等标识。传入时须为 1–128 字节的字符串，不能包含空字符或首尾空白。</td></tr>
          <tr><td><code>inputs</code><small>仅工作流 · 按需填写</small></td>
            <td>开始节点的自定义参数对象。有必填字段时必须传入。内置的 <code>text</code> 由顶层 <code>query</code> 提供，<code>conversation_id</code> 也放在顶层。</td></tr>
        </>}
      </tbody>
    </table>
    {id === 'run' && <>
      <h3>重试与多轮对话</h3>
      <p>工作流和 Harness 都支持幂等重试。使用同一 API Key 调用同一智能体，原样重试时复用 <code>request_id</code>，即可沿用首次调用的运行记录、发布版本和响应方式。</p>
      <p>重试时保留 <code>query</code> 原文、<code>conversation_id</code> 和 <code>inputs</code>。首次省略会话 ID 时，重试也要省略。对象字段顺序不影响匹配。复用标识但修改参数会返回 409。</p>
      <p>追问时，等待上一轮结束，传回会话 ID，并换用新的请求标识或省略该字段。例如，第二轮请求体可写为 <code>{'{"query":"请举个例子","conversation_id":"2100000000000000002","request_id":"review-02"}'}</code>。</p>
      <p><strong>Harness</strong> 只接受此接口返回的会话 ID，与广场会话隔离。下一轮最多带入最近 8 轮成功对话，总计不超过 32 KiB。会话不存在或无权访问时返回 404。同一会话仍在运行时，提交不同请求会返回 409。</p>
      <p><strong>工作流</strong>的短期记忆按 Key、智能体和会话隔离，长期记忆按 Key 和智能体共享。</p>
      <h3>工作流开始节点参数</h3>
      <p>按调试表单或「列出智能体」返回的 <code>input_fields</code> 填写 <code>inputs</code>。例如，开始节点声明了城市和加急标志时，可传入 <code>{'{"city":"杭州","rush":false}'}</code>。没有自定义参数时可省略。</p>
      <p>支持字符串、整数、浮点数、布尔值、数组和对象。整数绝对值应小于 2⁵³，浮点数须为有限值。省略选填字段会沿用默认值，显式传入 <code>0</code>、<code>false</code> 或 <code>""</code> 会覆盖默认值。</p>
    </>}
  </>
}

// The reference describes the endpoint. Agent-specific state belongs to
// the request form and the runnable examples only.
export function Documentation({ operation, base }: { operation: Operation; base: string }) {
  const { id, scope } = operation
  const { method, path } = debugRequest(id, emptyParams)
  const url = base + path
  const syncHeading = useRef<HTMLHeadingElement>(null)
  const asyncHeading = useRef<HTMLHeadingElement>(null)
  const sseHeading = useRef<HTMLHeadingElement>(null)
  function jumpTo(heading: HTMLHeadingElement | null) {
    heading?.focus({ preventScroll: true })
    heading?.scrollIntoView({ block: 'start' })
  }
  return <>
    <h3>接口信息</h3>
    <dl className="api-facts">
      <div><dt>接口地址</dt><dd>
        <span className="api-method" data-method={method}>{method}</span>
        <Address url={url} /><CopyButton text={url} label="接口地址" />
      </dd></div>
      <div><dt>所需权限</dt><dd><code>{scope}</code></dd></div>
      <div><dt>响应格式</dt>{id === 'run' ? <dd className="api-format-links">
        <button type="button" className="api-text-button" onClick={() => jumpTo(syncHeading.current)}>
          同步 JSON
        </button>
        <button type="button" className="api-text-button" onClick={() => jumpTo(asyncHeading.current)}>
          异步 JSON
        </button>
        <button type="button" className="api-text-button" onClick={() => jumpTo(sseHeading.current)}>
          流式 SSE
        </button>
      </dd> : <dd><code>application/json</code></dd>}</div>
    </dl>
    {id === 'run' && <p>工作流和 Harness 共用此接口，均支持三种响应方式。响应方式由已发布的编排决定，默认为同步 JSON。同步和流式调用无需轮询，异步结果需另行查询。请求顶层不接受 <code>async</code>、<code>stream</code> 或 <code>mode</code>。</p>}
    <RequestFields id={id} />
    <h3>响应说明</h3>
    {id === 'run' ? <>
      <p>按 HTTP 状态码和响应头 <code>Content-Type</code> 选择解析方式。三种响应都返回 <code>data.conversation_id</code>。同步和流式请求最长等待 5 分钟。</p>
      <p>两类智能体的响应字段相同。<code>data.run_id</code> 标识单次运行，Harness 和异步工作流返回正整数字符串，工作流的同步和流式调用返回 UUID。续聊时复用会话 ID，每轮都会生成新的运行 ID。</p>
      <p>断开连接后，Harness 运行可能继续，工作流可能中止。原样重试已中止或失败的工作流不会自动重新执行。确认需要重新执行时请换用新的 <code>request_id</code>。</p>
      <section className="api-response-format">
        <h4 ref={syncHeading} tabIndex={-1}>非流式同步 · JSON</h4>
        <p>运行完成后一次返回 <code>application/json</code>。确认 HTTP 200、<code>status</code> 为 0 且 <code>data.status</code> 为 succeeded，再读取 <code>data.answer</code>。</p>
        <p>请求失败时检查 HTTP 状态码和 <code>message</code>。执行失败返回 502，等待超时返回 504。</p>
        <CodeBlock title="同步响应示例 · HTTP 200" label="同步响应示例" text={jsonExample(exampleAnswer)} />
      </section>
      <section className="api-response-format">
        <h4 ref={asyncHeading} tabIndex={-1}>非流式异步 · JSON</h4>
        <p>HTTP 202 且 <code>status</code> 为 0 表示已受理。<code>data.status</code> 通常为 queued 或 running，重试时可能已经结束。受理响应不含 <code>answer</code>。</p>
        <p>用同一 Key 和智能体请求 <code>GET {debugRequest('result', emptyParams).path}</code>，需 <code>runs:read</code> 权限。排队或运行中可稍后再查。成功时读取 <code>data.answer</code>，失败时查看 <code>data.error_code</code>。</p>
        <CodeBlock title="异步受理示例 · HTTP 202" label="异步受理示例" text={jsonExample(exampleReceipt)} />
      </section>
      <section className="api-response-format">
        <h4 ref={sseHeading} tabIndex={-1}>流式响应 · SSE</h4>
        <p>建立连接后通过 <code>text/event-stream</code> 逐步返回。按空行分隔事件，解析 <code>data:</code> 后的 JSON，忽略 <code>: keep-alive</code> 心跳。建流前的错误仍返回 JSON。</p>
        <table className="api-fields">
          <thead><tr><th>事件类型</th><th>处理方式</th></tr></thead>
          <tbody>
            <tr><td><code>run.started</code></td><td>记录 <code>data.run_id</code> 和 <code>data.conversation_id</code>，等待回答。</td></tr>
            <tr><td><code>message.delta</code></td><td>依次追加 <code>data.text</code>，用于实时预览。</td></tr>
            <tr><td><code>run.completed</code></td><td>核对运行 ID 和 <code>data.status</code>。状态为 succeeded 时，用 <code>data.answer</code> 替换预览。</td></tr>
            <tr><td><code>run.failed</code></td><td>本次运行失败。<code>data.error_code</code> 为 timeout 表示超时，run_failed 表示执行失败。</td></tr>
          </tbody>
        </table>
        <p>HTTP 200 只表示流已建立。未收到完成事件就断开时，已收到的片段不能当作最终回答。重试时可能只回放最终答案。多个输出、工具调用或角色委派可能让片段延后至运行结束时才发出。</p>
        <CodeBlock title="SSE 响应示例 · HTTP 200" label="SSE 响应示例" text={streamExample()} />
      </section>
      <h3>使用限制</h3>
      <p>工作流需要开始节点和消息输出节点，暂不支持旧版会话读取和消息写入节点。Harness 暂不支持引用其他智能体、MCP 工具、技能脚本或创建技能草稿。</p>
    </> : <>
      <p>{notes[id]}</p>
      <CodeBlock title="JSON 响应示例 · HTTP 200" label="响应示例" text={jsonExample(responses[id])} />
    </>}
  </>
}

export function Examples({ id, base, params }: { id: DebugEndpoint; base: string; params: DebugParams }) {
  const { curl, node, error } = exampleCode(base, id, params)
  if (error) return <><h3>调用示例</h3><p role="alert">{error}更正参数后即可查看示例。</p></>
  return <>
    <h3>调用示例</h3>
    <p>示例随请求参数更新，未填写问题时使用示例文本。请将密钥放入服务端环境变量 <code>FLOQEX_API_KEY</code>，通过 HTTPS 调用。</p>
    {id === 'run' && <p>cURL 显示响应头{params.stream && <>，并用 <code>-N</code> 实时显示事件</>}。Node.js 按实际响应处理同步 JSON、异步 JSON 或 SSE。仅在收到 HTTP 202 时，使用同一 Key 自动查询结果，需 <code>runs:read</code> 权限。</p>}
    {id === 'run' && <p>仅原样重试时复用 <code>request_id</code>。追问时传入上次返回的 <code>conversation_id</code>，请求标识请换新或留空。</p>}
    {id === 'run' && !!params.inputFields?.length && !params.query.trim() && !params.inputs &&
      <p>当前 <code>inputs</code> 使用各类型的示例值。点击「填入示例」可在请求区编辑这些参数。</p>}
    {id !== 'list' && !params.appId && <p>将智能体 ID 设为环境变量 <code>AGENT_ID</code>。</p>}
    {id === 'result' && debugRequest(id, params).path.endsWith('/{run_id}') && <p>将运行 ID 设为环境变量 <code>RUN_ID</code>。</p>}
    <CodeBlock text={curl} title="cURL" label="请求示例" />
    {id === 'run' && params.async && <>
      <p>收到 HTTP 202 后，将 <code>data.run_id</code> 设为环境变量 <code>RUN_ID</code>，再执行下方查询。</p>
      <CodeBlock text={exampleCode(base, 'result', { ...params, runId: '' }).curl} title="cURL · 查询异步结果" label="异步查询示例" />
    </>}
    <CodeBlock text={node} title="Node.js · ES 模块" label="Node.js 示例" />
  </>
}

const errors = [
  ['400', '检查 JSON 语法、顶层字段、正文大小和 User-Agent 请求头。'],
  ['401', '请使用完整的 API Key，检查 Key 是否已停用、撤销或失效。'],
  ['403', '检查接口权限和智能体授权，确认应用仍在发布中。'],
  ['404', '检查智能体、运行 ID 和会话 ID。Harness 续聊和查询记录需使用原 API Key 与智能体。'],
  ['409', '仅原样重试可复用 request_id。核对问题原文、会话 ID 和工作流 inputs，新请求请换用新标识。同一 Harness 会话仍在运行时，请等待上一轮结束。'],
  ['422', '检查 request_id 的字节数、空字符和首尾空白。对照 input_fields 核对 inputs 的字段名、必填项和 JSON 类型，并检查已发布的节点、模型、技能与工具配置。'],
  ['500 / 502 / 504', '服务异常、智能体运行失败或超时，请先排查服务状态。'],
]

export function ErrorCodes() {
  return <>
    <h3>错误码与排查</h3>
    <p>先检查 HTTP 状态码和响应头。SSE 建立前的错误也会返回 JSON，顶层 <code>status</code> 非零，<code>message</code> 包含说明。SSE 建立后收到 <code>run.failed</code> 时，<code>data.error_code</code> 为 timeout 表示超时，run_failed 表示执行失败。</p>
    <dl className="api-facts">{errors.map(([code, desc]) => <div key={code}><dt>{code}</dt><dd>{desc}</dd></div>)}</dl>
    <p>若浏览器无法获取响应，请检查服务地址、证书和跨域设置。跨域调用需允许当前前台来源及 Authorization、Content-Type 请求头。</p>
  </>
}
