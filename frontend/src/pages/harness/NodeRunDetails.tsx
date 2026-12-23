import { useEffect, useId, useRef } from 'react'
import { History, X } from 'lucide-react'
import type { HarnessRun, HarnessStep } from '@/api/harness'
import { graphRun, graphStatusLabels, graphStepStatus, type RunTarget } from './graphRun'
import './node-run-details.css'

const phases = {
  harness_pre: '输入处理', role_pre: '角色输入', manual: '手动调用', tool: '工具调用',
  role_post: '角色输出', harness_post: '交付处理', handoff: '角色间工作流',
}

function stepLabel(step: HarnessStep) {
  if (step.workflow) return phases[step.workflow.phase]
  if (step.kind === 'mcp.call') return 'MCP 工具'
  if (step.kind === 'run_skill_script') return '技能脚本'
  if (step.kind === 'create_skill_draft') return '创建技能草稿'
  if (step.kind === 'read_skill_file' || step.kind === 'load_skill') return '加载技能'
  return ['agent.turn', 'model', 'llm'].includes(step.kind) ? '模型调用' : '历史步骤'
}

function emptyMessage(target: RunTarget, run: HarnessRun) {
  if (target.kind === 'start') return '任务已受理。'
  if (target.kind !== 'end') return '本次运行尚无该节点的执行记录。'
  switch (run.status) {
    case 'succeeded': return '最终答复已交付。'
    case 'failed': return '任务失败，未交付答复。'
    case 'canceled': return '任务已取消，未交付答复。'
    case 'needs_reconciliation': return '写入结果尚未核实，请先核对原操作。'
    default: return '等待任务完成后交付答复。'
  }
}

type Props = { run: HarnessRun; target: RunTarget; name: string; close: () => void }

export default function NodeRunDetails({ run, target, name, close }: Props) {
  const title = useId()
  const dismiss = useRef<HTMLButtonElement>(null)
  const { status, steps } = graphRun(run, target)
  const tasks = new Map<string, number>()
  // Use the same task number across the model, its hooks and shared tools.
  for (const step of [...run.steps].sort((a, b) => a.position - b.position)) {
    if (step.parent_id && !tasks.has(step.task_id)) tasks.set(step.task_id, tasks.size + 1)
  }

  useEffect(() => {
    const previous = document.activeElement
    const button = dismiss.current
    button?.focus({ preventScroll: true })
    return () => {
      if (previous instanceof HTMLElement && (document.activeElement === button || document.activeElement === document.body)) {
        previous.focus({ preventScroll: true })
      }
    }
  }, [run.run_id, target.kind, target.bindingId, target.roleId])
  useEffect(() => {
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented || document.querySelector('[aria-modal="true"]')) return
      event.preventDefault()
      close()
    }
    document.addEventListener('keydown', escape)
    return () => document.removeEventListener('keydown', escape)
  }, [close])

  // Keep this summary metadata-only, even if a historical snapshot carries
  // model previews, assignments, tool arguments or an unapproved answer.
  return <aside className="hgr-details" aria-labelledby={title}>
    <div className="hgr-heading">
      <History size={16} aria-hidden />
      <h3 id={title} title={name}>{name} · 运行记录</h3>
      <button type="button" className="hgr-close" ref={dismiss} aria-label="关闭节点运行记录" onClick={close}>
        <X size={16} aria-hidden />
      </button>
    </div>
    <div className="hgr-summary" role="status">
      <span data-state={status}>{graphStatusLabels[status]}</span>
      {steps.length > 0 && <span>{steps.length} {target.kind === 'workflow' ? '次调用' : '个步骤'}</span>}
    </div>
    {!steps.length ? <p>{emptyMessage(target, run)}</p> : <ol>
      {steps.map(step => {
        const flow = step.workflow
        const state = graphStepStatus(run, step)
        const label = flow?.rejected ? (flow.phase.endsWith('_post') ? '审核未通过' : '校验未通过') : graphStatusLabels[state]
        const duration = flow?.duration_ms ?? step.duration_ms
        return <li key={step.position}>
          <div className="hgr-row">
            <strong>第 {step.position + 1} 步 · {stepLabel(step)}</strong>
            <span data-state={state}>{label}</span>
          </div>
          <div>节点 ID <code>{step.node_id}</code></div>
          <div>{step.role_name}{step.parent_id && ' · 子任务 ' + tasks.get(step.task_id)}
            {duration != null && ' · ' + duration + ' 毫秒'}</div>
          {flow && <div>{flow.name} · 版本 {flow.version_id}{flow.reused && ' · 已复用上游结果'}</div>}
        </li>
      })}
    </ol>}
  </aside>
}
