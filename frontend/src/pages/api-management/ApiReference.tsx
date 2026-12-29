import { Fragment, useRef, useState } from 'react'
import { Check, Copy, Terminal } from 'lucide-react'
import { debugAccept, debugRequest, type DebugEndpoint, type DebugParams, type PendingApproval } from '@/api/apiDebug'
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
const exampleApprovals = [
  {
    approval_id: '2100000000000000007', revision: 1, tool_name: 'save_draft', effect: 'write',
    policy: 'confirm', argument_keys: ['title', 'content'], expires_at: 1893456000, can_approve: true,
  },
  {
    approval_id: '2100000000000000008', revision: 1, tool_name: 'read_report', effect: 'read',
    policy: 'admin', argument_keys: ['report_id'], expires_at: 1893456000, can_approve: false,
  },
] satisfies PendingApproval[]
const exampleWaiting = { ...exampleReceipt, status: 'waiting_approval', approvals: exampleApprovals }
const exampleMCPError = {
  ...exampleReceipt, status: 'failed', error_code: 'mcp_error', tool_name: 'read_report',
  mcp_http_status: 429, error_message: 'Too many requests. Please retry in 60 seconds.',
}

const responses = {
  result: { ...exampleAnswer, run_id: exampleReceipt.run_id },
  decide: { run_id: exampleReceipt.run_id, approval_id: exampleApprovals[0].approval_id, status: 'rejected' },
  list: { agents: [
    {
      id: '2100000000000000004', name: '产品推荐', mode: 'workflow', stream: true, accepts_images: true, accepts_files: true,
      file_limits: { max_bytes: 20971520, max_total_bytes: 52428800, max_files: 4 },
      input_fields: [
        { name: 'category', type: 'string', required: true },
        { name: 'limit', type: 'int', required: false, has_default: true },
        { name: 'cover', type: 'file', required: false, accepts_images: true },
        { name: 'reports', type: 'array[file]', required: false, accepts_files: true },
      ],
    },
    { id: '2100000000000000003', name: '会议纪要', mode: 'harness', async: true, stream: false, include_steps: true },
    { id: '2100000000000000006', name: '客服问答', mode: 'workflow', async: false, stream: false },
  ] },
}

const exampleSource = { position: 0, node_id: 'root', role_name: '主智能体', is_main_role: true, kind: 'agent.turn' }
const exampleStep = { ...exampleSource, status: 'running', is_role_result: false }
const completedStep = { ...exampleSource, status: 'succeeded', is_role_result: true, text: exampleAnswer.answer }
const finalStep = { ...completedStep, thinking: '先梳理可用的资料。' }

function streamExample() {
  const result = responses.result
  const { run_id, conversation_id, answer } = result
  const started = { run_id, conversation_id, include_steps: true }
  const snapshot = { ...started, origin: 'api', status: 'running', revision: 1, steps: [exampleStep] }
  return [
    { type: 'run.started', data: started },
    { type: 'run.snapshot', data: snapshot },
    { type: 'step.thinking', data: { ...exampleSource, text: finalStep.thinking } },
    { type: 'step.delta', data: { ...exampleSource, text: answer } },
    { type: 'run.snapshot', data: { ...snapshot, revision: 2, status: 'succeeded', answer, steps: [finalStep] } },
    { type: 'step.completed', data: completedStep },
    { type: 'run.completed', data: { ...result, include_steps: true } },
  ].map(event => 'event: ' + event.type + '\ndata: ' + JSON.stringify({ run_id, ...event }) + '\n\n').join('')
}

function jsonExample(data: unknown) {
  return JSON.stringify({ status: 0, message: '', data }, null, 2)
}

const notes = {
  result: <>使用原 Key 和智能体查询运行记录。工作流仅支持回查异步运行，Agent 支持回查所有响应方式。通过 <code>data.conversation_id</code> 确认所属会话，核对 <code>data.run_id</code> 和 <code>data.status</code>。queued 或 running 表示尚未结束，可稍后再次查询。succeeded 时读取 <code>data.answer</code>，failed 时检查 <code>data.error_code</code>。</>,
  decide: <>HTTP 200 且顶层 <code>status</code> 为 0 表示已记录决定。核对 <code>data.run_id</code> 和 <code>data.approval_id</code>。<code>data.status</code> 为 <code>approved</code> 表示允许执行该次调用，<code>rejected</code> 表示已拒绝。收到批准回执后可用原运行 ID 查询最终结果，需 <code>runs:read</code> 权限。</>,
  list: <>从 <code>data.agents</code> 读取智能体列表。<code>id</code> 用作 app_id，<code>mode</code> 为 <code>harness</code> 表示 Agent，为 <code>workflow</code> 表示工作流。<code>stream</code> 为 true 表示流式 SSE，<code>async</code> 为 true 表示异步 JSON。两项互斥，都为 false 或缺省时返回同步 JSON。
    Agent 的 <code>include_steps</code> 表示是否输出过程节点内容。<code>true</code> 表示开启，<code>false</code> 表示关闭。
    <code>accepts_images</code> 为 true 表示该发布版本接收图片；<code>accepts_files</code> 为 true 表示接收文件，大小和数量上限见 <code>file_limits</code>。
    工作流的 <code>input_fields</code> 列出开始节点的自定义参数。普通参数按 <code>name</code> 和 <code>type</code> 放入 <code>inputs</code>。文件参数通过 <code>attachments</code> 提交。
    <code>required</code> 表示是否必填，<code>has_default</code> 为 true 表示已配置默认值，具体值不会返回。</>,
}

