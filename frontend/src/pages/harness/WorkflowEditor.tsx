import { useId, useRef, useState } from 'react'
import { ArrowDownToLine, ArrowUpFromLine, RefreshCw, Settings2, SlidersHorizontal, TriangleAlert } from 'lucide-react'
import type { Delegation, HarnessDraft, NodeStage, PendingWorkflow, Role, WorkflowBinding, WorkflowField, WorkflowInput, WorkflowStage } from '@/api/harness'
import Checkbox from '@/components/Checkbox'
import ManualAccessFields from './ManualAccessFields'
import NodeFields, { nodeIDs } from './NodeFields'
import { canRunManuallyAlone, linkedManual, manualForNode } from './manualAccess'
import Select from '@/components/Select'
import {
  brokenHandoff, fieldTypes, linkTrigger, lookup, modes, newBinding, preceding, reusableSteps,
} from './workflowBindings'
import { WorkflowForm, type useWorkflows } from './WorkflowForm'
import Section from './SettingsSection'
import WorkflowInputMapping, { ArgumentExample } from './WorkflowInputMapping'
import { workflowParameters, type ConstantDraft } from './workflowInputPlan'

export const titles = { pre: '工作流', post: '工作流', tools: '工作流工具', manual: '对话手动调用', handoff: '角色间工作流' }
type Props = {
  draft: HarnessDraft
  role?: Role
  catalog: ReturnType<typeof useWorkflows<'catalog'>>
}

// The insertion point can precede a saved step, or move an existing step.
// Use the next sibling as the exclusive boundary in the original draft.
export function priorAt(draft: HarnessDraft, role: Role | undefined, stage: WorkflowStage, id: string, index?: number) {
  if (index === undefined || stage !== 'pre' && stage !== 'post') return preceding(draft, role, stage, id)
  const siblings = (role ?? draft).workflows?.[stage] ?? []
  const next = siblings.filter(item => item.id !== id)[index]
  return preceding(draft, role, stage, next?.id ?? '').filter(item => item.id !== id)
}

type NodeEdit = { stage: NodeStage; binding?: WorkflowBinding; edge?: Delegation; pending?: PendingWorkflow }

