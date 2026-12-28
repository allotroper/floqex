import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import {
  Archive, ArchiveRestore, Check, ChevronDown, ChevronLeft, ChevronRight, Download,
  FileImage, FileSpreadsheet, FileText, FolderOpen, LoaderCircle, Pencil, Search, Settings2, X,
} from 'lucide-react'
import { ApiError, errorText, filesApi, type FileList, type FileWorkspace, type ManagedFile } from './api'
import Select from './Select'
import { LoadState, Message, useNotice } from './ui'

const pageSize = 20
const images = ['png', 'jpg', 'jpeg', 'tif', 'tiff', 'bmp', 'webp']
const extensions = ['pdf', 'doc', 'docx', 'pptx', 'xlsx', 'csv', 'txt', 'md', 'markdown', 'json', 'log', 'zip', ...images]
const formatOptions = [
  { value: '', label: '全部格式' },
  ...extensions.map(value => ({ value, label: value.toUpperCase() })),
]
const fileTypes = { datasets: '知识库文件', image: '对话图片', document: '对话文档', file: '对话文件' }
const typeOptions = [
  { value: '', label: '全部类型' },
  ...Object.entries(fileTypes).map(([value, label]) => ({ value, label })),
]
const origins = { debug: '调试', plaza: '广场', api: '外部 API' }
type Action = { kind: 'rename' | 'archive'; file: ManagedFile }

function fileDate(value?: string | null) {
  const date = value ? new Date(value) : undefined
  return date && Number.isFinite(date.getTime()) ? date.toLocaleString('zh-CN', {
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  }) : '—'
}

function formatBytes(size: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  while (size >= 1024 && i < units.length - 1) {
    size /= 1024
    i++
  }
  return size.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + ' ' + units[i]
}

function WorkspacePicker({ value, change }: { value?: FileWorkspace; change: (workspace?: FileWorkspace) => void }) {
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState<{ items: FileWorkspace[]; total: number }>()
  const [error, setError] = useState('')
  const picker = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const search = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!open) return
    function dismiss(event: PointerEvent) {
      if (!picker.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', dismiss)
    return () => document.removeEventListener('pointerdown', dismiss)
  }, [open])

  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setError('')
    setList(undefined)
    const timer = window.setTimeout(() => {
      filesApi.workspaces(keyword.trim(), page, pageSize, controller.signal)
        .then(data => { if (!controller.signal.aborted) setList(data) })
        .catch(err => { if (!controller.signal.aborted) setError(errorText(err)) })
    }, keyword ? 200 : 0)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [open, keyword, page])

  function close() {
    setOpen(false)
    trigger.current?.focus()
  }

  function select(workspace?: FileWorkspace) {
    change(workspace)
    close()
  }

  function turnPage(next: number) {
    // The pager is removed while loading. Keep focus in the picker for Esc and Tab.
    search.current?.focus()
    setPage(next)
  }

  return <div ref={picker} className="space-filter" onKeyDown={event => {
    if (open && event.key === 'Escape') {
      event.preventDefault()
      close()
    }
  }} onBlur={event => {
    if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) setOpen(false)
  }}>
    <button ref={trigger} aria-haspopup="dialog" aria-expanded={open} title={value?.name} onClick={() => {
      setKeyword('')
      setPage(1)
      setOpen(!open)
    }}>
      <span>{value ? value.name || value.id : '全部工作空间'}</span><ChevronDown size={16} />
    </button>
    {open && <div className="space-options" role="dialog" aria-label="筛选工作空间">
      <input ref={search} autoFocus type="search" aria-label="搜索工作空间" placeholder="搜索工作空间" maxLength={255}
        value={keyword} onChange={e => { setKeyword(e.target.value); setPage(1) }} />
      <div className="space-list">
        <button className="plain" aria-pressed={!value} onClick={() => select()}>
          全部工作空间{!value && <Check size={16} />}
        </button>
        {error ? <Message>{error}</Message> : !list ? <small role="status">正在加载…</small> :
          !list.items.length ? <small>没有匹配的工作空间</small> :
            list.items.map(workspace => <button className="plain" key={workspace.id} aria-pressed={value?.id === workspace.id}
              onClick={() => select(workspace)}>
              <span>{workspace.name}<small>ID {workspace.id}</small></span>
              {value?.id === workspace.id && <Check size={16} />}
            </button>)}
      </div>
      {list && list.total > pageSize && <div className="pages">
        <button aria-label="上一页工作空间" disabled={page === 1} onClick={() => turnPage(page - 1)}><ChevronLeft size={16} /></button>
        {page} / {Math.ceil(list.total / pageSize)}
        <button aria-label="下一页工作空间" disabled={page * pageSize >= list.total} onClick={() => turnPage(page + 1)}><ChevronRight size={16} /></button>
      </div>}
    </div>}
  </div>
}