function ApprovalGuide({ id }: { id: 'run' | 'result' }) {
  return <>
    <h3>Agent 工具审批</h3>
    {id === 'run' && <p>需要审批时，同步调用返回 HTTP 202。异步调用可在受理回执或运行记录中看到审批状态。流式调用以 <code>run.waiting_approval</code> 结束本次连接，事件的 <code>data</code> 与下方 JSON 示例中的 <code>data</code> 结构相同。</p>}
    <p><code>data.status</code> 为 <code>waiting_approval</code> 表示正在等待审批。如果原 Key 对此智能体同时拥有 <code>agents:run</code> 和 <code>runs:approve</code> 权限，响应会直接包含 <code>data.approvals</code>。未授权时不返回审批明细。可编辑原 Key，勾选「确认 MCP 调用」后查询运行记录。</p>
    <p>一次运行可能有多个待审批项。逐项核对工具和操作影响，再用原 Key 调用「提交审批决定」。批准后原任务自动继续，拒绝或过期会终止任务。</p>
    <table className="api-fields">
      <thead><tr><th>审批项字段</th><th>说明</th></tr></thead>
      <tbody>
        <tr><td><code>approval_id</code><br /><code>revision</code></td><td>审批 ID 和版本号。提交决定时分别用于路径中的 <code>approval_id</code> 和正文中的 <code>expected_revision</code>。</td></tr>
        <tr><td><code>tool_name</code><br /><code>effect</code></td><td>工具名称和操作类型。<code>read</code> 为只读，<code>write</code> 可能写入外部系统。</td></tr>
        <tr><td><code>argument_keys</code></td><td>工具参数名列表，省略参数值和凭据。</td></tr>
        <tr><td><code>policy</code><br /><code>can_approve</code></td><td>仅 <code>confirm</code>（发起人确认）且 <code>can_approve</code> 为 true 时可用 Key 处理。<code>admin</code> 要求管理员审批。</td></tr>
        <tr><td><code>expires_at</code></td><td>到期时间，Unix 时间戳，单位为秒。待审批项在 24 小时后过期。</td></tr>
      </tbody>
    </table>
    <p>在工作空间的「MCP 工具 → 待我审批」中也可以按运行 ID 查找。发起人确认由 Key 签发人处理，管理员审批由工作空间管理员或所有者处理。</p>
    <p>如果 Agent 原先使用流式响应，在「提交审批决定」中选择批准并携带 <code>Accept: text/event-stream, application/json</code>，即可在审批响应中继续接收回答，无需 <code>request_id</code> 或轮询。</p>
    <p>独立查询或恢复 SSE 需要 <code>runs:read</code> 权限，请使用原 Key 和运行 ID。{id === 'run' && <>首次传了 <code>request_id</code> 时，同步或流式调用也可原样重试。未传此标识时，重新提交问题会创建新任务。请在原任务结束后再追问。</>}</p>
    <CodeBlock title={'待审批响应示例 · HTTP ' + (id === 'run' ? '202' : '200')} label="待审批响应示例" text={jsonExample(exampleWaiting)} />
  </>
}

function ResumeGuide({ id }: { id: 'result' | 'decide' }) {
  return <>
    {id === 'decide'
      ? <p>批准后，直接在本次 POST 响应中接收原运行的事件。原 Key 对该智能体只需 <code>agents:run</code> 和 <code>runs:approve</code> 权限，无需 <code>request_id</code> 或轮询。连接中断时，可用同一 <code>command_id</code> 原样重试，已生效的决定不会重复执行。</p>
      : <p>流式连接中断或已在其他入口完成审批时，用原 Key、智能体和运行 ID 发起 GET 即可重新接收事件。只需 <code>runs:read</code> 权限，无需重新提交问题或审批决定。</p>}
    <p>收到 <code>run.started</code> 后，核对原 <code>data.run_id</code> 和 <code>data.conversation_id</code>。重连时清空旧预览，按新快照重建步骤，或从头接收 <code>message.delta</code>。服务端可能一次发回完整回答，不保证逐个 token 推送。</p>
    <ProgressGuide />
    <p>收到 <code>run.completed</code> 且 <code>data.status</code> 为 succeeded 时，以 <code>data.answer</code> 为准。遇到 <code>run.waiting_approval</code>，请停止等待，核对 <code>data.approvals</code> 后逐项处理。遇到 <code>run.failed</code>，查看 <code>data.error_code</code> 和可选的 <code>data.error_message</code>。</p>
    <CodeBlock title="恢复 SSE 示例 · HTTP 200" label="恢复 SSE 示例" text={streamExample()} />
  </>
}

