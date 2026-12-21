import { useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Check, Copy, Eye, EyeOff, Info, KeyRound, X } from 'lucide-react'
import { displayKey, keyAppIDs, keyInputError, sameAppScopes, sameGrants, type ApiKey, type KeyInput, type ReleasedAgent } from '@/api/apiManagement'
import { grantFields, initialGrants } from './keyGrants'
import KeyPermissions from './KeyPermissions'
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
      <h2 id="api-key-heading"><span><KeyRound size={19} aria-hidden="true" /></span>{title}</h2>
      <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={onDismiss}><X size={18} /></button>
    </header>
    {children}
  </dialog>
}

export function KeyForm({ row, apps, error, busy, onClose, onSave }: {
  row?: ApiKey
  apps: ReleasedAgent[]
  error: string
  busy: boolean
  onClose: () => void
  onSave: (input: KeyInput) => void
}) {
  const [initial] = useState(() => initialGrants(apps, row))
  const [name, setName] = useState(row?.name ?? '')
  const [draft, setDraft] = useState(initial)
  const { scopes, allApps, rows } = draft
  const [validation, setValidation] = useState('')
  const [confirm, setConfirm] = useState<'discard' | 'update'>()
  const input = { name, enabled: row?.enabled ?? true, ...grantFields(allApps, scopes, rows) }
  const dirty = name.trim() !== (row?.name ?? '') || allApps !== initial.allApps ||
    (allApps ? !sameGrants(scopes, initial.scopes) : !sameAppScopes(rows, initial.rows))
  const unavailable = row && !allApps && keyAppIDs(row).length !== Object.keys(initial.rows).length
  const missingRead = apps.some(app => {
    const permissions = allApps ? scopes : rows[app.id]
    return app.async && permissions?.includes('agents:run') && !permissions.includes('runs:read')
  })
  const range = allApps ? '本空间全部已发布的智能体（含后续发布）' : '指定的 ' + Object.keys(rows).length + ' 个智能体'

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
          <label htmlFor="api-key-name">密钥名称</label>
          <div className="api-key-title-input">
            <input id="api-key-name" placeholder="例如，官网客服" disabled={busy} value={name}
              aria-required="true" onChange={e => setName(e.target.value)} />
            <span>{Array.from(name.trim()).length} / 64</span>
          </div>
        </div>
        <KeyPermissions apps={apps} draft={draft} busy={busy} onChange={next => {
          setValidation('')
          setDraft(next)
        }} />
        {missingRead && <p className="api-key-hint" role="status"><Info size={15} />
          <span>如需查询异步调用的结果，请为相应智能体勾选「查询运行记录」。</span></p>}
        {unavailable && <p className="api-key-hint">部分智能体已不可用，保存后将移除这些授权。</p>}
      </div>
      {(validation || error) && <div role="alert" className="error-msg">{validation || error}</div>}
      <footer>
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={close}>取消</button>
        <button type="submit" className="btn btn-primary" disabled={busy || (!allApps && !apps.length) || (!!row && !dirty && !unavailable)}>
          {busy ? '保存中…' : row ? '保存修改' : '创建 API Key'}
        </button>
      </footer>
    </form>
    {confirm && <ConfirmDialog open title={confirm === 'discard' ? '放弃修改？' : '更新 API Key？'}
      description={confirm === 'discard' ? '关闭后将丢失本次尚未保存的名称和授权设置。'
        : '「' + row?.name + '」的访问范围将设为' + range + '，原有授权会被替换。' +
          (row?.enabled ? '' : '该 Key 仍将保持停用。')}
      variant={confirm === 'discard' ? 'danger' : 'primary'}
      confirmText={confirm === 'discard' ? '放弃修改' : '确认保存'}
      onCancel={() => setConfirm(undefined)} onConfirm={confirm === 'discard' ? onClose : save} />}
  </Dialog>
}

export function KeySecret({ row, secret, created, onClose }: {
  row: ApiKey
  secret: string
  created: boolean
  onClose: () => void
}) {
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [visible, setVisible] = useState(true)
  const oneTime = created && !row.can_reveal
  const label = visible ? '隐藏密钥' : '显示完整密钥'

  async function copy() {
    try {
      await navigator.clipboard.writeText(secret)
      setCopied(true)
      setFailed(false)
    } catch {
      setCopied(false)
      setFailed(true)
    }
  }

  return <Dialog title={created ? 'API Key 已创建' : '查看 API Key'}
    onDismiss={() => oneTime && !copied ? setConfirm(!confirm) : onClose()}>
    <div className="api-key-body">
      <div>
        <strong>{row.name}</strong>
        <p>{oneTime ? '当前服务仅在创建时提供完整密钥，请在关闭前复制。'
          : created ? '关闭后，你仍可在列表中查看和复制完整密钥。' : '请妥善保管密钥，避免在共享屏幕时显示。'}</p>
      </div>
      <div className="api-key-secret">
        <code>{visible ? secret : displayKey(row.masked_key)}</code>
        <button type="button" title={label} aria-label={label} onClick={() => setVisible(!visible)}>
          {visible ? <EyeOff size={17} /> : <Eye size={17} />}
        </button>
      </div>
      {failed && <p role="alert">无法访问剪贴板，请{visible ? '' : '显示完整密钥后'}选中密钥手动复制。</p>}
    </div>
    <footer>
      <button className="btn btn-secondary api-key-copy" type="button" onClick={copy}>
        {copied ? <Check size={16} /> : <Copy size={16} />}{copied ? '已复制' : '复制密钥'}
      </button>
      <button className="btn btn-primary" type="button" onClick={onClose}>{oneTime ? '我已保存' : '完成'}</button>
    </footer>
    {confirm && <ConfirmDialog open title="确认已保存密钥？" description="关闭后无法再次查看完整密钥。"
      confirmText="确认关闭" onCancel={() => setConfirm(false)} onConfirm={onClose} />}
  </Dialog>
}
