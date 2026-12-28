import { useId, type ReactNode } from 'react'
import { ImageIcon, Cpu, FileText, GitFork, Plug, Plus, Settings2, SlidersHorizontal, Sparkles } from 'lucide-react'
import { receivesFiles, type Role, type RoleModelParams } from '@/api/harness'
import { toolBindingKey } from '@/api/mcp'
import type { Provider } from '@/api/workspace'
import Checkbox from '@/components/Checkbox'
import WorkspaceGroupedModelSelect from '@/components/WorkspaceGroupedModelSelect'
import Section from './SettingsSection'
import McpBindings, { type useMcpCatalog } from './McpBindings'
import SkillBindings from '../skills/SkillBindings'

const parameters = [
  { key: 'temperature', label: '温度', range: '0 – 1' },
  { key: 'top_p', label: 'Top P', range: '0 – 1' },
  { key: 'max_tokens', label: '最大 Tokens', range: '1 – 128000' },
] as const
type Parameter = typeof parameters[number]['key']
export type RoleField = Parameter | 'timeout_seconds'
type Group = 'vision' | 'model' | 'params' | 'prompt' | 'tools' | 'skills' | 'team' | 'agent'

// Expansion and unfinished input belong to the editor, never the published role.
export interface RolePanel {
  expanded?: Partial<Record<Group, boolean>>
  inputs?: Partial<Record<RoleField, string>>
}

function valid(field: RoleField, value: string) {
  if (value === '') return true
  if (field === 'timeout_seconds') return /^\d+$/.test(value) && Number(value) <= 9_223_372_036
  if (field === 'max_tokens') return /^\d+$/.test(value) && Number(value) >= 1 && Number(value) <= 128000
  return /^(?:\d+(?:\.\d*)?|\.\d+)$/.test(value) && Number(value) <= 1
}

export function invalidField(panel?: RolePanel) {
  const inputs = panel?.inputs
  if (!inputs) return
  return (Object.keys(inputs) as RoleField[]).find(field => !valid(field, inputs[field] ?? ''))
}

export function sameSettings(role: Role, saved?: Role) {
  if (!saved || (role.timeout_seconds ?? 0) !== (saved.timeout_seconds ?? 0)) return false
  if ((role.node_id || role.id) !== (saved.node_id || saved.id)) return false
  if (role.model_params?.enable_thinking !== saved.model_params?.enable_thinking) return false
  if (receivesFiles(role) !== receivesFiles(saved) || !!role.allow_file_history !== !!saved.allow_file_history || !!role.receive_images !== !!saved.receive_images ||
    !!role.allow_image_history !== !!saved.allow_image_history) return false
  if (!!role.allow_skill_drafts !== !!saved.allow_skill_drafts) return false
  const skills = role.skill_bindings ?? []
  if (skills.length !== (saved.skill_bindings?.length ?? 0) || skills.some(binding =>
    !saved.skill_bindings?.some(item => item.skill_id === binding.skill_id && item.mode === binding.mode &&
      !!item.follow_latest === !!binding.follow_latest && (item.version_id ?? '') === (binding.version_id ?? '')))) return false
  const bindings = new Set(role.mcp_bindings?.map(toolBindingKey))
  if (bindings.size !== (role.mcp_bindings?.length ?? 0) || bindings.size !== (saved.mcp_bindings?.length ?? 0) ||
    saved.mcp_bindings?.some(item => !bindings.delete(toolBindingKey(item)))) return false
  return parameters.every(({ key }) => role.model_params?.[key] === saved.model_params?.[key])
}

interface SettingsProps {
  mainRole: Role
  role: Role
  mcp: ReturnType<typeof useMcpCatalog>
  unavailable: boolean
  imageNotice?: ReactNode
  panel: RolePanel
  changePanel: (next: RolePanel) => void
  update: (patch: Partial<Role>) => void
  workspace: string
  providers: Provider[]
  setProviders: (list: Provider[]) => void
  disabled: boolean
  canAdd: boolean
  onAdd: () => void
}

