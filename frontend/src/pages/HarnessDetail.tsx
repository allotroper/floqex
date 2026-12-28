import { useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, Bot, ChevronRight, GitFork, MessageCircle, Network, Play, Plus, RefreshCw, Save, SlidersHorizontal, Trash2, Users, X } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { acceptsFiles, forwardsFiles, receivesFiles, harnessApi, harnessFailure, type HarnessDraft, type Role, type WorkflowSpec } from '@/api/harness'
import { workspaceApi, type Provider, type ReleasedApp } from '@/api/workspace'
import { showToast } from '@/utils/toast'
import { isImageFile } from '@/api/chatAttachments'
import ChatAttachments, { AttachmentHistory, useDebugAttachmentAccess, useAttachmentDraft } from '@/components/ChatAttachments'
import Checkbox from '@/components/Checkbox'
import ConfirmDialog from '@/components/ConfirmDialog'
import { sameResponseMode } from '@/api/apiManagement'
import PublishMenu from '@/components/PublishMenu'
import ApiResponseMode from '@/components/ApiResponseMode'
import Select from '@/components/Select'
import RoleSettings, { invalidField, sameSettings, type RolePanel } from './harness/RoleSettings'
import { bindingIssue, useMcpCatalog } from './harness/McpBindings'
import NodeFields, { nodeIDs } from './harness/NodeFields'
import RoleGraph from './harness/RoleGraph'
import NodeID from './harness/NodeID'
import { cleanLayout } from './harness/boardActions'
import { nodeRemoval } from './harness/nodeRemoval'
import { bindingKey, disconnectedNodes, roleKey, type Point } from './harness/graphLayout'
import WorkflowPicker from './harness/WorkflowPicker'
import WorkflowNodeInspector, { type NodeEdit } from './harness/WorkflowNodeInspector'
import RunProgress from './harness/RunProgress'
import { publicText } from './harness/runStream'
import TaskPolicy from './harness/TaskPolicy'
import { useHarnessRun } from './harness/useHarnessRun'
import ManualPicker, { useManualWorkflow } from './harness/ManualWorkflow'
import { useWorkflows } from './harness/WorkflowForm'
import { draftAcceptsFiles, draftAcceptsImages, brokenReference, clearRoleBindings, manualMenu, newBinding, sameWorkflowBindings, withoutShared } from './harness/workflowBindings'
import './harness/editor.css'

const limits = [
  ['max_steps', '总步数', 64],
  ['max_depth', '委派深度', 8],
  ['max_children', '最多子任务数', 16],
] as const

const researcher = { name: '调研员', prompt: '核对任务提供的资料，逐项列出关键事实、依据和还需要确认的信息。' }

function validate(draft: HarnessDraft, runnable: boolean) {
  if (runnable) {
    const missing = disconnectedNodes(draft)
    if (missing.length) {
      const names = missing.slice(0, 4).map(n => '「' + n.name + '」').join('、')
      return names + (missing.length > 4 ? '等 ' + missing.length + ' 个节点' : '') + '尚未连通，请完成连线后再调试或发布'
    }
  }
  const roles = [draft.root_role, ...draft.roles]
  for (const [key, label, upper] of limits) {
    const n = draft.limits[key]
    if (!Number.isInteger(n) || n < 1 || n > upper) return `${label}需为 1 到 ${upper} 的整数`
  }
  const depth = new Map<string, number>([['root', 0]])
  for (const role of roles) {
    if (draft.delegations.filter(e => e.from === role.id).length > draft.limits.max_children)
      return `「${role.name}」的委派数量超过上限`
  }
  // Propagate the longest path, including roles shared by multiple parents.
  for (let i = 0; i < roles.length; i++) {
    for (const { from, to } of draft.delegations) {
      const d = depth.get(from)
      if (d === undefined) continue
      if (d + 1 > draft.limits.max_depth) return '委派关系存在循环或超出深度上限'
      depth.set(to, Math.max(d + 1, depth.get(to) ?? 0))
    }
  }
  return ''
}

export default function HarnessDetail() {
  const { workspaceId = '', appId = '' } = useParams()
  const { user } = useAuth()
  const { currentId, setCurrent, workspaces } = useWorkspace()
  const allowed = workspaces.some(w => w.id === workspaceId)
  useEffect(() => {
    if (allowed && currentId !== workspaceId) setCurrent(workspaceId, { redirectTo: false })
  }, [allowed, workspaceId, currentId, setCurrent])
  if (!allowed || !user || currentId !== workspaceId) {
    return <div className="he-state">{allowed ? '切换工作空间…' : '无法访问此工作空间'}<Link to="/apps">返回智能体</Link></div>
  }
  return <Editor key={`${user.id}:${workspaceId}:${appId}`} workspace={workspaceId} app={appId} />
}

