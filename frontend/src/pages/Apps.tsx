import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Bot, Workflow, X } from 'lucide-react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import ResourceList from '@/components/ResourceList'
import { workspaceApi } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'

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
        <CreateAgentDialog workspaceId={currentId} onClose={() => setShowCreateModal(false)} />
      )}
    </>
  )
}

function CreateAgentDialog({ workspaceId, onClose }: { workspaceId: string; onClose: () => void }) {
  const navigate = useNavigate()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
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
    if (creating) return
    setCreating(true)
    setError('')
    try {
      const { data } = await workspaceApi.createApp(workspaceId, {
        name: name.trim() || '未命名工作流智能体',
        mode: 'workflow',
      })
      if (!data.data?.id) throw new Error('创建智能体失败')
      navigate(`/workspaces/${workspaceId}/apps/${data.data.id}/workflow`)
    } catch (err) {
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
            placeholder="未命名工作流智能体"
            value={name}
            onChange={(event) => setName(event.target.value)}
            ref={nameRef}
            disabled={creating}
          />
        </div>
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
