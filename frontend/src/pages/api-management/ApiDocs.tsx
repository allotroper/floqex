import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Braces, KeyRound, ListFilter, LoaderCircle, Play, RefreshCw, Search, Square } from 'lucide-react'
import { apiResponseMode, displayKey, documentationBaseURL, matchesKey, scopesForApp, type ApiKey, type KeyCatalog } from '@/api/apiManagement'
import { debugInputError, debugKeyError, debugRequest, sendDebug, type DebugEndpoint, type DebugParams, type DebugResponse } from '@/api/apiDebug'
import Select from '@/components/Select'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Address, CodeBlock, CopyButton, Documentation, ErrorCodes, Examples } from './ApiReference'
import { agentsFor, emptyParams, followUpParams, operationsFor, paramsForAgent, sampleParams } from './operations'
import WorkflowInputs from './WorkflowInputs'
import './api-docs.css'

const tabs = ['接口文档', '调用结果', '代码示例', '错误码'] as const
type Tab = typeof tabs[number]

export default function ApiDocs({ catalog, reload }: { catalog: KeyCatalog; reload: () => void }) {
  const [keyId, setKeyId] = useState('')
  const key = catalog.keys.find(row => row.id === keyId && row.enabled && row.issuer_valid)
  const local = documentationBaseURL(undefined, window.location.origin)
  const configured = documentationBaseURL(catalog.external_api_base_url, window.location.origin)
  if (!configured) return <p className="error-msg" role="alert">无法生成请求地址，请联系管理员检查服务器地址和 API 前缀。</p>
  return <Explorer key={key?.id ?? ''} grant={key} catalog={catalog} chooseKey={setKeyId}
    configured={configured} local={local} reload={reload} />
}

