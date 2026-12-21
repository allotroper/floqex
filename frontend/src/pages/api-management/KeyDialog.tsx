import { useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Check, Copy, X } from 'lucide-react'
import { apiScopes, keyInputError, sameGrants, type ApiKey, type KeyInput, type ReleasedAgent } from '@/api/apiManagement'
import Checkbox from '@/components/Checkbox'
import ConfirmDialog from '@/components/ConfirmDialog'

function Dialog({ title, onDismiss, children, busy }: {
  title: string
  onDismiss: () => void
  children: ReactNode
  busy?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    dialog.querySelector<HTMLElement>('input, .api-key-copy')?.focus()
    return () => dialog.close()
  }, [])
  return <dialog ref={ref} className="modal resource-dialog api-key-dialog" aria-labelledby="api-key-heading"
    onCancel={e => { e.preventDefault(); if (!busy) onDismiss() }}>
    <header>
      <h2 id="api-key-heading">{title}</h2>
      <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={onDismiss}><X size={18} /></button>
    </header>
    {children}
  </dialog>
}

function selected(values: string[], id: string, checked: boolean) {
  return checked ? [...values, id] : values.filter(value => value !== id)
}

export function KeyForm({ row, apps, error, busy, onClose, onSave }: {
  row?: ApiKey
  apps: ReleasedAgent[]
  error: string
  busy: boolean
  onClose: () => void
  onSave: (input: KeyInput) => void
}) {
  const [name, setName] = useState(row?.name ?? '')
  const [scopes, setScopes] = useState(row?.scopes ?? [])
  const available = new Set(apps.map(app => app.id))
  const initialIDs = row?.app_ids.filter(id => available.has(id)) ?? []
  const [ids, setIDs] = useState(initialIDs)
  const [query, setQuery] = useState('')
  const [validation, setValidation] = useState('')
  const [confirm, setConfirm] = useState<'discard' | 'update'>()
  const input = { name, scopes, app_ids: ids, enabled: row?.enabled ?? true }
  const dirty = name.trim() !== (row?.name ?? '') || !sameGrants(scopes, row?.scopes ?? []) || !sameGrants(ids, initialIDs)
  const unavailable = row && row.app_ids.length !== initialIDs.length
  const filters = query.trim().toLowerCase()
  const shown = apps.filter(app => app.name.toLowerCase().includes(filters) || app.id.includes(filters))
  const harness = apps.some(app => app.mode === 'harness' && ids.includes(app.id))

  function close() {
    if (confirm) setConfirm(undefined)
    else if (dirty) setConfirm('discard')
    else onClose()
  }

  function save() {
    setConfirm(undefined)
    onSave(input)
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (busy || confirm) return
    const reason = keyInputError(input)
    if (reason) return setValidation(reason)
    if (row) setConfirm('update')
    else save()
  }

  return <Dialog title={row ? '编辑 API Key' : '创建 API Key'} busy={busy} onDismiss={close}>
    <form autoComplete="off" onSubmit={submit} onChange={() => setValidation('')}>
      <div className="api-key-body">
        <div className="form-group">
          <label htmlFor="api-key-name">名称</label>
          <input id="api-key-name" placeholder="例如，官网客服" disabled={busy} value={name}
            onChange={e => setName(e.target.value)} />
        </div>
        <fieldset>
          <legend>接口权限</legend>
          <div className="api-key-options">
            {apiScopes.map(scope => <div key={scope.value}>
              <Checkbox label={scope.label} checked={scopes.includes(scope.value)} disabled={busy}
                onChange={checked => setScopes(selected(scopes, scope.value, checked))} />
              <code>{scope.value}</code>
            </div>)}
          </div>
        </fieldset>
        <fieldset>
          <legend>授权智能体 <span>已选 {ids.length}</span></legend>
          {apps.length > 6 && <input aria-label="搜索智能体" type="search" placeholder="搜索智能体名称或 ID"
            onKeyDown={e => { if (e.key === 'Enter') e.preventDefault() }}
            value={query} onChange={e => setQuery(e.target.value)} disabled={busy} />}
          <div className="api-key-options api-key-agents">
            {shown.map(app => <div key={app.id}>
              <Checkbox label={app.name + ' · ' + app.id} checked={ids.includes(app.id)} disabled={busy}
                onChange={checked => setIDs(selected(ids, app.id, checked))} />
              <span>{app.mode === 'harness' ? 'Harness' : '工作流'}</span>
            </div>)}
            {!shown.length && <p>{apps.length ? '没有匹配的智能体' : '暂无可授权的智能体，请先发布。'}</p>}
          </div>
          {unavailable && <p>部分智能体已不可用，保存后将移除这些授权。</p>}
          {harness && <p>要获取 Harness 的回复，需同时勾选「调用智能体」和「查询本 Key 的 Harness 任务」。</p>}
        </fieldset>
      </div>
      {(validation || error) && <div role="alert" className="error-msg">{validation || error}</div>}
      <footer>
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={close}>取消</button>
        <button type="submit" className="btn btn-primary" disabled={busy || !apps.length || (!!row && !dirty && !unavailable)}>
          {busy ? '保存中…' : row ? '保存修改' : '创建'}
        </button>
      </footer>
    </form>
    {confirm && <ConfirmDialog open title={confirm === 'discard' ? '放弃修改？' : '更新 API Key？'}
      description={confirm === 'discard' ? '关闭后将丢失本次尚未保存的名称和授权设置。'
        : '「' + row?.name + '」将按新设置访问 ' + ids.length + ' 个智能体，原有授权会被替换。' +
          (row?.enabled ? '' : '该 Key 仍将保持停用。')}
      variant={confirm === 'discard' ? 'danger' : 'primary'}
      confirmText={confirm === 'discard' ? '放弃修改' : '确认保存'}
      onCancel={() => setConfirm(undefined)} onConfirm={confirm === 'discard' ? onClose : save} />}
  </Dialog>
}

export function KeySecret({ secret, onClose }: { secret: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)
  const [confirm, setConfirm] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(secret)
      setCopied(true)
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }

  return <Dialog title="API Key 已创建" onDismiss={() => copied ? onClose() : setConfirm(!confirm)}>
    <div className="api-key-body">
      <p>完整密钥仅显示一次。请立即复制到安全的位置，关闭后无法再次查看。</p>
      <code className="api-key-secret">{secret}</code>
      {failed && <p role="alert">无法访问剪贴板，请选中上方密钥后手动复制。</p>}
    </div>
    <footer>
      <button className="btn btn-secondary api-key-copy" type="button" onClick={copy}>
        {copied ? <Check size={16} /> : <Copy size={16} />}{copied ? '已复制' : '复制密钥'}
      </button>
      <button className="btn btn-primary" type="button" onClick={onClose}>我已保存</button>
    </footer>
    {confirm && <ConfirmDialog open title="确认已保存密钥？" description="关闭后无法再次查看完整密钥。"
      confirmText="确认关闭" onCancel={() => setConfirm(false)} onConfirm={onClose} />}
  </Dialog>
}
