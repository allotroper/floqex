import { useEffect, useState, type FormEvent } from 'react'
import { CloudUpload, Images } from 'lucide-react'
import { ApiError, errorText, filesApi, type FilePolicy, type FilePolicyInput } from './api'
import { accessChanged, imageAccess, ImageAccessFields, scopeError, type ImageAccess } from './ImageAccess'
import { LoadState, Message, useNotice } from './ui'

export function fileSettingsInput(current: FilePolicy, maxSize: string, chunkSize: string, retention: string, access: ImageAccess): FilePolicyInput | undefined {
  if (scopeError(access)) return
  if (!/^\d+$/.test(retention) || !Number.isSafeInteger(Number(retention)) || Number(retention) < 1) return
  const input = {
    revision: current.revision,
    max_file_size_mb: Number(maxSize),
    chunk_size_mb: Number(chunkSize),
    chat_image_retention_days: Number(retention),
  }
  if (!accessChanged(current, access)) return input
  return {
    ...input,
    chat_images_enabled: access.enabled,
    chat_images_workspaces: access.restricted ? access.spaces.map(space => space.id) : [],
  }
}

export function ImageRetention({ days, onChange }: { days: string; onChange: (value: string) => void }) {
  return <div className="policy-row">
    <div>
      <label htmlFor="chat-image-retention">已发送附件保留天数</label>
      <small id="retention-hint">默认从首次发送起保留 30 天，修改只影响之后发送的附件。到期后无法预览、下载或再次引用。正在使用的附件会在任务结束后清理。</small>
    </div>
    <div className="policy-input">
      <input id="chat-image-retention" aria-describedby="retention-hint" type="number" required min={1} step={1}
        value={days} onChange={event => onChange(event.target.value)} />
      <span>天</span>
    </div>
  </div>
}

export default function FileSettings() {
  const [current, setCurrent] = useState<FilePolicy>()
  const [maxSize, setMaxSize] = useState('')
  const [chunkSize, setChunkSize] = useState('')
  const [retention, setRetention] = useState('')
  const [access, setAccess] = useState<ImageAccess>()
  const [reload, setReload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useNotice()

  function apply(policy: FilePolicy) {
    if (typeof policy?.chat_images_enabled !== 'boolean' || !Array.isArray(policy.chat_images_workspaces) ||
      policy.chat_images_workspaces.some(id => typeof id !== 'string') ||
      !['environment', 'admin'].includes(policy.chat_images_source)) {
      throw new ApiError('附件输入设置不完整，请检查管理服务版本后重新加载。')
    }
    setCurrent(policy)
    setAccess(imageAccess(policy))
    setMaxSize(String(policy.max_file_size_mb))
    setChunkSize(String(policy.chunk_size_mb))
    setRetention(String(policy.chat_image_retention_days))
    setConflict(false)
  }

  useEffect(() => {
    const controller = new AbortController()
    setBusy(true)
    setError('')
    filesApi.settings(controller.signal)
      .then(policy => { if (!controller.signal.aborted) apply(policy) })
      .catch(err => { if (!controller.signal.aborted) setError(errorText(err)) })
      .finally(() => { if (!controller.signal.aborted) setBusy(false) })
    return () => controller.abort()
  }, [reload])

  const refresh = () => setReload(n => n + 1)
  if (!current || !access) return <LoadState error={error} retry={refresh} />

  const changed = Number(maxSize) !== current.max_file_size_mb || Number(chunkSize) !== current.chunk_size_mb ||
    Number(retention) !== current.chat_image_retention_days || accessChanged(current, access)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!current || !access || !changed || busy || conflict || scopeError(access)) return
    const input = fileSettingsInput(current, maxSize, chunkSize, retention, access)
    if (!input) {
      setError('附件保留天数必须为正整数。')
      return
    }
    setBusy(true)
    setError('')
    try {
      apply(await filesApi.saveSettings(input))
      setNotice('文件设置已保存')
    } catch (err) {
      setConflict(err instanceof ApiError && err.status === 409)
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <form onSubmit={submit}>
    {notice}
    <fieldset disabled={busy}>
      <section className="panel file-policy">
        <h2><CloudUpload />文件上传设置</h2>
        <p>适用于各工作空间新上传的知识库文件。调整设置不会影响已上传的文件。</p>
        <div className="policy-row">
          <div>
            <label htmlFor="max-file-size">单文件大小上限</label>
            <small id="max-hint">可设为 1 至 100 MiB。工作空间可以设置更低的上限。</small>
          </div>
          <div className="policy-input">
            <input id="max-file-size" aria-describedby="max-hint" type="number" required min={1} max={100} step={1}
              value={maxSize} onChange={event => setMaxSize(event.target.value)} />
            <span>MiB</span>
          </div>
        </div>
        <div className="policy-row">
          <div>
            <label htmlFor="chunk-size">默认分块大小</label>
            <small id="chunk-hint">可设为 5 至 20 MiB。已自定义分块大小的工作空间会保留原设置。</small>
          </div>
          <div className="policy-input">
            <input id="chunk-size" aria-describedby="chunk-hint" type="number" required min={5} max={20} step={1}
              value={chunkSize} onChange={event => setChunkSize(event.target.value)} />
            <span>MiB</span>
          </div>
        </div>
      </section>
      <section className="panel file-policy image-policy">
        <h2><Images />对话图片与文档</h2>
        <ImageAccessFields key={current.revision} source={current.chat_images_source} draft={access} change={setAccess} />
        <ImageRetention days={retention} onChange={setRetention} />
      </section>
      <Message>{error}</Message>
      <div className="actions">
        {error && <button type="button" onClick={refresh}>重新加载设置</button>}
        <button type="submit" className="primary" disabled={!changed || conflict || !!scopeError(access)}>{busy ? '处理中…' : '保存设置'}</button>
      </div>
    </fieldset>
  </form>
}
