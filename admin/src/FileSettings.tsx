import { useEffect, useState, type FormEvent } from 'react'
import { CloudUpload } from 'lucide-react'
import { ApiError, errorText, filesApi, type FilePolicy } from './api'
import { LoadState, Message, useNotice } from './ui'

export default function FileSettings() {
  const [current, setCurrent] = useState<FilePolicy>()
  const [maxSize, setMaxSize] = useState('')
  const [chunkSize, setChunkSize] = useState('')
  const [reload, setReload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useNotice()

  function apply(policy: FilePolicy) {
    setCurrent(policy)
    setMaxSize(String(policy.max_file_size_mb))
    setChunkSize(String(policy.chunk_size_mb))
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
  if (!current) return <LoadState error={error} retry={refresh} />

  const changed = Number(maxSize) !== current.max_file_size_mb || Number(chunkSize) !== current.chunk_size_mb

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!current || !changed || busy || conflict) return
    setBusy(true)
    setError('')
    try {
      apply(await filesApi.saveSettings({
        revision: current.revision,
        max_file_size_mb: Number(maxSize),
        chunk_size_mb: Number(chunkSize),
      }))
      setNotice('文件上传设置已保存')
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
      <Message>{error}</Message>
      <div className="actions">
        {error && <button type="button" onClick={refresh}>重新加载设置</button>}
        <button type="submit" className="primary" disabled={!changed || conflict}>{busy ? '处理中…' : '保存设置'}</button>
      </div>
    </fieldset>
  </form>
}