const filterExample = `// event 为每条 data: 后解析出的 JSON
function pickResult(event, { main = false, nodeId } = {}) {
  const { type, data } = event
  if (data?.status !== "succeeded") return
  if (!main && nodeId === undefined) {
    if (type === "run.completed") return data.answer
    return
  }
  if (type !== "step.completed" || !data.is_role_result) return
  if (main ? data.is_main_role : data.node_id === nodeId) return data.text
}
// pickResult(event)                         最终回答
// pickResult(event, { main: true })         主智能体的角色结果
// pickResult(event, { nodeId: "reviewer" }) 审校角色的结果

// 查看指定工作流节点的执行状态
function workflowStatus({ type, data }, nodeId) {
  if (type === "run.snapshot") {
    return data.steps.filter(step =>
      step.kind === "workflow" && step.node_id === nodeId
    ).map(step => ({ position: step.position, status: step.status }))
  }
}`

function ProgressGuide() {
  return <>
    <p>Agent 的 SSE 事件名（<code>event:</code>）与 <code>data:</code> 中 JSON 的 <code>type</code> 一致。可按任一字段筛选。</p>
    <p><strong>只取最终回答</strong>&emsp;筛选 <code>run.completed</code> 中 <code>data.status</code> 为 succeeded 的事件，读取 <code>data.answer</code>。最终回答可能经过工作流处理。</p>
    <p><strong>查看节点 ID</strong>&emsp;在 Agent 编排画布上查看节点 ID。主智能体的角色名称和节点 ID 只读，默认分别为「主智能体」和 <code>root</code>。</p>
    <p><strong>配置节点 ID</strong>&emsp;选中子角色或工作流，在右侧设置节点 ID（<code>node_id</code>）。可用 1–64 个英文字母、数字、下划线或短横线，区分大小写。同一编排内的 ID 不能重复，<code>start</code>、<code>end</code> 和 <code>root</code> 为保留值。发布后，新运行使用新 ID，已有运行和审批续流保留原 ID。</p>
    <p>在「运行策略」勾选「输出过程节点内容」并发布，<code>include_steps</code> 为 true 时即可在调试结果的「过程节点」中核对 ID。引用团队中的节点带有引用前缀，如 <code>team.reviewer</code>。临时角色的节点 ID（如 <code>temp:3</code>）仅在本次运行内有效。</p>
    <p><strong>只取角色结果</strong>&emsp;筛选 <code>step.completed</code> 中 <code>data.is_role_result</code> 为 true 的事件。只取主智能体时，再检查 <code>data.is_main_role</code> 为 true。指定子角色时，匹配 <code>data.node_id</code>。读取 <code>data.text</code> 即可得到本次角色结果。</p>
    <p><strong>跟踪工作流</strong>&emsp;工作流步骤的 <code>data.kind</code> 为 <code>workflow</code>，<code>data.node_id</code> 对应工作流节点自身。快照中的 <code>steps</code> 可用于查看执行状态，接口不返回工作流的内部输入和输出。</p>
    <CodeBlock title="按节点筛选 · JavaScript" label="筛选示例" text={filterExample} />
    <p><strong>定位单次执行</strong>&emsp;同一节点可以执行多次。使用事件顶层的 <code>run_id</code> 和 <code>data.position</code> 定位单步并在重连时去重。例如第三步的 <code>position</code> 为 2。</p>
    <p><strong>实时预览</strong>&emsp;用 <code>run.snapshot</code> 的 <code>data.steps</code> 整体替换步骤列表。筛选 <code>step.delta</code> 的 <code>data.node_id</code> 和 <code>data.kind</code>，把 <code>data.text</code> 追加到对应步骤。主智能体的片段也可能是调用工具前的过渡语。<code>step.thinking</code> 单独展示。步骤完成事件中的正文已包含在快照里，无需重复追加。</p>
    <p>关闭过程输出时，通过 <code>message.delta</code> 接收回答片段。调试页展开「查看 SSE 事件」可检查脱敏后的事件。</p>
  </>
}

function MCPErrorGuide() {
  return <>
    <h3>MCP 服务端错误</h3>
    <p>工具执行失败时，先检查 <code>data.error_code</code>。若有可显示的服务端响应，<code>data.error_message</code> 包含脱敏后的错误内容，<code>data.tool_name</code> 标识出错的工具。</p>
    <p><code>data.mcp_http_status</code> 和 <code>data.mcp_rpc_code</code> 分别表示 MCP 服务端的 HTTP 状态码和 JSON-RPC 错误码，均可省略。上游 HTTP 200 也可能包含工具错误。</p>
    <p>若 <code>data.status</code> 为 <code>needs_reconciliation</code>，写入结果尚未确认。请先核对外部系统，避免重复写入。</p>
  </>
}

