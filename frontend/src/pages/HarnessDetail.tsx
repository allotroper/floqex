import { useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, Bot, ChevronRight, GitFork, MessageCircle, Network, Play, Plus, RefreshCw, Save, SlidersHorizontal, Trash2, Users, X } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { harnessApi, harnessFailure, type HarnessDraft, type Role } from '@/api/harness'
import { workspaceApi, type Provider, type ReleasedApp } from '@/api/workspace'
import { showToast } from '@/utils/toast'
import Checkbox from '@/components/Checkbox'
import ConfirmDialog from '@/components/ConfirmDialog'
import { sameResponseMode } from '@/api/apiManagement'
import PublishMenu from '@/components/PublishMenu'
import ApiResponseMode from '@/components/ApiResponseMode'
import Select from '@/components/Select'
import RoleSettings, { invalidField, sameSettings, type RolePanel } from './harness/RoleSettings'
import RoleGraph from './harness/RoleGraph'
import RunProgress from './harness/RunProgress'
import { publicText } from './harness/runStream'
import TaskPolicy from './harness/TaskPolicy'
import { useHarnessRun } from './harness/useHarnessRun'
import './harness/editor.css'

const limits = [
  ['max_steps', '总步数', 64],
  ['max_depth', '委派深度', 8],
  ['max_children', '最多子任务数', 16],
] as const

const researcher = { name: '调研员', prompt: '核对任务提供的资料，逐项列出关键事实、依据和还需要确认的信息。' }

