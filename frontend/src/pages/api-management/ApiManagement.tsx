import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { BookOpen, Bot, KeyRound, LockKeyhole, Plus, RefreshCw, Search } from 'lucide-react'
import { apiKeys, apiScopes, type ApiKey, type KeyCatalog, type KeyInput } from '@/api/apiManagement'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import ConfirmDialog from '@/components/ConfirmDialog'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { showToast } from '@/utils/toast'
import ApiDocs from './ApiDocs'
import { KeyForm, KeySecret } from './KeyDialog'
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

type Dialog =
  | { kind: 'form'; key?: ApiKey }
  | { kind: 'toggle' | 'revoke'; key: ApiKey }
  | { kind: 'secret'; secret: string }

function WorkspaceAPI({ workspace, docs }: { workspace: string; docs: boolean }) {
  const [catalog, setCatalog] = useState<KeyCatalog>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [dialog, setDialog] = useState<Dialog>()
  const [busy, setBusy] = useState(false)
  const [query, setQuery] = useState('')
  const mounted = useRef(false)
  const locked = useRef(false)
  const apps = catalog?.apps ?? []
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
    }
  }, [workspace, refresh])

  function reload() {
    setError('')
    setDialog(undefined)
    setCatalog(undefined)
    setRefresh(n => n + 1)
  }

  function close() {
    setDialog(undefined)
    setError('')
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
        showToast('已永久撤销 API Key', 'success')
      } else if (row) {
        const value = await client.update(row, input ?? { ...row, enabled: !row.enabled })
        if (!mounted.current) return
        setCatalog({ ...catalog, keys: keys.map(item => item.id === value.id ? value : item) })
        showToast(input ? '已更新 API Key' : value.enabled ? '已启用 API Key' : '已停用 API Key', 'success')
      } else if (input) {
        const { key, secret } = await client.create(input)
        if (!mounted.current) return
        setCatalog({ ...catalog, keys: [key, ...keys] })
        setQuery('')
        setDialog({ kind: 'secret', secret })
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
  const actionLabel = action?.kind === 'revoke' ? '撤销' : action?.key.enabled ? '停用' : '启用'
  const canCreate = !docs && catalog?.can_manage && apps.length > 0
  const create = <button className="btn btn-primary" type="button" onClick={() => setDialog({ kind: 'form' })}>
    <Plus size={16} />创建 API Key
  </button>

  return <div className={docs ? 'api-explorer-page' : 'page resource-list api-management'}>
    {!docs && <header className="resource-header">
      <h1>API Keys</h1>
      <div className="api-key-toolbar">
        {catalog && <button type="button" title="刷新" aria-label="刷新 API 管理" disabled={busy}
          onClick={reload}><RefreshCw size={16} /></button>}
        <Link to="/api-management/docs" className="btn btn-secondary"><BookOpen size={16} />文档与调试</Link>
        {canCreate && keys.length > 0 && create}
      </div>
      <p>为外部服务分配 API Key，指定可访问的接口和已发布智能体。</p>
    </header>}
    {error && !dialog && <div role="alert" className="error-msg">{error}
      <button className="btn btn-secondary btn-sm" type="button" onClick={reload}>重新加载</button>
    </div>}
    {!catalog && !error && <p role="status">正在加载…</p>}
    {catalog && (docs ? <ApiDocs catalog={catalog} reload={reload} /> : !catalog.can_manage ? <div className="resource-empty">
      <span className="resource-icon"><LockKeyhole size={28} /></span><h2>联系工作空间管理员获取授权</h2>
      <p>仅工作空间所有者和管理员可以查看和管理 API Key。</p>
      <Link to="/api-management/docs"><BookOpen size={16} />查看文档与调试</Link>
    </div> : !keys.length ? <div className="resource-empty">
      {canCreate ? <>
        <span className="resource-icon"><KeyRound size={28} /></span><h2>还没有 API Key</h2>
        <p>建议每个外部服务使用独立的 Key，只授予必要的访问权限。</p>
        {create}
      </> : <>
        <span className="resource-icon"><Bot size={28} /></span><h2>先发布一个智能体</h2>
        <p>当前空间暂无可授权的智能体。发布后即可创建 API Key。</p>
        <Link className="btn btn-primary" to="/apps">前往智能体</Link>
      </>}
    </div> : <KeyList catalog={catalog} query={query} setQuery={setQuery} open={setDialog} />)}
    {dialog?.kind === 'form' && <KeyForm row={dialog.key} apps={apps} busy={busy} error={error}
      onClose={close} onSave={save} />}
    {dialog?.kind === 'secret' && <KeySecret secret={dialog.secret} onClose={close} />}
    {action && <ConfirmDialog open loading={busy} variant={actionLabel === '启用' ? 'primary' : 'danger'}
      title={actionLabel + ' API Key？'} confirmText={actionLabel} onConfirm={() => void save()} onCancel={close}
      description={'「' + action.key.name + '」(' + action.key.masked_key + ') ' + (action.kind === 'revoke'
        ? '将永久失效，所有使用它的服务都需要改用新的 Key。'
        : action.key.enabled ? '将立即停止接受新请求，可在此重新启用。' : '将按现有接口和智能体授权恢复访问。')} />}
  </div>
}