function RequestFields({ id }: { id: DebugEndpoint }) {
  return <>
    <h3>请求参数</h3>
    <table className="api-fields">
      <thead><tr><th>字段</th><th>说明</th></tr></thead>
      <tbody>
        <tr><td><code>Authorization</code><small>请求头 · 必填</small></td>
          <td>使用 <code>{'Bearer <API_KEY>'}</code>，密钥需具备上述权限。</td></tr>
        {(id === 'run' || id === 'decide') && <tr><td><code>Content-Type</code><small>请求头 · 必填</small></td><td><code>application/json</code></td></tr>}
        {id !== 'list' && <tr><td><code>Accept</code><small>请求头 · 选填</small></td>
          <td><code>text/event-stream, application/json</code>。{id === 'run' ? '响应方式由发布配置决定。' : id === 'decide' ? '仅批准时生效，拒绝时始终返回 JSON。' : '恢复 Agent 的流式响应时传入，普通查询默认返回 JSON。'}
            是否输出过程节点内容由 Agent 的「运行策略」决定。</td></tr>}
        {id !== 'list' && <tr><td><code>app_id</code><small>路径 · 必填</small></td>
          <td>已发布智能体的 ID。密钥须对该智能体拥有上述权限。拥有 <code>agents:read</code> 权限时，可通过「列出智能体」获取 ID。</td></tr>}
        {id !== 'list' && id !== 'run' && <tr><td><code>run_id</code><small>路径 · 必填</small></td>
          <td>原调用返回的正整数字符串，取自 <code>data.run_id</code>。</td></tr>}
        {id === 'decide' && <>
          <tr><td><code>approval_id</code><small>路径 · 必填</small></td>
            <td>取自 <code>data.approvals</code> 中相应条目的 <code>approval_id</code>，正整数字符串。仅可处理 <code>can_approve</code> 为 true 的项目。</td></tr>
          <tr><td><code>decision</code><small>正文 · 必填</small></td>
            <td>填 <code>approve</code> 批准本次调用，或 <code>reject</code> 拒绝并终止原任务。</td></tr>
          <tr><td><code>expected_revision</code><small>正文 · 必填</small></td>
            <td>该审批项的 <code>revision</code>，以 JSON 正整数传入。版本不匹配时返回 409。</td></tr>
          <tr><td><code>command_id</code><small>正文 · 必填</small></td>
            <td>审批命令的幂等标识。每次决定使用新标识，仅原样重试时复用。长度为 1–128 字节，不能包含空字符或首尾空白。</td></tr>
        </>}
        {id === 'run' && <>
          <tr><td><code>query</code><small>正文 · 有附件时可省略</small></td>
            <td>发给智能体的问题，最多 32 KiB。至少填写非空白问题或提供一个附件。JSON 请求体上限为 128 KiB。</td></tr>
          <tr><td><code>attachments</code><small>正文 · 选填</small></td>
            <td>按发送顺序排列的附件列表。<code>image</code> 可填 <code>file_id</code> 或公网 HTTPS <code>url</code>，<code>file</code> 只填 <code>file_id</code>。省略或传空数组代表本轮无附件。附件不接受 null、Base64 或 data URI。</td></tr>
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
      <h3>上传和发送附件</h3>
      <p>图片和文件共用 <code>file_limits.max_files</code> 的数量上限。发送图片前确认 <code>accepts_images</code> 为 true。支持静态 JPEG、PNG 和 WebP，图片最多 4 张，单张最多 5 MiB 和 2000 万像素，图片合计最多 12 MiB。发送文件前确认 <code>accepts_files</code> 为 true，再按 <code>file_limits</code> 校验单个文件大小和本次附件总大小。</p>
      <p>持有 <code>agents:run</code> 权限时，用同一 Key 向 <code>POST /agents/{'{app_id}'}/files</code> 发送 <code>multipart/form-data</code>，每次用 <code>file</code> 字段上传一个附件。成功后取 <code>data.file_id</code> 和 <code>data.type</code>，<code>data.expires_at</code> 是待发送附件的到期时间戳（Unix 毫秒）。也可直接传公网 HTTPS 图片地址，仅支持 443 端口，不跟随跳转。</p>
      <p>文件可先向 <code>POST /agents/{'{app_id}'}/files/check-upload</code> 发送包含 <code>type</code>（<code>file</code>）、<code>sha256</code>、<code>name</code>、<code>mime_type</code> 和 <code>size_bytes</code> 的 JSON。命中时使用 <code>data.attachment</code> 中的新引用，返回 null 时再上传原件。</p>
      <p>仅发图时可传 <code>{'{"attachments":[{"type":"image","file_id":"file_before"}]}'}</code>。图文混合时可传 <code>{'{"query":"对比两张图","attachments":[{"type":"image","file_id":"file_before"},{"type":"image","url":"https://example.com/after.png"}]}'}</code>。单独发送文件可用 <code>{'{"attachments":[{"type":"file","file_id":"file_report"}]}'}</code>。工作流的其他必填参数仍需通过 <code>inputs</code> 提供。</p>
      <p>工作流的单文件（<code>file</code>）和文件列表（<code>array[file]</code>）是开始节点参数。用附件项的 <code>field</code> 指定参数名，例如 <code>{'{"attachments":[{"type":"image","file_id":"file_cover","field":"cover"},{"type":"file","file_id":"file_report","field":"reports"}]}'}</code>。有多个可接收附件的参数时，每项都要填写 <code>field</code>。只有一个时可以省略。单文件参数最多接收一项，每个参数接收的附件类型见 <code>input_fields</code>。</p>
      <p>首次受理后附件绑定到调用身份、应用和会话。文件原件在上传时保存。模型收到引用，可按需调用文件工具或文档解析工具。工作流通过「文件读取」节点读取选定的开始节点文件参数，模型可引用节点输出的图片和正文。Agent 获授权后可按需读取同一会话的历史附件。到期后请重新上传。查询异步结果和恢复审批时，使用原运行 ID。</p>
      <h3>重试与多轮对话</h3>
      <p>Agent 和工作流都支持幂等重试。使用同一 API Key 调用同一智能体，原样重试时复用 <code>request_id</code>，即可沿用首次调用的运行记录、发布版本和响应方式。</p>
      <p>重试时保留 <code>query</code> 原文、<code>conversation_id</code>、<code>inputs</code> 和 <code>attachments</code>。更换附件、换序、修改图片链接或修改目标文件参数都会改变请求。首次省略会话 ID 时，重试也要省略。对象字段顺序不影响匹配。复用标识但修改参数会返回 409。</p>
      <p>追问时，等待上一轮结束，传回会话 ID，并换用新的请求标识或省略该字段。例如，第二轮请求体可写为 <code>{'{"query":"请举个例子","conversation_id":"2100000000000000002","request_id":"review-02"}'}</code>。</p>
      <p><strong>Agent</strong> 只接受此接口返回的会话 ID，与广场会话隔离。下一轮最多带入最近 8 轮成功对话，总计不超过 32 KiB。会话不存在或无权访问时返回 404。同一会话仍在运行时，提交不同请求会返回 409。</p>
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
      <div><dt>所需权限</dt><dd><code>{scope}</code>{scope === 'runs:approve' && <>和 <code>agents:run</code></>}</dd></div>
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
      </dd> : id === 'list' ? <dd><code>application/json</code></dd> : <dd className="api-format-links">
        <button type="button" className="api-text-button" onClick={() => jumpTo(syncHeading.current)}>JSON</button>
        <button type="button" className="api-text-button" onClick={() => jumpTo(sseHeading.current)}>恢复 SSE</button>
      </dd>}</div>
    </dl>
    {id === 'run' && <p>Agent 和工作流共用此接口，均支持三种响应方式。响应方式由已发布的编排决定，默认为同步 JSON。同步和流式调用通常直接返回答案。异步调用需另行查询最终结果。请求顶层不接受 <code>async</code>、<code>stream</code> 或 <code>mode</code>。</p>}
    {scope === 'runs:approve' && <p>仅支持原 API Key 发起的 Agent 运行。审批策略 <code>confirm</code> 允许原 Key 确认。策略 <code>admin</code> 要求工作空间管理员或所有者在「MCP 工具 → 待我审批」中处理。</p>}
    {id === 'decide' && <p>收到 <code>waiting_approval</code> 后，直接从响应的 <code>data.approvals</code> 选择要处理的工具调用。批准后工具可能写入外部系统。决定仅对本次调用生效，不能修改工具参数或记住授权。</p>}
    {(id === 'decide' || id === 'result') && <p>响应方式以原运行的发布快照为准。{id === 'decide' ? '调试页在选择批准时自动请求 SSE。' : '调试时勾选「恢复 SSE」即可请求事件流。'}未明确请求 SSE、原运行为非流式或建流前出错时均返回 JSON。请按实际响应头 <code>Content-Type</code> 选择解析方式。</p>}
    <RequestFields id={id} />
    <h3>响应说明</h3>
    {(id === 'run' || id === 'result') && <>
      <p>Agent 开启过程节点后，同步 JSON 和运行记录会附带 <code>data.steps</code>。异步提交仍只返回受理回执，请查询原运行记录查看步骤。</p>
      <p>每步包含从 0 开始的 <code>position</code>、类型 <code>kind</code>、状态 <code>status</code>、节点 ID <code>node_id</code> 和所属角色名称 <code>role_name</code>。工作流步骤使用工作流节点的 ID，其他步骤使用所属角色的节点 ID。<code>is_main_role</code> 表示该步骤是否属于主智能体。<code>is_role_result</code> 为 true 时，<code>text</code> 是该角色本次执行的完整结果。若 <code>previews_hidden</code> 为 true，隐藏中间内容。</p>
    </>}
    {id === 'run' ? <>
      <p>按 HTTP 状态码和响应头 <code>Content-Type</code> 选择解析方式。三种响应都返回 <code>data.conversation_id</code>。同步和流式请求最长等待 5 分钟。</p>
      <p>两类智能体的响应字段相同。<code>data.run_id</code> 标识单次运行，Agent 和异步工作流返回正整数字符串，工作流的同步和流式调用返回 UUID。续聊时复用会话 ID，每轮都会生成新的运行 ID。</p>
      <p>断开连接后，Agent 运行可能继续，工作流可能中止。原样重试已中止或失败的工作流不会自动重新执行。确认需要重新执行时请换用新的 <code>request_id</code>。</p>
      <section className="api-response-format">
        <h4 ref={syncHeading} tabIndex={-1}>非流式同步 · JSON</h4>
        <p>运行完成后一次返回 <code>application/json</code>。确认 HTTP 200、<code>status</code> 为 0 且 <code>data.status</code> 为 succeeded，再读取 <code>data.answer</code>。</p>
        <p>需要工具审批时返回 HTTP 202 和 <code>waiting_approval</code>，有权限的 Key 可直接读取 <code>data.approvals</code>。执行失败返回 502，等待超时返回 504。请求失败时检查 HTTP 状态码和 <code>message</code>。MCP 调用失败时，502 响应还可能包含 <code>data.error_message</code>。</p>
        <CodeBlock title="同步响应示例 · HTTP 200" label="同步响应示例" text={jsonExample(exampleAnswer)} />
      </section>
      <section className="api-response-format">
        <h4 ref={asyncHeading} tabIndex={-1}>非流式异步 · JSON</h4>
        <p>HTTP 202 且 <code>status</code> 为 0 表示已受理。<code>data.status</code> 通常为 queued 或 running，重试时可能已经结束。受理响应不含 <code>answer</code>。若为 <code>waiting_approval</code>，有权限的 Key 可直接读取 <code>data.approvals</code>。</p>
        <p>用同一 Key 和智能体请求 <code>GET {debugRequest('result', emptyParams).path}</code>，需 <code>runs:read</code> 权限。排队或运行中可稍后再查。成功时读取 <code>data.answer</code>，失败时查看 <code>data.error_code</code>。</p>
        <CodeBlock title="异步受理示例 · HTTP 202" label="异步受理示例" text={jsonExample(exampleReceipt)} />
      </section>
      <section className="api-response-format">
        <h4 ref={sseHeading} tabIndex={-1}>流式响应 · SSE</h4>
        <p>建立连接后通过 <code>text/event-stream</code> 逐步返回。按空行分隔事件，解析 <code>data:</code> 后的 JSON，忽略 <code>: keep-alive</code> 心跳。建流前的错误仍返回 JSON。</p>
        <ProgressGuide />
        <table className="api-fields">
          <thead><tr><th>事件类型</th><th>处理方式</th></tr></thead>
          <tbody>
            <tr><td><code>run.started</code></td><td>记录 <code>data.run_id</code> 和 <code>data.conversation_id</code>，等待回答。</td></tr>
            <tr><td><code>run.snapshot</code></td><td>步骤全量快照。核对 <code>data.origin</code> 为 api、运行和会话 ID 一致，<code>data.revision</code> 为正整数。快照中的回答仅供预览。</td></tr>
            <tr><td><code>step.delta</code><br /><code>step.thinking</code></td><td>步骤正文和思考增量。第一条快照前和步骤停止运行后不接受增量。</td></tr>
            <tr><td><code>step.completed</code></td><td>单步成功。按 <code>data.kind</code> 区分模型调用（agent.turn）、工具调用（mcp.call）和工作流（workflow）。仅在有可见正文时返回 <code>data.text</code>，工具回执不公开。</td></tr>
            <tr><td><code>message.delta</code></td><td>工作流及未开启过程内容的 Agent 依次追加 <code>data.text</code>，用于实时预览。</td></tr>
            <tr><td><code>run.waiting_approval</code></td><td>工具正在等待审批。有权限的 Key 可直接从事件读取 <code>data.approvals</code>。保留运行 ID，提交批准时可直接恢复 SSE。</td></tr>
            <tr><td><code>run.completed</code></td><td>核对运行 ID 和 <code>data.status</code>。状态为 succeeded 时，用 <code>data.answer</code> 替换预览。</td></tr>
            <tr><td><code>run.failed</code></td><td>本次运行失败。检查 <code>data.error_code</code>。MCP 调用失败时可从 <code>data.error_message</code> 读取服务端错误内容。</td></tr>
          </tbody>
        </table>
        <p>HTTP 200 只表示流已建立。未收到完成事件就断开时，已收到的片段不能当作最终回答。重试时可能只回放最终答案。多个输出、工具调用或角色委派可能让片段延后至运行结束时才发出。</p>
        <CodeBlock title="SSE 响应示例 · HTTP 200" label="SSE 响应示例" text={streamExample()} />
      </section>
      <ApprovalGuide id={id} />
      <MCPErrorGuide />
      <h3>使用限制</h3>
      <p>Agent 可按发布配置运行内部工作流、引用同一工作空间已发布的 Agent，并使用服务账号的 MCP 工具。同一工具 ID 下，新调用自动采用最新策略。请求只能指定入口智能体，不能直接指定内部工作流、工具或角色。</p>
      <p>Agent 暂不支持使用个人凭据的 MCP 工具、技能脚本或创建技能草稿。直接调用工作流时，需要开始节点和消息输出节点，暂不支持「会话读取」和「消息写入」节点。</p>
    </> : id === 'list' ? <>
      <p>{notes.list}</p>
      <CodeBlock title="JSON 响应示例 · HTTP 200" label="响应示例" text={jsonExample(responses.list)} />
    </> : <>
      <section className="api-response-format">
        <h4 ref={syncHeading} tabIndex={-1}>{id === 'decide' ? '审批回执' : '运行记录'} · JSON</h4>
        <p>{notes[id]}</p>
        <CodeBlock title="JSON 响应示例 · HTTP 200" label="响应示例" text={jsonExample(id === 'result'
          ? { ...responses.result, include_steps: true, steps: [finalStep] } : responses.decide)} />
      </section>
      <section className="api-response-format">
        <h4 ref={sseHeading} tabIndex={-1}>恢复原运行 · SSE</h4>
        <ResumeGuide id={id} />
      </section>
      <MCPErrorGuide />
      {id === 'result' && <>
        <p>下例中，查询运行记录成功，MCP 服务端返回了限流错误。</p>
        <CodeBlock title="MCP 调用失败示例 · HTTP 200" label="MCP 调用失败示例" text={jsonExample(exampleMCPError)} />
        <ApprovalGuide id={id} />
      </>}
    </>}
  </>
}