type Confirmation = Pick<ComponentProps<typeof ConfirmDialog>, 'title' | 'description' | 'confirmText' | 'onConfirm'>

function Editor({ workspace, app }: { workspace: string; app: string }) {
  const navigate = useNavigate()
  const [draft, setDraft] = useState<HarnessDraft>()
  const [name, setName] = useState('')
  const [providers, setProviders] = useState<Provider[]>([])
  const [targets, setTargets] = useState<ReleasedApp[]>([])
  const [targetsFailed, setTargetsFailed] = useState(false)
  const [selected, setSelected] = useState('root')
  const [rolePanels, setRolePanels] = useState(new Map<string, RolePanel>())
  const [confirmation, setConfirmation] = useState<Confirmation>()
  const [dirty, setDirty] = useState(false)
  const [pending, setPending] = useState('')
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [showPlazaLink, setShowPlazaLink] = useState(false)
  const [query, setQuery] = useState('')
  const attachmentAccess = useDebugAttachmentAccess(workspace)
  const attachments = useAttachmentDraft(workspace, app, 'debug', attachmentAccess.enabled, true, attachmentAccess.fileLimits)
  const roles = draft ? [draft.root_role, ...draft.roles] : []
  const hasTools = roles.some(r => r.mcp_bindings?.length)
  const mcp = useMcpCatalog(workspace, hasTools || !!rolePanels.get(selected)?.expanded?.tools, reload)
  const catalog = useWorkflows(workspace, app, 'catalog', true, reload)
  const manual = useManualWorkflow(manualMenu(draft?.workflows, catalog.items))
  const resetManual = manual.reset
  const task = useHarnessRun(workspace, app, 'debug')
  const [picker, setPicker] = useState<{ point?: Point }>()
  const [nodeEdit, setNodeEdit] = useState<NodeEdit>()
  const [nodeDirty, setNodeDirty] = useState(false)
  const [panel, setPanel] = useState<'node' | 'path' | 'role' | 'graph' | 'limits' | 'debug'>(task.active ? 'debug' : 'role')
  const inspector = useRef<HTMLElement>(null)
  const followDebug = useRef(true)
  useLayoutEffect(() => {
    followDebug.current = true
  }, [panel, task.run?.run_id])
  useLayoutEffect(() => {
    const el = inspector.current
    if (panel === 'debug' && task.run && el && followDebug.current) el.scrollTop = el.scrollHeight
  }, [panel, task.run])
  useLayoutEffect(() => {
    if (panel !== 'debug' && inspector.current) inspector.current.scrollTop = 0
  }, [panel, selected, nodeEdit])

  const mounted = useRef(false)
  const applying = useRef(false)
  const api = harnessApi(workspace, app)

  useEffect(() => {
    let ignore = false
    workspaceApi.getReleasedApps(workspace).then(({ data }) => {
      if (ignore) return
      setTargets((data.data.apps ?? []).filter(row => row.workspace_id === workspace && row.app_id !== app &&
        (row.execution_mode ?? row.mode) === 'harness'))
      setTargetsFailed(false)
    }).catch(() => {
      if (ignore) return
      setTargets([])
      setTargetsFailed(true)
    })
    return () => { ignore = true }
  }, [workspace, app, reload])

  useEffect(() => {
    let ignore = false
    mounted.current = true
    setPending('加载')
    setError('')
    Promise.all([
      workspaceApi.getApp(workspace, app),
      harnessApi(workspace, app).draft(),
      workspaceApi.getProviders(workspace, { model_type: 'llm' }),
    ]).then(([meta, config, models]) => {
      if (ignore) return
      if (meta.data.data?.mode !== 'harness' || !config.data.data?.root_role) throw new Error('无法读取 Agent 草稿')
      resetManual()
      setName(meta.data.data.name)
      setDraft(config.data.data)
      setRolePanels(new Map())
      setProviders(models.data.data ?? [])
      setSelected('root')
      setNodeEdit(undefined)
      setPicker(undefined)
      setNodeDirty(false)
      setPanel(prev => prev === 'node' ? 'graph' : prev)
      setConfirmation(undefined)
      setDirty(false)
      setShowPlazaLink(false)
    }).catch(err => {
      if (ignore) return
      if ([401, 403, 404].includes(harnessFailure(err))) {
        setDraft(undefined)
        setDirty(false)
      }
      setError(getApiErrorMessage(err, '加载草稿失败'))
    }).finally(() => { if (!ignore) setPending('') })
    return () => { ignore = true; mounted.current = false }
  }, [workspace, app, reload, resetManual])

  useEffect(() => {
    if (!dirty && !nodeDirty) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = '' }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty, nodeDirty])

  if (task.denied) return <div className="he-state" role="alert">{task.error}<Link to="/apps">返回智能体</Link></div>
  if (!draft) return <div className="he-state" role="status">
    {error || '加载草稿…'}
    {error && <button className="btn btn-secondary" onClick={() => setReload(n => n + 1)}>重新加载</button>}
    <Link to="/apps">返回智能体</Link>
  </div>
  const data = draft
  const saveBeforePublish = dirty || data.include_steps === undefined
  const affected = roles.filter(r => r.mcp_bindings?.some(b => bindingIssue(mcp.tools, b)))
  const role = roles.find(r => r.id === selected) ?? data.root_role
  const root = role.id === 'root'
  const hasDelegations = data.delegations.some(edge => edge.from === role.id) ||
    data.pending_workflows?.some(chain => chain.from === roleKey(role.id)) === true
  const publishedGroup = '工作空间已发布的 Agent'
  const disabled = !!pending
  const configuredForImages = !!manual.current?.accepts_images || (manual.choice?.mode === 'direct'
    ? [data, data.root_role].some(owner => owner.workflows?.pre?.some(row => row.forward_images))
    : draftAcceptsImages(data))
  const configuredForFiles = !!(manual.current && acceptsFiles(manual.current)) || (manual.choice?.mode === 'direct'
    ? [data, data.root_role].some(owner => owner.workflows?.pre?.some(forwardsFiles))
    : draftAcceptsFiles(data))
  const acceptsImages = attachmentAccess.enabled && configuredForImages
  const acceptsRawFiles = !!attachmentAccess.fileLimits && configuredForFiles
  const canAttach = acceptsImages || acceptsRawFiles
  function canUse(file: File) {
    return isImageFile(file) ? acceptsImages : acceptsRawFiles
  }
  function selectFiles(files: File[]) {
    if (files.some(file => !canUse(file))) return attachments.reportError('当前调试配置不接收所选附件，请检查角色权限和工作流转交设置。')
    void attachments.append(files)
  }
  const attachmentDisabled = disabled || task.busy || task.active
  const attachmentMismatch = attachments.rows.some(row => !canUse(row.file))
  const debugBlocked = attachmentDisabled || attachments.blocked || attachmentMismatch || (!!manual.choice && !manual.current) ||
    (!query.trim() && !attachments.rows.length)
  const debug = panel === 'debug' || panel === 'path'
  const snapshot = !dirty && task.run?.origin === 'debug' && task.run.version_id === 'draft-' + data.revision
    ? task.run : undefined
  function switchView(proceed: () => void) {
    if (!nodeDirty) return proceed()
    setConfirmation({
      title: '放弃未应用的节点修改？',
      description: '如需保留修改，请取消切换，先在节点设置中点击「应用节点」。',
      confirmText: '放弃修改',
      onConfirm: () => {
        setNodeDirty(false)
        proceed()
      },
    })
  }
  function closeNode(bindingId?: string) {
    setNodeDirty(false)
    setNodeEdit(bindingId && nodeEdit ? { ...nodeEdit, bindingId } : undefined)
    setPanel('graph')
  }
  const rolePanel = rolePanels.get(role.id) ?? {}
  function changePanel(id: string, next: RolePanel) {
    setRolePanels(previous => new Map(previous).set(id, next))
  }

  function edit(next: HarnessDraft) {
    if (disabled) return
    const cleaned = cleanLayout(next)
    if (cleaned.workflows?.manual !== data.workflows?.manual) manual.reset()
    setDraft(cleaned)
    setDirty(true)
    setError('')
    setShowPlazaLink(false)
  }

  function update(patch: Partial<Role>) {
    const updated = { ...role, ...patch }
    edit(root ? { ...data, root_role: updated } : { ...data, roles: data.roles.map(r => r.id === role.id ? updated : r) })
  }

  function select(id: string) {
    setSelected(id)
    setPanel('role')
  }

  function inspectTools(id: string) {
    const state = rolePanels.get(id)
    select(id)
    changePanel(id, { ...state, expanded: { ...state?.expanded, tools: true } })
    requestAnimationFrame(() => inspector.current?.querySelector<HTMLElement>('.he-mcp [role=alert]')?.focus())
  }

  function add(preset?: Pick<Role, 'name' | 'prompt'>, point?: Point) {
    if (data.roles.length >= 16) return
    const number = nodeIDs(data).nextRoleNumber()
    // A role ID can be reused after a deletion in the same unsaved draft.
    // Reset any previous public ID and grants for that slot on save.
    const id = `role_${number}`
    const child = { id, node_id: id, name: `子智能体 ${number}`, prompt: '', required: true, provider_id: '', model_id: '',
      mcp_bindings: [], skill_bindings: [], workflows: { pre: [], tools: [], post: [] }, ...preset }
    edit({ ...data, roles: [...data.roles, child], layout: point ? { ...data.layout, [child.id]: point } : data.layout })
    setNodeEdit(undefined)
    setSelected(child.id)
    setPanel('graph')
  }

  function addWorkflow(spec: WorkflowSpec, point?: Point) {
    if (disabled) return
    const binding = { ...newBinding('handoff', spec), mode: 'replace', passed_field: undefined }
    const next = [...data.pending_workflows ?? [], { workflows: [binding] }]
    edit({ ...data, pending_workflows: next,
      layout: point ? { ...data.layout, [bindingKey(binding.id)]: point } : data.layout })
    setNodeEdit({ stage: 'handoff', pending: true, bindingId: binding.id })
    setPanel('graph')
  }

  function changeTarget(id: string) {
    if (id && !role.app_id && (role.prompt || role.model_id || role.allow_temporary || role.mcp_bindings?.length ||
      role.skill_bindings?.length || role.allow_skill_drafts || role.receive_images || receivesFiles(role) || role.allow_file_history || role.allow_image_history ||
      Object.values(role.workflows ?? {}).some(list => list.length) || data.workflows?.tools?.some(row => row.role_ids?.includes(role.id)) ||
      role.model_params || Object.keys(rolePanel.inputs ?? {}).some(k => k !== 'timeout_seconds'))) {
      setConfirmation({
        title: '确认引用已发布的智能体？',
        description: '引用后将清除当前角色的本地模型、参数、指令、MCP 工具、技能、工作流绑定和共享调用权限，并清除文件权限及创建临时助手和技能草稿的权限。',
        confirmText: '确认引用',
        onConfirm: () => applyTarget(id),
      })
      return
    }
    applyTarget(id)
  }

  function applyTarget(id: string) {
    const target = targets.find(t => t.app_id === id)
    const name = target && role.name.startsWith('子智能体 ') ? target.name : role.name
    changePanel(role.id, { ...rolePanel, inputs: { timeout_seconds: rolePanel.inputs?.timeout_seconds } })
    const next = { ...role, name, receive_images: undefined, receive_files: undefined, receive_documents: undefined, allow_file_history: undefined, allow_image_history: undefined, prompt: '', provider_id: '', model_id: '', model_params: undefined, app_id: id || undefined,
      version_id: undefined, follow_latest: id ? false : undefined, allow_temporary: undefined, mcp_bindings: [],
      skill_bindings: [], allow_skill_drafts: undefined, ...clearRoleBindings(role, data.workflows) }
    edit({ ...data, workflows: withoutShared(data.workflows, role.id), roles: data.roles.map(r => r.id === role.id ? next : r) })
  }

  function requestRemove(key: string) {
    if (disabled || debug || confirmation) return
    const removal = nodeRemoval(data, key)
    if (!removal) return
    const { title, description, confirmText, roleId } = removal
    setConfirmation({
      title, confirmText,
      description: nodeDirty ? description + '当前节点设置中未应用的修改也会丢失。' : description,
      onConfirm: () => {
        if (roleId) {
          const remaining = new Map(rolePanels)
          remaining.delete(roleId)
          setRolePanels(remaining)
        }
        edit(removal.draft)
        closeNode()
        if (roleId && roleId === selected) select(data.root_role.id)
      },
    })
  }

  function requestDiscard(action: 'leave' | 'reload') {
    const leave = action === 'leave'
    setConfirmation({
      title: '放弃尚未保存的草稿修改？',
      description: leave ? '将返回智能体列表，未保存的修改会丢失。' : '将重新加载已保存的草稿，未保存的修改会丢失。',
      confirmText: '放弃修改',
      onConfirm: () => leave ? navigate('/apps') : setReload(n => n + 1),
    })
  }

  async function apply(action: '保存' | '发布' | '调试') {
    if (applying.current || pending || (action === '调试' && debugBlocked)) return
    const ids = nodeIDs(data)
    // If two IDs collide, keep focus on the role the user is editing.
    for (const item of [role, ...roles.filter(r => r.id !== role.id)]) {
      const idError = ids.error(item)
      if (idError) {
        select(item.id)
        setError(`请检查「${item.name || '未命名角色'}」的节点 ID。${idError}`)
        requestAnimationFrame(() => inspector.current?.querySelector<HTMLInputElement>('#he-node-id')?.focus())
        return
      }
      const state = rolePanels.get(item.id)
      const field = invalidField(state)
      if (!field) continue
      const timeout = field === 'timeout_seconds'
      select(item.id)
      changePanel(item.id, { ...state, expanded: { ...state?.expanded, ...(timeout ? { agent: true } : { model: true, params: true }) } })
      setError(`请检查「${item.name || '未命名角色'}」的${timeout ? '模型调用超时设置' : '模型参数'}`)
      requestAnimationFrame(() => inspector.current?.querySelector<HTMLInputElement>('#he-' + field)?.focus())
      return
    }
    for (const { binding, target, pending } of ids.nodes) {
      if (!binding) continue
      const issue = ids.error(binding)
      if (!issue) continue
      setNodeEdit({ stage: target.stage ?? 'handoff', pending, bindingId: binding.id, roleId: target.roleId, from: target.from })
      setPanel('node')
      setError(`请检查「${binding.name || binding.id}」的节点 ID。${issue}`)
      requestAnimationFrame(() => inspector.current?.querySelector<HTMLInputElement>('#he-node-id')?.focus())
      return
    }
    const unnamed = roles.find(item => !item.name.trim())
    if (unnamed) {
      select(unnamed.id)
      setError('请为每个角色填写名称')
      requestAnimationFrame(() => inspector.current?.querySelector<HTMLInputElement>('#he-node-name')?.focus())
      return
    }
    const message = validate(data, action !== '保存') || brokenReference(data)
    if (message) {
      setError(message)
      return
    }
    if (action !== '保存' && !data.root_role.model_id) {
      select('root')
      const state = rolePanels.get('root')
      changePanel('root', { ...state, expanded: { ...state?.expanded, model: true } })
      requestAnimationFrame(() => inspector.current?.querySelector<HTMLButtonElement>('.he-groups .tf-select-trigger')?.focus())
      setError('请先为主智能体选择语言模型')
      return
    }
    applying.current = true
    setPending(action)
    setError('')
    try {
      let current = data
      if (dirty || (action === '发布' && saveBeforePublish)) {
        const res = await api.save(data)
        if (!mounted.current) return
        current = res.data.data
        if (!current?.root_role || current.revision <= data.revision) throw new Error('草稿版本未更新，请重新加载')
        if (!sameResponseMode(current, data) || current.include_steps !== (data.include_steps === true)) {
          throw new Error('响应方式或过程输出设置未保存，请重新加载后重试')
        }
        if (!sameWorkflowBindings(data, current)) throw new Error('工作流绑定保存结果不一致，请重新加载后核对版本、顺序和输入映射')
        if (Object.entries(data.layout ?? {}).some(([key, p]) => current.layout?.[key]?.x !== p.x || current.layout?.[key]?.y !== p.y))
          throw new Error('画布位置保存结果不一致，请重新加载后核对')
        const saved = [current.root_role, ...current.roles]
        if (roles.some(item => !sameSettings(item, saved.find(r => r.id === item.id)))) {
          throw new Error('保存结果与角色设置不一致，请重新加载草稿后核对节点 ID、参数、工具和技能')
        }
        setDraft(current)
        setRolePanels(previous => new Map([...previous].map(([id, state]) => [id, { expanded: state.expanded }])))
        setDirty(false)
      }
      if (action === '发布') {
        const { data: release } = await api.release(current.revision)
        if (!mounted.current) return
        const version = release.data?.version_id
        if (release.status !== 0 || typeof version !== 'string' || !version.trim()) throw new Error('发布失败，请重试')
        setShowPlazaLink(true)
        showToast(release.message?.trim() || '发布成功', 'success')
        return release.data
      }
      if (action === '调试') {
        const prepared = attachments.rows.length ? await attachments.prepare() : { refs: undefined }
        if (!mounted.current || !prepared) return
        await task.submit(query.trim(), {
          revision: current.revision, workflow: manual.choice, attachments: prepared.refs,
          onAccepted: () => { attachments.reset(); manual.reset() },
        })
      }
    } catch (e) {
      if ([401, 403, 404].includes(harnessFailure(e))) {
        setDraft(undefined)
        setDirty(false)
      }
      setError(getApiErrorMessage(e, action + '失败'))
    } finally {
      applying.current = false
      setPending('')
    }
  }

  return (
    <div className="he-editor" data-panel={panel === 'path' ? 'graph' : panel}>
      <header className="he-top">
        <div className="he-title">
          <Link aria-label="返回智能体" to="/apps" onClick={e => {
            if ((!dirty && !nodeDirty) || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
            e.preventDefault()
            requestDiscard('leave')
          }}><ArrowLeft size={19} /></Link>
          <span className="he-mark"><Bot size={22} /></span>
          <h1 title={name}>{name}</h1>
          <span className="he-type">Agent</span>
          {(dirty || nodeDirty) && !pending && <small>{nodeDirty ? '节点未应用' : '未保存'}</small>}
          {showPlazaLink && !nodeDirty && (
            <Link className="he-plaza-link" to={`/plaza/apps/${app}/chat`} aria-label="前往广场对话" title="前往广场对话">
              <MessageCircle size={16} aria-hidden /><span>前往广场对话</span>
            </Link>
          )}
        </div>
        <div className="he-actions">
          <button className="he-icon" disabled={disabled} title="重新加载草稿" aria-label="重新加载草稿"
            onClick={() => dirty || nodeDirty ? requestDiscard('reload') : setReload(n => n + 1)}><RefreshCw size={16} /></button>
          <button className="btn btn-secondary" disabled={!dirty || nodeDirty || disabled} onClick={() => void apply('保存')}><Save size={15} />{pending === '保存' ? '保存中…' : '保存'}</button>
          <button className="btn btn-secondary" aria-pressed={debug} onClick={() => switchView(() => setPanel(debug ? 'role' : 'debug'))}><Play size={15} />调试</button>
          <PublishMenu key={reload} workspaceId={workspace} appId={app} disabled={disabled || nodeDirty}
            responseSettings={data} includeSteps={data.include_steps === true} dirty={saveBeforePublish}
            publishing={pending === '发布'} onPublish={() => apply('发布')} />
        </div>
      </header>
      {error && <div className="he-notice" role="alert">{error}</div>}
      {affected.length > 0 && <div className="he-notice" role="alert">
        <span>「{affected[0].name || '未命名角色'}」{affected.length > 1 && '等 ' + affected.length + ' 个角色'}的 MCP 工具不可用，当前编排无法运行。</span>
        <button type="button" className="he-link" disabled={disabled}
          onClick={() => switchView(() => inspectTools(affected[0].id))}>查看绑定</button>
      </div>}
      {hasTools && mcp.failed && <div className="he-notice" role="status">
        无法检查 MCP 工具状态。<button type="button" className="he-link" onClick={mcp.refresh}>重试</button>
      </div>}
      <nav className="he-mobile" aria-label="编辑视图">
        <button aria-pressed={panel === 'role'} onClick={() => switchView(() => setPanel('role'))}><Users size={15} />角色</button>
        <button aria-pressed={panel === 'graph' || panel === 'path' || panel === 'node'} onClick={() => switchView(() => setPanel('graph'))}><Network size={15} />编排画布</button>
        <button aria-pressed={panel === 'limits'} onClick={() => switchView(() => setPanel('limits'))}><SlidersHorizontal size={15} />运行策略</button>
      </nav>
      <div className="he-layout">
        <aside className="he-roles">
          <div className="he-section"><h2>协作角色 <small>{roles.length}</small></h2>
            <button className="he-icon" onClick={() => switchView(() => add())} disabled={disabled || data.roles.length >= 16}
              title="添加子智能体" aria-label="添加子智能体"><Plus size={18} /></button>
          </div>
          <div className="he-list">
            {roles.map(r => <button key={r.id} aria-pressed={panel === 'role' && r.id === selected} onClick={() => switchView(() => select(r.id))}>
              {r.id === 'root' ? <Bot size={18} /> : <GitFork size={17} />}
              <span className="he-role-summary">
                <span>{r.name || '未命名'}</span>
                <NodeID id={r.node_id || r.id} />
              </span>
              <ChevronRight size={14} />
            </button>)}
          </div>
          <button className="he-add" onClick={() => switchView(() => add())} disabled={disabled || data.roles.length >= 16}>
            <Plus size={15} />添加角色
          </button>
          <div className="he-presets"><small>快速添加</small>
            <button aria-label="快速添加调研员" onClick={() => switchView(() => add(researcher))} disabled={disabled || data.roles.length >= 16}>
              <Plus size={13} />{researcher.name}
            </button>
          </div>
          <button className="he-settings" aria-pressed={panel === 'limits'} onClick={() => switchView(() => setPanel('limits'))}>
            <SlidersHorizontal size={17} />运行策略<ChevronRight size={14} />
          </button>
        </aside>
        <div className="he-graph">
          <RoleGraph draft={data} specs={catalog.items} selected={role.id} onRemove={requestRemove}
            onAddRole={point => switchView(() => add(undefined, point))}
            onAddWorkflow={point => {
              const count = data.pending_workflows?.reduce((sum, row) => sum + row.workflows.length, 0) ?? 0
              if (count >= 256) return showToast('待连接的工作流已达到 256 个，请先完成部分连线')
              setPicker({ point })
            }}
            onPending={bindingId => switchView(() => {
              setNodeEdit({ stage: 'handoff', bindingId, pending: true })
              setPanel('node')
            })}
            onArrange={(next, inspect) => switchView(() => {
              if (next !== data) edit(next)
              setNodeEdit(inspect)
              if (inspect?.roleId) setSelected(inspect.roleId)
              setPanel(inspect ? 'node' : 'graph')
            })}
            selectedBinding={panel === 'node' || panel === 'graph' ? nodeEdit?.bindingId : undefined}
            onSelect={id => switchView(() => {
              setNodeEdit(undefined)
              select(id)
            })} onChange={edit} disabled={disabled}
            onEdit={next => {
              if (panel === 'node' && nodeEdit?.stage === next.stage && nodeEdit.roleId === next.roleId && nodeEdit.from === next.from &&
                nodeEdit.bindingId === next.bindingId && nodeEdit.index === next.index) return
              switchView(() => {
                setNodeEdit(next)
                if (next.roleId) setSelected(next.roleId)
                setPanel('node')
              })
            }}
            debug={debug} staleRun={debug && !!task.run && !snapshot} run={debug ? snapshot : undefined}
            onDebug={show => setPanel(show ? 'debug' : 'graph')} />
        </div>
        <aside className="he-inspector" ref={inspector} onScroll={({ currentTarget: el }) => {
          if (debug) followDebug.current = el.scrollHeight - el.clientHeight - el.scrollTop < 64
        }}>
          <div className="he-section">
            <h2>{panel === 'node' ? '节点设置' : debug ? '草稿调试' : panel === 'limits' ? '运行策略' : root ? '主智能体' : '子智能体'}</h2>
            {panel === 'node' ? <button className="he-icon" aria-label="关闭节点设置" onClick={() => switchView(() => closeNode())}><X size={17} /></button>
              : (debug || panel === 'limits') ? <button className="he-icon" aria-label="返回角色设置" onClick={() => switchView(() => setPanel('role'))}><X size={17} /></button>
              : !root && <button className="he-icon he-delete" disabled={disabled} aria-label="删除角色" title="删除角色"
                onClick={() => requestRemove(roleKey(role.id))}><Trash2 size={16} /></button>}
          </div>
          {panel === 'node' && nodeEdit ? <WorkflowNodeInspector draft={data} edit={nodeEdit} catalog={catalog}
            change={edit} disabled={disabled} close={closeNode} onRemove={requestRemove} onModify={() => setNodeDirty(true)} /> : debug ? <div className="he-fields">
            <div {...attachments.dropZone(attachmentDisabled || !canAttach, selectFiles)}>
              <label>测试任务<textarea rows={4} value={query} disabled={attachmentDisabled}
                placeholder="输入任务或添加附件" onChange={e => setQuery(e.target.value)} /></label>
              {(canAttach || attachments.rows.length > 0) && <ChatAttachments draft={attachments} canAdd={canAttach} images={acceptsImages} files={acceptsRawFiles} disabled={attachmentDisabled} onFiles={selectFiles} />}
              {attachmentMismatch && <div role="alert">当前配置不接收部分附件。请移除这些附件，或检查角色权限和工作流转交设置。</div>}
              {attachmentAccess.notice}
              {attachmentAccess.enabled && !canAttach && !attachmentMismatch && <span className="ci-hint">开启角色的本轮附件权限或工作流的附件转交设置后可添加相应附件。</span>}
            </div>
            <div className="he-select-field">
              <label htmlFor="he-task-policy">本次任务失败时</label>
              <TaskPolicy id="he-task-policy" task={task} disabled={disabled} />
            </div>
            {!!data.workflows?.manual?.length && catalog.error &&
              <div role="alert">{catalog.error} <button className="he-link" onClick={catalog.retry}>重试</button></div>}
            <ManualPicker state={manual} disabled={attachmentDisabled} />
            <button className="btn btn-primary" disabled={debugBlocked} onClick={() => void apply('调试')}>
              <Play size={15} />{attachments.uploading ? '准备附件中…' : dirty ? '保存并运行' : '开始运行'}</button>
            {task.run && <div className="he-answer"><h3>任务</h3>
              <AttachmentHistory workspace={workspace} app={app} attachments={task.run.attachments} />{task.run.query}</div>}
            {snapshot && <button type="button" className="btn btn-secondary he-mobile-path" onClick={() => setPanel('path')}>
              <Network size={15} />查看调试路径</button>}
            <RunProgress task={task} />
            {task.run?.answer && !task.active && <div className="he-answer"><h3>{task.run.status === 'succeeded' ? '运行结果' : '部分结果'}</h3>{publicText(task.run.answer)}</div>}
          </div> : panel === 'limits' ? <fieldset className="he-fields" disabled={disabled}>
            <div className="he-select-field">
              <ApiResponseMode settings={data} disabled={disabled} onChange={flags => edit({ ...data, ...flags })}
                steps={{ checked: data.include_steps === true, onChange: include_steps => edit({ ...data, include_steps }) }} />
            </div>
            {limits.map(([key, label, max]) => <label key={key}>{label} <small>1–{max}</small>
              <input type="number" min={1} max={max} value={data.limits[key] || ''} onChange={e => edit({
                ...data, limits: { ...data.limits, [key]: Number(e.target.value) },
              })} /></label>)}
            <div className="he-select-field">
              <label htmlFor="he-failure-policy">任务失败时</label>
              <Select id="he-failure-policy" aria-label="任务失败时" disabled={disabled}
                value={data.failure_policy}
                options={[
                  { value: 'required', label: '按角色重要程度处理' },
                  { value: 'best_effort', label: '保留已完成的结果' },
                  { value: 'fail_fast', label: '遇到失败立即停止' },
                ]}
                onChange={value => edit({ ...data, failure_policy: value as HarnessDraft['failure_policy'] })}
              />
            </div>
          </fieldset> : <fieldset className="he-fields" disabled={disabled}>
            <NodeFields node={role} draft={data} onChange={update} />
            {!root && <div className="he-select-field">
              <label htmlFor="he-role-source">角色来源</label>
              <Select id="he-role-source" aria-label="角色来源" disabled={disabled}
                value={role.app_id || ''} onChange={changeTarget}
                options={[
                  { value: '', label: '当前应用自定义角色' },
                  ...role.app_id && !targets.some(r => r.app_id === role.app_id)
                    ? [{ value: role.app_id, label: '当前引用不可用', group: publishedGroup, disabled: true }] : [],
                  ...targets.map(r => ({ value: r.app_id, label: r.name, group: publishedGroup, disabled: hasDelegations })),
                  ...targets.length ? [] : [{
                    value: '_empty', label: targetsFailed ? '列表加载失败' : '暂无其他已发布的智能体', group: publishedGroup, disabled: true,
                  }],
                ]}
              />
              {hasDelegations && <small>请先移除此角色发出的委派，再改为引用。</small>}
            </div>}
            {role.app_id && <>
              <Checkbox label="每次运行跟随最新发布版本" checked={!!role.follow_latest}
                onChange={checked => update({ follow_latest: checked, version_id: undefined })} />
              {!role.follow_latest && <small>{role.version_id ? '已固定发布版本' : '保存时将固定当前发布版本'}</small>}
            </>}
            <RoleSettings key={role.id} role={role} mainRole={data.root_role} workspace={workspace} providers={providers} setProviders={setProviders}
              mcp={mcp} unavailable={affected.includes(role)} imageNotice={attachmentAccess.notice}
              panel={rolePanel} changePanel={next => changePanel(role.id, next)} update={update} disabled={disabled}
              canAdd={data.roles.length < 16} onAdd={() => add()} />
          </fieldset>}
        </aside>
      </div>
      {picker && <WorkflowPicker catalog={catalog} onClose={() => setPicker(undefined)}
        onPick={spec => {
          setPicker(undefined)
          switchView(() => addWorkflow(spec, picker.point))
        }} />}
      {confirmation && <ConfirmDialog
        open
        {...confirmation}
        variant="danger"
        onCancel={() => setConfirmation(undefined)}
        onConfirm={() => {
          setConfirmation(undefined)
          confirmation.onConfirm()
        }}
      />}
    </div>
  )
}
