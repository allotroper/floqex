import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { Braces, KeyRound, ListFilter, LoaderCircle, Play, RefreshCw, Search, Square } from 'lucide-react'
import { documentationBaseURL, type ApiKey, type KeyCatalog } from '@/api/apiManagement'
import { debugInputError, debugKeyError, debugRequest, sendDebug, type DebugEndpoint, type DebugParams, type DebugResponse } from '@/api/apiDebug'
import Select from '@/components/Select'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Address, CodeBlock, CopyButton, Documentation, ErrorCodes, Examples } from './ApiReference'
import { agentsFor, emptyParams, operationsFor, sampleQuestion, type Operation } from './operations'
import './api-docs.css'

const tabs = ['接口文档', '调用结果', '代码示例', '错误码'] as const
type Tab = typeof tabs[number]

export default function ApiDocs({ catalog, reload }: { catalog: KeyCatalog; reload: () => void }) {
  const location = useLocation()
  const [keyId, setKeyId] = useState<string>(location.state?.keyId ?? '')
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
  const [selected, setSelected] = useState<DebugEndpoint>('workflow')
  const operation = available.find(op => op.id === selected) ?? available[0]
  const id = operation?.id ?? 'workflow'
  const [search, setSearch] = useState('')
  const [base, setBase] = useState(configured)
  const [secret, setSecret] = useState('')
  const [drafts, setDrafts] = useState<Partial<Record<DebugEndpoint, DebugParams>>>({})
  const [tab, setTab] = useState<Tab>('接口文档')
  const [error, setError] = useState('')
  const [failure, setFailure] = useState('')
  const [response, setResponse] = useState<DebugResponse>()
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const request = useRef<AbortController>()
  const output = useRef<HTMLElement>(null)
  const question = useRef<HTMLTextAreaElement>(null)
  useEffect(() => () => request.current?.abort(), [])

  const agents = agentsFor(id, catalog.apps, grant)
  const params = drafts[id] ?? { ...emptyParams, appId: agents[0]?.id ?? '' }
  const { method, path } = debugRequest(id, params)
  const crossOrigin = new URL(base).origin !== window.location.origin
  const canQuery = available.some(op => op.id === 'result')
  const missing = id !== 'list' && !agents.length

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
    setDrafts({})
    resetResult()
  }

  function showResult() {
    setTab('调用结果')
    output.current?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
  }

  async function execute(target = id, input = params) {
    if (request.current) return
    setConfirm(false)
    const controller = new AbortController()
    request.current = controller
    const timeout = window.setTimeout(() => controller.abort('timeout'), 310_000)
    setBusy(true)
    setFailure('')
    setResponse(undefined)
    showResult()
    try {
      const result = await sendDebug(base, target, input, secret, controller.signal)
      if (!controller.signal.aborted) setResponse(result)
    } catch {
      if (controller.signal.aborted) {
        setFailure((controller.signal.reason === 'timeout' ? '等待响应超时。' : '已停止等待。') +
          (target === 'harness' || target === 'workflow' ? '服务端可能仍在执行，请先核对任务状态。' : ''))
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

  function submit() {
    const value = secret.trim()
    const problem = debugKeyError(value) || debugInputError(id, params)
    if (problem) return setError(problem)
    if (grant && value.slice(0, 8) + '••••' + value.slice(-4) !== grant.masked_key) {
      return setError('输入的密钥与所选 Key 不匹配，请检查密钥或切换筛选条件。')
    }
    setError('')
    if (crossOrigin) setConfirm(true)
    else void execute()
  }

  function queryRun(runId: string) {
    const input = { ...emptyParams, appId: params.appId, runId }
    select('result')
    setSearch('')
    setDrafts({ ...drafts, result: input })
    if (crossOrigin) setConfirm(true)
    else void execute('result', input)
  }

  const filtered = available.filter(item => {
    const info = debugRequest(item.id, emptyParams)
    return [item.title, item.id, item.scope, info.method, info.path].join(' ').toLowerCase().includes(search.trim().toLowerCase())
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
          value: row.id, label: row.name + ' · ' + row.masked_key +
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
              placeholder={grant?.masked_key ?? '输入完整的 API Key'} />
            <small>密钥仅在本页使用，离开页面后清除。{crossOrigin && '当前目标为跨域地址。'}</small>
          </div>
          <h3>请求参数</h3>
          {id === 'list' ? <p>此接口无需其他参数。</p> : <>
            <div className="api-input">
              <label htmlFor="debug-agent">智能体 <em>*</em> <code>app_id</code></label>
              <Select id="debug-agent" aria-label="智能体" value={params.appId} disabled={busy || missing}
                placeholder="暂无可用智能体" options={agents.map(app => ({ value: app.id, label: app.name + ' · ' + app.id }))}
                onChange={appId => change({ appId, conversationId: '', requestId: '', runId: '' })} />
              {missing && <small>当前空间暂无已发布的{operation.id === 'workflow' ? '工作流' : ' Harness 智能体'}，<Link to="/apps">去发布</Link>。</small>}
            </div>
            {id === 'result' ? <div className="api-input">
              <label htmlFor="debug-run">任务 ID <em>*</em> <code>run_id</code></label>
              <input id="debug-run" inputMode="numeric" value={params.runId} placeholder="提交任务后返回的 run_id" disabled={busy}
                onChange={e => change({ runId: e.target.value })} />
            </div> : <>
              <div className="api-input">
                <div className="api-query-label">
                  <label htmlFor="debug-query">问题 <em>*</em> <code>query</code></label>
                  <button type="button" className="api-text-button" disabled={busy} onClick={() => change({ query: sampleQuestion[id] })}>填入示例</button>
                </div>
                <textarea ref={question} id="debug-query" disabled={busy} rows={3} value={params.query}
                  placeholder="输入要发送给智能体的问题" onChange={e => change({ query: e.target.value })} />
              </div>
              {id === 'workflow' ? <div className="api-input">
                <label htmlFor="debug-conversation">会话 ID <code>conversation_id</code></label>
                <input id="debug-conversation" inputMode="numeric" placeholder="选填，留空创建新会话" disabled={busy}
                  value={params.conversationId} onChange={e => change({ conversationId: e.target.value })} />
              </div> : <div className="api-input">
                <label htmlFor="debug-request">请求标识 <code>request_id</code></label>
                <input id="debug-request" placeholder="选填，重试时使用相同标识" disabled={busy}
                  value={params.requestId} onChange={e => change({ requestId: e.target.value })} />
                {!canQuery && <small>需要增加 runs:read 权限才能查询结果。</small>}
              </div>}
            </>}
          </>}
        </div>
        <footer>
          {error ? <p role="alert">{error}</p> : method === 'POST' && <small>调用会实际运行智能体，可能消耗模型额度。</small>}
          <div>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={clear}>清空</button>
            {busy ? <button type="button" className="btn btn-secondary" onClick={() => request.current?.abort()}>
              <Square size={14} />停止等待</button>
              : <button type="button" className="btn btn-primary" disabled={missing} onClick={submit}><Play size={14} />发起调用</button>}
          </div>
        </footer>
      </section>
      <section ref={output} className="api-inspector" aria-label="文档和结果">
        <nav aria-label="接口详情">
          {tabs.map(name => <button key={name} type="button" aria-pressed={name === tab} onClick={() => setTab(name)}>
            {name}{name === '调用结果' && (response || failure || busy) &&
              <i data-state={busy ? 'pending' : response?.outcome ?? 'failed'} />}
          </button>)}
        </nav>
        <article className="api-reading" key={tab + id}>
          {tab === '接口文档' && <Documentation operation={operation} base={configured} />}
          {tab === '代码示例' && <Examples id={id} base={base} params={params} />}
          {tab === '错误码' && <ErrorCodes />}
          {tab === '调用结果' && <CallResult operation={operation} response={response} failure={failure}
            busy={busy} canQuery={canQuery} queryTask={queryRun} retry={submit} continueChat={conversationId => {
              change({ conversationId, query: '' })
              question.current?.focus()
            }} />}
        </article>
      </section>
    </>}
    <ConfirmDialog open={confirm} title="确认跨域调用？" confirmText="确认调用" onCancel={() => setConfirm(false)}
      onConfirm={() => void execute()} description={'本次将把 API Key 和请求参数发送至 ' + new URL(base).origin + '。请确认此地址由你信任的服务提供。'} />
  </div>
}

function CallResult({ operation, response, failure, busy, canQuery, queryTask, retry, continueChat }: {
  operation: Operation
  response?: DebugResponse
  failure: string
  busy: boolean
  canQuery: boolean
  queryTask: (id: string) => void
  retry: () => void
  continueChat: (id: string) => void
}) {
  if (busy) return <div className="api-result-placeholder" role="status"><LoaderCircle size={24} />正在等待响应…</div>
  if (failure) return <p role="alert">{failure}</p>
  if (!response) return <div className="api-result-placeholder"><Braces size={26} />发起调用后，在这里查看响应内容。</div>
  const { httpStatus, elapsedMs, text, outcome, runId, conversationId } = response
  return <>
    <div className="api-result-info" role="status">
      <strong data-state={outcome}>{outcome === 'success' ? '调用成功' : outcome === 'failed' ? '调用失败' :
        operation.id === 'harness' ? '已受理' : '处理中'}</strong>
      <code>HTTP {httpStatus}</code><span>{elapsedMs} ms</span>
    </div>
    {operation.id === 'harness' && runId && (canQuery
      ? <button className="btn btn-secondary" type="button" onClick={() => queryTask(runId)}>带入任务 ID 查询</button>
      : <p>此 Key 缺少 runs:read 权限，无法查询最终结果。</p>)}
    {operation.id === 'result' && outcome === 'pending' &&
      <button className="btn btn-secondary" type="button" onClick={retry}>再次查询</button>}
    {conversationId && outcome === 'success' &&
      <button className="btn btn-secondary" type="button" onClick={() => continueChat(conversationId)}>沿用会话追问</button>}
    <CodeBlock title="响应正文" text={text || '（空响应）'} label="调用结果" />
  </>
}
