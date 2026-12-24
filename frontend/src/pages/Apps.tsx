import { useCallback, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { BookOpen, Bot, ClipboardCheck, FilePenLine, FilePlus2, FileText, Info, MessagesSquare, NotebookPen, Workflow, X } from 'lucide-react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import ResourceList from '@/components/ResourceList'
import { useResourceFilters } from '@/components/useResourceFilters'
import { workspaceApi, type AgentMode, type AppListOptions } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { agentModeLabel } from '@/utils/agentModeLabels'

const agentTypes = [
  { mode: 'harness', Icon: Bot, description: '自主规划任务、调用工具，支持多角色协作。' },
  { mode: 'workflow', Icon: Workflow, description: '通过可视化编排，按照预设步骤执行任务。' },
] as const

const filters = agentTypes.map(({ mode, Icon }) => ({
  value: mode, Icon, label: agentModeLabel(mode),
  empty: mode === 'harness' ? '还没有 Agent' : '还没有工作流智能体',
  hint: '可以创建一个，或切换分类查看其他智能体。',
}))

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

const harnessTemplates = [
  {
    id: '', title: '空白团队', Icon: FilePlus2,
    description: '从一个主智能体开始',
    hint: '创建后可添加角色、选择模型并设置委派关系。',
  },
  {
    id: 'meeting_notes', title: '会议纪要', Icon: NotebookPen,
    description: '梳理会议决定与待办',
    hint: '记录员提炼要点，行动项整理员列出待办。创建后请为主智能体选择模型。',
  },
  {
    id: 'proposal_review', title: '方案评审', Icon: ClipboardCheck,
    description: '评估可行性与风险',
    hint: '方案评审员和风险分析员分别审阅方案。创建后请为主智能体选择模型。',
  },
  {
    id: 'copywriting', title: '文案创作', Icon: FilePenLine,
    description: '撰写初稿并校对润色',
    hint: '撰稿人起草文案，审校员核对事实和措辞。创建后请为主智能体选择模型。',
  },
] as const

function AgentIcon({ mode, inDialog = false }: { mode: AgentMode; inDialog?: boolean }) {
  const Icon = mode === 'harness' ? Bot : Workflow
  return (
    <span className={inDialog ? 'agent-type-card__icon' : 'resource-icon'} data-agent-mode={mode}>
      <Icon size={inDialog ? 22 : 23} strokeWidth={1.8} aria-hidden />
    </span>
  )
}

async function loadApps(workspaceId: string, page: number, options: AppListOptions) {
  const { data } = await workspaceApi.getApps(workspaceId, page, 15, options)
  const byCreation = options.sort === 'created_at'
  return {
    pager: data.data?.pager,
    items: (data.data?.apps ?? []).map((app) => {
      const mode = app.mode === 'harness' ? 'harness' : 'workflow'
      return {
        id: app.id,
        to: `/workspaces/${workspaceId}/apps/${app.id}/${mode}`,
        name: app.name || '未命名智能体',
        detail: agentModeLabel(mode),
        status: typeof app.published === 'boolean' ? {
          active: app.published,
          label: app.published ? '已发布' : '未发布',
        } : undefined,
        icon: <AgentIcon mode={mode} />,
        creator: app.creator_name?.trim(),
        date: byCreation ? app.created_at : app.updated_at ?? app.updatedAt,
        dateLabel: byCreation ? '创建' : '更新',
      }
    }),
  }
}

export default function Apps() {
  const { currentId } = useWorkspace()
  const location = useLocation()
  const navigate = useNavigate()
  const { value: mode, sort, q, listProps } = useResourceFilters('智能体', 'mode', filters)
  const loadPage = useCallback(
    (id: string, page: number, signal: AbortSignal) => loadApps(id, page, { mode, sort, q, signal }),
    [mode, sort, q],
  )
  const [createMode, setCreateMode] = useState<AgentMode | null>(null)

  useEffect(() => {
    if (!location.state?.openCreate) return
    if (currentId) setCreateMode(location.state.openCreate === 'harness' ? 'harness' : 'workflow')
    const state = { ...location.state }
    delete state.openCreate
    navigate(location.pathname + location.search + location.hash, { replace: true, state })
  }, [location, navigate, currentId])

  return (
    <>
      <ResourceList
        kind="apps"
        loadPage={loadPage}
        onCreate={() => setCreateMode(mode ?? 'workflow')}
        {...listProps}
      />
      {createMode && currentId && (
        <CreateAgentDialog key={currentId} workspaceId={currentId} initialMode={createMode}
          onClose={() => setCreateMode(null)} />
      )}
    </>
  )
}

function CreateAgentDialog({ workspaceId, initialMode, onClose }: { workspaceId: string; initialMode: AgentMode; onClose: () => void }) {
  const navigate = useNavigate()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  const submitting = useRef(false)
  const [name, setName] = useState('')
  const [mode, setMode] = useState(initialMode)
  const [selected, setSelected] = useState({ workflow: '', harness: '' })
  const harness = mode === 'harness'
  const workflowTemplate = workflowTemplates.find(item => item.id === selected.workflow) ?? workflowTemplates[0]
  const harnessTemplate = harnessTemplates.find(item => item.id === selected.harness) ?? harnessTemplates[0]
  const template = harness ? harnessTemplate : workflowTemplate
  const defaultName = template.id ? template.title : harness ? '未命名 Agent' : '未命名工作流智能体'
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
        ...(harness
          ? { mode: 'harness', harness_template: harnessTemplate.id || undefined }
          : { mode: 'workflow', workflow_template: workflowTemplate.id || undefined }),
      })
      if (!dialogRef.current?.open) return
      if (!data.data?.id) throw new Error('创建智能体失败')
      navigate(`/workspaces/${workspaceId}/apps/${data.data.id}/${mode}`)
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
      <form onSubmit={handleSubmit} onChange={() => setError('')}>
        <h2 id="create-agent-title">创建智能体</h2>
        <div className="agent-type-grid" role="radiogroup" aria-label="智能体类型">
          {agentTypes.map(({ mode: value, description }) => (
            <label key={value} className={`agent-type-card${mode === value ? ' agent-type-card--selected' : ''}`}>
              <input type="radio" name="mode" value={value} checked={mode === value} onChange={() => setMode(value)} disabled={creating} />
              <AgentIcon mode={value} inDialog />
              <span className="agent-type-card__body">
                <span className="agent-type-card__title">{agentModeLabel(value)}</span>
                <span className="agent-type-card__subtitle">{description}</span>
              </span>
            </label>
          ))}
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
          <legend className="agent-create-form__label">{harness ? 'Agent 模板' : '工作流模板'}</legend>
          <div className="agent-templates__grid">
            {(harness ? harnessTemplates : workflowTemplates).map((item) => (
              <label key={item.id} className="agent-template">
                <item.Icon size={18} aria-hidden />
                <span className="agent-template__title">{item.title}</span>
                <input
                  type="radio"
                  name={`${mode}-template`}
                  value={item.id}
                  checked={template.id === item.id}
                  onChange={() => setSelected({ ...selected, [mode]: item.id })}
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