export function Examples({ id, base, params }: { id: DebugEndpoint; base: string; params: DebugParams }) {
  const { curl, node, error } = exampleCode(base, id, params)
  if (error) return <><h3>调用示例</h3><p role="alert">{error}更正参数后即可查看示例。</p></>
  const { path } = debugRequest(id, params)
  const accept = debugAccept(id, params)
  return <>
    <h3>调用示例</h3>
    <p>示例随请求参数更新。{id === 'run' && '没有填写问题或附件时使用示例文本。'}请将密钥放入服务端环境变量 <code>FLOQEX_API_KEY</code>，通过 HTTPS 调用。</p>
    {id === 'decide' && <p>{!params.decision && <>示例使用 <code>reject</code>（拒绝）。</>}执行前请核对决定和版本号。每个新决定使用唯一的 <code>command_id</code>，原样重试时保持不变。批准可能触发实际写入，拒绝会终止任务。</p>}
    {id !== 'run' && accept
      ? <p>示例显式请求恢复 SSE。cURL 用 <code>-N</code> 实时显示事件，Node.js 按实际 <code>Content-Type</code> 读取 SSE 或 JSON。遇到下一次审批时仅展示待处理项，需人工核对。</p>
      : id === 'decide' ? <p>在参数区选择「批准本次调用」可查看直接接收 SSE 的示例。</p>
      : id === 'result' && params.mode === 'harness' && <p>勾选「恢复 SSE」可查看重连示例。</p>}
    {id === 'run' && <p>cURL 显示响应头{(params.stream || accept) && <>，并用 <code>-N</code> 关闭输出缓冲</>}。Node.js 按实际 <code>Content-Type</code> 处理同步 JSON、异步 JSON 或 SSE。收到异步回执后，使用同一 Key 自动查询结果，需 <code>runs:read</code> 权限。遇到待审批状态时停止等待，打印运行 ID 和可见的审批明细。</p>}
    {accept && params.mode === 'harness' && <p>开启「输出过程节点内容」时，Node.js 示例将步骤单独写入标准错误流。最终回答以 <code>data.answer</code> 为准。</p>}
    {id === 'run' && <p>仅原样重试时复用 <code>request_id</code>。追问时传入上次返回的 <code>conversation_id</code>，请求标识请换新或留空。</p>}
    {id === 'run' && !!params.inputFields?.length && !params.query.trim() && !params.attachments?.length && !params.inputs &&
      <p>当前 <code>inputs</code> 使用各类型的示例值。点击「填入示例」可在请求区编辑这些参数。</p>}
    {path.includes('{app_id}') && <p>将智能体 ID 设为环境变量 <code>AGENT_ID</code>。</p>}
    {path.includes('{run_id}') && <p>将运行 ID 设为环境变量 <code>RUN_ID</code>。</p>}
    {path.includes('{approval_id}') && <p>将 <code>data.approvals</code> 中选定的审批 ID 设为环境变量 <code>APPROVAL_ID</code>。</p>}
    {id === 'run' && (params.accepts_images || params.accepts_files) && <>
      <p>调试时在发起调用后准备本地附件。自行调用时，可先用以下命令上传，将示例的本地附件占位 ID 替换为返回的 <code>data.file_id</code>。示例中的远程图片链接也已替换为占位地址。</p>
      <CodeBlock text={'curl -sS "' + base + path.replace('{app_id}', '$AGENT_ID').replace(/\/runs$/, '/files') +
        '" -H "Authorization: Bearer $FLOQEX_API_KEY" -F "file=@' + (params.accepts_files ? 'report.pdf' : 'before.png') + '"'} title="cURL · 上传附件" label="上传附件示例" />
    </>}
    <CodeBlock text={curl} title="cURL" label="请求示例" />
    {id === 'run' && (params.async || params.mode === 'harness') && <>
      {params.mode === 'harness' && <p>收到 <code>waiting_approval</code> 时，先核对 <code>data.approvals</code>。{params.stream ? '提交批准时可直接接收 SSE，断线后也可用下方命令重连。' : '处理审批后再查询最终结果。'}</p>}
      <p>将 <code>data.run_id</code> 设为环境变量 <code>RUN_ID</code>，执行下方命令查询原运行记录。</p>
      <CodeBlock text={exampleCode(base, 'result', { ...params, runId: '', resumeStream: params.stream }).curl}
        title={params.stream ? 'cURL · 恢复 SSE' : params.async ? 'cURL · 查询异步结果' : 'cURL · 查询运行记录'} label="查询示例" />
    </>}
    <CodeBlock text={node} title="Node.js · ES 模块" label="Node.js 示例" />
  </>
}

