import { useState } from 'react'
import { createPortal } from 'react-dom'
import { CircleCheck, CircleDashed, CircleX, LoaderCircle, Pause, Play, Square } from 'lucide-react'
import ConfirmDialog from '@/components/ConfirmDialog'
import type { useHarnessRun } from './useHarnessRun'
import './run-progress.css'

const states: Record<string, string> = {
  queued: '排队中', pending: '等待中', running: '运行中', paused: '已暂停', canceled: '已取消',
  succeeded: '已完成', success: '已完成', failed: '失败', needs_reconciliation: '等待核对',
  skipped: '已跳过', ready: '就绪', waiting: '等待中',
}
const errors: Record<string, string> = {
  budget_exceeded: '本次任务已达到运行上限', model_error: '模型调用失败，请检查模型配置',
  invalid_action: '模型返回了无效操作', access_denied: '当前用户无权执行该操作',
  timeout: '任务超时', invalid_input: '请检查输入内容', step_error: '任务步骤执行失败',
}
const kinds: Record<string, string> = {
  'agent.turn': '模型推理', 'agent.quote': '核价',
  model: '模型推理', llm: '模型推理', quote: '核价', delegate: '委派', tool: '工具调用',
  finish: '汇总结果', join: '汇总结果', agent: '智能体执行',
}

// Keyed by run ID so a completed or replaced task dismisses its own dialog.
function CancelRun({ busy, onConfirm }: { busy: boolean; onConfirm: () => void }) {
  const [open, setOpen] = useState(false)
  return <>
    <button type="button" disabled={busy} aria-haspopup="dialog" onClick={() => setOpen(true)}>
      <Square size={13} />取消
    </button>
    {open && createPortal(
      <ConfirmDialog
        open
        title="确定取消这次运行？"
        description="已完成的操作会保留。"
        confirmText="确认取消"
        cancelText="返回"
        variant="danger"
        loading={busy}
        onCancel={() => setOpen(false)}
        onConfirm={() => { setOpen(false); onConfirm() }}
      />,
      document.body,
    )}
  </>
}

export default function RunProgress({ task }: { task: ReturnType<typeof useHarnessRun> }) {
  const { run, active, control, busy, offline, retry, error } = task
  if (!run && !error && !active) return null
  const paused = run?.status === 'paused'
  const steps = run?.steps ?? []
  return (
    <section className="hr-progress" aria-label="任务进度">
      <div className="hr-actions">
        <strong role="status">
          {active && !paused && <LoaderCircle size={15} className="hr-spin" />}
          {run ? states[run.status] || run.status : task.recovering ? '正在确认上次提交…' : active ? '正在恢复任务…' : '未能获取任务'}
        </strong>
        {!!steps.length && <span>{steps.length} 步</span>}
        {active && run && <>
          <button type="button" disabled={busy} onClick={() => void control(paused ? 'resume' : 'pause', run.run_id)}>
            {paused ? <Play size={14} /> : <Pause size={14} />}{paused ? '继续' : '暂停'}
          </button>
          <CancelRun key={run.run_id} busy={busy} onConfirm={() => void control('cancel', run.run_id)} />
        </>}
      </div>
      {offline && <p role="status">连接中断，正在重试 <button onClick={retry}>立即重连</button></p>}
      {error && <p role="alert">{error}</p>}
      {run?.status === 'failed' && <p role="alert">{errors[run.error_code] || '本次任务执行失败'}</p>}
      {run?.status === 'needs_reconciliation' && <p>操作结果尚未确认，请联系管理员核对后再继续。</p>}
      {!!steps.length && <details open={active}>
        <summary>执行记录</summary>
        <ol>{steps.map((step, index) => {
          const Icon = step.status === 'running' ? LoaderCircle : ['succeeded', 'success'].includes(step.status) ? CircleCheck :
            step.status === 'failed' ? CircleX : CircleDashed
          return (
            <li key={index} data-state={step.status} style={{ paddingLeft: step.parent_id ? 16 : 0 }}>
              <Icon size={15} className={step.status === 'running' ? 'hr-spin' : ''} />
              <span>{step.role_name || step.role_id || '主智能体'} · {kinds[step.kind] || step.kind}</span>
              <small>{states[step.status] || step.status}</small>
            </li>
          )
        })}</ol>
      </details>}
    </section>
  )
}
