import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Search, X } from 'lucide-react'
import { errorText } from './api'
import { LoadState, Message, Toggle } from './ui'
import { useCatalog } from './WorkspaceCatalog'

export function CatalogList<T extends { id: string }>({ title, hint, actions, data, search, placeholder, render }: {
  title: string
  hint: string
  actions: ReactNode
  data: { value?: T[]; error: string; retry: () => void }
  search: (row: T) => string
  placeholder: string
  render: (row: T) => ReactNode
}) {
  const [input, setInput] = useState('')
  const keyword = input.trim().toLowerCase()
  const items = data.value?.filter(row => search(row).toLowerCase().includes(keyword))
  return <>
    <div className="catalog-summary">
      <p>{hint}</p>
      <fieldset className="actions" disabled={!data.value}>{actions}</fieldset>
    </div>
    <section className="panel users-panel">
      <div className="catalog-filter">
        <div className="search">
          <Search size={16} />
          <input type="search" aria-label={placeholder} placeholder={placeholder}
            value={input} onChange={event => setInput(event.target.value)} />
        </div>
        {items && <small>共 {items.length} 项</small>}
      </div>
      {!items ? <LoadState error={data.error} retry={data.retry} /> :
        items.length ? items.map(row => <article key={row.id}>{render(row)}</article>) :
          <div className="empty"><strong>{keyword ? '没有匹配的结果' : '尚未添加' + title}</strong>
            {keyword && <button onClick={() => setInput('')}>清除搜索</button>}
          </div>}
    </section>
  </>
}

export function CatalogDialog({ title, children, close, action, save, extraAction, warning, danger, disabled, dirty, wide }: {
  title: string
  children: ReactNode
  close: () => void
  action?: string
  save?: () => Promise<void>
  extraAction?: { label: string; run: () => Promise<void> }
  warning?: string
  danger?: boolean
  disabled?: boolean
  dirty?: boolean
  wide?: boolean
}) {
  const { workspace } = useCatalog()
  const ref = useRef<HTMLDialogElement>(null)
  const submitting = useRef(false)
  const [pending, setPending] = useState<'save' | 'extra'>()
  const busy = !!pending
  const [discard, setDiscard] = useState(false)
  const [error, setError] = useState('')
  const [accepted, setAccepted] = useState('')
  const blocked = busy || (!!warning && warning !== accepted)

  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  useEffect(() => { setAccepted('') }, [warning])

  function dismiss() {
    if (submitting.current) return
    if (dirty) setDiscard(!discard)
    else close()
  }

  async function run(kind: 'save' | 'extra') {
    const operation = kind === 'save' ? save : extraAction?.run
    if (submitting.current || blocked || discard || !operation || (kind === 'save' && disabled)) return
    submitting.current = true
    setError('')
    setPending(kind)
    try {
      await operation()
    } catch (err) {
      setError(errorText(err))
    } finally {
      submitting.current = false
      setPending(undefined)
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    void run('save')
  }

  return <dialog ref={ref} className={'panel modal catalog-dialog' + (wide ? ' large' : '')} aria-labelledby="catalog-dialog-title"
    onCancel={event => { event.preventDefault(); dismiss() }}>
    <div className="heading">
      <h2 id="catalog-dialog-title">{discard ? '放弃修改' : title}</h2>
      <button className="plain" type="button" aria-label="关闭" disabled={busy} onClick={dismiss}><X size={19} /></button>
    </div>
    {workspace && <p className="catalog-target">{workspace.name || '未命名工作空间'} · ID {workspace.id}</p>}
    {discard && <div className="catalog-discard">
      <p>退出“{title}”后，未保存的修改将丢失。</p>
      <div className="actions">
        <button type="button" autoFocus onClick={dismiss}>继续编辑</button>
        <button type="button" className="danger" onClick={close}>放弃修改</button>
      </div>
    </div>}
    <form hidden={discard} onSubmit={submit} autoComplete="off" noValidate>
      <fieldset disabled={busy} onChange={() => { setError(''); setAccepted('') }}>{children}</fieldset>
      {warning && <div className="hint warning">
        <Toggle title="我已确认以下影响" hint={warning} value={accepted === warning}
          change={value => setAccepted(value ? warning : '')} disabled={busy} />
      </div>}
      <Message>{error}</Message>
      <div className={extraAction ? 'actions catalog-choices' : 'actions'}>
        <button type="button" disabled={busy} onClick={dismiss}>{action ? '取消' : '关闭'}</button>
        {action && <button type="submit" disabled={blocked || disabled} className={danger ? 'danger' : extraAction ? undefined : 'primary'}>
          {pending === 'save' ? '处理中…' : action}
        </button>}
        {extraAction && <button type="button" className="primary" disabled={blocked}
          onClick={() => void run('extra')}>
          {pending === 'extra' ? '处理中…' : extraAction.label}
        </button>}
      </div>
    </form>
  </dialog>
}
