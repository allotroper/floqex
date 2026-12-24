import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronUp, Sparkles, X } from 'lucide-react'
import { harnessApi, type Grant, type PersonalScope, type PersonalSelection } from '@/api/harness'
import { listSkills, type Skill } from '@/api/skills'
import { getApiErrorMessage } from '@/api/client'
import Checkbox from '@/components/Checkbox'
import ConfirmDialog from '@/components/ConfirmDialog'
import Select from '@/components/Select'
import { effectiveGrants, skillChoices } from './skillChoices'
import ManualPicker, { WorkflowShortcut, type useManualWorkflow } from './ManualWorkflow'
import './personal-skills.css'

const labels = { task: '仅本次任务', conversation: '当前会话', app: '当前智能体' }
const scopes = Object.entries(labels).map(([value, label]) => ({ value, label }))

export function usePersonalSkills(workspace: string, app: string, conversation: string, enabled: boolean) {
  const client = useMemo(() => harnessApi(workspace, app), [workspace, app])
  const [rows, setRows] = useState<Grant[]>([])
  const [catalog, setCatalog] = useState<Skill[]>([])
  const [selected, setSelected] = useState<PersonalSelection[]>([])
  const [skipped, setSkipped] = useState<string[]>([])
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [loading, setLoading] = useState(true)
  const [revoking, setRevoking] = useState(false)
  const [bypass, setBypass] = useState(false)
  function reset() {
    setSelected([])
    setSkipped([])
    setBypass(false)
    setRefresh(n => n + 1)
  }
  useEffect(() => {
    setBypass(false)
    setRows([])
    setCatalog([])
    setSelected([])
    setSkipped([])
  }, [client, conversation])
  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    const signal = controller.signal
    setBypass(false)
    setLoading(true)
    setError('')
    Promise.all([client.grants(conversation, signal), listSkills(workspace, signal)])
      .then(([grants, { skills }]) => {
        if (signal.aborted) return
        setRows(grants)
        setCatalog(skills.filter(item => item.scope === 'personal' && item.enabled && item.version_id))
      })
      .catch(e => {
        if (!signal.aborted) setError(getApiErrorMessage(e, '个人技能加载失败'))
      }).finally(() => { if (!signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [client, enabled, conversation, workspace, refresh])
  const active = effectiveGrants(rows)
  const chosen = new Map<string, PersonalSelection>(active)
  for (const row of selected) chosen.set(row.skill_id, row)
  for (const id of skipped) chosen.delete(id)
  function choose(item: Pick<Skill, 'id' | 'version_id'>, scope?: PersonalScope) {
    const id = item.id
    setSkipped(prev => active.has(id) && !scope ? [...prev.filter(v => v !== id), id] : prev.filter(v => v !== id))
    setSelected(prev => {
      const rest = prev.filter(row => row.skill_id !== id)
      if (!scope) return rest
      return [...rest, { skill_id: id, version_id: item.version_id, scope }]
    })
  }
  return {
    rows, catalog, chosen, active, choose, error, reset, loading, client,
    hasChanges: selected.length > 0 || skipped.length > 0,
    setRevoking, revoked: (id: string) => {
      setSelected(prev => prev.filter(row => row.skill_id !== id))
      setSkipped(prev => prev.filter(item => item !== id))
      setLoading(true)
      setRefresh(n => n + 1)
    },
    bypass, skipAll: () => setBypass(true), blocked: enabled && (revoking || loading || (!!error && !bypass)),
    reload: () => setRefresh(n => n + 1),
    choices: bypass ? { skip_personal_skills: true } :
      { ...skillChoices(selected, skipped), expected_skill_grants: rows.map(row => row.id) },
  }
}

export default function PersonalSkills({ state, disabled, slash, clearSlash, workflow, workflowError, retryWorkflows }: {
  state: ReturnType<typeof usePersonalSkills>
  disabled: boolean
  slash?: string
  clearSlash: () => void
  workflow: ReturnType<typeof useManualWorkflow>
  workflowError: string
  retryWorkflows: () => void
}) {
  const { rows, catalog, active, chosen, choose, client } = state
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [revoke, setRevoke] = useState<Grant>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const root = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const query = (slash ?? search).toLowerCase().trim()
  const expanded = !disabled && (open || slash != null)
  const direct = workflow.choice?.mode === 'direct'
  const matches = catalog.filter(item => (item.name + ' ' + item.description).toLowerCase().includes(query))
  function close() {
    if (slash != null) clearSlash()
    setSearch('')
    setOpen(false)
  }
  useEffect(() => {
    if (!expanded || revoke) return
    function outside(e: PointerEvent) {
      if (e.target instanceof Element && !root.current?.contains(e.target) && !e.target.closest('[role=listbox],.plaza-chat-input')) close()
    }
    function escape(e: KeyboardEvent) {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        close()
        trigger.current?.focus()
      }
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('keydown', escape)
    }
  }, [expanded, revoke, slash])
  async function remove() {
    if (busy || !revoke) return
    setBusy(true)
    state.setRevoking(true)
    setError('')
    try {
      await client.revokeGrant(revoke.id)
      state.revoked(revoke.skill_id)
    } catch (e) {
      setError(getApiErrorMessage(e, '无法撤销授权，请重试'))
    } finally {
      state.setRevoking(false)
      setBusy(false)
      setRevoke(undefined)
    }
  }
  const nameOf = (id: string) => catalog.find(item => item.id === id)?.name || '不可用技能'
  return <div className="plaza-skills" ref={root}>
    <button ref={trigger} type="button" className="ps-trigger" disabled={disabled || direct} aria-expanded={expanded}
      onClick={() => expanded ? close() : setOpen(true)}>
      <Sparkles size={15} aria-hidden />技能{!direct && !state.error && chosen.size ? ' · ' + chosen.size : ''}<ChevronUp size={13} aria-hidden />
    </button>
    <ManualPicker state={workflow} disabled={disabled} beforeOpen={expanded ? close : undefined} />
    {workflowError && <div className="ps-fallback" role="alert">{workflowError}
      <button type="button" onClick={retryWorkflows}>重试</button>
    </div>}
    {direct && <span className="ps-fallback">本次不使用技能</span>}
    {!direct && state.error && <div className="ps-fallback" role="alert">
      {state.bypass ? '本次不使用个人技能' : '无法核对技能授权'}
      <button type="button" onClick={state.reload}>重试</button>
      {!state.bypass && <button type="button" onClick={state.skipAll}>本次不用技能</button>}
    </div>}
    {!direct && !state.error && <div className="ps-chips">{Array.from(chosen.values()).map(item =>
      <button type="button" key={item.skill_id} disabled={disabled} title={nameOf(item.skill_id) + ' · 本次不用'}
        onClick={() => choose({ id: item.skill_id, version_id: item.version_id })}>
        <span>{nameOf(item.skill_id)}</span> · {labels[item.scope]}<X size={13} />
      </button>)}</div>}
    {expanded && <section className="ps-panel" aria-label="我的技能">
      <header><strong>{slash != null && workflow.items.length ? '工作流与技能' : '我的技能'}</strong><Link to="/skills">管理技能</Link></header>
      {slash == null && <input type="search" autoFocus value={search} placeholder="搜索名称或描述" aria-label="搜索技能"
        onChange={e => setSearch(e.target.value)} />}
      <div className="ps-list">
        {slash != null && <WorkflowShortcut state={workflow} search={query} close={close} />}
        {direct ? <p>直接返回时不使用个人技能。</p> : <>
        {(error || state.error) && <p role="alert">{error || state.error} <button type="button" onClick={state.reload}>刷新</button></p>}
        {state.loading ? <p>正在加载…</p> : !matches.length && !state.error &&
          <p>{catalog.length ? '没有匹配的技能' : '启用个人技能后，可在这里选择。'}</p>}
        {matches.map(item => {
          const pick = chosen.get(item.id)
          const current = active.get(item.id)
          return <div key={item.id} className="ps-choice">
            <div>
              <Checkbox label={item.name} checked={!!pick} disabled={!pick && chosen.size >= 8}
                onChange={on => {
                  choose({ id: item.id, version_id: current?.version_id ?? item.version_id }, on ? current?.scope ?? 'task' : undefined)
                  if (slash != null) clearSlash()
                }} />
              <p>{item.description}</p>
            </div>
            {pick && <Select aria-label={item.name + '使用范围'} value={pick.scope} options={scopes}
              onChange={scope => choose({ id: item.id, version_id: pick.version_id }, scope as PersonalScope)} />}
            {pick && pick.version_id !== item.version_id && <button type="button" onClick={() => choose(item, pick.scope)}>改用最新启用版本</button>}
          </div>
        })}
        {!!rows.length && <div className="ps-grants">
          <strong>持续授权</strong>
          {rows.map(row => <div key={row.id}><span>{nameOf(row.skill_id)} · {labels[row.scope]}</span>
            <button type="button" disabled={busy} onClick={() => setRevoke(row)}>撤销</button></div>)}
        </div>}
        </>}
      </div>
      <footer><span>仅主智能体使用。取消勾选仅跳过本次任务。</span>
        <button type="button" className="btn btn-primary" onClick={close}>完成</button></footer>
    </section>}
    <ConfirmDialog open={!!revoke} title="撤销技能授权？" variant="danger" confirmText="撤销" loading={busy}
      description={revoke ? '撤销「' + nameOf(revoke.skill_id) + '」在' + labels[revoke.scope] + '的授权，同时清除此范围内的脚本授权。' : ''}
      onCancel={() => setRevoke(undefined)} onConfirm={() => void remove()} />
  </div>
}