function validate(draft: HarnessDraft) {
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
  const detached = roles.find(r => !depth.has(r.id))
  return detached ? `请在委派图中将「${detached.name}」与主智能体连接` : ''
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
  const task = useHarnessRun(workspace, app, 'debug')
  const [panel, setPanel] = useState<'role' | 'graph' | 'limits' | 'debug'>(task.active ? 'debug' : 'role')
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
    if (panel === 'role' && inspector.current) inspector.current.scrollTop = 0
  }, [panel, selected])

  const mounted = useRef(false)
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
      if (meta.data.data?.mode !== 'harness' || !config.data.data?.root_role) throw new Error('无法读取 Harness 草稿')
      setName(meta.data.data.name)
      setDraft(config.data.data)
      setRolePanels(new Map())
      setProviders(models.data.data ?? [])
      setSelected('root')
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
  }, [workspace, app, reload])

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = '' }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  if (task.denied) return <div className="he-state" role="alert">{task.error}<Link to="/apps">返回智能体</Link></div>
  if (!draft) return <div className="he-state" role="status">
    {error || '加载草稿…'}
    {error && <button className="btn btn-secondary" onClick={() => setReload(n => n + 1)}>重新加载</button>}
    <Link to="/apps">返回智能体</Link>
  </div>
  const data = draft
  const roles = [data.root_role, ...data.roles]
  const role = roles.find(r => r.id === selected) ?? data.root_role
  const root = role.id === 'root'
  const hasDelegations = data.delegations.some(edge => edge.from === role.id)
  const publishedGroup = '工作空间已发布的 Harness'
  const disabled = !!pending
  const debug = panel === 'debug'
  const rolePanel = rolePanels.get(role.id) ?? {}
  function changePanel(id: string, next: RolePanel) {
    setRolePanels(previous => new Map(previous).set(id, next))
  }

  function edit(next: HarnessDraft) {
    if (disabled) return
    setDraft(next)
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

  function add(parent: string, preset?: Pick<Role, 'name' | 'prompt'>) {
    if (data.roles.length >= 16) return
    let number = 1
    while (roles.some(r => r.id === `role_${number}`)) number++
    const child = { id: `role_${number}`, name: `子智能体 ${number}`, prompt: '', required: true, provider_id: '', model_id: '', ...preset }
    edit({ ...data, roles: [...data.roles, child], delegations: [...data.delegations, { from: parent, to: child.id }] })
    select(child.id)
  }

  function changeTarget(id: string) {
    if (id && !role.app_id && (role.prompt || role.model_id || role.allow_temporary || role.mcp_bindings?.length ||
      role.skill_bindings?.length || role.allow_skill_drafts ||
      role.model_params || Object.keys(rolePanel.inputs ?? {}).some(k => k !== 'timeout_seconds'))) {
      setConfirmation({
        title: '确认引用已发布的智能体？',
        description: '引用后将清除当前角色的本地模型、参数、指令、MCP 工具和技能绑定，并关闭创建临时助手和技能草稿的权限。',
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
    update({ name, prompt: '', provider_id: '', model_id: '', model_params: undefined, app_id: id || undefined,
      version_id: undefined, follow_latest: id ? false : undefined, allow_temporary: undefined, mcp_bindings: [],
      skill_bindings: [], allow_skill_drafts: undefined })
  }

  function requestRemove() {
    if (disabled || root) return
    setConfirmation({
      title: '确认删除子智能体？',
      description: `将从当前草稿中移除「${role.name.trim() || '未命名子智能体'}」及其所有委派连线。${role.app_id ? '不会删除被引用的智能体。' : ''}`,
      confirmText: '删除',
      onConfirm: () => removeRole(role.id),
    })
  }

  function removeRole(id: string) {
    const layout = { ...data.layout }
    delete layout[id]
    const remaining = new Map(rolePanels)
    remaining.delete(id)
    setRolePanels(remaining)
    edit({ ...data, layout, roles: data.roles.filter(r => r.id !== id),
      delegations: data.delegations.filter(e => e.from !== id && e.to !== id) })
    select('root')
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
    if (pending) return
    for (const item of roles) {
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
    const unnamed = roles.find(item => !item.name.trim())
    if (unnamed) {
      select(unnamed.id)
      setError('请为每个角色填写名称')
      requestAnimationFrame(() => inspector.current?.querySelector<HTMLInputElement>('#he-role-name')?.focus())
      return
    }
    const message = validate(data)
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
    setPending(action)
    setError('')
    try {
      let current = data
      if (dirty) {
        const res = await api.save(data)
        if (!mounted.current) return
        current = res.data.data
        if (!current?.root_role || current.revision <= data.revision) throw new Error('草稿版本未更新，请重新加载')
        if (!sameResponseMode(current, data)) throw new Error('API 响应方式未保存，请重新加载后重试')
        const saved = [current.root_role, ...current.roles]
        if (roles.some(item => !sameSettings(item, saved.find(r => r.id === item.id)))) {
          throw new Error('保存结果与角色设置不一致，请重新加载草稿后核对参数、工具和技能')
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
      if (action === '调试') await task.submit(query.trim(), current.revision)
    } catch (e) {
      if ([401, 403, 404].includes(harnessFailure(e))) {
        setDraft(undefined)
        setDirty(false)
      }
      setError(getApiErrorMessage(e, action + '失败'))
    } finally {
      setPending('')
    }
  }

  return (
    <div className="he-editor" data-panel={panel}>
      <header className="he-top">
        <div className="he-title">
          <Link aria-label="返回智能体" to="/apps" onClick={e => {
            if (!dirty || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
            e.preventDefault()
            requestDiscard('leave')
          }}><ArrowLeft size={19} /></Link>
          <span className="he-mark"><Bot size={22} /></span>
          <h1 title={name}>{name}</h1>
          <span className="he-type">Harness</span>
          {dirty && !pending && <small>未保存</small>}
          {showPlazaLink && (
            <Link className="he-plaza-link" to={`/plaza/apps/${app}/chat`} aria-label="前往广场对话" title="前往广场对话">
              <MessageCircle size={16} aria-hidden /><span>前往广场对话</span>
            </Link>
          )}
        </div>
        <div className="he-actions">
          <button className="he-icon" disabled={disabled} title="重新加载草稿" aria-label="重新加载草稿"
            onClick={() => dirty ? requestDiscard('reload') : setReload(n => n + 1)}><RefreshCw size={16} /></button>
          <button className="btn btn-secondary" disabled={!dirty || disabled} onClick={() => void apply('保存')}><Save size={15} />{pending === '保存' ? '保存中…' : '保存'}</button>
          <button className="btn btn-secondary" aria-pressed={debug} onClick={() => setPanel(debug ? 'role' : 'debug')}><Play size={15} />调试</button>
          <PublishMenu key={reload} workspaceId={workspace} appId={app} disabled={disabled}
            responseSettings={data} dirty={dirty} publishing={pending === '发布'} onPublish={() => apply('发布')} />
        </div>
      </header>
      {error && <div className="he-notice" role="alert">{error}</div>}
      <nav className="he-mobile" aria-label="编辑视图">
        <button aria-pressed={panel === 'role'} onClick={() => setPanel('role')}><Users size={15} />角色</button>
        <button aria-pressed={panel === 'graph'} onClick={() => setPanel('graph')}><Network size={15} />委派图</button>
        <button aria-pressed={panel === 'limits'} onClick={() => setPanel('limits')}><SlidersHorizontal size={15} />运行策略</button>
      </nav>
      <div className="he-layout">
        <aside className="he-roles">
          <div className="he-section"><h2>协作角色 <small>{roles.length}</small></h2>
            <button className="he-icon" onClick={() => add('root')} disabled={disabled || data.roles.length >= 16}
              title="添加子智能体" aria-label="添加子智能体"><Plus size={18} /></button>
          </div>
          <div className="he-list">
            {roles.map(r => <button key={r.id} aria-pressed={panel === 'role' && r.id === selected} onClick={() => select(r.id)}>
              {r.id === 'root' ? <Bot size={18} /> : <GitFork size={17} />}
              <span>{r.name || '未命名'}</span><ChevronRight size={14} />
            </button>)}
          </div>
          <button className="he-add" onClick={() => add('root')} disabled={disabled || data.roles.length >= 16}>
            <Plus size={15} />添加角色
          </button>
          <div className="he-presets"><small>快速添加</small>
            <button aria-label="快速添加调研员" onClick={() => add('root', researcher)} disabled={disabled || data.roles.length >= 16}>
              <Plus size={13} />{researcher.name}
            </button>
          </div>
          <button className="he-settings" aria-pressed={panel === 'limits'} onClick={() => setPanel('limits')}>
            <SlidersHorizontal size={17} />运行策略<ChevronRight size={14} />
          </button>
        </aside>
        <div className="he-graph">
          <RoleGraph draft={data} selected={role.id} onSelect={panel === 'graph' ? setSelected : select} onChange={edit} disabled={disabled} />
        </div>
        <aside className="he-inspector" ref={inspector} onScroll={({ currentTarget: el }) => {
          if (debug) followDebug.current = el.scrollHeight - el.clientHeight - el.scrollTop < 64
        }}>
          <div className="he-section">
            <h2>{debug ? '草稿调试' : panel === 'limits' ? '运行策略' : root ? '主智能体' : '子智能体'}</h2>
            {(debug || panel === 'limits') ? <button className="he-icon" aria-label="返回角色设置" onClick={() => setPanel('role')}><X size={17} /></button>
              : !root && <button className="he-icon he-delete" disabled={disabled} aria-label="删除角色" title="删除角色"
                onClick={requestRemove}><Trash2 size={16} /></button>}
          </div>
          {debug ? <div className="he-fields">
            <label>测试任务<textarea rows={4} value={query} placeholder="输入要交给主智能体的任务" onChange={e => setQuery(e.target.value)} /></label>
            <div className="he-select-field">
              <label htmlFor="he-task-policy">本次任务失败时</label>
              <TaskPolicy id="he-task-policy" task={task} />
            </div>
            <button className="btn btn-primary" disabled={!query.trim() || task.busy || task.active || disabled} onClick={() => void apply('调试')}>
              <Play size={15} />{dirty ? '保存并运行' : '开始运行'}</button>
            {task.run?.query && <div className="he-answer"><h3>任务</h3>{task.run.query}</div>}
            <RunProgress task={task} />
            {task.run?.answer && !task.active && <div className="he-answer"><h3>{task.run.status === 'succeeded' ? '运行结果' : '部分结果'}</h3>{publicText(task.run.answer)}</div>}
          </div> : panel === 'limits' ? <fieldset className="he-fields" disabled={disabled}>
            <div className="he-select-field">
              <ApiResponseMode settings={data} disabled={disabled} onChange={flags => edit({ ...data, ...flags })} />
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
            <label>角色名称<input id="he-role-name" type="text" maxLength={128} value={role.name} onChange={e => update({ name: e.target.value })} /></label>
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
            <RoleSettings key={role.id} role={role} workspace={workspace} providers={providers} setProviders={setProviders}
              panel={rolePanel} changePanel={next => changePanel(role.id, next)} update={update} disabled={disabled}
              canAdd={data.roles.length < 16} onAdd={() => add(role.id)} />
          </fieldset>}
        </aside>
      </div>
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