const errors = [
  ['400', '检查 JSON 语法、顶层字段、正文大小和 User-Agent 请求头。'],
  ['401', '请使用完整的 API Key，检查 Key 是否已停用、撤销或失效。'],
  ['403', '检查接口权限和智能体授权，确认应用仍在发布中。审批接口需要 runs:approve 和 agents:run。管理员审批须在工作空间处理。'],
  ['404', '检查智能体、运行 ID、会话 ID 和审批 ID。Agent 续聊、查询和审批需使用原 API Key 与智能体。'],
  ['409', '仅原样重试可复用 request_id。核对问题原文、会话 ID、工作流 inputs、附件来源和顺序，新请求请换用新标识。同一 Agent 会话仍在运行时，请等待上一轮结束。审批项已处理、失效或 command_id 冲突时，请查询运行记录核对最新状态。'],
  ['413', '请减少附件数量或大小，检查图片尺寸和单件及总容量限制。'],
  ['422', '检查附件格式、来源和有效期，以及发布配置是否允许接收该附件。检查 request_id 的字节数、空字符和首尾空白。对照 input_fields 核对 inputs 的字段名、必填项和 JSON 类型。检查已发布的 Agent 及引用角色是否绑定了个人凭据工具、技能脚本，或开启了创建技能草稿。提交审批决定时，检查 decision、expected_revision 和 command_id。'],
  ['500 / 502 / 504', '服务异常、智能体运行失败或超时，请先排查服务状态。'],
]