function keyTime(value: string) {
  return new Date(value).toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hour12: false })
}

function KeyList({ catalog, query, setQuery, open }: {
  catalog: KeyCatalog
  query: string
  setQuery: (value: string) => void
  open: (dialog: Dialog) => void
}) {
  const names = new Map(catalog.apps.map(app => [app.id, app.name]))
  const needle = query.trim().toLowerCase()
  const rows = catalog.keys.filter(row => [row.name, row.masked_key, ...row.app_ids.map(id => names.get(id))]
    .some(text => text?.toLowerCase().includes(needle)))
  return <>
    <div className="api-key-tools">
      <strong>{rows.length} 个 API Key</strong>
      <label><Search size={15} /><input aria-label="搜索 Key 或智能体" type="search"
        placeholder="搜索 Key 或智能体" value={query} onChange={e => setQuery(e.target.value)} /></label>
    </div>
    {!rows.length ? <p role="status">没有匹配的 API Key</p> : <div className="api-key-table">
      <table aria-label="API Keys">
        <thead><tr><th>名称与密钥</th><th>接口权限</th><th>授权智能体</th><th>最近使用</th><th>操作</th></tr></thead>
        <tbody>{rows.map(row => {
          const missing = row.app_ids.some(id => !names.has(id))
          const labels = row.app_ids.map(id => names.get(id) || '已不可用')
          return <tr key={row.id}>
            <td>
              <div className="api-key-name"><strong>{row.name}</strong>
                <span data-state={!row.issuer_valid ? 'invalid' : row.enabled ? 'on' : 'off'}>
                  {!row.issuer_valid ? '已失效' : row.enabled ? '已启用' : '已停用'}
                </span>
              </div>
              <code>{row.masked_key}</code>
              {!row.issuer_valid && <small>签发人的凭据或权限已变化，请撤销并重建。</small>}
            </td>
            <td data-label="接口权限"><div className="api-key-scopes">
              {apiScopes.filter(scope => row.scopes.includes(scope.value)).map(scope =>
                <code key={scope.value} title={scope.label}>{scope.value}</code>)}
            </div></td>
            <td data-label="授权智能体"><div>
              {labels.length === 1 ? labels[0] : <details>
                <summary>{labels.length} 个智能体</summary>
                {labels.map((name, i) => <div key={row.app_ids[i]}>{name}</div>)}
              </details>}
              {missing && row.issuer_valid && <small>含不可用的授权，请更新。</small>}
            </div></td>
            <td data-label="最近使用"><div>
              {row.last_used_at ? keyTime(row.last_used_at) : '尚未使用'}
              <small>创建于 {keyTime(row.created_at)}</small>
            </div></td>
            <td><div className="api-key-actions" role="group" aria-label={row.name + ' ' + row.masked_key}>
              {row.enabled && row.issuer_valid && <Link to="/api-management/docs" state={{ keyId: row.id }}>调试</Link>}
              {row.issuer_valid && <>
                <button type="button" onClick={() => open({ kind: 'form', key: row })}>编辑</button>
                <button type="button" onClick={() => open({ kind: 'toggle', key: row })} disabled={!row.enabled && missing}>
                  {row.enabled ? '停用' : '启用'}
                </button>
              </>}
              <button type="button" onClick={() => open({ kind: 'revoke', key: row })}>撤销</button>
            </div></td>
          </tr>
        })}</tbody>
      </table>
    </div>}
  </>
}
