import { useEffect, useRef } from 'react'
import { ArrowDown, ArrowUp, FilePlus, ImagePlus, Link2, Plus, X } from 'lucide-react'
import { attachmentCountLimit, attachmentName, defaultFileLimits, fileHint, imageFormats, imageHint, isImageFile, maxImageAttachments, type FileLimits } from '@/api/chatAttachments'
import Select from '@/components/Select'
import { isWorkflowFileField, type WorkflowInputField } from '@/api/apiManagement'
import { debugAttachmentError, needsDebugUpload, type DebugAttachmentDraft } from '@/api/apiDebug'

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

export default function DebugImages({ sources = [], disabled, unavailableReason, acceptsImages = true, acceptsFiles = false, fileLimits, inputFields, uploading, change, onError }: {
  sources?: DebugAttachmentDraft[]
  disabled: boolean
  unavailableReason?: string
  acceptsImages?: boolean
  acceptsFiles?: boolean
  fileLimits?: FileLimits
  inputFields?: WorkflowInputField[]
  uploading?: number
  change: (sources: DebugAttachmentDraft[]) => void
  onError: (message: string) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const limits = fileLimits ?? (acceptsFiles ? defaultFileLimits : undefined)
  const full = disabled || !!unavailableReason || sources.length >= attachmentCountLimit(limits)
  const imagesFull = full || sources.filter(source => source.type === 'image').length >= maxImageAttachments
  const pickerDisabled = acceptsFiles ? full : imagesFull
  const fields = inputFields?.filter(isWorkflowFileField) ?? []
  function supports(field: WorkflowInputField, type: DebugAttachmentDraft['type']) {
    return (type === 'image' ? field.accepts_images : field.accepts_files) === true
  }
  function withTarget(source: DebugAttachmentDraft): DebugAttachmentDraft {
    const targets = fields.filter(field => supports(field, source.type))
    return targets.length === 1 ? { ...source, field: targets[0].name } : source
  }
  function move(from: number, to: number) {
    const next = [...sources]
    next.splice(to, 0, ...next.splice(from, 1))
    change(next)
  }

  return <div className="api-input api-images">
    <strong>{acceptsFiles ? '附件' : '图片'} <code>attachments</code></strong>
    {!unavailableReason && sources.map((source, index) => {
      const url = 'url' in source
      const local = 'file' in source
      const pending = needsDebugUpload(source)
      const label = (source.type === 'image' ? '图片 ' : '文件 ') + (index + 1)
      const targets = fields.filter(field => supports(field, source.type))
      return <div key={index} className="api-image-row">
        {local
          ? <strong>{label} · {uploading === index ? '准备中…' : !pending ? '可提交' : source.receipt ? '已过期，待补传' : '待发送'}</strong>
          : <label htmlFor={'debug-image-' + index}>{label} · {url ? 'HTTPS 地址' : '文件 ID'}</label>}
        <button type="button" className="api-icon" aria-label={'上移' + label} disabled={disabled || !index}
          onClick={() => move(index, index - 1)}><ArrowUp size={14} /></button>
        <button type="button" className="api-icon" aria-label={'下移' + label} disabled={disabled || index === sources.length - 1}
          onClick={() => move(index, index + 1)}><ArrowDown size={14} /></button>
        <button type="button" className="api-icon" aria-label={'移除' + label} disabled={disabled}
          onClick={() => change(sources.filter((_, i) => index !== i))}><X size={14} /></button>
        {local ? <>
          {source.type === 'image' ? <LocalImage file={source.file} /> :
            <div className="api-image-preview"><span title={attachmentName(source.file.name)}>{attachmentName(source.file.name)}</span>
              <small>{Math.ceil(source.file.size / 1024)} KiB</small></div>}
          {!pending && source.receipt && <input aria-label={label + ' 文件 ID'} value={source.receipt.file_id} readOnly />}
        </> : <input id={'debug-image-' + index} type={url ? 'url' : 'text'} autoComplete="off" spellCheck={false} disabled={disabled}
          placeholder={url ? 'https://example.com/image.png' : '上传返回的 file_id'}
          value={url ? source.url : source.file_id} onChange={event => {
            const value = event.target.value
            change(sources.map((row, i) => index === i ? { ...source, ...(url ? { url: value } : { file_id: value }) } : row))
          }} />}
        {!!fields.length && <Select className="api-attachment-target" aria-label={label + '的文件参数'}
          value={source.field ?? (fields.length === 1 ? fields[0].name : '')} placeholder="选择开始节点文件参数"
          disabled={disabled} options={targets.map(field => ({
            value: field.name, label: field.name + (field.type === 'file' ? ' · 单文件' : ' · 文件列表'),
          }))} onChange={field => change(sources.map((row, i) => index === i ? { ...row, field } : row))} />}
      </div>
    })}
    <input ref={input} type="file" multiple hidden accept={acceptsFiles ? undefined : imageFormats.join(',')} disabled={pickerDisabled}
      onChange={event => {
        const files = Array.from(event.target.files ?? [])
        event.target.value = ''
        if (!files.length) return
        if (files.some(isImageFile) && !acceptsImages) return onError('此发布版本不支持图片输入。')
        if (files.some(file => !isImageFile(file)) && !acceptsFiles) return onError('此发布版本不支持文件输入。')
        const next = [...sources, ...files.map(file => withTarget({ type: isImageFile(file) ? 'image' : 'file', file }))]
        const error = debugAttachmentError(next, limits)
        if (error) return onError(error)
        change(next)
      }} />
    <div className="api-image-actions">
      <button type="button" className="api-text-button" disabled={pickerDisabled} onClick={() => input.current?.click()}>
        {acceptsFiles ? <><FilePlus size={15} />选择文件</> : <><ImagePlus size={15} />选择图片</>}
      </button>
      {acceptsImages && <>
        <button type="button" className="api-text-button" disabled={imagesFull} onClick={() => change([...sources, withTarget({ type: 'image', url: '' })])}>
          <Link2 size={15} />添加图片链接
        </button>
        <button type="button" className="api-text-button" disabled={imagesFull} onClick={() => change([...sources, withTarget({ type: 'image', file_id: '' })])}>
          <Plus size={15} />{acceptsFiles ? '填写图片 ID' : '填写 ID'}
        </button>
      </>}
      {acceptsFiles && <button type="button" className="api-text-button" disabled={full} onClick={() => change([...sources, withTarget({ type: 'file', file_id: '' })])}>
        <Plus size={15} />填写文件 ID
      </button>}
    </div>
    {!unavailableReason && sources.some(item => 'file' in item && item.receipt?.submitted) &&
      <small>重试时沿用已发送附件的 ID。如服务端提示附件过期，或需要新建会话，请移除后重新选择。</small>}
    {unavailableReason ? <small role="status">{unavailableReason}</small> :
      <small>{acceptsFiles ? fileHint(limits) : imageHint(limits)}本地附件仅在发起调用时使用所选 API Key 准备。</small>}
  </div>
}