function FileDialog({ action: { file, kind }, close, saved }: {
  action: Action
  close: () => void
  saved: (notice: string) => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const dot = file.name.lastIndexOf('.')
  const suffix = dot < 0 ? '.' + file.extension : file.name.slice(dot)
  const [base, setBase] = useState(dot < 0 ? file.name : file.name.slice(0, dot))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const rename = kind === 'rename'
  const title = rename ? '重命名文件' : file.archived ? '恢复文件' : '归档文件'
  const name = base.trim() + suffix

  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    if (rename) el.querySelector('input')?.select()
    return () => el.close()
  }, [rename])

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    if (rename && (!/[^.\s]/.test(base) || /[\\/\p{Cc}]/u.test(base) || Array.from(name).length > 255)) {
      return setError('请输入有效文件名，包含扩展名在内最多 255 个字符，不能包含路径分隔符。')
    }
    setBusy(true)
    setError('')
    try {
      if (rename) await filesApi.rename(file.id, name)
      else await filesApi.archive(file.id, !file.archived)
      saved(rename ? '文件已重命名' : file.archived ? '文件已恢复' : '文件已归档')
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <dialog ref={dialog} className="panel modal" aria-labelledby="file-dialog-title" onCancel={event => {
    event.preventDefault()
    if (!busy) close()
  }}>
    <form onSubmit={submit}>
      <div className="heading">
        <h2 id="file-dialog-title">{title}</h2>
        <button className="plain" aria-label="关闭" type="button" disabled={busy} onClick={close}><X size={19} /></button>
      </div>
      <fieldset disabled={busy}>
        {rename ? <label className="field">文件名
          <span className="rename-input">
            <input required value={base} onChange={event => setBase(event.target.value)} aria-label="文件名" />
            <span>{suffix}</span>
          </span>
        </label> : <>
          <p className="subject">{file.name}</p>
          <p>{file.archived ? '恢复后，文件将回到原工作空间的可用文件列表。' :
            '归档后将暂停下载和重命名。原件会保留，已导入的知识库文档不受影响。'}</p>
        </>}
        <Message>{error}</Message>
        <div className="actions">
          <button type="button" onClick={close}>取消</button>
          <button className="primary" type="submit" disabled={rename && name === file.name}>
            {busy ? '提交中…' : rename ? '保存' : file.archived ? '恢复' : '归档'}
          </button>
        </div>
      </fieldset>
    </form>
  </dialog>
}

