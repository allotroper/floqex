import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ClipboardCheck, RefreshCw } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import { mcpApi, policyLabels, type Approval, type Decision } from '@/api/mcp'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import './approval.css'

export function ArgumentSummary({ keys, digest }: { keys?: string[]; digest?: string }) {
  if (!keys?.length && !digest) return null
  return <details className="mcp-arguments">
    <summary>参数摘要</summary>
    {!!keys?.length && <div>参数名　{keys.join('、')}</div>}
    {digest && <div>校验值　<code>{digest}</code></div>}
  </details>
}

type Request = Pick<Approval, 'id' | 'revision' | 'role_name' | 'connection_name' | 'tool_name' | 'effect'>
export function ApprovalActions({ workspace, request, refresh, disabled }: {
  workspace: string
  request: Request
  refresh: () => void
  disabled?: boolean
}) {
  const [decision, setDecision] = useState<Decision>()
  const [busy, setBusy] = useState(false)
  const [stale, setStale] = useState(false)
  const [error, setError] = useState('')
  const command = useRef<{ decision: Decision; id: string }>()
  const locked = useRef(false)
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  useEffect(() => {
    if (disabled) setDecision(undefined)
  }, [disabled])

  async function decide() {
    if (!decision || locked.current || disabled || stale) return
    locked.current = true
    setBusy(true)
    setError('')
    if (command.current?.decision !== decision) {
      const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
      command.current = { decision, id }
    }
    try {
      await mcpApi(workspace).decide(request.id, request.revision, decision, command.current.id)
      if (!mounted.current) return
      setStale(true)
      showToast(decision === 'approve' ? '已批准本次调用' : '已拒绝本次调用', 'success')
      refresh()
    } catch (e) {
      if (!mounted.current) return
      if ([401, 403, 404, 409].includes(harnessFailure(e))) {
        setStale(true)
        showToast('审批状态或权限已变化，正在刷新', 'error')
        refresh()
      } else {
        setError('未能确认审批结果，请刷新核对或重试同一操作。')
      }
    } finally {
      locked.current = false
      if (mounted.current) {
        setDecision(undefined)
        setBusy(false)
      }
    }
  }

  const approve = decision === 'approve'
  if (stale) return <div role="status">正在同步审批状态…</div>
  return <>
    <div className="mcp-decisions">
      <button type="button" disabled={disabled || busy || command.current?.decision === 'approve'}
        onClick={() => setDecision('reject')}>拒绝</button>
      <button type="button" disabled={disabled || busy || command.current?.decision === 'reject'}
        onClick={() => setDecision('approve')}>批准本次</button>
      {error && <button type="button" disabled={busy} onClick={refresh}>刷新</button>}
    </div>
    {error && <div role="alert">{error}</div>}
    {decision && !disabled && createPortal(<ConfirmDialog open variant={approve ? 'primary' : 'danger'}
      title={approve ? '批准本次工具调用？' : '拒绝本次工具调用？'}
      description={'「' + request.role_name + '」申请调用「' + (request.connection_name ? request.connection_name + ' / ' : '') + request.tool_name + '」。' +
        (approve ? request.effect === 'read' ? '此操作为只读。' : '此操作可能修改外部数据。' : '拒绝后将不执行此请求。')}
      confirmText={approve ? '确认批准' : '确认拒绝'} cancelText="返回" loading={busy}
      onConfirm={() => void decide()} onCancel={() => setDecision(undefined)} />, document.body)}
  </>
}

export function ApprovalList({ workspace }: { workspace: string }) {
  const [items, setItems] = useState<Approval[]>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  function reload() {
    setItems(undefined)
    setError('')
    setRefresh(n => n + 1)
  }
  useEffect(() => {
    const controller = new AbortController()
    mcpApi(workspace).pending(controller.signal).then(rows => {
      if (controller.signal.aborted) return
      if (!Array.isArray(rows) || rows.some(row =>
        !row || typeof row.id !== 'string' || !row.id || !Number.isSafeInteger(row.revision) || !Number.isSafeInteger(row.expires_at) ||
        (row.connection_name != null && typeof row.connection_name !== 'string') ||
        (row.auth_mode != null && !['personal', 'service'].includes(row.auth_mode)) ||
        ![row.role_name, row.tool_name, row.run_id, row.app_id].every(v => typeof v === 'string') ||
        !['confirm', 'admin'].includes(row.policy) || !['write', 'read'].includes(row.effect) ||
        (row.argument_keys != null && (!Array.isArray(row.argument_keys) || row.argument_keys.some((key: unknown) => typeof key !== 'string'))) ||
        (row.argument_digest != null && typeof row.argument_digest !== 'string'))) throw new Error('审批记录无效，请重新加载')
      setItems(rows.filter(row => row.status === 'pending' && row.can_approve === true))
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '加载审批失败，请重试'))
    })
    return () => controller.abort()
  }, [workspace, refresh])
  return <>
    <div className="mcp-bar"><strong>{items ? items.length + ' 个待审批请求' : '待审批请求'}</strong>
      <button type="button" className="btn btn-secondary" onClick={reload}><RefreshCw size={14} />刷新</button>
    </div>
    {error ? <p role="alert" className="error-msg">{error}</p> : !items ? <p role="status">加载中…</p> :
      !items.length ? <div className="resource-empty"><span className="resource-icon"><ClipboardCheck size={28} /></span>
        <h2>暂无待审批请求</h2><p>需要你确认的工具调用会显示在这里。</p>
      </div> :
        items.map(row => <article className="mcp-card mcp-pending" key={row.id + ':' + row.revision}>
          <h2>{row.tool_name}<span className="mcp-state">{policyLabels[row.policy]}</span></h2>
          {row.connection_name && <p>{row.connection_name} · {row.auth_mode === 'personal' ? '个人凭据' : '服务账号'}</p>}
          <p>{row.role_name} · {row.effect === 'write' ? '写入' : '只读'} · {new Date(row.expires_at * 1000).toLocaleString()} 到期</p>
          <p>智能体 {row.app_id} · 运行 {row.run_id}</p>
          <ArgumentSummary keys={row.argument_keys} digest={row.argument_digest} />
          <ApprovalActions workspace={workspace} request={row} refresh={reload} />
        </article>)}
  </>
}
