import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { BookOpen, Bot, FilePlus2, FileText, Info, MessagesSquare, Workflow, X } from 'lucide-react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import ResourceList from '@/components/ResourceList'
import { workspaceApi } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'

const workflowTemplates = [
  {
    id: '', title: '空白工作流', Icon: FilePlus2,
    description: '从开始节点自由搭建',
    hint: '创建后可在画布中添加节点和连线。',
  },
  {
    id: 'knowledge_qa', title: '知识库问答', Icon: BookOpen,
    description: '根据检索结果生成回答',
    hint: '运行前，请选择知识库和语言模型。',
  },
  {
    id: 'full_conversation', title: '完整对话', Icon: MessagesSquare,
    description: '记住上文，按意图查库',
    hint: '为「意图识别」「生成回复」「记忆添加」选择语言模型，绑定知识库，并在「记忆管理」配置向量模型。',
  },
  {
    id: 'summary', title: '文本摘要', Icon: FileText,
    description: '概括原文并提取要点',
    hint: '运行前，请在 LLM 节点选择语言模型。',
  },
] as const

async function loadApps(workspaceId: string, page: number) {
  const { data } = await workspaceApi.getApps(workspaceId, page, 15)
  return {
    pager: data.data?.pager,
    items: (data.data?.apps ?? []).map((app) => ({
      id: app.id,
      to: `/workspaces/${workspaceId}/apps/${app.id}/workflow`,
      name: app.name || '未命名智能体',
      detail: app.mode === 'harness' ? 'Harness' : '工作流',
      creator: app.creator_name?.trim(),
      date: app.updated_at ?? app.updatedAt,
    })),
  }
}

export default function Apps() {
  const { currentId } = useWorkspace()
  const location = useLocation()
  const navigate = useNavigate()
  const [showCreateModal, setShowCreateModal] = useState(false)

  useEffect(() => {
    if (!location.state?.openCreate) return
    setShowCreateModal(Boolean(currentId))
    const state = { ...location.state }
    delete state.openCreate
    navigate(location.pathname + location.search + location.hash, { replace: true, state })
  }, [location, navigate, currentId])

  return (
    <>
      <ResourceList kind="apps" loadPage={loadApps} onCreate={() => setShowCreateModal(true)} />
      {showCreateModal && currentId && (
        <CreateAgentDialog key={currentId} workspaceId={currentId} onClose={() => setShowCreateModal(false)} />
      )}
    </>
  )
}

function CreateAgentDialog({ workspaceId, onClose }: { workspaceId: string; onClose: () => void }) {
  const navigate = useNavigate()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  const submitting = useRef(false)
  const [name, setName] = useState('')
  const [template, setTemplate] = useState<(typeof workflowTemplates)[number]>(workflowTemplates[0])
  const defaultName = template.id ? template.title : '未命名工作流智能体'
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState('')

  useLayoutEffect(() => {
    const dialog = dialogRef.current!
    dialog.showModal()
    nameRef.current?.focus()
    return () => dialog.close()
  }, [])

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (submitting.current) return
    submitting.current = true
    setCreating(true)
    setError('')
    try {
      const { data } = await workspaceApi.createApp(workspaceId, {
        name: name.trim() || defaultName,
        mode: 'workflow',
        workflow_template: template.id || undefined,
      })
      if (!dialogRef.current?.open) return
      if (!data.data?.id) throw new Error('创建智能体失败')
      navigate(`/workspaces/${workspaceId}/apps/${data.data.id}/workflow`)
    } catch (err) {
      submitting.current = false
      setError(getApiErrorMessage(err, '创建智能体失败'))
      setCreating(false)
    }
  }

  return (
    <dialog
      className="modal modal--type-select resource-dialog"
      aria-labelledby="create-agent-title"
      ref={dialogRef}
      onCancel={(event) => {
        event.preventDefault()
        if (!creating) onClose()
      }}
      onClick={(event) => {
        if (!creating && event.target === event.currentTarget) onClose()
      }}
    >
      <form onSubmit={handleSubmit}>
        <h2 id="create-agent-title">创建智能体</h2>
        <div className="agent-type-grid" role="radiogroup" aria-label="智能体类型">
          <label className="agent-type-card agent-type-card--selected">
            <input type="radio" name="mode" value="workflow" defaultChecked disabled={creating} />
            <span className="agent-type-card__icon"><Workflow size={22} aria-hidden /></span>
            <span className="agent-type-card__body">
              <span className="agent-type-card__title">工作流</span>
              <span className="agent-type-card__subtitle">按预设步骤执行任务</span>
            </span>
          </label>
          <label className="agent-type-card agent-type-card--disabled">
            <input type="radio" name="mode" value="harness" disabled />
            <span className="agent-type-card__icon"><Bot size={22} aria-hidden /></span>
            <span className="agent-type-card__body">
              <span className="agent-type-card__title">Harness（开发中）</span>
              <span className="agent-type-card__subtitle">自主规划并调整执行步骤</span>
            </span>
          </label>
        </div>
        <div className="agent-create-form">
          <label className="agent-create-form__label" htmlFor="agent-create-name">智能体名称</label>
          <input
            id="agent-create-name"
            type="text"
            className="agent-create-form__input"
            placeholder={defaultName}
            value={name}
            onChange={(event) => setName(event.target.value)}
            ref={nameRef}
            disabled={creating}
          />
        </div>
        <fieldset className="agent-templates" disabled={creating}>
          <legend className="agent-create-form__label">工作流模板</legend>
          <div className="agent-templates__grid">
            {workflowTemplates.map((item) => (
              <label key={item.id} className="agent-template">
                <item.Icon size={18} aria-hidden />
                <span className="agent-template__title">{item.title}</span>
                <input
                  type="radio"
                  name="workflow-template"
                  value={item.id}
                  checked={template.id === item.id}
                  onChange={() => setTemplate(item)}
                />
                <span className="agent-template__description">{item.description}</span>
              </label>
            ))}
          </div>
          <div className="agent-templates__hint" aria-live="polite">
            <Info size={14} aria-hidden />{template.hint}
          </div>
        </fieldset>
        {error && <div className="error-msg agent-create-error" role="alert">{error}</div>}
        <div className="modal-actions agent-create-actions">
          <button type="submit" className="btn btn-primary" disabled={creating}>
            {creating ? '创建中…' : '创建'}
          </button>
        </div>
        <button type="button" className="modal-close" aria-label="关闭" disabled={creating} onClick={onClose}>
          <X size={18} aria-hidden />
        </button>
      </form>
    </dialog>
  )
}