function Explorer({ catalog, grant, chooseKey, configured, local, reload }: {
  catalog: KeyCatalog
  grant?: ApiKey
  chooseKey: (id: string) => void
  configured: string
  local: string
  reload: () => void
}) {
  const available = operationsFor(catalog.apps, grant)
  const [selected, setSelected] = useState<DebugEndpoint>('run')
  const operation = available.find(op => op.id === selected) ?? available[0]
  const id = operation?.id ?? 'run'
  const [search, setSearch] = useState('')
  const [base, setBase] = useState(configured)
  const [secret, setSecret] = useState('')
  const [drafts, setDrafts] = useState<Partial<Record<DebugEndpoint, DebugParams>>>({})
  const [tab, setTab] = useState<Tab>('接口文档')
  const [error, setError] = useState('')
  const [failure, setFailure] = useState('')
  const [response, setResponse] = useState<DebugResponse>()
  const [confirm, setConfirm] = useState<{ target: DebugEndpoint; input: DebugParams }>()
  const [busy, setBusy] = useState(false)
  const request = useRef<AbortController>()
  const output = useRef<HTMLElement>(null)
  const question = useRef<HTMLTextAreaElement>(null)
  useEffect(() => () => request.current?.abort(), [])

  const agents = agentsFor(id, catalog.apps, grant)
  const params = drafts[id] ?? paramsForAgent(agents[0])
  const { method, path } = debugRequest(id, { ...emptyParams, appId: params.appId, runId: params.runId })
  const crossOrigin = new URL(base).origin !== window.location.origin
  const missing = id !== 'list' && !agents.length
  const scopes = grant && scopesForApp(grant, params.appId)
  const canRead = !scopes || scopes.includes('runs:read')
  const canRun = !scopes || scopes.includes('agents:run')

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

  function change(update: Partial<DebugParams>) {
    resetResult()
    setDrafts({ ...drafts, [id]: { ...params, ...update } })
  }

  function clear() {
    setSecret('')
    setDrafts({ [id]: paramsForAgent(agents.find(agent => agent.id === params.appId)) })
    resetResult()
  }

  function showResult() {
    setTab('调用结果')
    output.current?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
  }

  async function execute(target: DebugEndpoint, input: DebugParams) {
    if (request.current) return
    setConfirm(undefined)
    if (target !== id) {
      setSelected(target)
      setSearch('')
      setDrafts({ ...drafts, [target]: input })
    }
    const controller = new AbortController()
    request.current = controller
    const timeout = window.setTimeout(() => controller.abort('timeout'), 310_000)
    setBusy(true)
    setFailure('')
    setResponse(undefined)
    showResult()
    try {
      const result = await sendDebug(base, target, input, secret, controller.signal, progress => {
        if (!controller.signal.aborted && request.current === controller) setResponse(progress)
      })
      if (!controller.signal.aborted) setResponse(result)
    } catch {
      if (controller.signal.aborted) {
        setFailure((controller.signal.reason === 'timeout' ? '等待响应超时。' : '已停止等待。') +
          (target === 'run' ? '服务端可能仍在执行，请避免重复调用。' : ''))
      } else {
        setFailure('无法读取响应，请检查服务地址、网络和跨域配置。' +
          (base !== local && local ? '也可以切换到前台当前 API 调试。' : ''))
      }
    } finally {
      window.clearTimeout(timeout)
      request.current = undefined
      setBusy(false)
    }
  }

  function submit(target = id, input = params) {
    const value = secret.trim()
    const problem = debugKeyError(value) || debugInputError(target, input)
    if (problem) return setError(problem)
    if (grant && !matchesKey(value, grant.masked_key)) {
      return setError('输入的密钥与所选 Key 不匹配，请检查密钥或切换筛选条件。')
    }
    setError('')
    if (crossOrigin) setConfirm({ target, input })
    else void execute(target, input)
  }

  function continueChat(conversationId: string) {
    const previous = drafts.run?.appId === params.appId ? drafts.run : paramsForAgent(agents.find(app => app.id === params.appId))
    resetResult()
    setSearch('')
    setSelected('run')
    setDrafts({ ...drafts, run: followUpParams(previous, conversationId) })
    window.requestAnimationFrame(() => question.current?.focus())
  }

  const filtered = available.filter(item => {
    const info = debugRequest(item.id, emptyParams)
    return [item.title, item.summary, item.id, item.scope, info.method, info.path]
      .join(' ').toLowerCase().includes(search.trim().toLowerCase())
  })

  return <div className="api-explorer">
    <aside className="api-directory">
      <header>
        <h2><ListFilter size={18} />接口列表</h2>
        <button type="button" className="api-icon" aria-label="刷新 API 管理" title="刷新接口和授权，清空调试内容"
          disabled={busy} onClick={reload}><RefreshCw size={16} /></button>
      </header>
      <label className="api-search"><Search size={15} />
        <input type="search" aria-label="搜索接口" placeholder="搜索接口或路径" value={search} onChange={event => setSearch(event.target.value)} />
      </label>
      {!!catalog.keys.length && <Select aria-label="按 Key 查看授权接口" value={grant?.id ?? ''} onChange={chooseKey}
        disabled={busy} options={[{ value: '', label: '全部接口（不限 Key）' }, ...catalog.keys.map(row => ({
          value: row.id, label: row.name + ' · ' + displayKey(row.masked_key) +
            (!row.issuer_valid ? '（已失效）' : !row.enabled ? '（已停用）' : ''),
          disabled: !row.enabled || !row.issuer_valid,
        }))]} />}
      <nav aria-label="接口列表">
        {filtered.map(item => {
          const verb = debugRequest(item.id, emptyParams).method
          return <button type="button" key={item.id} disabled={busy} aria-pressed={id === item.id} onClick={() => select(item.id)}>
            <span className="api-method" data-method={verb}>{verb}</span>{item.title}
          </button>
        })}
        {!filtered.length && !!available.length && <p role="status">没有匹配的接口</p>}
      </nav>
      <Link to="/api-management"><KeyRound size={15} />API Keys</Link>
    </aside>
    {!operation ? <p className="api-unavailable" role="status">此 Key 暂无可用的授权接口，请切换 Key 或更新授权。</p> : <>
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
          <div className="api-input">
            <label htmlFor="debug-secret">API Key <em>*</em></label>
            <input type="password" id="debug-secret" autoComplete="new-password" spellCheck={false} disabled={busy}
              value={secret} onChange={e => { setSecret(e.target.value); resetResult() }}
              placeholder={grant ? displayKey(grant.masked_key) : '输入完整的 API Key'} />
            <small>密钥仅在本页使用，离开页面后清除。{crossOrigin && '当前目标为跨域地址。'}</small>
          </div>
          <h3>请求参数</h3>
          {id === 'list' ? <p>此接口无需其他参数。</p> : <>
            <div className="api-input">
              <label htmlFor="debug-agent">智能体 <em>*</em> <code>app_id</code></label>
              <Select id="debug-agent" aria-label="智能体" value={params.appId} disabled={busy || missing}
                placeholder="暂无可用智能体" options={agents.map(app => ({ value: app.id, label: app.name + ' · ' + app.id }))}
                onChange={appId => change(paramsForAgent(agents.find(app => app.id === appId)))} />
              {missing && <small>当前空间暂无已发布的智能体，<Link to="/apps">去发布</Link>。</small>}
              {id === 'run' && !missing && <small className="api-published-mode">
                <span>当前发布 · {params.mode === 'harness' ? 'Harness' : '工作流'}<strong>{apiResponseMode(params).label}</strong></span>
                <span>在{params.mode === 'harness' ? ' Harness 编排的「运行策略」' : '工作流编排的「开始」节点'}中设置，发布后生效。</span>
                {params.async && (canRead
                  ? <span>受理后，用同一 Key 和运行 ID 查询结果，需 runs:read 权限。</span>
                  : <span role="status">此 Key 对该智能体缺少 runs:read 权限，可以发起调用，但无法查询异步结果。</span>)}
              </small>}
            </div>
            {id === 'result' ? <div className="api-input">
              <label htmlFor="debug-run">运行 ID <em>*</em> <code>run_id</code></label>
              <input id="debug-run" inputMode="numeric" value={params.runId} placeholder="调用时返回的数字运行 ID" disabled={busy}
                onChange={e => change({ runId: e.target.value, conversationId: '' })} />
              {params.mode === 'workflow' && <small>工作流仅支持查询异步运行记录。</small>}
            </div> : <>
              <div className="api-input">
                <div className="api-query-label">
                  <label htmlFor="debug-query">问题 <em>*</em> <code>query</code></label>
                  <button type="button" className="api-text-button" disabled={busy}
                    title={params.inputFields?.length ? '用示例填入问题和开始节点参数' : '填入示例问题'}
                    onClick={() => change(sampleParams(params.mode, params.inputFields))}>填入示例</button>
                </div>
                <textarea ref={question} id="debug-query" disabled={busy} rows={3} value={params.query}
                  placeholder="输入要发送给智能体的问题" onChange={e => change({ query: e.target.value })} />
              </div>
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
              {params.mode !== 'harness' && !!params.inputFields?.length && <WorkflowInputs key={params.appId}
                fields={params.inputFields} inputs={params.inputs} disabled={busy} onChange={inputs => change({ inputs })} />}
            </>}
          </>}
        </div>
        <footer>
          {error ? <p role="alert">{error}</p> : method === 'POST' && <small>调用会实际运行智能体，可能消耗模型额度。</small>}
          <div>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={clear}>清空</button>
            {busy ? <button type="button" className="btn btn-secondary" onClick={() => request.current?.abort()}>
              <Square size={14} />停止等待</button>
              : <button type="button" className="btn btn-primary" disabled={missing} onClick={() => submit()}>
                <Play size={14} />{id === 'result' ? '查询结果' : '发起调用'}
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
          {tab === '调用结果' && <CallResult id={id} response={response} failure={failure} busy={busy}
            continueChat={canRun ? continueChat : undefined}
            queryRun={canRead ? (runId, conversationId = '') => submit('result', {
              ...emptyParams, appId: params.appId, mode: params.mode, runId, conversationId,
            }) : undefined} />}
        </article>
      </section>
    </>}
    <ConfirmDialog open={!!confirm} title="确认跨域调用？" confirmText="确认调用" onCancel={() => setConfirm(undefined)}
      onConfirm={() => { if (confirm) void execute(confirm.target, confirm.input) }}
      description={'本次将把 API Key 和请求参数发送至 ' + new URL(base).origin + '。请确认此地址由你信任的服务提供。'} />
  </div>
}

function StreamingAnswer({ text }: { text: string }) {
  const preview = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  useLayoutEffect(() => {
    const el = preview.current
    if (el && follow.current) el.scrollTop = el.scrollHeight
  }, [text])
  return <div className="api-stream-preview" ref={preview} tabIndex={0} onScroll={event => {
    const el = event.currentTarget
    follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 12
  }}>{text || '已连接，正在等待回答…'}</div>
}

export function CallResult({ id, response, failure, busy, continueChat, queryRun }: {
  id: DebugEndpoint
  response?: DebugResponse
  failure: string
  busy: boolean
  continueChat?: (id: string) => void
  queryRun?: (runId: string, conversationId?: string) => void
}) {
  if (failure) return <>
    <p role="alert">{failure}</p>
    {response?.runId && <p>运行 ID <code>{response.runId}</code></p>}
  </>
  if (busy && !response) return <div className="api-result-placeholder" role="status"><LoaderCircle size={24} />正在等待响应…</div>
  if (!response) return <div className="api-result-placeholder"><Braces size={26} />发起调用后，在这里查看响应内容。</div>
  const { httpStatus, elapsedMs, text, outcome, runId, conversationId, stream } = response
  const accepted = id === 'run' && httpStatus === 202 && outcome === 'pending' && !!runId
  const pending = id === 'result' && outcome === 'pending'
  const label = busy ? '正在接收' : accepted ? '已受理' : pending ? (response.status === 'queued' ? '排队中' : '运行中')
    : outcome === 'success' ? '调用成功' : '调用失败'
  const format = stream ? '流式 SSE' : accepted ? '异步 JSON' : id === 'run' && outcome === 'success' ? '同步 JSON' : ''
  return <>
    <div className="api-result-info" role="status">
      <strong data-state={outcome}>{label}</strong>
      <code>HTTP {httpStatus}{format && ' · ' + format}</code>
      {busy ? <LoaderCircle size={15} /> : <span>{elapsedMs} ms</span>}
    </div>
    {(accepted || pending) && runId && <div className="api-async-result">
      <p>运行 ID <code>{runId}</code></p>
      {queryRun ? <>
        <p>{accepted ? '本次响应只确认受理，请查询最终结果。' : '运行尚未结束，请稍后再次查询。'}</p>
        <button className="btn btn-secondary" type="button" onClick={() => queryRun(runId, conversationId)}>
          {accepted ? '带入运行 ID 查询结果' : '再次查询'}
        </button>
      </> : <p role="alert">请为此 Key 添加 runs:read 权限，再用同一 Key 和运行 ID 查询结果。</p>}
    </div>}
    {busy && runId && <p>运行 ID <code>{runId}</code></p>}
    {!busy && continueChat && conversationId && outcome === 'success' &&
      <button className="btn btn-secondary" type="button" onClick={() => continueChat(conversationId)}>沿用会话追问</button>}
    {busy ? <StreamingAnswer text={text} />
      : <CodeBlock title={stream ? 'SSE 最终响应' : '响应正文'} text={text || '（空响应）'} label="调用结果" />}
  </>
}
