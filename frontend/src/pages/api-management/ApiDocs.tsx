import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Braces, CircleAlert, LoaderCircle, Play, Square } from 'lucide-react'
import { apiKeys, apiResponseMode, documentationBaseURL, isWorkflowValueField, scopesForApp, type KeyCatalog } from '@/api/apiManagement'
import {
  debugDraftError, debugKeyError, debugPreviewParams, debugRequest, DebugUploadExpired,
  needsDebugUpload, prepareDebugRun, sendDebug, submittedDebugDraft,
  type DebugDraft, type DebugEndpoint, type DebugResponse, type PendingApproval,
} from '@/api/apiDebug'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'
import ConfirmDialog from '@/components/ConfirmDialog'
import { agentModeLabel } from '@/utils/agentModeLabels'
import { Address, CodeBlock, CopyButton, Documentation, ErrorCodes, Examples } from './ApiReference'
import { agentsFor, emptyParams, followUpParams, operations, paramsForAgent, sampleParams } from './operations'
import ApiDirectory from './ApiDirectory'
import DebugIdentity, { debugKeyOptions } from './DebugIdentity'
import DebugImages from './DebugImages'
import WorkflowInputs from './WorkflowInputs'
import RunSteps from './RunSteps'
import { ApprovalItems, DecisionFields, decisionParams } from './ApprovalDebug'
import '../plaza-chat.css'
import './api-docs.css'

const tabs = ['接口文档', '调用结果', '代码示例', '错误码'] as const
type Tab = typeof tabs[number]

interface DocsProps {
  workspace: string
  catalog: KeyCatalog
  reload: () => void
}

export default function ApiDocs(props: DocsProps) {
  const local = documentationBaseURL(undefined, window.location.origin)
  const configured = documentationBaseURL(props.catalog.external_api_base_url, window.location.origin)
  if (!configured) return <p className="error-msg" role="alert">无法生成请求地址，请联系管理员检查服务器地址和 API 前缀。</p>
  return <Explorer {...props} configured={configured} local={local} />
}

