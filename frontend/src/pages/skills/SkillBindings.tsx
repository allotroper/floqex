import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, RefreshCw, X } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { listSkills, scopeLabels, type Skill, type SkillBinding } from '@/api/skills'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'
import './bindings.css'

interface BindingProps {
  workspaceId: string
  bindings: SkillBinding[]
  onChange: (bindings: SkillBinding[]) => void
  alwaysOnly?: boolean
  toolIds?: string[]
}

export default function SkillBindings({ workspaceId, bindings, onChange, alwaysOnly, toolIds = [] }: BindingProps) {
  const [available, setAvailable] = useState<Skill[]>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setAvailable(undefined)
    setError('')
    listSkills(workspaceId, controller.signal).then(({ skills }) => {
      if (!controller.signal.aborted) setAvailable(skills.filter(item => item.scope !== 'personal'))
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '无法加载技能'))
    })
    return () => controller.abort()
  }, [workspaceId, refresh])

  const choices = (available ?? []).filter(item =>
    item.enabled && item.version_id && !bindings.some(binding => binding.skill_id === item.id))
  const unsupported = (row: Skill) => alwaysOnly && !!row.required_tool_ids?.length
  const full = bindings.length >= 8

  function add(id: string) {
    const row = choices.find(item => item.id === id)
    if (!row || full || unsupported(row)) return
    onChange([...bindings, { skill_id: row.id, version_id: row.version_id, mode: alwaysOnly ? 'always' : 'on_demand' }])
  }

  return <div className="skill-bindings">
    <div className="skill-binding-pick">
      <Select aria-label="添加技能" value="" disabled={!choices.length || full}
        placeholder={error ? '加载失败' : !available ? '加载中…' : full ? '最多绑定 8 个技能' : choices.length ? '添加技能' : '暂无可添加的技能'}
        options={choices.map(item => ({ value: item.id, group: scopeLabels[item.scope], disabled: unsupported(item),
          label: item.name + (unsupported(item) ? '（需要 MCP 工具）' : '') }))}
        onChange={add} />
      <button className="btn btn-secondary" type="button" title="刷新技能列表" aria-label="刷新技能列表"
        disabled={!available && !error} onClick={() => setRefresh(n => n + 1)}><RefreshCw size={14} /></button>
    </div>
    {error && <span role="alert">{error}</span>}
    {bindings.map((binding, i) => {
      const item = available?.find(row => row.id === binding.skill_id)
      const name = item?.name ?? '技能 ' + binding.skill_id
      const enabled = item?.enabled && !!item.version_id
      const current = binding.follow_latest || binding.version_id === item?.version_id
      const missing = current ? item?.required_tool_ids?.filter(id => !toolIds.includes(id)) : undefined
      const update = (changes: Partial<SkillBinding>) => onChange(bindings.map((row, index) =>
        index === i ? { ...row, ...changes } : row))
      return <div key={binding.skill_id} className="skill-binding">
        <div>
          <strong>{name}</strong>
          <button type="button" aria-label={'移除技能 ' + name}
            onClick={() => onChange(bindings.filter((_, index) => i !== index))}><X size={15} /></button>
        </div>
        {item && <small>{scopeLabels[item.scope]} · {item.description}</small>}
        {available && !enabled && <small role="alert">技能已停用或不可用，请检查绑定。</small>}
        {enabled && !!missing?.length && <small role="alert">
          {alwaysOnly ? '工作流不支持带工具依赖的技能。' : '请为此角色再绑定 ' + missing.length + ' 个必需的 MCP 工具。'}
          <Link to={'/skills?skill=' + encodeURIComponent(item.id)} target="_blank" rel="noopener noreferrer">查看技能依赖 <ExternalLink size={12} /></Link>
        </small>}
        {!alwaysOnly && <Select aria-label={name + '加载方式'} value={binding.mode} options={[
          { value: 'on_demand', label: '按需加载' }, { value: 'always', label: '常驻' },
        ]} onChange={value => update({ mode: value === 'always' ? 'always' : 'on_demand' })} />}
        <Checkbox label="跟随最新版本" checked={!!binding.follow_latest} disabled={!enabled || unsupported(item)}
          onChange={follow_latest => { if (enabled) update({ follow_latest, version_id: follow_latest ? '' : item.version_id }) }} />
        {enabled && !binding.follow_latest && item.version_id !== binding.version_id &&
          <small>当前固定在较早版本。
            {unsupported(item) ? '最新版需要 MCP 工具，暂不支持此节点。' :
              <button type="button" onClick={() => update({ version_id: item.version_id })}>使用最新版</button>}
          </small>}
      </div>
    })}
    <small>{alwaysOnly ? '每次执行此节点时加载技能正文，不向模型发送附件或运行脚本。' : '角色按需读取技能，常驻技能每轮加载。'}默认固定版本。</small>
    <Link to="/skills" target="_blank" rel="noopener noreferrer">管理技能 <ExternalLink size={12} /></Link>
  </div>
}
