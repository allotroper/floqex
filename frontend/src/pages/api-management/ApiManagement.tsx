import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { BookOpen, KeyRound, LockKeyhole, Plus, RefreshCw } from 'lucide-react'
import { apiKeys, displayKey, type ApiKey, type KeyCatalog, type KeyInput } from '@/api/apiManagement'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import ConfirmDialog from '@/components/ConfirmDialog'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { showToast } from '@/utils/toast'
import ApiDocs from './ApiDocs'
import { KeyForm, KeySecret } from './KeyDialog'
import KeyList, { type KeyAction } from './KeyList'
import '../resources.css'
import './api-management.css'

export default function ApiManagement({ docs = false }: { docs?: boolean }) {
  const { currentId, workspaces } = useWorkspace()
  const { user } = useAuth()
  const location = useLocation()
  const workspace = workspaces.find(row => row.id === currentId)
  if (!workspace || !user) return <div className="page resource-list">
    <div className="resource-empty">
      <KeyRound size={28} /><h2>请先选择工作空间</h2>
      <Link to={workspaces.length ? '/dashboard' : '/workspace'}>{workspaces.length ? '选择工作空间' : '加入工作空间'}</Link>
    </div>
  </div>
  return <WorkspaceAPI key={user.id + ':' + workspace.id + ':' + location.key} workspace={workspace.id} docs={docs} />
}

type Dialog = KeyAction
  | { kind: 'secret'; key: ApiKey; secret: string; created: boolean }

