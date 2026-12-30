import { useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { FileText, Images, X } from 'lucide-react'
import ResourceTypePicker from '@/components/ResourceTypePicker'

const datasetTypes = [
  { value: 'document', title: '文档知识库', Icon: FileText, description: '从文档、PDF 或扫描件中查找相关文字。' },
  { value: 'image', title: '图片知识库', Icon: Images, tone: 'teal', description: '用文字描述或参考图片查找相似画面。' },
] as const

export type DatasetType = typeof datasetTypes[number]['value']

export default function DatasetTypeDialog({ onClose, onSelect }: {
  onClose: () => void
  onSelect: (type: DatasetType) => void
}) {
  const [selectedType, setSelectedType] = useState<DatasetType>('document')
  const dialog = useRef<HTMLDialogElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const label = useId()

  useLayoutEffect(() => {
    const element = dialog.current
    const trigger = document.activeElement
    element?.showModal()
    heading.current?.focus({ preventScroll: true })
    return () => {
      element?.close()
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus()
    }
  }, [])

  return createPortal(
    <dialog ref={dialog} className="modal modal--type-select resource-dialog"
      aria-labelledby={label}
      onCancel={event => {
        event.preventDefault()
        onClose()
      }}
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
      onKeyDown={event => event.stopPropagation()}>
      <form onSubmit={event => { event.preventDefault(); onSelect(selectedType) }}>
        <h2 id={label} ref={heading} tabIndex={-1}>创建知识库</h2>
        <ResourceTypePicker label="知识库类型" options={datasetTypes} value={selectedType} onChange={setSelectedType} />
        <div className="modal-actions resource-create-actions">
          <button type="submit" className="btn btn-primary">创建</button>
        </div>
        <button type="button" className="modal-close" aria-label="关闭创建知识库" onClick={onClose}>
          <X size={18} aria-hidden />
        </button>
      </form>
    </dialog>,
    document.body,
  )
}