export default function RoleSettings({ role, mainRole, mcp, unavailable, imageNotice, panel, changePanel, update, workspace, providers, setProviders, disabled, canAdd, onAdd }: SettingsProps) {
  const root = role.id === 'root'
  const params = role.model_params
  const { expanded = {}, inputs = {} } = panel
  const timeout = inputs.timeout_seconds ?? String(role.timeout_seconds || '')
  const timeoutValid = valid('timeout_seconds', timeout)
  const model = providers.find(p => p.id === role.provider_id)?.models?.find(m => m.id === role.model_id)
  const effective = role.app_id ? undefined : role.model_id ? model
    : providers.find(p => p.id === mainRole.provider_id)?.models?.find(m => m.id === mainRole.model_id)
  const visionIssue = !!(role.receive_images || role.allow_image_history) && !role.app_id && !effective?.supports_vision
  const group = (key: Group) => {
    const open = expanded[key] ?? !['agent', 'params', 'tools', 'skills', 'vision'].includes(key)
    return { open, toggle: () => changePanel({ ...panel, expanded: { ...expanded, [key]: !open } }) }
  }
  const paramGroup = group('params')
  const paramId = useId()

  function setParams(next: RoleModelParams) {
    update({ model_params: Object.values(next).some(v => v !== undefined) ? next : undefined })
  }

  function input(field: RoleField, value: string) {
    changePanel({ ...panel, inputs: { ...inputs, [field]: value } })
    // Preserve invalid input across role switches, while keeping it off the wire.
    if (!valid(field, value)) return update({})
    if (field === 'timeout_seconds') return update({ timeout_seconds: Number(value) || undefined })
    setParams({ ...params, [field]: value === '' ? undefined : Number(value) })
  }

  return <div className="he-groups">
    {!role.app_id && <>
      <Section title="模型配置" icon={Cpu} {...group('model')}
        summary={model?.model_name ?? (root ? '未选择' : '沿用主模型')}>
        <div>
          <WorkspaceGroupedModelSelect key={role.id} workspaceId={workspace} providers={providers} modelType="llm"
            label="语言模型" placeholder={root ? '请选择语言模型' : '沿用主智能体的模型'}
            value={role} disabled={disabled} onProvidersUpdated={setProviders}
            onChange={m => update({ provider_id: m.provider_id ?? '', model_id: m.model_id ?? '' })}
            selectTrailing={<button type="button" className="he-params-toggle" aria-label="模型参数"
              aria-expanded={paramGroup.open} aria-controls={paramId} onClick={paramGroup.toggle}>
              <SlidersHorizontal size={14} aria-hidden />参数
              {params && <i aria-hidden />}
            </button>} />
          {!root && role.model_id && <button type="button" className="he-link"
            onClick={() => update({ provider_id: '', model_id: '' })}>改为沿用主智能体模型</button>}
        </div>
        <div id={paramId} hidden={!paramGroup.open} className="he-params">
          <div className="he-params-heading">
            模型参数
            <button type="button" className="he-link" onClick={() => {
              changePanel({ ...panel, inputs: { timeout_seconds: inputs.timeout_seconds } })
              update({ model_params: undefined })
            }}>恢复默认</button>
          </div>
          {parameters.map(({ key, label, range }) => {
            const value = inputs[key] ?? String(params?.[key] ?? '')
            const bad = !valid(key, value)
            return <div className="he-param" key={key}>
              <label htmlFor={'he-' + key}>{label}</label>
              <input id={'he-' + key} type="text" inputMode={key === 'max_tokens' ? 'numeric' : 'decimal'}
                autoComplete="off" placeholder={range} value={value} aria-invalid={bad}
                aria-describedby={bad ? 'he-error-' + key : undefined} onChange={e => input(key, e.target.value)} />
              {bad && <small id={'he-error-' + key}>请输入 {range} {key === 'max_tokens' ? '的整数' : '之间的数值'}</small>}
            </div>
          })}
          <Checkbox label="思考模式" checked={!!params?.enable_thinking}
            onChange={checked => setParams({ ...params, enable_thinking: checked })} />
          <small>留空沿用默认值。开启思考模式后，只有模型返回思考过程或摘要时才会显示。</small>
        </div>
      </Section>
      <Section title="角色指令" icon={FileText} {...group('prompt')} summary={role.prompt ? '已填写' : '未填写'}>
        <textarea rows={7} aria-label="角色指令" placeholder={root ? '描述目标、何时委派任务，以及如何汇总各角色的结果。' : '说明该角色负责什么，以及需要交付的结果。'}
          maxLength={16384} value={role.prompt} onChange={e => update({ prompt: e.target.value })} />
      </Section>
      <Section title="MCP 工具" icon={Plug} {...group('tools')} warning={unavailable}
        summary={unavailable ? '工具不可用' : role.mcp_bindings?.length ? role.mcp_bindings.length + ' 个' : undefined}>
        <McpBindings catalog={mcp} value={role.mcp_bindings ?? []}
          onChange={mcp_bindings => update({ mcp_bindings })} />
      </Section>
      <Section title="技能" icon={Sparkles} {...group('skills')} summary={role.skill_bindings?.length ? role.skill_bindings.length + ' 个' : undefined}>
        <SkillBindings workspaceId={workspace} bindings={role.skill_bindings ?? []}
          toolIds={role.mcp_bindings?.map(binding => binding.tool_id)}
          onChange={skill_bindings => update({ skill_bindings })} />
        <Checkbox label="允许创建个人技能草稿" checked={!!role.allow_skill_drafts}
          onChange={allow_skill_drafts => update({ allow_skill_drafts })} />
        <small className="skill-draft-hint">草稿仅任务发起人可见，确认启用后才能使用。</small>
      </Section>
    </>}
    <Section title="文件权限" icon={ImageIcon} {...group('vision')} warning={visionIssue}
      summary={visionIssue ? '需要视觉模型' : [role.receive_images && '图片', role.allow_image_history && '历史图片', receivesFiles(role) && '文件', role.allow_file_history && '历史文件'].filter(Boolean).join('、') || '关闭'}>
      <div className="ci-vision">
        <Checkbox label="接收本轮图片" checked={!!role.receive_images} disabled={disabled}
          onChange={receive_images => update({ receive_images })} />
        <Checkbox label="允许按需回看本会话的历史图片" checked={!!role.allow_image_history} disabled={disabled}
          onChange={allow_image_history => update({ allow_image_history })} />
        <Checkbox label="接收本轮文件" checked={receivesFiles(role)} disabled={disabled}
          onChange={receive_files => update({ receive_files, receive_documents: undefined })} />
        <Checkbox label="允许按需读取本会话的历史文件" checked={!!role.allow_file_history} disabled={disabled}
          onChange={allow_file_history => update({ allow_file_history })} />
        <span className="ci-hint">{role.app_id ? '仅授予所引用智能体的主角色。' :
          !role.model_id && !root ? '沿用主模型' + (effective ? '「' + effective.model_name + '」' : '') + '。' : ''}
          文件权限仅对该角色生效。模型收到附件引用，可按需使用文件工具读取，或调用文档解析。历史文件与图片仅在支持历史记录的对话中可用。
        </span>
        {imageNotice}
        {visionIssue && <span role="alert">调试或发布前，请选择支持图片输入的模型。</span>}
      </div>
    </Section>
    <Section title="协作设置" icon={GitFork} {...group('team')}>
      {!role.app_id && <Checkbox label="允许创建临时助手" checked={!!role.allow_temporary}
        onChange={checked => update({ allow_temporary: checked })} />}
      {!root && <Checkbox label="设为必需角色" checked={role.required}
        onChange={checked => update({ required: checked })} />}
      {!role.app_id && <button type="button" className="btn btn-secondary" disabled={!canAdd} onClick={onAdd}>
        <Plus size={15} />添加独立角色</button>}
    </Section>
    <Section title="智能体配置" icon={Settings2} {...group('agent')}>
      <div className="he-timeout">
        <label htmlFor="he-timeout_seconds">单轮模型调用超时</label>
        <div className="he-timeout-input">
          <input id="he-timeout_seconds" type="text" inputMode="numeric" autoComplete="off"
            placeholder={role.app_id ? '沿用所选智能体的时限' : '不限时'}
            aria-describedby="he-timeout-unit he-timeout-hint" aria-invalid={!timeoutValid}
            value={timeout} onChange={e => input('timeout_seconds', e.currentTarget.value)} />
          <span id="he-timeout-unit">秒</span>
        </div>
        <small id="he-timeout-hint">
          {!timeoutValid ? '请输入 0 到 9223372036 之间的整数，或留空' :
            role.app_id ? '留空或填 0 沿用所选智能体的时限。两边都设置时取较短值。' :
            '留空或填 0 不限时。等待其他角色不计时。'}
          {timeoutValid && !role.app_id && role.allow_temporary && <><br />临时助手沿用此设置。</>}
        </small>
      </div>
    </Section>
  </div>
}