function WorkspaceAPI({ workspace, docs }: { workspace: string; docs: boolean }) {
  const [catalog, setCatalog] = useState<KeyCatalog>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [dialog, setDialog] = useState<Dialog>()
  const [busy, setBusy] = useState(false)
  const [reading, setReading] = useState<string>()
  const request = useRef<AbortController>()
  const [list, setList] = useState({ query: '', page: 1 })
  const mounted = useRef(false)
  const locked = useRef(false)
  const keys = catalog?.keys ?? []

  useEffect(() => {
    const controller = new AbortController()
    mounted.current = true
    apiKeys(workspace).list(controller.signal).then(data => {
      if (!controller.signal.aborted) setCatalog(data)
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '加载 API 管理失败'))
    })
    return () => {
      mounted.current = false
      controller.abort()
      request.current?.abort()
    }
  }, [workspace, refresh])

  function cancelRead() {
    request.current?.abort()
    request.current = undefined
    setReading(undefined)
  }

  function open(next: Dialog) {
    cancelRead()
    setDialog(next)
  }

  function reload() {
    cancelRead()
    setError('')
    setDialog(undefined)
    setCatalog(undefined)
    setRefresh(n => n + 1)
  }

  function close() {
    setDialog(undefined)
    setError('')
  }

  async function readKey(key: ApiKey, action: 'view' | 'copy') {
    if (request.current || locked.current || dialog || !catalog?.can_manage) return
    const controller = new AbortController()
    request.current = controller
    setReading(key.id)
    try {
      const secret = await apiKeys(workspace).reveal(key, controller.signal)
      if (controller.signal.aborted) return
      if (action === 'view') {
        setDialog({ kind: 'secret', key, secret, created: false })
        return
      }
      try {
        await navigator.clipboard.writeText(secret)
        if (!controller.signal.aborted) showToast('已复制完整 API Key', 'success')
      } catch {
        if (!controller.signal.aborted) showToast('无法访问剪贴板，请点击查看后手动复制。', 'error')
      }
    } catch (e) {
      if (controller.signal.aborted) return
      const status = harnessFailure(e)
      if ([403, 404, 409].includes(status)) {
        reload()
        showToast('权限或密钥已变更，已刷新列表。', 'error')
      } else {
        showToast(status === 503 ? '密钥存储暂不可用，请联系管理员检查配置。' : '读取密钥失败，请稍后重试。', 'error')
      }
    } finally {
      if (request.current === controller) {
        request.current = undefined
        setReading(undefined)
      }
    }
  }

  async function save(input?: KeyInput) {
    if (locked.current || !catalog?.can_manage || !dialog || dialog.kind === 'secret') return
    const row = dialog.key
    const client = apiKeys(workspace)
    locked.current = true
    setBusy(true)
    setError('')
    try {
      if (dialog.kind === 'revoke') {
        await client.revoke(dialog.key)
        if (!mounted.current) return
        setCatalog({ ...catalog, keys: keys.filter(item => item.id !== dialog.key.id) })
        showToast('已删除 API Key', 'success')
      } else if (row) {
        const value = await client.update(row, input ?? { ...row, enabled: !row.enabled })
        if (!mounted.current) return
        setCatalog({ ...catalog, keys: keys.map(item => item.id === value.id ? value : item) })
        showToast(input ? '已更新 API Key' : value.enabled ? '已启用 API Key' : '已停用 API Key', 'success')
      } else if (input) {
        const { key, secret } = await client.create(input)
        if (!mounted.current) return
        setCatalog({ ...catalog, keys: [key, ...keys] })
        setList({ query: '', page: 1 })
        setDialog({ kind: 'secret', key, secret, created: true })
        return
      }
      close()
    } catch (e) {
      if (!mounted.current) return
      const status = harnessFailure(e)
      if ([0, 403, 404, 409].includes(status)) {
        reload()
        showToast(status ? '权限或数据已变更，已重新加载，请核对后重试' :
          '未收到操作确认，已重新加载。请先核对列表，避免重复操作。')
      } else if (dialog.kind === 'form') setError(getApiErrorMessage(e, '保存失败，请重试'))
      else {
        close()
        showToast(getApiErrorMessage(e, '操作失败，请重试'))
      }
    } finally {
      locked.current = false
      if (mounted.current) setBusy(false)
    }
  }

  const action = dialog?.kind === 'toggle' || dialog?.kind === 'revoke' ? dialog : undefined
  const actionLabel = action?.kind === 'revoke' ? '删除' : action?.key.enabled ? '停用' : '启用'
  const create = <button className="btn btn-primary" type="button" onClick={() => open({ kind: 'form' })}>
    <Plus size={16} />创建 API Key
  </button>

  return <div className={docs ? 'api-explorer-page' : 'page resource-list api-management'}>
    {!docs && <header className="resource-header">
      <h1>API Keys</h1>
      <div className="api-key-toolbar">
        {catalog && <button type="button" title="刷新" aria-label="刷新 API 管理" disabled={busy}
          onClick={reload}><RefreshCw size={16} /></button>}
        {catalog?.can_manage && keys.length > 0 && create}
      </div>
      <p>为外部服务分配 API Key，指定可访问的接口和已发布智能体。</p>
    </header>}
    {error && !dialog && <div role="alert" className="error-msg">{error}
      <button className="btn btn-secondary btn-sm" type="button" onClick={reload}>重新加载</button>
    </div>}
    {!catalog && !error && <p role="status">正在加载…</p>}
    {catalog && (docs ? <ApiDocs workspace={workspace} catalog={catalog} reload={reload} /> : !catalog.can_manage ? <div className="resource-empty">
      <span className="resource-icon"><LockKeyhole size={28} /></span><h2>联系工作空间管理员获取授权</h2>
      <p>仅工作空间所有者和管理员可以查看和管理 API Key。</p>
      <Link to="/api-management/docs"><BookOpen size={16} />查看文档与调试</Link>
    </div> : <KeyList catalog={catalog} createButton={create} {...list} onChange={value => { cancelRead(); setList(value) }}
      open={open} readKey={readKey} reading={reading} />)}
    {dialog?.kind === 'form' && catalog && <KeyForm row={dialog.key} apps={catalog.apps} busy={busy} error={error}
      onClose={close} onSave={save} />}
    {dialog?.kind === 'secret' && <KeySecret row={dialog.key} secret={dialog.secret} created={dialog.created} onClose={close} />}
    {action && <ConfirmDialog open loading={busy} variant={actionLabel === '启用' ? 'primary' : 'danger'}
      title={actionLabel + ' API Key？'} confirmText={actionLabel} onConfirm={() => void save()} onCancel={close}
      description={'「' + action.key.name + '」(' + displayKey(action.key.masked_key) + ') ' + (action.kind === 'revoke'
        ? '删除后无法恢复。使用此密钥的服务需要改用新的 API Key。'
        : action.key.enabled ? '将立即停止接受新请求，可在此重新启用。' : '将按现有接口和智能体授权恢复访问。')} />}
  </div>
}
