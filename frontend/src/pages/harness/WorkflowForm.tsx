import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Workflow, X } from 'lucide-react'
import { harnessApi, type ManualWorkflow, type WorkflowField, type WorkflowSpec } from '@/api/harness'
import Select from '@/components/Select'
import { fieldTypes } from './workflowBindings'
import './workflows.css'

type Lists = { catalog: WorkflowSpec; menu: ManualWorkflow }

function validFields(list?: WorkflowField[]) {
  if (list == null) return true
  return Array.isArray(list) && new Set(list.map(field => field?.name)).size === list.length &&
    list.every(field => field && typeof field.name === 'string' && field.name &&
    field.name !== 'conversation_id' && typeof field.type === 'string' && Object.prototype.hasOwnProperty.call(fieldTypes, field.type) &&
    (field.required == null || typeof field.required === 'boolean') &&
    (field.has_default == null || typeof field.has_default === 'boolean'))
}

function validItem(item: Lists[keyof Lists], kind: keyof Lists) {
  if (!item || !item.name || typeof item.name !== 'string' || (item.description != null && typeof item.description !== 'string') ||
      (item.accepts_images !== undefined && typeof item.accepts_images !== 'boolean') ||
      (item.accepts_files !== undefined && typeof item.accepts_files !== 'boolean') ||
      (item.accepts_documents !== undefined && typeof item.accepts_documents !== 'boolean') || !validFields(item.inputs)) return false
  if (kind === 'menu') return 'binding_id' in item && typeof item.binding_id === 'string' && !!item.binding_id &&
    (item.mode === 'agent' || item.mode === 'direct') && (item.allow_switch == null || typeof item.allow_switch === 'boolean')
  return 'app_id' in item && typeof item.app_id === 'string' && !!item.app_id &&
    typeof item.version_id === 'string' && !!item.version_id && validFields(item.outputs) && typeof item.current === 'boolean'
}

// The editor's authorized catalog and the published menu have different
// permissions. Never use the catalog as a fallback for a failed menu request.
export function useWorkflows<K extends keyof Lists>(workspace: string, app: string, kind: K, enabled: boolean, reload = 0) {
  const [items, setItems] = useState<Lists[K][]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(enabled)
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    setItems([])
    setError('')
    setLoading(enabled)
    if (!enabled) return
    const controller = new AbortController()
    const api = harnessApi(workspace, app)
    const req = kind === 'menu' ? api.manualWorkflows : api.workflows
    req(controller.signal).then(({ data }) => {
      if (controller.signal.aborted) return
      const rows = data.data?.items
      if (data.status !== 0 || !Array.isArray(rows) || rows.some(item => !validItem(item, kind))) throw new Error()
      setItems(rows as Lists[K][])
    }).catch(() => {
      if (!controller.signal.aborted) setError('工作流列表加载失败')
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [workspace, app, kind, enabled, revision, reload])
  return { items, error, loading, retry: () => setRevision(n => n + 1) }
}

export function WorkflowForm({ title, submit, close, error, children, action, inline, footerStart }: {
  title: string; submit: () => void; close: () => void; error?: string; children: ReactNode; action: string; inline?: boolean
  footerStart?: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    dialog.showModal()
    return () => dialog.close()
  }, [inline])
  const form = (
    <form className={inline ? 'hw-inline' : undefined} aria-label={title} onSubmit={e => { e.preventDefault(); submit() }}>
      {!inline && <header>
        <Workflow size={18} aria-hidden />
        <h2>{title}</h2>
        <button type="button" aria-label="关闭" onClick={close}><X size={18} aria-hidden /></button>
      </header>}
      <div className="hw-body">{children}</div>
      <footer>
        {footerStart}
        {error && <div className="hw-error" role="alert">{error}</div>}
        <button type="button" className="btn btn-secondary" onClick={close}>取消</button>
        <button className="btn btn-primary" type="submit">{action}</button>
      </footer>
    </form>
  )
  if (inline) return form
  return createPortal(<dialog className="hw-dialog" ref={ref} aria-label={title}
    onCancel={e => { e.preventDefault(); close() }}
    onClick={e => { if (e.target === e.currentTarget) close() }}>
    {form}
  </dialog>, document.body)
}

export function ValueInput({ id, field, value, change, optional }: {
  id?: string; field: WorkflowField; value?: string; change: (next?: string) => void; optional?: boolean
}) {
  const editor = useRef<HTMLTextAreaElement>(null)
  const label = field.name + ' · ' + fieldTypes[field.type]
  const omit = field.has_default ? '使用默认值' : '不传入'
  const { type } = field
  if (type === 'bool') return <Select id={id} className="hw-value" aria-label={label}
    placeholder="请选择布尔值" value={value ?? ''} onChange={v => change(v === '' ? undefined : v)}
    options={[
      ...(optional ? [{ value: '', label: omit }] : []),
      { value: 'true', label: '是 · true' }, { value: 'false', label: '否 · false' },
    ]} />

  const example = {
    string: value === '' ? '空文本，输入可替换' : '输入文本',
    int: '整数，如 10',
    float: '数值，如 0.75',
    array: 'JSON 数组，如 ["A", "B"]',
    object: 'JSON 对象，如 {"id": 1}',
  }
  const emptyText = type === 'string' && value === undefined
  return <div className="hw-field hw-value">
    <textarea id={id} ref={editor} rows={type === 'object' || type === 'array' ? 3 : 1}
      aria-label={label} autoComplete="off" spellCheck={false} placeholder={example[type]}
      inputMode={type === 'int' ? 'numeric' : type === 'float' ? 'decimal' : 'text'}
      value={value ?? ''} onChange={({ target }) =>
        change(optional && type !== 'string' && target.value === '' ? undefined : target.value)} />
    {(emptyText || (optional && value !== undefined)) && <div>
      <button type="button" className="btn-link" onClick={() => {
        change(emptyText ? '' : undefined)
        editor.current?.focus()
      }}>{emptyText ? '传空文本' : omit}</button>
    </div>}
  </div>
}
