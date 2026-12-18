import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { ArrowUpRight, Bot, FileText, LockKeyhole, Plus, RefreshCw, Search, Sparkles, Upload, Users } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { listSkills, scopeLabels, sourceLabels, type Skill, type SkillCatalog } from '@/api/skills'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import SkillDialog from './SkillDialog'
import '../resources.css'
import './skills.css'

const filters = ['all', 'personal', 'workspace', 'builtin'] as const
type Filter = typeof filters[number]

export default function SkillsPage() {
  const { currentId, workspaces } = useWorkspace()
  const { user } = useAuth()
  const workspace = workspaces.find(item => item.id === currentId)
  if (!workspace || !user) return <div className="page resource-list">
    <div className="resource-empty"><Sparkles size={28} /><h2>请先选择工作空间</h2>
      <Link to={workspaces.length ? '/dashboard' : '/workspace'}>{workspaces.length ? '选择工作空间' : '加入工作空间'}</Link>
    </div>
  </div>
  return <Catalog key={user.id + ':' + workspace.id} workspaceId={workspace.id} />
}

function Catalog({ workspaceId }: { workspaceId: string }) {
  const [params, setParams] = useSearchParams()
  const [catalog, setCatalog] = useState<SkillCatalog>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [filter, setFilter] = useState<Filter>('all')
  const [query, setQuery] = useState('')
  const [create, setCreate] = useState<'create' | 'import'>()
  const id = params.get('skill')
  const rows = catalog?.skills ?? []
  const current = rows.find(item => item.id === id)

  useEffect(() => {
    const controller = new AbortController()
    listSkills(workspaceId, controller.signal).then(data => {
      if (!controller.signal.aborted) setCatalog(data)
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '加载技能失败'))
    })
    return () => controller.abort()
  }, [workspaceId, refresh])

  function open(row?: Skill) {
    setCreate(undefined)
    setParams(row ? { skill: row.id } : {}, { replace: true })
  }

  function reload() {
    setCatalog(undefined)
    setError('')
    setRefresh(n => n + 1)
  }

  function update(row: Skill, action: 'review' | 'archive' | 'close') {
    if (!catalog) return
    const rest = rows.filter(item => item.id !== row.id)
    setCatalog({ ...catalog, skills: action === 'archive' ? rest : [row, ...rest] })
    if (action === 'review') {
      setQuery('')
      if (filter !== 'all') setFilter(row.scope)
      open(row)
    } else open()
  }

  const needle = query.trim().toLowerCase()
  const matches = rows.filter(item => (filter === 'all' || item.scope === filter) &&
    (item.name + ' ' + item.description).toLowerCase().includes(needle))
  const scope = filter === 'workspace' && catalog?.can_manage ? 'workspace' : 'personal'
  return <div className="page resource-list skills-page">
    <header className="resource-header">
      <h1>技能</h1>
      {filter !== 'builtin' && <div className="skills-actions">
        <button type="button" className="btn btn-secondary" disabled={!catalog} onClick={() => setCreate('import')}>
          <Upload size={15} />导入</button>
        <button type="button" className="btn btn-primary" disabled={!catalog} onClick={() => setCreate('create')}>
          <Plus size={16} />创建技能</button>
      </div>}
      <p>将常用方法和参考资料整理为技能，供智能体和工作流复用。</p>
    </header>
    <div className="skills-toolbar">
      <div aria-label="技能范围" role="group">
        {filters.map(key => <button type="button" key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>
          {key === 'all' ? '全部' : scopeLabels[key]}
          {catalog && <span>{key === 'all' ? rows.length : rows.filter(row => row.scope === key).length}</span>}
        </button>)}
      </div>
      <div className="skills-actions">
        <label><Search size={15} /><input aria-label="搜索技能" type="search" value={query}
          onChange={e => setQuery(e.target.value)} placeholder="搜索技能名称或描述" /></label>
        <button type="button" className="btn btn-secondary" aria-label="刷新技能列表" title="刷新技能列表"
          disabled={!catalog && !error} onClick={reload}><RefreshCw size={15} /></button>
      </div>
    </div>
    {error && <p role="alert" className="error-msg">{error} <button type="button" className="btn btn-secondary" onClick={reload}>重新加载</button></p>}
    {!catalog && !error && <p role="status">加载技能中…</p>}
    {catalog && id && !current && <p role="alert" className="error-msg">
      该技能在当前空间不可用。<button type="button" className="btn btn-secondary" onClick={() => open()}>返回列表</button>
    </p>}
    {catalog && !matches.length && <div className="resource-empty">
      <span className="resource-icon"><Sparkles size={28} /></span>
      <h2>{needle ? '没有匹配的技能' : '还没有技能'}</h2>
      <p>{needle ? '换个关键词，或切换技能范围。' : filter === 'builtin' ? '平台管理员发布并启用技能后，可在这里查看。' : filter === 'workspace' && !catalog.can_manage
        ? '管理员发布后，团队即可使用。' : '新建技能或导入 SKILL.md 文件。'}</p>
    </div>}
    <div className="resource-grid">
      {matches.map(row => <SkillCard key={row.id} row={row} onOpen={() => open(row)} />)}
    </div>
    {catalog && (create || current) && <SkillDialog key={create ?? current?.id + ':' + current?.revision}
      workspaceId={workspaceId} canManage={catalog.can_manage} row={create ? undefined : current} scope={scope}
      mode={create ?? 'detail'} onClose={() => open()} onUpdate={update}
      onReload={() => { open(); reload() }} />}
  </div>
}

function SkillCard({ row, onOpen }: { row: Skill; onOpen: () => void }) {
  const Icon = row.source === 'agent' ? Bot : ({ personal: LockKeyhole, workspace: Users, builtin: Sparkles })[row.scope]
  const status = !row.version_id ? '草稿' : row.enabled ? '已启用' : '已停用'
  return <article className="resource-card skill-card" data-scope={row.scope}>
    <div className="resource-heading">
      <span className="resource-icon"><Icon size={21} /></span>
      <div className="resource-title">
        <h2 title={row.name}><button type="button" onClick={onOpen}>{row.name}</button></h2>
        <span>{scopeLabels[row.scope]}</span>
      </div>
      <ArrowUpRight className="resource-arrow" size={18} />
    </div>
    <p title={row.description}>{row.description}</p>
    <div className="resource-meta">
      <span className="resource-creator"><FileText size={14} />{sourceLabels[row.source]}</span>
      {row.version_id && row.has_draft && <span>有草稿</span>}
      <span className="skill-status" data-enabled={row.enabled && !!row.version_id}>{status}</span>
    </div>
  </article>
}
