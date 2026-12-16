import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useLocation } from 'react-router-dom'
import {
  Archive, ArchiveRestore, BookPlus, ChevronDown, Download, FileImage, FileSpreadsheet, FileText,
  FolderOpen, Layers, LoaderCircle, Pencil, Presentation, Search, Settings2, Upload, X,
} from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { datasetExtensions } from '@/api/datasetUpload'
import { downloadFile, listFiles, updateFile, type FilePage, type WorkspaceFile } from '@/api/files'
import DatasetFileUpload from '@/components/DatasetFileUpload'
import Pagination from '@/components/Pagination'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { showToast } from '@/utils/toast'
import { formatFileSize } from '@/utils/fileSize'
import './resources.css'
import './files.css'

const perPage = 20
const initialFilters = { archived: false, extension: '', keyword: '', page: 1 }
const dateLabel = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short', hour12: false })
type Dialog = { kind: 'upload' } | { kind: 'rename' | 'archive'; file: WorkspaceFile }

function FileIcon({ extension }: { extension: string }) {
  const Icon = ['xlsx', 'csv'].includes(extension) ? FileSpreadsheet
    : extension === 'pptx' ? Presentation
    : ['png', 'jpg', 'jpeg', 'tif', 'tiff', 'bmp', 'webp'].includes(extension) ? FileImage
    : FileText
  return <span className="resource-icon" data-format={extension}><Icon size={19} aria-hidden /></span>
}

function FileDate({ value }: { value: string | null }) {
  if (!value || Number.isNaN(Date.parse(value))) return <>—</>
  return <time dateTime={value}>{dateLabel.format(new Date(value))}</time>
}

function CreateDatasetLink({ file }: { file: WorkspaceFile }) {
  const { id, name, extension, file_size, workspace_id, user_id, archived } = file
  return (
    <Link title="创建知识库" aria-label="创建知识库" className="icon-btn" to="/datasets/new"
      state={{ file: { id, name, extension, file_size, workspace_id, user_id, archived } }}>
      <BookPlus size={17} aria-hidden />
    </Link>
  )
}

