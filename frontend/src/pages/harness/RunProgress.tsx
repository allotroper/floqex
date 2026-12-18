import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { ArrowRight, Bot, Check, ChevronDown, GitFork, Lightbulb, LoaderCircle, Locate, Pause, Play, Square, UserRound } from 'lucide-react'
import { harnessApi, type HarnessRun, type HarnessStep } from '@/api/harness'
import ConfirmDialog from '@/components/ConfirmDialog'
import { checkRun, publicText } from './runStream'
import type { useHarnessRun } from './useHarnessRun'
import './run-progress.css'

const states: Record<string, string> = {
  queued: '排队中', pending: '等待中', running: '运行中', paused: '已暂停', canceled: '已取消',
  succeeded: '已完成', success: '已完成', failed: '失败', needs_reconciliation: '等待核对',
  skipped: '已跳过', ready: '就绪', waiting: '等待中', blocked: '等待中',
}
const errors: Record<string, string> = {
  budget_exceeded: '本次任务已达到运行上限', model_error: '模型调用失败，请检查模型配置',
  invalid_action: '模型返回了无效操作', access_denied: '当前用户无权执行该操作',
  timeout: '模型调用超时，请检查角色时限或稍后重试', invalid_input: '请检查输入内容', step_error: '任务步骤执行失败',
}

function roleName(step?: HarnessStep) {
  return step?.role_name || (step?.parent_id ? '子智能体' : '主智能体')
}

// Only render the dedicated provider field. It is plain text, separate from
// both the public reply and any tool call that ended this turn.
function Thinking({ text, writing, hasReply }: { text: string; writing: boolean; hasReply: boolean }) {
  const body = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  useLayoutEffect(() => {
    const el = body.current
    if (el && writing && following.current) el.scrollTop = el.scrollHeight
  }, [text, writing])
  return <details className="hr-thinking" open={writing}>
    <summary>
      <Lightbulb size={15} aria-hidden />{writing && !hasReply ? '思考中…' : '思考过程'}
      <ChevronDown size={14} aria-hidden />
    </summary>
    <div ref={body} onScroll={({ currentTarget: el }) => {
      following.current = el.scrollHeight - el.clientHeight - el.scrollTop < 24
    }}>{text}</div>
  </details>
}

// A long later assignment can push an earlier role's live output offscreen.
// Offer a jump instead of moving the reader between parallel responses.
function LocateStep({ panel, step }: { panel: string; step: HarnessStep }) {
  const [hidden, setHidden] = useState(false)
  const id = panel + '-live-' + step.position
  useEffect(() => {
    const tail = document.getElementById(id)
    if (!tail || typeof IntersectionObserver === 'undefined') return
    const header = tail.closest('.hr-progress')?.querySelector('.hr-actions')
    const observer = new IntersectionObserver(([entry]) => setHidden(!entry.isIntersecting), {
      root: tail.closest('.plaza-chat-stream, .he-inspector'),
      rootMargin: '-' + (header?.clientHeight ?? 0) + 'px 0px 0px',
    })
    observer.observe(tail)
    return () => observer.disconnect()
  }, [id])
  if (!hidden) return null
  const title = '定位正在生成的' + roleName(step)
  return <button className="hr-locate" type="button" title={title} aria-label={title}
    onClick={() => document.getElementById(id)?.scrollIntoView({ block: 'center' })}>
    <Locate size={13} aria-hidden /><span>{roleName(step)}</span>
  </button>
}

function Transcript({ run, panel }: { run: HarnessRun; panel: string }) {
  const steps = [...run.steps].sort((a, b) => a.position - b.position)
  const tasks = new Map<string, HarnessStep>()
  const colors = new Map<string, number>()
  for (const step of steps) {
    if (!tasks.has(step.task_id)) tasks.set(step.task_id, step)
    if (step.parent_id && !colors.has(step.role_id)) colors.set(step.role_id, colors.size % 3)
  }
  return <ol className="hr-transcript">
    {steps.map((step, index) => {
      const first = tasks.get(step.task_id) === step
      const parent = step.parent_id && first ? roleName(tasks.get(step.parent_id)) : ''
      const assignment = parent ? publicText(step.assignment) : ''
      const done = step.status === 'succeeded' || step.status === 'success'
      const writing = run.status === 'running' && step.status === 'running'
      // The canonical final answer has its own chat bubble (or debug result).
      const final = !step.parent_id && index === steps.length - 1 && run.status === 'succeeded' && !!run.answer
      const known = ['agent.turn', 'model', 'llm'].includes(step.kind)
      const text = final || !known ? '' : publicText(step.text)
      const thinking = known && step.thinking
      const status = run.status === 'paused' && !done && step.status === 'running' ? 'paused' : step.status
      return (
        <li key={step.position} data-state={step.status} data-tone={colors.get(step.role_id)}>
          <span className="hr-avatar" aria-hidden>{step.parent_id ? <UserRound size={15} /> : <Bot size={16} />}</span>
          <div className="hr-content">
            <div className="hr-byline">
              {parent && <span className="hr-parent">{parent}<ArrowRight size={14} aria-label="委派给" /></span>}
              <strong>{roleName(step)}</strong>
              <span className="hr-state">
                {done && <Check size={13} aria-hidden />}
                {writing ? '生成中' : final && steps.length > 1 ? '已汇总' : states[status] || '处理中'}
              </span>
            </div>
            {assignment && <div className="hr-assignment">{assignment}</div>}
            {thinking && <Thinking text={thinking} writing={writing} hasReply={!!text} />}
            {text && <div className="hr-output" data-writing={writing}>{text}</div>}
            {writing && !text && !thinking && <span className="hr-dots" aria-hidden><i /><i /><i /></span>}
            {writing && <span id={panel + '-live-' + step.position} className="hr-live-end" aria-hidden />}
            {!known && !text && <small>历史步骤</small>}
          </div>
        </li>
      )
    })}
  </ol>
}

