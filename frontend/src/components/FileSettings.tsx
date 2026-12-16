import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { getApiErrorMessage } from '@/api/client'
import { getFileSettings, maxChunkMiB, minChunkMiB, saveFileSettings, type FileSettings } from '@/api/files'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { showToast } from '@/utils/toast'

export default function FileSettingsPanel() {
  const { user } = useAuth()
  const { currentId, workspaces } = useWorkspace()
  const active = workspaces.find(space => space.id === currentId)

  if (!active) return <Link to="/files">请先选择工作空间</Link>
  return <FileSettingsForm key={`${user?.id}:${active.id}`} workspaceId={active.id} name={active.name} />
}

function FileSettingsForm({ workspaceId, name }: { workspaceId: string; name: string }) {
  const [current, setCurrent] = useState<FileSettings | null>(null)
  const [inherit, setInherit] = useState(true)
  const [maxSize, setMaxSize] = useState('')
  const [chunkSize, setChunkSize] = useState('')
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [saving, setSaving] = useState(false)
  const mutation = useRef<AbortController | null>(null)

  function populate(settings: FileSettings) {
    setCurrent(settings)
    setInherit(settings.inherit)
    setMaxSize(String(settings.max_file_size_mb))
    setChunkSize(String(settings.chunk_size_mb))
  }

  useEffect(() => {
    const controller = new AbortController()
    setCurrent(null)
    setError('')
    getFileSettings(workspaceId, controller.signal).then(
      data => { if (!controller.signal.aborted) populate(data) },
      err => { if (!controller.signal.aborted) setError(getApiErrorMessage(err, '无法读取上传设置。')) },
    )
    return () => {
      controller.abort()
      mutation.current?.abort()
    }
  }, [workspaceId, reload])

  const retry = <button type="button" className="btn btn-secondary" onClick={() => setReload(n => n + 1)}>重新加载</button>
  if (!current) return error
    ? <div className="preferences-actions"><span role="alert">{error}</span>{retry}</div>
    : <span role="status" className="text-muted">正在获取上传设置…</span>

  const size = inherit ? current.system_max_file_size_mb : Number(maxSize)
  const chunk = inherit ? current.system_chunk_size_mb : Number(chunkSize)
  const changed = current.inherit !== inherit || current.max_file_size_mb !== size || current.chunk_size_mb !== chunk

  async function save(event: FormEvent) {
    event.preventDefault()
    if (!current?.can_edit || mutation.current || !changed) return
    const controller = new AbortController()
    mutation.current = controller
    setError('')
    setSaving(true)
    try {
      const result = await saveFileSettings(workspaceId, {
        revision: current.revision,
        system_revision: current.system_revision,
        inherit,
        max_file_size_mb: size,
        chunk_size_mb: chunk,
      }, controller.signal)
      if (controller.signal.aborted) return
      populate(result)
      showToast('工作空间的文件设置已保存', 'success')
    } catch (err) {
      if (!controller.signal.aborted) setError(getApiErrorMessage(err, '无法保存文件设置，请重试。'))
    } finally {
      mutation.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return (
    <form onSubmit={save} className="file-settings">
      <div className="preferences-actions">
        <strong>{name}</strong>
        <Link to="/files">管理文件</Link>
      </div>
      <label className="file-settings-source">
        <input type="checkbox" checked={inherit} disabled={saving || !current.can_edit}
          onChange={event => setInherit(event.target.checked)} />
        <span>
          使用系统默认设置
          <small>单文件上限 {current.system_max_file_size_mb} MiB，分块大小 {current.system_chunk_size_mb} MiB。</small>
        </span>
      </label>
      <div className="file-settings-fields">
        <div className="form-group">
          <label htmlFor="file-size">单文件大小上限（MiB）</label>
          <input id="file-size" type="number" min={1} max={current.system_max_file_size_mb} required
            disabled={saving || inherit || !current.can_edit}
            value={inherit ? size : maxSize} onChange={event => setMaxSize(event.target.value)} />
          <small>可设置 1 至 {current.system_max_file_size_mb} MiB。</small>
        </div>
        <div className="form-group">
          <label htmlFor="chunk-size">上传分块大小（MiB）</label>
          <input id="chunk-size" type="number" min={minChunkMiB} max={maxChunkMiB} required
            disabled={saving || inherit || !current.can_edit}
            value={inherit ? chunk : chunkSize} onChange={event => setChunkSize(event.target.value)} />
          <small>可设置 {minChunkMiB} 至 {maxChunkMiB} MiB，小文件一次上传。</small>
        </div>
      </div>
      {error && <div className="preferences-actions"><span role="alert">{error}</span>{retry}</div>}
      <div className="preferences-actions">
        {current.can_edit ? (
          <>
            <span>设置对当前空间的所有成员生效，已上传的文件不受影响。</span>
            <button type="submit" className="btn btn-primary" disabled={saving || !changed}>
              {saving ? '保存中…' : '保存设置'}
            </button>
          </>
        ) : <span>仅工作空间所有者和管理员可修改上传设置。</span>}
      </div>
    </form>
  )
}