export default function Files() {
  const { user } = useAuth()
  const location = useLocation()
  const { currentId, workspaces, setCurrent } = useWorkspace()
  const active = workspaces.find(w => w.id === currentId)
  if (!active || !user) {
    return (
      <div className="page resource-list files-page">
        <header className="resource-header"><h1>文件管理</h1></header>
        <div className="resource-empty">
          <span className="resource-icon"><FolderOpen size={28} aria-hidden /></span>
          <h2>请先选择工作空间</h2>
          {workspaces.length ? (
            <div className="form-group">
              <select value="" aria-label="工作空间" onChange={event => setCurrent(event.target.value, { redirectTo: false })}>
                <option disabled value="">选择工作空间</option>
                {workspaces.map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
              </select>
            </div>
          ) : <Link to="/workspace" state={{ openJoin: true }}>通过邀请码加入工作空间</Link>}
        </div>
      </div>
    )
  }

  return <WorkspaceFiles key={`${user.id}:${active.id}:${location.key}`} workspaceId={active.id} userId={user.id} />
}

function WorkspaceFiles({ workspaceId, userId }: { workspaceId: string; userId: string }) {
  const { workspaces, setCurrent } = useWorkspace()
  const { state } = useLocation()
  const [filters, setFilters] = useState({ ...initialFilters, archived: state?.showArchived === true })
  const [result, setResult] = useState<FilePage | null>(null)
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const [downloading, setDownloading] = useState('')
  const download = useRef<AbortController | null>(null)
  const { archived, keyword, extension, page } = filters
  const filtered = !!(keyword.trim() || extension)

  useEffect(() => {
    const controller = new AbortController()
    setResult(null)
    setError('')
    const timer = window.setTimeout(() => {
      listFiles(workspaceId, { ...filters, keyword: filters.keyword.trim(), per_page: perPage }, controller.signal).then(
        data => {
          if (controller.signal.aborted) return
          const last = Math.max(1, Math.ceil(data.total / perPage))
          if (filters.page > last) setFilters({ ...filters, page: last })
          else setResult(data)
        },
        err => { if (!controller.signal.aborted) setError(getApiErrorMessage(err, '无法获取文件列表。')) },
      )
    }, filters.keyword ? 250 : 0)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [workspaceId, filters, refresh])

  useEffect(() => () => download.current?.abort(), [])

  function filter(changes: Partial<typeof filters>) {
    setFilters({ ...filters, page: 1, ...changes })
  }

  async function handleDownload(file: WorkspaceFile) {
    if (download.current) return
    const controller = new AbortController()
    download.current = controller
    setDownloading(file.id)
    try {
      await downloadFile(workspaceId, file, controller.signal)
    } catch {
      if (!controller.signal.aborted) showToast('文件下载失败，请刷新后重试。', 'error')
    } finally {
      download.current = null
      if (!controller.signal.aborted) setDownloading('')
    }
  }

  function completed(message: string, reusedName = '') {
    if (dialog?.kind === 'upload') setFilters({ ...initialFilters, keyword: reusedName })
    setDialog(null)
    setRefresh(n => n + 1)
    showToast(message, 'success')
  }

  return (
    <div className="page resource-list files-page">
      <header className="resource-header">
        <h1>文件管理</h1>
        <button className="btn btn-primary" onClick={() => setDialog({ kind: 'upload' })}>
          <Upload size={16} aria-hidden />上传文件
        </button>
        <p>
          可使用自己上传的文件创建知识库。
          <Link to="/settings?tab=files"><Settings2 size={15} aria-hidden />上传设置</Link>
        </p>
      </header>
      <div className="files-filters">
        <label className="files-control">
          <Layers size={16} aria-hidden />
          <select aria-label="工作空间" value={workspaceId}
            onChange={event => setCurrent(event.target.value, { redirectTo: false })}>
            {workspaces.map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
          </select>
          <ChevronDown size={15} aria-hidden />
        </label>
        <label className="files-control files-search">
          <Search size={16} aria-hidden />
          <input type="search" placeholder="搜索文件名或上传人" aria-label="搜索文件名或上传人"
            value={keyword} maxLength={255} onChange={event => filter({ keyword: event.target.value })} />
        </label>
        <label className="files-control">
          <select aria-label="文件格式" value={extension} onChange={event => filter({ extension: event.target.value })}>
            <option value="">全部格式</option>
            {datasetExtensions.map(ext => (
              <option key={ext} value={ext.slice(1)}>{ext.slice(1).toUpperCase()}</option>
            ))}
          </select>
          <ChevronDown size={15} aria-hidden />
        </label>
      </div>
      <section className="files-panel" aria-label="文件列表">
        <div className="files-tabs">
          <button aria-pressed={!archived} onClick={() => filter({ archived: false })}><FolderOpen size={16} aria-hidden />文件</button>
          <button aria-pressed={archived} onClick={() => filter({ archived: true })}><Archive size={16} aria-hidden />已归档</button>
          {result && (
            <span role="status">
              {result.can_manage_all ? '所有成员' : '我上传的'} · {result.total} 个文件 · {formatFileSize(result.total_bytes)}
            </span>
          )}
        </div>
        {error ? (
          <div className="resource-empty">
            <p role="alert">{error}</p>
            <button className="btn btn-secondary" onClick={() => setRefresh(n => n + 1)}>重新加载</button>
          </div>
        ) : !result ? <div className="resource-empty" role="status"><p>正在加载文件…</p></div>
          : result.items.length === 0 ? (
            <div className="resource-empty">
              <span className="resource-icon"><FolderOpen size={28} aria-hidden /></span>
              <h2>{filtered ? '没有匹配的文件' : archived ? '暂无已归档文件' : '还没有文件'}</h2>
              {filtered
                ? <button className="btn btn-secondary" onClick={() => filter({ extension: '', keyword: '' })}>清除筛选</button>
                : <p>{archived ? '归档后可在这里恢复文件。' : '上传的文档、表格和图片会显示在这里。'}</p>}
            </div>
          ) : (
            <table className="files-table">
              <thead>
                <tr><th>文件名</th><th>大小</th><th>上传人</th><th>上传时间</th><th>操作</th></tr>
              </thead>
              <tbody>
                {result.items.map(file => {
                  const FileDownloadIcon = downloading === file.id ? LoaderCircle : Download
                  return (
                    <tr key={file.id}>
                      <td>
                        <div className="files-name">
                          <FileIcon extension={file.extension} />
                          <span title={file.name}>{file.name}</span>
                        </div>
                      </td>
                      <td>{formatFileSize(file.file_size)}</td>
                      <td title={file.user_name}>{file.user_name || '—'}</td>
                      <td><FileDate value={file.created_at} /></td>
                      <td>
                        <div className="files-actions">
                          {archived ? (
                            <button className="btn btn-secondary" onClick={() => setDialog({ kind: 'archive', file })}>
                              <ArchiveRestore size={15} aria-hidden />恢复
                            </button>
                          ) : (
                            <>
                              {file.user_id === userId && <CreateDatasetLink file={file} />}
                              <button className="icon-btn" title="下载" aria-label="下载" disabled={!!downloading} onClick={() => handleDownload(file)}>
                                <FileDownloadIcon size={17} aria-hidden />
                              </button>
                              <button className="icon-btn" title="重命名" aria-label="重命名" onClick={() => setDialog({ kind: 'rename', file })}>
                                <Pencil size={16} aria-hidden />
                              </button>
                              <button className="icon-btn" title="归档" aria-label="归档" onClick={() => setDialog({ kind: 'archive', file })}>
                                <Archive size={17} aria-hidden />
                              </button>
                            </>
                          )}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
      </section>
      {result && result.total > perPage && (
        <Pagination variant="inline" currentPage={page} totalPages={Math.ceil(result.total / perPage)}
          onPageChange={next => filter({ page: next })} />
      )}
      {dialog && <FileDialog workspaceId={workspaceId} dialog={dialog} close={() => setDialog(null)} completed={completed} />}
    </div>
  )
}

function FileDialog({ workspaceId, dialog, close, completed }: {
  workspaceId: string
  dialog: Dialog
  close: () => void
  completed: (message: string, reusedName?: string) => void
}) {
  const element = useRef<HTMLDialogElement>(null)
  const controller = useRef<AbortController | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const file = dialog.kind === 'upload' ? null : dialog.file
  const dot = file?.name.lastIndexOf('.') ?? -1
  const suffix = file && dot >= 0 ? file.name.slice(dot) : ''
  const [name, setName] = useState(file?.name.slice(0, dot >= 0 ? dot : undefined) ?? '')
  const action = file?.archived ? '恢复' : '归档'
  const title = dialog.kind === 'upload' ? '上传文件' : dialog.kind === 'rename' ? '重命名文件' : action + '文件'

  useLayoutEffect(() => {
    const modal = element.current!
    modal.showModal()
    modal.querySelector<HTMLInputElement>('#new-file-name')?.select()
    return () => {
      controller.current?.abort()
      modal.close()
    }
  }, [])

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!file || controller.current) return
    const request = new AbortController()
    controller.current = request
    setBusy(true)
    setError('')
    try {
      const input = dialog.kind === 'rename' ? { name: name.trim() + suffix } : { archived: !file.archived }
      await updateFile(workspaceId, file.id, input, request.signal)
      if (!request.signal.aborted) completed(dialog.kind === 'rename' ? '文件已重命名' : '文件已' + action)
    } catch (err) {
      if (!request.signal.aborted) setError(getApiErrorMessage(err, '文件更新失败，请重试。'))
    } finally {
      controller.current = null
      if (!request.signal.aborted) setBusy(false)
    }
  }

  return (
    <dialog ref={element} className="modal modal--type-select resource-dialog files-dialog" aria-labelledby="file-dialog-title"
      onCancel={event => { event.preventDefault(); if (!busy) close() }}
      onClick={event => { if (!busy && event.target === event.currentTarget) close() }}>
      <form onSubmit={submit}>
        <h2 id="file-dialog-title">{title}</h2>
        {dialog.kind === 'upload' ? (
          <DatasetFileUpload workspaceId={workspaceId} storage={null} onChange={item => {
            if (item?.reused) completed('内容相同，已复用原文件', item.name)
            else if (item) completed('文件已上传')
          }} />
        ) : (
          <>
            {dialog.kind === 'rename' ? (
              <div className="form-group">
                <label htmlFor="new-file-name">文件名</label>
                <div className="files-rename">
                  <input id="new-file-name" required disabled={busy} value={name}
                    maxLength={255 - suffix.length} onChange={event => setName(event.target.value)} />
                  <span>{suffix}</span>
                </div>
              </div>
            ) : (
              <p className="text-muted">
                确认{action}「{dialog.file.name}」？{dialog.file.archived
                  ? '恢复后可在文件列表中使用。' : '归档不影响已入库的文档，之后可在「已归档」中恢复。'}
              </p>
            )}
            {error && <div className="error-msg" role="alert">{error}</div>}
            <div className="confirm-actions">
              <button type="button" className="btn btn-secondary" disabled={busy} onClick={close}>取消</button>
              <button className="btn btn-primary" disabled={busy || (dialog.kind === 'rename' && (!name.trim() || name.trim() + suffix === dialog.file.name))}>
                {busy ? '处理中…' : dialog.kind === 'rename' ? '保存' : action}
              </button>
            </div>
          </>
        )}
        <button type="button" className="modal-close" disabled={busy} onClick={close} aria-label="关闭"><X size={18} aria-hidden /></button>
      </form>
    </dialog>
  )
}