export function FileRow({ file, act }: { file: ManagedFile; act: (action: Action) => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const download = useRef<AbortController>()
  useEffect(() => () => download.current?.abort(), [])
  // Older servers only returned knowledge base files and omitted type.
  const dataset = (file.type === 'datasets' || file.type === undefined) && !file.id.startsWith('chat_')
  const type = dataset ? 'datasets' : file.type
  const extension = file.extension.toLowerCase()
  const Icon = type === 'image' || images.includes(extension) ? FileImage :
    ['csv', 'xlsx'].includes(extension) ? FileSpreadsheet : FileText

  async function saveOriginal() {
    if (busy || !dataset || file.archived) return
    setBusy(true)
    setError('')
    const controller = new AbortController()
    download.current = controller
    try {
      const blob = await filesApi.download(file.id, controller.signal)
      if (controller.signal.aborted) return
      if (blob.size !== file.file_size) throw new ApiError('下载内容不完整，请重试。')
      const link = document.createElement('a')
      link.href = URL.createObjectURL(blob)
      link.download = file.name
      link.click()
      setTimeout(() => URL.revokeObjectURL(link.href), 1000)
    } catch (err) {
      if (!controller.signal.aborted) setError(errorText(err))
    } finally {
      if (!controller.signal.aborted) setBusy(false)
    }
  }

  return <tr>
    <td><div className="file-name">
      <Icon size={20} aria-hidden="true" />
      <div><strong title={file.name} dir="auto">{file.name}</strong><small>{file.extension.toUpperCase()} · {formatBytes(file.file_size)}</small></div>
    </div>
    {error && <Message>{error}</Message>}</td>
    <td data-label="类型">
      <div className="file-type">
        <code>{type || '—'}</code>
        {type && <small>{fileTypes[type]}</small>}
      </div>
    </td>
    <td data-label="工作空间" title={file.workspace_id}>{file.workspace_name || file.workspace_id}</td>
    <td data-label="上传人" title={file.user_id}>
      <div>{file.user_name || file.user_id || '—'}
        {!dataset && file.origin && <small>{origins[file.origin]}</small>}
      </div>
    </td>
    <td data-label="上传时间" className="date">{fileDate(file.created_at)}</td>
    <td>{!dataset ? <div className="file-readonly">
      {file.status === 'pending' && <span>待关联 · </span>}
      {file.status === 'bound' && '已关联 · '}只读
      {file.expires_at && <small><time dateTime={file.expires_at}>{fileDate(file.expires_at)}</time> 到期</small>}
    </div> : <div className="file-actions">
      {!file.archived && <>
        <button className="plain" disabled={busy} aria-label="下载" title="下载" onClick={saveOriginal}>
          {busy ? <LoaderCircle className="spin" size={16} /> : <Download size={16} />}<span>下载</span>
        </button>
        <button className="plain" disabled={busy} aria-label="重命名" title="重命名" onClick={() => act({ kind: 'rename', file })}>
          <Pencil size={16} /><span>重命名</span>
        </button>
      </>}
      <button className="plain" disabled={busy} aria-label={file.archived ? '恢复' : '归档'}
        title={file.archived ? '恢复' : '归档'} onClick={() => act({ kind: 'archive', file })}>
        {file.archived ? <ArchiveRestore size={16} /> : <Archive size={16} />}<span>{file.archived ? '恢复' : '归档'}</span>
      </button>
    </div>}</td>
  </tr>
}

interface Query {
  workspace?: FileWorkspace
  keyword: string
  type: string
  extension: string
  archived: boolean
  page: number
}

const initialQuery: Query = { keyword: '', type: '', extension: '', archived: false, page: 1 }

export function fileListParams(query: Query) {
  const params = new URLSearchParams({
    page: String(query.page), per_page: String(pageSize), archived: String(query.archived),
    keyword: query.keyword, extension: query.extension, workspace_id: query.workspace?.id ?? '',
  })
  if (!query.archived && query.type) params.set('type', query.type)
  return params
}

export default function FilesPage() {
  const [query, setQuery] = useState(initialQuery)
  const [input, setInput] = useState('')
  const [data, setData] = useState<{ query: Query; list?: FileList; error?: string }>()
  const { list, error } = data?.query === query ? data : {}
  const [notice, setNotice] = useNotice()
  const [action, setAction] = useState<Action>()

  useEffect(() => {
    const controller = new AbortController()
    filesApi.list(fileListParams(query), controller.signal)
      .then(result => {
        if (controller.signal.aborted) return
        const lastPage = Math.max(1, Math.ceil(result.total / pageSize))
        if (query.page > lastPage) setQuery({ ...query, page: lastPage })
        else setData({ query, list: result })
      })
      .catch(err => { if (!controller.signal.aborted) setData({ query, error: errorText(err) }) })
    return () => controller.abort()
  }, [query])

  function filter(next: Partial<Query>) {
    setQuery({ ...query, keyword: input.trim(), page: 1, ...next })
  }

  const filtered = query.keyword || query.type || query.extension || query.workspace

  return <main className="content files">
    <div className="heading">
      <h1>文件管理</h1>
      <Link className="upload-settings" to="/settings/files"><Settings2 size={16} />上传设置</Link>
    </div>
    {notice}
    <section className="panel files-panel" aria-label={query.archived ? '已归档的知识库文件' : '知识库文件与对话附件'}>
      <div className="file-status">
        <div className="choices" role="group" aria-label="归档状态">
          <button aria-pressed={!query.archived} onClick={() => filter({ archived: false })}>可用文件</button>
          <button aria-pressed={query.archived} onClick={() => filter({ archived: true, type: '' })}>已归档</button>
        </div>
        {list && <span role="status">共 {list.total.toLocaleString()} 个文件 · {formatBytes(list.total_bytes)}</span>}
      </div>
      <div className="file-filters">
        <WorkspacePicker value={query.workspace} change={workspace => filter({ workspace })} />
        {!query.archived && <Select label="文件类型" value={query.type} options={typeOptions} onChange={type => filter({ type })} />}
        <Select label="文件格式" value={query.extension} options={formatOptions} onChange={extension => filter({ extension })} />
        <form className="search" onSubmit={event => { event.preventDefault(); filter({}) }}>
          <Search size={16} />
          <input type="search" aria-label="搜索文件" placeholder="搜索文件或上传人" title="可搜索文件名、上传人或工作空间" maxLength={255}
            value={input} onChange={event => setInput(event.target.value)} />
          <button type="submit">搜索</button>
        </form>
      </div>
      {!list ? <LoadState error={error} retry={() => setQuery({ ...query })} /> :
        !list.total ? <div className="empty">
          <FolderOpen size={32} />
          <strong>{filtered ? '没有匹配的文件' : query.archived ? '暂无归档文件' : '暂无可用文件'}</strong>
          {filtered ? <button onClick={() => { setInput(''); setQuery({ ...initialQuery, archived: query.archived }) }}>清空筛选</button> :
            !query.archived && <p>这里会显示各工作空间的知识库文件和保留期内的对话附件。</p>}
        </div> : <>
          <table aria-label="文件列表">
            <thead><tr><th>文件名</th><th>类型</th><th>工作空间</th><th>上传人</th><th>上传时间</th><th>操作</th></tr></thead>
            <tbody>{list.items.map(file => <FileRow key={file.id} file={file} act={setAction} />)}</tbody>
          </table>
          <div className="pages">
            <button aria-label="上一页" disabled={query.page === 1} onClick={() => setQuery({ ...query, page: query.page - 1 })}><ChevronLeft size={16} /></button>
            {query.page} / {Math.ceil(list.total / pageSize)}
            <button aria-label="下一页" disabled={query.page * pageSize >= list.total} onClick={() => setQuery({ ...query, page: query.page + 1 })}><ChevronRight size={16} /></button>
          </div>
        </>}
    </section>
    {action && <FileDialog action={action} close={() => setAction(undefined)} saved={message => {
      setNotice(message)
      setAction(undefined)
      setQuery({ ...query })
    }} />}
  </main>
}