function Explorer({ workspace, catalog, configured, local, reload }: DocsProps & { configured: string; local: string }) {
  const [id, setSelected] = useState<DebugEndpoint>('run')
  const operation = operations.find(op => op.id === id)!
  const options = useMemo(() => debugKeyOptions(catalog, id), [catalog, id])
  // A blank selection never silently chooses a credential. null means manual entry.
  const [keyId, setKeyId] = useState<string | null>(options.length ? '' : null)
  const grant = catalog.keys.find(key => key.id === keyId)
  const unavailable = !!keyId && !options.some(option => option.value === keyId && !option.disabled)
  const [base, setBase] = useState(configured)
  const [secret, setSecret] = useState('')
  const [drafts, setDrafts] = useState<Partial<Record<DebugEndpoint, DebugDraft>>>({})
  const [tab, setTab] = useState<Tab>('接口文档')
  const [error, setError] = useState('')
  const [failure, setFailure] = useState('')
  const [response, setResponse] = useState<DebugResponse>()
  const [confirm, setConfirm] = useState<{ target: DebugEndpoint; input: DebugDraft; uploads: number }>()
  const [uploading, setUploading] = useState<number>()
  const [busy, setBusy] = useState(false)
  const request = useRef<AbortController>()
  const output = useRef<HTMLElement>(null)
  const question = useRef<HTMLTextAreaElement>(null)
  useEffect(() => () => request.current?.abort(), [])

  const agents = useMemo(() => agentsFor(id, catalog.apps, grant), [id, catalog.apps, grant])
  const draft: DebugDraft = drafts[id] ?? paramsForAgent(agents[0])
  const params = debugPreviewParams(draft)
  const { method, path } = debugRequest(id, { ...emptyParams, appId: params.appId, runId: params.runId, approvalId: params.approvalId })
  const valueFields = params.inputFields?.filter(isWorkflowValueField) ?? []
  const crossOrigin = new URL(base).origin !== window.location.origin
  const missing = id !== 'list' && !agents.length
  const hasAttachments = params.accepts_images || params.accepts_files
  let attachmentUnavailable = ''
  if (missing || unavailable) {
    attachmentUnavailable = '请选择有权调用的已发布应用。'
  } else if (!hasAttachments) {
    const setting = params.mode === 'harness'
      ? '在角色设置中勾选「接收本轮图片」或「接收本轮文件」'
      : '在开始节点添加「单文件」或「文件列表」参数，并在「文件读取」节点选择该参数'
    attachmentUnavailable = '请确认工作空间已启用对话附件。' + setting + '。保存并重新发布后即可调试。'
  }
  const scopes = grant && scopesForApp(grant, params.appId)
  const canRead = !scopes || scopes.includes('runs:read')
  const canRun = !scopes || scopes.includes('agents:run')
  const canApprove = params.mode === 'harness' && canRun && (!scopes || scopes.includes('runs:approve'))
  const deciding = confirm?.target === 'decide' ? confirm.input : undefined
  const approve = deciding?.decision === 'approve'
  const pendingAttachments = confirm?.uploads
  const warning = crossOrigin ? '本次将把 API Key 和请求参数发送至 ' + new URL(base).origin + '。请确认此地址由你信任的服务提供。' : ''
  const waiting = id === 'run' && response?.outcome === 'pending' && response.status === 'waiting_approval'
  const canReplay = waiting && !!params.requestId && (!params.async || !!response.stream)
  const decided = id === 'decide' && !busy && !failure &&
    (response?.outcome === 'success' || (response?.stream && !!response.runId && !response.interrupted))

  function resetResult() {
    setError('')
    setFailure('')
    setResponse(undefined)
    if (tab === '调用结果') setTab('接口文档')
  }

  function select(next: DebugEndpoint) {
    if (next === id) return
    resetResult()
    setSelected(next)
  }

  function change(update: Partial<DebugDraft>) {
    resetResult()
    const reset = update.appId !== undefined || (id === 'decide' && update.runId !== undefined)
    const current = reset ? paramsForAgent(agents.find(app => app.id === (update.appId ?? params.appId))) : draft
    setDrafts({ ...drafts, [id]: { ...current, ...update } })
  }

  function chooseKey(next: string | null) {
    const key = catalog.keys.find(row => row.id === next)
    const allowed = agentsFor(id, catalog.apps, key)
    const sameAgent = allowed.find(agent => agent.id === params.appId)
    const fresh = paramsForAgent(sameAgent ?? allowed[0])
    // Keep a compatible question, but never carry a private run or approval
    // from a previous credential into another key's request.
    if (sameAgent && id === 'run') {
      fresh.query = params.query
      fresh.inputs = params.inputs
    }
    setDrafts({ [id]: sameAgent && !keyId && !secret ? draft : fresh })
    setKeyId(next)
    setSecret('')
    resetResult()
  }

  function clear() {
    setKeyId(options.length ? '' : null)
    setSecret('')
    setDrafts({})
    resetResult()
  }

  function showResult() {
    setTab('调用结果')
    output.current?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
  }

  async function execute(target: DebugEndpoint, input: DebugDraft, confirmedCount?: number) {
    if (request.current) return
    setConfirm(undefined)
    if (target !== id || input !== draft) {
      setSelected(target)
      setDrafts({ ...drafts, [target]: input })
    }
    const controller = new AbortController()
    request.current = controller
    let timeout = window.setTimeout(() => controller.abort('timeout'), 310_000)
    let currentUpload: number | undefined
    setBusy(true)
    setFailure('')
    setResponse(undefined)
    showResult()
    let sent = false
    try {
      // Resolve saved keys only after confirmation. The plaintext stays
      // local to this attempt, outside React state and code examples.
      const credential = grant ? await apiKeys(workspace).reveal(grant, controller.signal) : secret
      controller.signal.throwIfAborted()
      const ready = target === 'run'
        ? await prepareDebugRun(base, input, credential, controller.signal, (index, receipt) => {
          if (!receipt) {
            currentUpload = index
            setUploading(index)
            window.clearTimeout(timeout)
            timeout = window.setTimeout(() => controller.abort('timeout'), 120_000)
            return
          }
          setDrafts(previous => {
            const run = previous.run
            if (!run) return previous
            const attachments = run.attachments?.map((item, i) =>
              i === index && 'file' in item ? { ...item, receipt } : item)
            return { ...previous, run: { ...run, attachments } }
          })
        }, confirmedCount) : debugPreviewParams(input)
      controller.signal.throwIfAborted()
      if (target === 'run' && input.attachments?.some(item => 'file' in item)) {
        setDrafts(previous => previous.run ? { ...previous, run: submittedDebugDraft(previous.run) } : previous)
      }
      if (currentUpload !== undefined) {
        setUploading(undefined)
        window.clearTimeout(timeout)
        timeout = window.setTimeout(() => controller.abort('timeout'), 310_000)
      }
      sent = true
      const result = await sendDebug(base, target, ready, credential, controller.signal, progress => {
        if (!controller.signal.aborted && request.current === controller) setResponse(progress)
      })
      if (!controller.signal.aborted) setResponse(result)
    } catch (error) {
      if (error instanceof DebugUploadExpired) {
        setFailure('待发送附件在等待期间到期，未发起运行。请重新发起调用，届时仅准备缺少有效回执的附件。')
      } else if (!sent && currentUpload !== undefined) {
        const reason = !controller.signal.aborted ? '附件准备失败，请检查大小、格式、密钥权限和服务地址。'
          : controller.signal.reason === 'timeout' ? '上传超时。' : '上传已取消。'
        setFailure('附件 ' + (currentUpload + 1) + ' ' + reason + '未发起运行，已保留草稿，可重新发起调用。')
      } else if (!sent) {
        setFailure(controller.signal.aborted ? '已停止等待。调试请求未发送。'
          : '无法读取所选 API Key，请刷新接口列表核对权限，或改用手动输入。')
      } else if (controller.signal.aborted) {
        setFailure((controller.signal.reason === 'timeout' ? '等待响应超时。' : '已停止等待。') +
          (target === 'run' ? '服务端可能仍在执行，请避免重复调用。' : target === 'decide' ? '审批决定可能已生效。' : ''))
      } else {
        setFailure('无法读取响应，请检查服务地址、网络和跨域配置。' +
          (base !== local && local ? '也可以切换到前台当前 API 调试。' : ''))
      }
    } finally {
      window.clearTimeout(timeout)
      request.current = undefined
      setUploading(undefined)
      setBusy(false)
    }
  }

  function submit(target = id, input = draft) {
    const keyError = keyId === null ? debugKeyError(secret) : !grant || unavailable ? '请选择可用的 API Key。' : ''
    const problem = keyError || debugDraftError(target, input)
    if (problem) return setError(problem)
    setError('')
    if (crossOrigin || target === 'decide') {
      const uploads = input.attachments?.filter(item => needsDebugUpload(item)).length ?? 0
      setConfirm({ target, input, uploads })
    } else void execute(target, input)
  }

  function chooseApproval(item: PendingApproval) {
    if (!canApprove || !item.can_approve || !response?.runId) return
    resetResult()
    setDrafts({ ...drafts, decide: {
      ...emptyParams, appId: params.appId, mode: params.mode, include_steps: params.include_steps, runId: response.runId,
      conversationId: response.conversationId ?? '', ...decisionParams(item),
    } })
    setSelected('decide')
    window.requestAnimationFrame(() => document.getElementById('debug-decision')?.focus())
  }

  function continueChat(conversationId: string) {
    const previous = drafts.run?.appId === params.appId ? drafts.run : paramsForAgent(agents.find(app => app.id === params.appId))
    resetResult()
    setSelected('run')
    setDrafts({ ...drafts, run: followUpParams(debugPreviewParams(previous), conversationId) })
    window.requestAnimationFrame(() => question.current?.focus())
  }

  return <div className="api-explorer">
    <ApiDirectory id={id} busy={busy} select={select} reload={reload} />
    <section className="api-composer" aria-label="请求配置">
      <div className="api-config" key={id}>
        <h1>{operation.title}</h1>
        <p>{operation.summary}</p>
        {local && local !== configured && <Select aria-label="调试服务" value={base} disabled={busy} options={[
          { value: configured, label: '对外服务 · ' + new URL(configured).host },
          { value: local, label: '前台当前 API · ' + new URL(local).host },
        ]} onChange={next => { setBase(next); clear() }} />}
        <div className="api-url">
          <span className="api-method" data-method={method}>{method}</span>
          <Address url={base + path} /><CopyButton text={base + path} label="请求地址" />
        </div>
        <h3>身份验证</h3>
        <DebugIdentity options={options} keyId={keyId} secret={secret} busy={busy} crossOrigin={crossOrigin}
          onSelect={chooseKey} onInput={value => {
            setSecret(value)
            if (!debugKeyError(secret) && drafts.run?.attachments?.length) setDrafts({ ...drafts, run: { ...drafts.run, attachments: undefined } })
            resetResult()
          }} />
        {unavailable && <p role="alert">所选密钥无法调用此接口，请切换密钥或手动输入。</p>}
        <h3>请求参数</h3>
        {id === 'list' ? <p>此接口无需其他参数。</p> : <>
          <div className="api-input">
            <label htmlFor="debug-agent">智能体 <em>*</em> <code>app_id</code></label>
            <Select id="debug-agent" aria-label="智能体" value={params.appId} disabled={busy || missing}
              placeholder="暂无可用智能体" options={agents.map(app => ({
                value: app.id, label: app.name + ' · ' + app.id + (id === 'run' && app.accepts_files ? ' · 支持文件' : id === 'run' && app.accepts_images ? ' · 支持图片' : ''),
              }))}
              onChange={appId => change({ appId })} />
            {missing && !unavailable && <small>当前空间暂无可用的{operation.scope === 'runs:approve' ? ' Agent' : '智能体'}，<Link to="/apps">去发布</Link>。</small>}
            {id === 'run' && !missing && <small className="api-published-mode">
              <span>当前发布 · {agentModeLabel(params.mode)}<strong>{apiResponseMode(params).label}</strong></span>
              {params.mode === 'harness' && params.include_steps !== undefined &&
                <span>过程节点内容 · {params.include_steps ? '已开启' : '已关闭'}</span>}
              <span>在{params.mode === 'harness' ? ' Agent 编辑器的「运行策略」' : '工作流编排的「开始」节点'}中设置，发布后生效。</span>
              {params.async && (canRead
                ? <span>受理后，用同一 Key 和运行 ID 查询结果，需 runs:read 权限。</span>
                : <span role="status">此 Key 对该智能体缺少 runs:read 权限，可以发起调用，但无法查询异步结果。</span>)}
            </small>}
          </div>
          {id !== 'run' ? <><div className="api-input">
            <label htmlFor="debug-run">运行 ID <em>*</em> <code>run_id</code></label>
            <input id="debug-run" inputMode="numeric" value={params.runId} placeholder="调用时返回的数字运行 ID" disabled={busy}
              onChange={e => change({ runId: e.target.value, conversationId: '' })} />
            {params.mode === 'workflow' && <small>工作流仅支持查询异步运行记录。</small>}
          </div>
            {id === 'result' && params.mode === 'harness' && <div className="api-resume">
              <Checkbox label="恢复 SSE" checked={!!params.resumeStream} disabled={busy}
                onChange={resumeStream => change({ resumeStream })} />
              <small>继续接收原运行的流式响应。非流式任务仍返回 JSON。</small>
            </div>}
            {id === 'decide' && <DecisionFields params={params} change={change} disabled={busy} />}
          </> : <>
            <div className="api-input">
              <div className="api-query-label">
                <label htmlFor="debug-query">问题 {!hasAttachments && <em>*</em>} <code>query</code></label>
                <button type="button" className="api-text-button" disabled={busy}
                  title={valueFields.length ? '用示例填入问题和开始节点参数' : '填入示例问题'}
                  onClick={() => change(sampleParams(params.mode, params.inputFields))}>填入示例</button>
              </div>
              <textarea ref={question} id="debug-query" disabled={busy} rows={3} value={params.query}
                placeholder={hasAttachments ? "输入问题或直接发送附件" : "输入要发送给智能体的问题"} onChange={e => change({ query: e.target.value })} />
            </div>
            <DebugImages sources={draft.attachments} disabled={busy} unavailableReason={attachmentUnavailable}
              acceptsImages={!hasAttachments || params.accepts_images === true} acceptsFiles={params.accepts_files === true}
              fileLimits={params.file_limits} inputFields={params.inputFields} uploading={uploading} change={attachments => change({ attachments })} onError={setError} />
            <div className="api-input">
              <label htmlFor="debug-conversation">会话 ID <code>conversation_id</code></label>
              <input id="debug-conversation" inputMode="numeric" placeholder="选填，留空创建新会话" disabled={busy}
                value={params.conversationId} onChange={e => change({ conversationId: e.target.value })} />
            </div>
            <div className="api-input">
              <label htmlFor="debug-request">请求标识 <code>request_id</code></label>
              <input id="debug-request" placeholder="选填，1–128 字节" disabled={busy} autoComplete="off" spellCheck={false}
                value={params.requestId} onChange={e => change({ requestId: e.target.value })} />
              <small>仅原样重试时复用。每轮追问请留空或使用新标识。</small>
            </div>
            {params.mode !== 'harness' && !!valueFields.length && <WorkflowInputs key={params.appId}
              fields={valueFields} inputs={params.inputs} disabled={busy} onChange={inputs => change({ inputs })} />}
          </>}
        </>}
      </div>
      <footer>
        {error ? <p role="alert">{error}</p> : waiting ? <small>等待工具审批，请勿重复发起任务。</small>
          : decided ? <small>本次审批决定已提交。</small>
          : id === 'decide' ? <small>请核对工具和审批 ID，提交后无法撤回。</small>
          : id === 'run' && <small>调用会实际运行智能体，可能消耗模型额度。</small>}
        <div>
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={clear}>清空</button>
          {busy ? <button type="button" className="btn btn-secondary" onClick={() => request.current?.abort()}>
            <Square size={14} />停止等待</button>
            : <button type="button" className="btn btn-primary" disabled={unavailable || missing || decided || (waiting && !canReplay)} onClick={() => submit()}>
              <Play size={14} />{id === 'result' ? params.resumeStream ? '恢复 SSE' : '查询结果' : id === 'decide' ? decided ? '已提交' : '提交决定'
                : canReplay ? '原样重试' : waiting ? '等待审批' : '发起调用'}
            </button>}
        </div>
      </footer>
    </section>
    <section ref={output} className="api-inspector" aria-label="文档和结果">
      <nav aria-label="接口详情">
        {tabs.map(name => <button key={name} type="button" aria-pressed={name === tab} onClick={() => setTab(name)}>
          {name}{name === '调用结果' && (response || failure || busy) &&
            <i data-state={busy ? 'pending' : failure ? 'failed' : response?.outcome} />}
        </button>)}
      </nav>
      <article className="api-reading" key={tab + id}>
        {tab === '接口文档' && <Documentation operation={operation} base={configured} />}
        {tab === '代码示例' && <Examples id={id} base={base} params={params} />}
        {tab === '错误码' && <ErrorCodes />}
        {tab === '调用结果' && <CallResult id={id} response={response} failure={failure} busy={busy} uploading={uploading} canReplay={canReplay}
          continueChat={canRun ? continueChat : undefined}
          chooseApproval={canApprove ? chooseApproval : undefined}
          queryRun={canRead && (!response?.stream || params.mode === 'harness') ? (runId, conversationId = '', resumeStream = false) => submit('result', {
            ...emptyParams, appId: params.appId, mode: params.mode, include_steps: params.include_steps, runId, conversationId, resumeStream,
          }) : undefined} />}
      </article>
    </section>
    <ConfirmDialog open={!!confirm}
      title={pendingAttachments ? '确认跨域发送附件并调用？' : deciding ? approve ? '批准本次 MCP 工具调用？' : '拒绝调用并终止运行？' : '确认跨域调用？'}
      confirmText={deciding ? approve ? '确认批准' : '确认拒绝' : '确认调用'}
      variant={deciding && !approve ? 'danger' : 'primary'} onCancel={() => setConfirm(undefined)}
      onConfirm={() => { if (confirm) void execute(confirm.target, confirm.input, confirm.uploads) }}
      description={pendingAttachments ? '将先准备 ' + pendingAttachments + ' 个本地附件（可能上传文件），全部成功后再发起调用。' + warning : deciding ? '运行 ' + deciding.runId + '，审批 ' + deciding.approvalId +
        (deciding.toolName ? '，工具 ' + deciding.toolName : '') + '。' +
        (approve ? '工具可能写入外部系统。流式任务将直接继续返回响应。' : '本次调用不会执行，原任务将终止。') + warning : warning} />
  </div>
}

