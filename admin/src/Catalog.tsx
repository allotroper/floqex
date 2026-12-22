import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Search, X } from 'lucide-react'
import { errorText } from './api'
import { LoadState, Message, Toggle } from './ui'
import './catalog.css'

export function useResource<T>(load: (signal: AbortSignal) => Promise<T>) {
  const [value, setValue] = useState<T>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setError('')
    setValue(undefined)
    load(controller.signal)
      .then(data => { if (!controller.signal.aborted) setValue(data) })
      .catch(err => { if (!controller.signal.aborted) setError(errorText(err)) })
    return () => controller.abort()
  }, [load, attempt])
  return { value, error, retry: () => setAttempt(old => old + 1) }
}

export function CatalogList<T extends { id: string }>({ title, hint, actions, globalSettings, data, search, placeholder, render }: {
  title: string
  hint: string
  actions: ReactNode
  globalSettings?: ReactNode
  data: { value?: T[]; error: string; retry: () => void }
  search: (row: T) => string
  placeholder: string
  render: (row: T) => ReactNode
}) {
  const [input, setInput] = useState('')
  const keyword = input.trim().toLowerCase()
  const items = data.value?.filter(row => search(row).toLowerCase().includes(keyword))
  return <main className="content users catalog">
    <div className="heading">
      <h1>{title}</h1>
      <div className="actions">{actions}</div>
    </div>
    {globalSettings}
    <p>{hint}</p>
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
  </main>
}

export function CatalogDialog({ title, children, close, action, save, warning, danger, disabled, dirty, wide }: {
  title: string
  children: ReactNode
  close: () => void
  action?: string
  save?: () => Promise<void>
  warning?: string
  danger?: boolean
  disabled?: boolean
  dirty?: boolean
  wide?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [discard, setDiscard] = useState(false)
  const [error, setError] = useState('')
  const [accepted, setAccepted] = useState('')
  const blocked = busy || disabled || (!!warning && warning !== accepted)

  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  useEffect(() => { setAccepted('') }, [warning])

  function dismiss() {
    if (busy) return
    if (dirty) setDiscard(!discard)
    else close()
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (blocked || discard || !save) return
    setError('')
    setBusy(true)
    try {
      await save()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <dialog ref={ref} className={'panel modal catalog-dialog' + (wide ? ' large' : '')} aria-labelledby="catalog-dialog-title"
    onCancel={event => { event.preventDefault(); dismiss() }}>
    <div className="heading">
      <h2 id="catalog-dialog-title">{discard ? '放弃修改' : title}</h2>
      <button className="plain" type="button" aria-label="关闭" disabled={busy} onClick={dismiss}><X size={19} /></button>
    </div>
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
      <div className="actions">
        <button type="button" disabled={busy} onClick={dismiss}>{action ? '取消' : '关闭'}</button>
        {action && <button type="submit" disabled={blocked} className={danger ? 'danger' : 'primary'}>
          {busy ? '处理中…' : action}
        </button>}
      </div>
    </form>
  </dialog>
}
