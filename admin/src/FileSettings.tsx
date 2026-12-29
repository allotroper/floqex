import { useEffect, useState, type FormEvent } from 'react'
import { CloudUpload, Images } from 'lucide-react'
import { ApiError, errorText, filesApi, type FilePolicy, type FilePolicyInput } from './api'
import { accessChanged, imageAccess, ImageAccessFields, scopeError, type ImageAccess } from './ImageAccess'
import { LoadState, Message, useNotice } from './ui'

const MiB = 1024 * 1024
const defaultCount = 4
const maxCount = 20

function validCount(value: string) {
  return /^\d+$/.test(value) && Number(value) >= 1 && Number(value) <= maxCount
}

export function fileSettingsInput(current: FilePolicy, maxSize: string, chunkSize: string, retention: string, access: ImageAccess, single?: string, total?: string, count?: string): FilePolicyInput | undefined {
  if (scopeError(access)) return
  if (!/^\d+$/.test(retention) || !Number.isSafeInteger(Number(retention)) || Number(retention) < 1) return
  let limits: FilePolicy['file_limits']
  if (single !== undefined || total !== undefined || count !== undefined) {
    const files = count ?? String(current.file_limits?.max_files ?? defaultCount)
    const bytes = single === undefined ? (current.file_limits?.max_bytes ?? 20 * MiB) / MiB : Number(single)
    const totalBytes = total === undefined ? (current.file_limits?.max_total_bytes ?? 50 * MiB) / MiB : Number(total)
    if (!validCount(files) || !Number.isInteger(bytes) || !Number.isInteger(totalBytes) ||
      bytes < 1 || bytes > 100 || totalBytes < Math.max(12, bytes) || totalBytes > 400) return
    limits = { max_bytes: bytes * MiB, max_total_bytes: totalBytes * MiB, max_files: Number(files) }
  }
  const input = {
    ...(limits && { file_limits: limits }),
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

export function ChatAttachmentLimits({ count, single, total, onCount, onSingle, onTotal }: {
  count: string; single: string; total: string
  onCount: (value: string) => void
  onSingle: (value: string) => void
  onTotal: (value: string) => void
}) {
  const showSummary = validCount(count) && Number(single) >= 1 && Number(single) <= 100 &&
    Number.isInteger(Number(single)) && Number.isInteger(Number(total)) &&
    Number(total) >= Math.max(12, Number(single)) && Number(total) <= 400
  return <section className="chat-attachment-policy" aria-labelledby="chat-attachment-policy-title">
    <h3 id="chat-attachment-policy-title">每条消息的附件限制</h3>
    <div className="chat-attachment-limits">
      <div>
        <label htmlFor="chat-attachment-count">附件数量上限</label>
        <div className="policy-input">
          <input id="chat-attachment-count" aria-describedby="chat-count-hint" type="number" required min={1} max={maxCount} step={1}
            value={count} onChange={event => onCount(event.target.value)} />
          <span>个</span>
        </div>
        <small id="chat-count-hint">图片和文件合计，可设为 1 至 {maxCount} 个。</small>
      </div>
      <div>
        <label htmlFor="chat-file-size">单个文件大小上限</label>
        <div className="policy-input">
          <input id="chat-file-size" aria-describedby="chat-file-hint" type="number" required min={1} max={100} step={1}
            value={single} onChange={event => onSingle(event.target.value)} />
          <span>MiB</span>
        </div>
        <small id="chat-file-hint">可设为 1 至 100 MiB。图片有单独的大小限制。</small>
      </div>
      <div>
        <label htmlFor="chat-total-size">全部附件总大小上限</label>
        <div className="policy-input">
          <input id="chat-total-size" aria-describedby="chat-total-hint" type="number" required min={12} max={400} step={1}
            value={total} onChange={event => onTotal(event.target.value)} />
          <span>MiB</span>
        </div>
        <small id="chat-total-hint">图片和文件占用的空间合计，可设为 12 至 400 MiB。</small>
      </div>
    </div>
    <div className="chat-attachment-summary">
      {showSummary && <p>每条消息最多 <strong>{Number(count)} 个附件</strong>，单个文件最多 <strong>{Number(single)} MiB</strong>，全部附件合计最多 <strong>{Number(total)} MiB</strong>。</p>}
      <small>其中图片最多 {validCount(count) ? Math.min(4, Number(count)) : 4} 张，单张不超过 5 MiB 和 2000 万像素，图片合计最多 12 MiB。</small>
    </div>
  </section>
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
  const [count, setCount] = useState('')
  const [single, setSingle] = useState('')
  const [total, setTotal] = useState('')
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
    setCount(String(policy.file_limits?.max_files ?? defaultCount))
    setSingle(String((policy.file_limits?.max_bytes ?? 20 * MiB) / MiB))
    setTotal(String((policy.file_limits?.max_total_bytes ?? 50 * MiB) / MiB))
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
    Number(count) !== (current.file_limits?.max_files ?? defaultCount) ||
    Number(single) * MiB !== (current.file_limits?.max_bytes ?? 20 * MiB) ||
    Number(total) * MiB !== (current.file_limits?.max_total_bytes ?? 50 * MiB) ||
    Number(retention) !== current.chat_image_retention_days || accessChanged(current, access)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!current || !access || !changed || busy || conflict || scopeError(access)) return
    const input = fileSettingsInput(current, maxSize, chunkSize, retention, access, single, total, count)
    if (!input) {
      setError('请检查附件数量、大小上限和保留天数。')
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
        <h2><Images />对话图片与文件</h2>
        <ImageAccessFields key={current.revision} source={current.chat_images_source} draft={access} change={setAccess} />
        <ChatAttachmentLimits count={count} single={single} total={total} onCount={setCount} onSingle={setSingle} onTotal={setTotal} />
        <ImageRetention days={retention} onChange={setRetention} />
      </section>
      <Message>{error || (Number(total) < Number(single) ? `全部附件总大小至少要设为 ${Number(single)} MiB，才能容纳一个达到上限的文件。` : '')}</Message>
      <div className="actions">
        {error && <button type="button" onClick={refresh}>重新加载设置</button>}
        <button type="submit" className="primary" disabled={!changed || conflict || !validCount(count) || Number(total) < Number(single) || !!scopeError(access)}>{busy ? '处理中…' : '保存设置'}</button>
      </div>
    </fieldset>
  </form>
}
