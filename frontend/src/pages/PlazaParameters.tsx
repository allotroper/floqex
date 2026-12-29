import { useLayoutEffect, useState } from 'react'
import { FileText, X } from 'lucide-react'
import ChatAttachments, { useAttachmentDraft } from '@/components/ChatAttachments'
import { attachmentCountLimit, fileHint, imageHint, isImageFile } from '@/api/chatAttachments'
import type { WorkflowNodeInput } from '@/api/workflow'
import PlazaDialog from './PlazaDialog'

export type StartInputField = { name: string; type: string; value: string; required: boolean }
type AttachmentDraft = ReturnType<typeof useAttachmentDraft>

export default function PlazaParameters({ workspace, app, fields, fileFields, attachments, unavailable, acceptsFiles, onConfirm, onDismiss }: {
  workspace: string
  app: string
  fields: StartInputField[]
  fileFields: WorkflowNodeInput[]
  attachments: Pick<AttachmentDraft, 'rows' | 'fileLimits' | 'replaceRows'>
  unavailable: (type: 'image' | 'file', field: string) => string
  acceptsFiles: boolean
  onConfirm: (fields: StartInputField[]) => void
  onDismiss: () => void
}) {
  const [values, setValues] = useState(fields)
  const staged = useAttachmentDraft(workspace, app, 'plaza', true, true, attachments.fileLimits)
  const replaceStaged = staged.replaceRows
  useLayoutEffect(() => replaceStaged(attachments.rows), [attachments.rows, replaceStaged])
  const unmatched = staged.rows.filter(row => row.orphaned || !fileFields.some(field => field.name === row.field))
  const showAttachments = fileFields.length > 0

  return <PlazaDialog label="对话参数" className="plaza-params" onDismiss={onDismiss}>
    <form onSubmit={event => {
      event.preventDefault()
      if (staged.blocked) return
      if (showAttachments) attachments.replaceRows(staged.rows)
      onConfirm(values)
    }}>
      <header>
        <h2>对话参数</h2>
        <button type="button" className="plaza-icon-btn" aria-label="关闭" onClick={onDismiss}><X size={18} aria-hidden /></button>
      </header>
      <div className="plaza-fields">
        {values.length > 0 && <section aria-label="会话参数">
          <h3>会话参数</h3>
          <p>以下参数随当前对话的每条消息发送。</p>
          <div className="plaza-parameter-grid">
            {values.map((field, index) => <div key={field.name} className="plaza-value-field">
              <label htmlFor={`plaza-field-${index}`} className="plaza-parameter-label">
                <span>{field.name}</span><small>{field.type}</small>{field.required && <small>必填</small>}
              </label>
              <input id={`plaza-field-${index}`} type="text" value={field.value} placeholder={`输入 ${field.name}`}
                aria-required={field.required} onChange={event => {
                  const value = event.target.value
                  setValues(current => current.map((item, i) => i === index ? { ...item, value } : item))
                }} />
            </div>)}
          </div>
        </section>}
        {showAttachments && <section aria-label="本条消息附件">
          <h3>本条消息附件</h3>
          <p>按字段选择附件，发送消息时上传。</p>
          <ChatAttachments draft={staged} disabled={false} rows={[]} previewOnly />
          <div className="plaza-parameter-grid">
            {fileFields.map(field => {
              const imageReason = unavailable('image', field.name)
              const fileReason = unavailable('file', field.name)
              const images = !imageReason
              const files = !fileReason
              const single = field.type === 'file'
              const enabled = images || files
              const rows = staged.rows.filter(row => !row.orphaned && row.field === field.name)
              const onFiles = (picked: File[]) => {
                if (staged.checking || !enabled) return
                for (const file of picked) {
                  const reason = isImageFile(file) ? imageReason : fileReason
                  if (reason) return staged.reportError(reason)
                }
                void staged.append(picked, field.name, single)
              }
              return <div key={field.name} className="plaza-file-field" role="group" aria-label={field.name}
                {...staged.dropZone(staged.checking || !enabled, onFiles)}>
                <div className="plaza-parameter-label"><FileText size={16} aria-hidden />
                  <span>{field.name}</span><small>{single ? '单文件' : '文件列表'}</small>
                </div>
                <ChatAttachments draft={staged} disabled={staged.checking} rows={rows} single={single}
                  canAdd={enabled} images={images} files={files} onFiles={onFiles} showStatus={false}
                  pickerLabel={`选择 ${field.name} 的附件`} />
                {!enabled && <small className="plaza-file-hint">{fileReason}</small>}
                {rows.some(row => unavailable(isImageFile(row.file) ? 'image' : 'file', field.name)) &&
                  <small className="plaza-file-hint">请移除该字段中已不支持的附件。</small>}
              </div>
            })}
            {unmatched.length > 0 && <div className="plaza-file-field">
              <div className="plaza-parameter-label">已失效的附件参数</div>
              <ChatAttachments draft={staged} disabled={staged.checking} rows={unmatched} previewOnly showFields showStatus={false} />
            </div>}
          </div>
        </section>}
      </div>
      <footer>
        {fileFields.length > 0 && <small className="plaza-file-hint" title={acceptsFiles ? fileHint(staged.fileLimits) : imageHint(staged.fileLimits)}>
          本条消息附件 {staged.rows.length} / {attachmentCountLimit(staged.fileLimits, acceptsFiles)}
        </small>}
        <button type="button" className="btn btn-secondary" onClick={onDismiss}>取消</button>
        <button type="submit" className="btn btn-primary" disabled={staged.blocked}>确定</button>
      </footer>
    </form>
  </PlazaDialog>
}