export function BindingForm({ draft, role, catalog, edit, close, save, position, onModify, onChatOnly }: Props & {
  edit: NodeEdit; close: () => void; save: (binding: WorkflowBinding, access?: WorkflowBinding) => void
  position?: number; onModify?: () => void; onChatOnly: (value: boolean) => void
}) {
  const { items: specs, loading, error: catalogError, retry } = catalog
  const inline = position !== undefined
  const { edge } = edit
  const [linked, setLinked] = useState(() => edit.binding && linkedManual(draft, edit.binding.id))
  const [enabled, setEnabled] = useState(edit.stage === 'manual' || !!linked)
  const [chatConstants, setChatConstants] = useState(new Map<string, ConstantDraft>())
  const stage = enabled && !linked ? 'manual' : edit.stage
  const handoff = stage === 'handoff'
  const serial = handoff || stage === 'pre' || stage === 'post'
  const chain = (edit.pending?.workflows ?? edge?.workflows ?? []).filter(row => row.id !== edit.binding?.id)
  const shared = role ? draft.workflows?.tools?.filter(row => row.role_ids?.includes(role.id)) : undefined
  const [binding, setBinding] = useState(edit.binding)
  const [error, setError] = useState('')
  const [constants, setConstants] = useState(new Map<string, ConstantDraft>())
  const versionId = useId()
  const [showVersion, setShowVersion] = useState<boolean>()
  const [expanded, setExpanded] = useState({ inputs: true, settings: false, outputs: false })
  function group(key: keyof typeof expanded) {
    return { open: expanded[key], keepMounted: true,
      toggle: () => setExpanded(prev => ({ ...prev, [key]: !prev[key] })) }
  }
  const [submitted, setSubmitted] = useState(false)
  const panel = useRef<HTMLDivElement>(null)
  const spec = binding && lookup(specs, binding)
  const versions = specs.filter(s => s.app_id === binding?.app_id)
  const versionExpanded = showVersion ?? !spec
  const workflowName = spec?.name ?? versions[0]?.name ?? binding?.name
  const prior = handoff || (edit.pending && stage !== 'manual') ? chain.slice(0, position)
    : binding ? priorAt(draft, role, stage, binding.id, position) : []
  const gate = binding?.mode === 'review' || binding?.mode === 'validate'
  const access = enabled && linked && binding && spec ? manualForNode(binding, spec, linked) : undefined
  const chatPlan = access && spec && workflowParameters(spec, access, 'manual',
    preceding(draft, undefined, 'manual', access.id), specs, chatConstants)
  const inputs = new Map(Object.entries(binding?.inputs ?? {}))
  const onDemand = (edge ?? edit.pending)?.trigger === 'on_demand'
  const receivers = onDemand ? edge?.workflows ?? edit.pending?.workflows : edge ?
    draft.delegations.filter(e => e.from === edge.from && linkTrigger(e) === 'sequence').flatMap(e => e.workflows ?? []) : []
  const plan = spec && binding && workflowParameters(spec, binding, stage, prior, specs, constants, receivers, onDemand)
  const sharedTool = stage === 'tools' && !role
  const needsRole = sharedTool && !binding?.role_ids?.length
  const options = (type: WorkflowField['type']) => (spec?.outputs ?? []).filter(f => f.type === type)
    .map(f => ({ value: f.name, label: f.name }))
  function modified() {
    setError('')
    onModify?.()
  }
  function update(patch: Partial<WorkflowBinding>) {
    setBinding({ ...binding!, ...patch })
    modified()
  }
  function toggleManual(value: boolean) {
    if (!binding || !spec) return
    const standalone = !linked && !!edit.binding && canRunManuallyAlone(edit.pending, edit.binding)
      && canRunManuallyAlone(edit.pending, binding)
    onChatOnly(value && (edit.stage === 'manual' || standalone))
    if (edit.stage !== 'manual' && !linked) {
      if (value && standalone) {
        setBinding({ ...binding, mode: 'agent' })
      } else if (value) {
        setLinked(manualForNode(binding, spec))
      } else {
        setBinding({ ...binding, mode: 'replace', allow_switch: undefined, reuse_from: undefined })
      }
    }
    setEnabled(value)
    modified()
  }
  function updateChat(patch: Partial<WorkflowBinding>) {
    if (!access) return
    setLinked({ ...access, ...patch })
    modified()
  }
  function mapChat(name: string, input?: WorkflowInput) {
    const next = new Map(Object.entries(access?.inputs ?? {}))
    if (input) next.set(name, input)
    else next.delete(name)
    updateChat({ inputs: Object.fromEntries(next) })
  }
  function map(name: string, input?: WorkflowInput) {
    const previous = plan?.rows.find(row => row.field.name === name)
    if (previous?.source === 'constant' && !constants.has(name) && previous.raw !== undefined) {
      setConstants(new Map(constants).set(name, { type: previous.field.type, raw: previous.raw }))
    }
    if (input) inputs.set(name, input)
    else inputs.delete(name)
    update({ inputs: Object.fromEntries(inputs) })
  }
  function invalid(section: 'inputs' | 'settings', message: string, selector: string) {
    setExpanded(prev => ({ ...prev, [section]: true }))
    setError(message)
    requestAnimationFrame(() => {
      const field = panel.current?.querySelector<HTMLElement>(selector)
      const details = field?.closest('details')
      if (details) details.open = true
      field?.scrollIntoView({ block: 'center' })
      field?.focus({ preventScroll: true })
    })
  }
  function submit() {
    if (loading || catalogError) return
    if (!binding || !spec || !plan) return setError('请选择有效的工作流版本')
    if (nodeIDs(draft).error(binding)) {
      panel.current?.querySelector<HTMLInputElement>('#he-node-id')?.focus()
      return
    }
    setSubmitted(true)
    if (edit.stage === 'manual' && !enabled) {
      if ((draft.pending_workflows ?? []).reduce((n, p) => n + p.workflows.length, 0) >= 256)
        return invalid('settings', '请先完成部分工作流连线，再将此节点转为待连接。', '.hw-chat-access button')
      return save({ ...binding, mode: 'replace', allow_switch: undefined, reuse_from: undefined })
    }
    if (enabled && edit.stage !== 'manual' &&
        !linkedManual(draft, binding.id) && (draft.workflows?.manual?.length ?? 0) >= 64)
      return invalid('settings', '最多可开放 64 个手动工作流。', '.hw-chat-access button')
    if (!plan.inputs) {
      if (plan.obsolete.length) return invalid('inputs', '请先移除失效的参数映射', '.hw-obsolete button')
      const issue = plan.issues[0]
      const detail = issue.source === 'constant' ? '.hw-value :is(textarea, button)'
        : issue.source === 'step' && issue.steps.length ? '.hw-source-row:last-of-type button' : '.hw-source-row button'
      return invalid('inputs', '请检查参数「' + issue.field.name + '」', '.hw-parameter[aria-invalid=true] ' + detail)
    }
    if (needsRole) return invalid('settings', '请至少选择一个可调用的角色', '.hw-role-options input:enabled')
    if (gate && !options('bool').some(o => o.value === binding.passed_field))
      return invalid('settings', '请选择布尔类型的通过字段', '#hw-pass')
    if (gate && binding.reason_field && !options('string').some(o => o.value === binding.reason_field))
      return invalid('settings', '请重新选择原因字段', '#hw-reason')
    const manual = access ?? (stage === 'manual' ? binding : undefined)
    if (manual?.reuse_from && !reusableSteps(draft, manual).some(row => row.id === manual.reuse_from))
      return invalid('settings', '请更新上游结果复用设置', '#hw-reuse')
    const row = { ...binding, name: binding.name?.trim() || spec.name, inputs: plan.inputs }
    if (handoff && !edit.pending && position !== undefined) {
      const ordered = [...chain]
      ordered.splice(position, 0, row)
      const problem = brokenHandoff(ordered)
      if (problem) return invalid('inputs', problem, '.hw-parameters button:enabled')
    }
    if (access && !chatPlan?.inputs)
      return invalid('settings', '请检查手动调用的输入映射', '.hw-chat-inputs .hw-obsolete button, .hw-chat-inputs [aria-invalid=true] button')
    save(row, access && { ...access, name: access.name?.trim() || spec.name, inputs: chatPlan?.inputs })
  }
  // A catalog refresh may temporarily have no versions. Keep this editor
  // mounted so its local inputs survive retries and can be revalidated.
  const missing = edit.binding ? !specs.some(s => s.app_id === edit.binding!.app_id) : !specs.some(s => s.current)
  if (inline && (loading || catalogError || missing)) {
    return <div className="hw-catalog-status">
      {loading ? <small role="status">正在加载工作流…</small> : <>
        <small role="status">{catalogError || (edit.binding ? '该工作流已不可用，请移除节点或重新发布工作流。' :
          '当前空间暂无可绑定的已发布工作流。')}</small>
        <button type="button" className="he-link" onClick={retry}>{catalogError ? '重试' : '刷新版本列表'}</button>
      </>}
    </div>
  }
  const inputIssues = plan ? plan.issues.length + plan.obsolete.length : 0
  const missingPass = gate && !options('bool').some(o => o.value === binding?.passed_field)
  const modeLabel = Object.entries(modes[stage]).find(([key]) => key === binding?.mode)?.[1]
  const settingsSummary = needsRole ? '待选择角色' : missingPass ? '待选择通过字段'
    : modeLabel || (binding?.optional ? '失败时继续' : '失败时停止任务')
  const treatment = binding && serial && <>
    <div className="hw-field hw-workflow-choice">
      <label htmlFor="hw-treatment">处理方式</label>
      <Select id="hw-treatment" aria-label="处理方式" value={binding.mode ?? ''}
        options={Object.entries(modes[stage]).map(([value, label]) => ({ value, label }))}
        onChange={mode => {
          const check = mode === 'review' || mode === 'validate'
          if (check) inputs.delete('text')
          update({ mode, optional: check ? false : binding.optional, inputs: Object.fromEntries(inputs),
            passed_field: check ? options('bool').find(o => o.value === 'passed')?.value : undefined, reason_field: undefined })
        }} />
    </div>
    {gate && <>
      <div className="hw-field hw-workflow-choice">
        <label htmlFor="hw-pass">通过字段</label>
        <Select id="hw-pass" aria-label="通过字段" value={binding.passed_field || ''} options={options('bool')}
          placeholder={options('bool').length ? '选择通过字段' : '此版本未声明布尔输出'} onChange={passed_field => update({ passed_field })} />
      </div>
      <small>返回 true 才进入下一步。{handoff ? '校验未通过时停止，不会启动下游角色。' : '未通过时停止任务。'}</small>
    </>}
  </>
  return <WorkflowForm title={titles[stage] + ' · ' + (role?.name || 'Agent')} submit={submit}
    close={close} action={inline ? '应用节点' : '应用绑定'} inline={inline} error={error}>
    <div className="hw-binding" ref={panel}>
      {binding && <NodeFields node={binding} draft={draft} placeholder={workflowName} onChange={update} />}
      <div className="hw-field hw-workflow-choice hw-app-choice">
        {edit.binding ? <>
          <span>工作流</span>
          <strong title={workflowName}>{workflowName}</strong>
        </> : <>
          <label htmlFor="hw-source">工作流</label>
          <Select id="hw-source" aria-label="已发布工作流" placeholder="请选择工作流" value={binding?.app_id || ''}
            options={specs.filter(s => s.current).map(s => ({
              value: s.app_id, label: s.name,
              disabled: stage === 'tools' && !!role?.workflows?.tools?.some(row => row.app_id === s.app_id && row.id !== binding?.id),
            }))}
            onChange={id => {
              const current = specs.find(s => s.current && s.app_id === id)!
              setBinding(newBinding(stage, current, shared?.find(row => row.app_id === id)))
              setExpanded({ inputs: true, settings: false, outputs: false })
              setShowVersion(undefined)
              setSubmitted(false)
              setConstants(new Map())
              modified()
            }} />
        </>}
        {binding && !catalogError ? <button type="button" className="he-params-toggle" aria-label="配置发布版本"
          aria-expanded={versionExpanded} aria-controls={versionId}
          title={binding.follow_latest ? '跟随最新发布版本' : '固定版本 · ' + binding.version_id}
          onClick={() => setShowVersion(!versionExpanded)}>
          <SlidersHorizontal size={14} aria-hidden />配置{!binding.follow_latest && <i aria-hidden />}
        </button> : <button type="button" className="he-icon hw-refresh" aria-label="刷新工作流列表"
          disabled={loading} onClick={retry}><RefreshCw size={15} aria-hidden /></button>}
      </div>
      {loading ? <small role="status">正在加载工作流…</small>
        : catalogError && <small role="alert" className="hw-param-error">{catalogError}，请重新刷新版本列表。</small>}
      {binding && !loading && !catalogError && <>
        <div id={versionId} className="he-params hw-version-panel" hidden={!versionExpanded}>
          {versionExpanded && <>
            <div className="he-params-heading">
              <label htmlFor="hw-version">发布版本</label>
              <button type="button" className="he-link" aria-label="刷新版本列表" onClick={retry}>
                <RefreshCw size={13} aria-hidden />刷新
              </button>
            </div>
            <Select id="hw-version" aria-label="发布版本" value={binding.follow_latest ? 'latest' : binding.version_id ?? ''}
              title={spec && (binding.follow_latest ? '跟随最新发布版本' : '固定版本') + ' · ' + spec.version_id}
              placeholder="版本不可用，请重新选择" onChange={value => {
                setExpanded(prev => ({ ...prev, inputs: true }))
                setSubmitted(false)
                update({ version_id: value === 'latest' ? undefined : value, follow_latest: value === 'latest', reuse_from: undefined })
              }} options={[
                { value: 'latest', label: '跟随最新发布版本', disabled: !versions.some(s => s.current) },
                ...versions.map(s => ({ value: s.version_id, label: (s.current ? '固定当前版本' : '固定历史版本') + ' · ' +
                  (s.version_id.length > 12 ? '…' + s.version_id.slice(-8) : s.version_id) })),
              ]} />
            {spec && <small>{binding.follow_latest ? '新任务使用最新发布版本，运行中的任务沿用原版本。' : '发布新版本后，此节点仍使用选定版本。'}</small>}
          </>}
        </div>
        {stage === 'tools' && shared?.some(row => row.app_id === binding.app_id) &&
          <small>应用后，此角色将移出该工作流的共享名单，保留独立配置。</small>}
        {!spec && <small role="alert" className="hw-param-error">所选版本不可用，请更新发布版本。</small>}
        {spec?.writes && <small className="hw-write-note"><TriangleAlert size={14} aria-hidden />重复调用该工作流可能多次写入数据。</small>}
        {spec && plan && <div className="he-groups">
          <Section title="输入映射" icon={ArrowDownToLine} {...group('inputs')} warning={!!inputIssues}
            summary={inputIssues ? inputIssues + ' 项待配置' : plan.rows.length + ' 项参数'}>
            <WorkflowInputMapping plan={plan} stage={stage} onDemand={onDemand} submitted={submitted} map={map}
              onImages={forward_images => update({ forward_images })}
              onFiles={forward_files => update({ forward_files, forward_documents: undefined })}
              changeConstant={(field, raw) => {
                setConstants(new Map(constants).set(field.name, { type: field.type, raw }))
                modified()
              }} />
          </Section>
          {(stage === 'tools' || handoff) && <ArgumentExample rows={plan.rows} handoff={handoff} onDemand={onDemand} />}
          <Section title="执行设置" icon={Settings2} {...group('settings')} warning={needsRole || missingPass} summary={settingsSummary}>
            <div className="hw-field hw-settings">
              {serial && <div className="hw-field hw-handoff-mode">
                {treatment}
                {!options('bool').length && <small>如需校验，请在工作流的「输出消息」节点声明布尔返回字段并重新发布。</small>}
                {handoff && !gate && <small>{binding.mode === 'replace' ? '将本节点返回的正文传给下一步。'
                  : binding.mode === 'context' ? '保留当前正文，向下游角色补充本节点的返回内容。' : '保留当前正文，后续节点可引用本节点的输出。'}</small>}
              </div>}
              {stage === 'tools' && <label className="hw-field">调用说明
                <textarea value={binding.description ?? ''} maxLength={4096} rows={2} onChange={e => update({ description: e.target.value })} /></label>}
              {gate && <div className="hw-field">
                <label htmlFor="hw-reason">公开原因字段 · 文本</label>
                <Select id="hw-reason" aria-label="公开原因字段" value={binding.reason_field || ''}
                  options={[{ value: '', label: '不展示原因' }, ...options('string')]} onChange={value => update({ reason_field: value || undefined })} />
                <small>校验或审核失败将停止任务。公开原因会展示给用户。</small>
              </div>}
              {stage !== 'manual' && <Checkbox label={stage === 'tools' ? '调用失败时停止任务' : '必需 · 执行失败时停止任务'}
                checked={!binding.optional} disabled={gate} onChange={v => update({ optional: !v })} />}
              {sharedTool && <div className="hw-field hw-role-options">
                <strong>允许调用的角色</strong>
                {[draft.root_role, ...draft.roles].filter(r => !r.app_id).map(r => {
                  const independent = r.workflows?.tools?.some(row => row.app_id === binding.app_id)
                  const other = draft.workflows?.tools?.some(row => row.id !== binding.id && row.app_id === binding.app_id && row.role_ids?.includes(r.id))
                  const members = binding.role_ids ?? []
                  return <Checkbox key={r.id} label={r.name + (independent ? ' · 已独立绑定' : other ? ' · 已共享' : '')}
                    disabled={independent || other} checked={members.includes(r.id)}
                    onChange={checked => update({ role_ids: checked ? [...members, r.id] : members.filter(id => id !== r.id) })} />
                })}
              </div>}
              <div className="hw-field hw-chat-access">
                <Checkbox label="允许用户在对话中手动调用" checked={enabled} onChange={toggleManual} />
                {!enabled && edit.stage === 'manual' && <small>应用后将从对话中移除，节点保留在画布上等待连线。</small>}
                {enabled && stage === 'manual' && <small>此节点仅供用户手动调用。可在「输入映射」中选择由用户填写的参数。</small>}
                {enabled && <ManualAccessFields draft={draft} item={access ?? binding} update={access ? updateChat : update}>
                  {access && chatPlan && <details className="hw-chat-more hw-chat-inputs">
                    <summary>手动调用参数 · {chatPlan.rows.filter(r => r.source === 'argument').length} 项由用户填写</summary>
                    <small>手动调用有独立的输入映射，角色的调用参数不受影响。</small>
                    <WorkflowInputMapping plan={chatPlan} stage="manual" submitted={submitted} map={mapChat}
                      onImages={forward_images => updateChat({ forward_images })}
                      onFiles={forward_files => updateChat({ forward_files, forward_documents: undefined })}
                      changeConstant={(field, raw) => {
                        setChatConstants(new Map(chatConstants).set(field.name, { type: field.type, raw }))
                        modified()
                      }} />
                  </details>}
                </ManualAccessFields>}
              </div>
            </div>
          </Section>
          <Section title="返回内容" icon={ArrowUpFromLine} {...group('outputs')}
            summary={spec.outputs?.length ? '正文和 ' + spec.outputs.length + ' 个字段' : '正文'}>
            <div className="hw-field hw-node-outputs">
              <div>正文<small>文本</small></div>
              {spec.outputs?.map(field => <div key={field.name}><code>{field.name}</code><small>{fieldTypes[field.type]}</small></div>)}
              {serial && <small>后续步骤可在「前序步骤输出」中选择类型匹配的字段。</small>}
            </div>
          </Section>
        </div>}
      </>}
    </div>
  </WorkflowForm>
}