function RunPanel({ run, actions, children }: { run: HarnessRun; actions?: ReactNode; children?: ReactNode }) {
  const id = useId()
  const [expanded, setExpanded] = useState(true)
  const count = run.steps.length
  return <section className="hr-progress" aria-label="任务进度">
    <div className="hr-actions">
      <button type="button" className="hr-toggle" aria-expanded={expanded} aria-controls={id}
        onClick={() => setExpanded(value => !value)}>
        <GitFork size={16} aria-hidden />协作记录
        <ChevronDown size={14} aria-hidden />
      </button>
      <span role="status">{states[run.status]}{count > 0 && ' · ' + count + ' 步'}</span>
      {expanded && run.status === 'running' && run.steps.map(step => step.status === 'running' && (step.text || step.thinking)
        ? <LocateStep key={step.position} panel={id} step={step} /> : null)}
      {actions}
    </div>
    {children}
    {run.status === 'failed' && <p role="alert">{errors[run.error_code] || '本次任务执行失败'}</p>}
    {run.status === 'needs_reconciliation' && <p>操作结果尚未确认，请联系管理员核对后再继续。</p>}
    <div id={id} hidden={!expanded}>
      {expanded && count > 0 && <Transcript run={run} panel={id} />}
    </div>
  </section>
}

// A historical turn fetches its own transcript on demand, never via the live
// bookmark. Unmounting a conversation cancels that request and drops its text.
export function HistoricalRun({ workspace, app, conversation, id }: {
  workspace: string; app: string; conversation: string; id: string
}) {
  const [load, setLoad] = useState(false)
  const [error, setError] = useState(false)
  const [run, setRun] = useState<HarnessRun>()
  useEffect(() => {
    if (!load) return
    const controller = new AbortController()
    harnessApi(workspace, app).run(id, controller.signal).then(({ data }) => {
      if (controller.signal.aborted) return
      checkRun(data.data, 'plaza', id, conversation)
      setRun(data.data)
    }).catch(() => {
      if (controller.signal.aborted) return
      setError(true)
      setLoad(false)
    })
    return () => controller.abort()
  }, [workspace, app, conversation, id, load])

  if (run && run.conversation_id === conversation && run.run_id === id) return <RunPanel run={run} />
  return <button type="button" className="hr-history" disabled={load} onClick={() => setLoad(true)}>
    {load ? <LoaderCircle className="hr-spin" size={15} /> : <GitFork size={15} />}
    {load ? '正在读取协作记录…' : error ? '读取失败，重试' : '查看协作记录'}<ChevronDown size={14} />
  </button>
}

function Controls({ task }: { task: ReturnType<typeof useHarnessRun> }) {
  const [open, setOpen] = useState(false)
  const { run, busy, control } = task
  if (!run) return null
  const paused = run.status === 'paused'
  return <div className="hr-controls">
    <button type="button" disabled={busy} onClick={() => void control(paused ? 'resume' : 'pause', run.run_id)}>
      {paused ? <Play size={13} /> : <Pause size={13} />}{paused ? '继续' : '暂停'}
    </button>
    <button type="button" disabled={busy} aria-haspopup="dialog" onClick={() => setOpen(true)}>
      <Square size={12} />取消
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
        onConfirm={() => { setOpen(false); void control('cancel', run.run_id) }}
      />,
      document.body,
    )}
  </div>
}

export default function RunProgress({ task }: { task: ReturnType<typeof useHarnessRun> }) {
  const { run, active, offline, retry, error } = task
  if (!run && !error && !active) return null
  const feedback = <>
    {offline && <p role="status">连接中断，正在重试 <button onClick={retry}>立即重连</button></p>}
    {error && <p role="alert">{error}</p>}
  </>
  if (!run) return <section className="hr-progress" aria-label="任务进度">
    {active && <div className="hr-actions" role="status">
      <LoaderCircle size={15} className="hr-spin" />{task.recovering ? '正在确认上次提交…' : '正在恢复任务…'}
    </div>}
    {feedback}
  </section>
  return <RunPanel key={run.run_id} run={run} actions={active && <Controls task={task} />}>{feedback}</RunPanel>
}
