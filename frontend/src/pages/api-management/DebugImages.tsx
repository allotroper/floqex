import { useEffect, useRef } from 'react'
import { ArrowDown, ArrowUp, ImagePlus, Link2, Plus, X } from 'lucide-react'
import { imageFormats, imageHint, maxAttachments } from '@/api/chatAttachments'
import { debugImageError, needsDebugUpload, type DebugImageDraft } from '@/api/apiDebug'

function LocalImage({ file }: { file: File }) {
  const preview = useRef<HTMLImageElement>(null)
  useEffect(() => {
    const url = URL.createObjectURL(file)
    if (preview.current) preview.current.src = url
    return () => URL.revokeObjectURL(url)
  }, [file])
  return <div className="api-image-preview">
    <img ref={preview} alt="" />
    <span title={file.name}>{file.name}</span>
    <small>{Math.ceil(file.size / 1024)} KiB</small>
  </div>
}

export default function DebugImages({ sources = [], disabled, uploading, change, onError }: {
  sources?: DebugImageDraft[]
  disabled: boolean
  uploading?: number
  change: (sources: DebugImageDraft[]) => void
  onError: (message: string) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const full = disabled || sources.length >= maxAttachments
  function move(from: number, to: number) {
    const next = [...sources]
    next.splice(to, 0, ...next.splice(from, 1))
    change(next)
  }

  return <div className="api-input api-images">
    <strong>图片 <code>attachments</code></strong>
    {sources.map((source, index) => {
      const url = 'url' in source
      const local = 'file' in source
      const pending = needsDebugUpload(source)
      const label = '图片 ' + (index + 1)
      return <div key={index} className="api-image-row">
        {local
          ? <strong>{label} · {uploading === index ? '上传中…' : !pending ? '已上传' : source.receipt ? '已过期，待补传' : '待发送'}</strong>
          : <label htmlFor={'debug-image-' + index}>{label} · {url ? 'HTTPS 地址' : '文件 ID'}</label>}
        <button type="button" className="api-icon" aria-label={'上移' + label} disabled={disabled || !index}
          onClick={() => move(index, index - 1)}><ArrowUp size={14} /></button>
        <button type="button" className="api-icon" aria-label={'下移' + label} disabled={disabled || index === sources.length - 1}
          onClick={() => move(index, index + 1)}><ArrowDown size={14} /></button>
        <button type="button" className="api-icon" aria-label={'移除' + label} disabled={disabled}
          onClick={() => change(sources.filter((_, i) => index !== i))}><X size={14} /></button>
        {local ? <>
          <LocalImage file={source.file} />
          {!pending && source.receipt && <input aria-label={label + ' 文件 ID'} value={source.receipt.file_id} readOnly />}
        </> : <input id={'debug-image-' + index} type={url ? 'url' : 'text'} autoComplete="off" spellCheck={false} disabled={disabled}
          placeholder={url ? 'https://example.com/image.png' : '上传返回的 file_id'}
          value={url ? source.url : source.file_id} onChange={event => {
            const value = event.target.value
            change(sources.map((row, i) => index === i ? url ? { type: 'image', url: value } : { type: 'image', file_id: value } : row))
          }} />}
      </div>
    })}
    <input ref={input} type="file" multiple hidden accept={imageFormats.join(',')} disabled={full}
      onChange={event => {
        const files = Array.from(event.target.files ?? [])
        event.target.value = ''
        if (!files.length) return
        const next = [...sources, ...files.map(file => ({ type: 'image' as const, file }))]
        const error = debugImageError(next)
        if (error) return onError(error)
        change(next)
      }} />
    <div className="api-image-actions">
      <button type="button" className="api-text-button" disabled={full} onClick={() => input.current?.click()}>
        <ImagePlus size={15} />选择图片
      </button>
      <button type="button" className="api-text-button" disabled={full} onClick={() => change([...sources, { type: 'image', url: '' }])}>
        <Link2 size={15} />添加链接
      </button>
      <button type="button" className="api-text-button" disabled={full} onClick={() => change([...sources, { type: 'image', file_id: '' }])}>
        <Plus size={15} />填写 ID
      </button>
    </div>
    {sources.some(item => 'file' in item && item.receipt?.submitted) &&
      <small>重试时沿用已发送图片的 ID。如服务端提示图片过期，或需要新建会话，请移除后重新选择。</small>}
    <small>{imageHint}本地图片仅在发起调用时使用所选 API Key 上传。</small>
  </div>
}