function StreamingAnswer({ text, busy }: { text: string; busy: boolean }) {
  const preview = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  useEffect(() => {
    const el = preview.current
    if (el && follow.current) el.scrollTop = el.scrollHeight
  }, [text])
  return <section className="api-stream-answer" aria-label="智能体回答" aria-busy={busy}>
    <header>智能体回答{!busy && <CopyButton text={text} label="回答" />}</header>
    <div className="api-stream-preview plaza-chat-md" ref={preview} tabIndex={0} onScroll={event => {
      const el = event.currentTarget
      follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 12
    }}>
      {text ? <ReactMarkdown remarkPlugins={[remarkGfm]} components={{
        // Treat debug output as untrusted. Do not fetch media from the response.
        img: ({ alt }) => <span>{alt || '图片'}</span>,
        a: ({ href, children }) => href && /^https?:\/\//i.test(href)
          ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <>{children}</>,
        input: ({ checked }) => <span>{checked ? '☑' : '☐'}</span>,
      }}>{text}</ReactMarkdown> : <span>已连接，正在等待回答…</span>}
    </div>
  </section>
}

export function CallResult({ id, response, failure, busy, uploading, canReplay, continueChat, queryRun, chooseApproval }: {
  id: DebugEndpoint
  response?: DebugResponse
  failure: string
  busy: boolean
  uploading?: number
  canReplay?: boolean
  continueChat?: (id: string) => void
  queryRun?: (runId: string, conversationId?: string, resumeStream?: boolean) => void
  chooseApproval?: (item: PendingApproval) => void
}) {
  const resumeID = response?.stream && response.runId
  const resume = !busy && resumeID && queryRun
    ? <button className="btn btn-secondary" type="button" onClick={() => queryRun(resumeID, response.conversationId, true)}>恢复 SSE</button>
    : null
  const recovery = !busy && resumeID && (failure || response.interrupted) && <div className="api-async-result">
    <p>运行 ID <code>{resumeID}</code></p>
    {id === 'decide' && !queryRun && <p>请保留相同的 <code>command_id</code> 和审批参数，原样重试即可继续接收流式响应。</p>}
    {resume}
  </div>
  if (failure) return <>
    <p role="alert">{failure}</p>
    {recovery}
  </>
  if (busy && !response) return <div className="api-result-placeholder" role="status"><LoaderCircle size={24} />
    {uploading === undefined ? '正在等待响应…' : '正在准备附件 ' + (uploading + 1) + '…'}</div>
  if (!response) return <div className="api-result-placeholder"><Braces size={26} />发起调用后，在这里查看响应内容。</div>
  const { httpStatus, elapsedMs, text, outcome, runId, conversationId, stream, mcpError, answer, events, completedSteps } = response
  const display = stream && busy ? response.steps ? undefined : text : outcome === 'success' ? answer : undefined
  const accepted = id === 'run' && httpStatus === 202 && outcome === 'pending' && !!runId
  const pending = !busy && id === 'result' && outcome === 'pending'
  const approval = outcome === 'pending' && response.status === 'waiting_approval'
  const directApproval = approval && stream && chooseApproval && response.approvals?.some(item => item.can_approve)
  const decided = id === 'decide' && !stream && outcome === 'success'
  const uncertain = outcome === 'failed' && response.status === 'needs_reconciliation'
  const label = busy ? '正在接收' : approval ? '等待审批' : accepted ? '已受理' : pending ? (response.status === 'queued' ? '排队中' : '运行中')
    : uncertain ? '写入结果待核对' : response.interrupted ? '接收中断' : outcome !== 'success' ? '调用失败'
    : decided ? (response.status === 'approved' ? '已批准' : '已拒绝') : '调用成功'
  const format = stream ? '流式 SSE' : approval ? 'JSON' : accepted ? '异步 JSON' : id === 'run' && outcome === 'success' ? '同步 JSON' : ''
  return <>
    <div className="api-result-info" role="status">
      <strong data-state={outcome}>{label}</strong>
      <code>HTTP {httpStatus}{format && ' · ' + format}</code>
      {busy && completedSteps && <span>已完成 {completedSteps} 步</span>}
      {busy ? <LoaderCircle size={15} /> : <span>{elapsedMs} ms</span>}
    </div>
    {!busy && outcome === 'failed' && mcpError && <div className="api-mcp-error" role="alert">
      <header>
        <CircleAlert size={16} aria-hidden /><strong>MCP 服务端错误</strong>
        <CopyButton text={mcpError.message} label="MCP 错误信息" />
      </header>
      <div>
        {mcpError.toolName && <code>{mcpError.toolName}</code>}
        {mcpError.httpStatus !== undefined && <code>上游 HTTP {mcpError.httpStatus}</code>}
        {mcpError.rpcCode !== undefined && <code>JSON-RPC {mcpError.rpcCode}</code>}
      </div>
      <pre tabIndex={0}>{mcpError.message}</pre>
    </div>}
    {uncertain && <p role="alert">请先在外部系统核对写入结果，避免重复执行。</p>}
    {recovery}
    {(approval || accepted || pending || decided) && runId && <div className="api-async-result">
      <p>运行 ID <code>{runId}</code></p>
      {decided && <p>{response.status === 'approved'
        ? '已批准本次工具调用。原任务将继续处理，可能还有其他调用需要审批。'
        : '已拒绝本次工具调用，原任务已终止。'}</p>}
      {approval && <>
        {response.approvals?.length
          ? <ApprovalItems items={response.approvals} choose={chooseApproval} />
          : <>
            <p>未返回审批明细。请核对原 Key 的 <code>runs:approve</code> 和 <code>agents:run</code> 权限。</p>
            <p>也可由 API Key 签发人或工作空间管理员在
              <a className="api-text-button" href="/mcp/approvals" target="_blank" rel="noreferrer">「MCP 工具 → 待我审批」</a>
              核对运行 ID。批准后原任务会自动继续。</p>
          </>}
        {canReplay && <p>本次已填写 <code>request_id</code>，审批后也可原样重试。</p>}
      </>}
      {directApproval && <p>批准后会直接继续接收流式响应。</p>}
      {approval && resume ? <>
        <p>若管理员或签发人在其他页面处理了审批，可恢复 SSE 继续接收原任务的响应。</p>
        {resume}
      </> : queryRun ? <>
        {!approval && !decided && <p>{accepted ? '本次响应只确认受理，请查询最终结果。' : '运行尚未结束，请稍后再次查询。'}</p>}
        <button className="btn btn-secondary" type="button" onClick={() => queryRun(runId, conversationId)}>
          {decided ? '查询运行记录' : id === 'run' ? '带入运行 ID 查询结果' : '再次查询'}
        </button>
      </> : !directApproval && <p role="alert">请为此 Key 添加 runs:read 权限，再用同一 Key 和运行 ID 查询结果。</p>}
    </div>}
    {(display !== undefined || (busy && response.steps)) && runId && <p>运行 ID <code>{runId}</code></p>}
    {response.steps && <RunSteps steps={response.steps} hidden={response.previewsHidden} busy={busy} />}
    {display !== undefined && <StreamingAnswer text={display} busy={busy} />}
    {!busy && continueChat && conversationId && outcome === 'success' &&
      <button className="btn btn-secondary" type="button" onClick={() => continueChat(conversationId)}>沿用会话追问</button>}
    {!busy && (display !== undefined ? <details className="api-stream-events">
      <summary>{stream ? '查看 SSE 事件' : '查看 JSON 响应'}</summary>
      <CodeBlock title={stream ? 'SSE 事件（已脱敏）' : 'JSON 响应（已脱敏）'} text={events ?? text} label={stream ? 'SSE 事件' : 'JSON 响应'} />
    </details> : <CodeBlock title={stream ? approval ? 'SSE 待审批事件' : 'SSE 最终响应' : '响应正文'}
      text={text || '（空响应）'} label="调用结果" />)}
  </>
}