export function ErrorCodes() {
  return <>
    <h3>错误码与排查</h3>
    <p>先检查 HTTP 状态码和响应头。SSE 建立前的错误也会返回 JSON，顶层 <code>status</code> 非零，<code>message</code> 包含说明。SSE 建立后收到 <code>run.failed</code> 时，<code>data.error_code</code> 为 timeout 表示超时，run_failed 表示执行失败。</p>
    <dl className="api-facts">{errors.map(([code, desc]) => <div key={code}><dt>{code}</dt><dd>{desc}</dd></div>)}</dl>
    <p>若 HTTP 422 提示 MCP 工具不可用，请检查服务和工具是否启用、调用策略是否允许执行。更换服务地址或认证配置后，请同步工具，在角色中移除失效绑定，重新绑定工具并发布智能体。同名工具的 ID 也可能变化。</p>
    <p>运行记录中的 <code>data.error_code</code> 为 <code>approval_rejected</code> 表示审批被拒绝，<code>approval_expired</code> 表示审批已过期。原任务已终止。</p>
    <p>若浏览器无法获取响应，请检查服务地址、证书和跨域设置。跨域调用需允许当前前台来源及 Authorization、Content-Type 请求头。</p>
    <MCPErrorGuide />
    <p><code>mcp_error</code> 表示参数校验或工具调用失败。<code>mcp_unavailable</code> 表示工具当前不可用，请检查授权、连接和工具策略。<code>write_unconfirmed</code> 表示外部写入结果待核对。</p>
  </>
}
