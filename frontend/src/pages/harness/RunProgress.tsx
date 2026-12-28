import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Link } from 'react-router-dom'
import { ArrowRight, Bot, Check, ChevronDown, Copy, GitFork, Lightbulb, LoaderCircle, Locate, Pause, Play, Square, UserRound } from 'lucide-react'
import { harnessApi, type HarnessRun, type HarnessStep } from '@/api/harness'
import { policyLabels } from '@/api/mcp'
import { ApprovalActions, ArgumentSummary, ScriptSummary } from '../mcp/Approval'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import { checkRun, isWaiting, publicText, showSteps } from './runStream'
import type { useHarnessRun } from './useHarnessRun'
import './run-progress.css'

const states: Record<string, string> = {
  queued: '排队中', pending: '等待中', running: '运行中', paused: '已暂停', canceled: '已取消',
  succeeded: '已完成', success: '已完成', failed: '失败', needs_reconciliation: '等待核对',
  skipped: '已跳过', ready: '就绪', waiting: '等待中', blocked: '等待中',
  waiting_approval: '等待审批',
}
const errors: Record<string, string> = {
  workflow_rejected: '工作流校验或审核未通过', workflow_failed: '工作流执行失败，请检查绑定和版本',
  workflow_input: '工作流输入无效，请核对参数和字段映射',
  skill_unavailable: '技能已停用或内容不可用，请核对绑定版本', sandbox_unavailable: '隔离沙箱不可用，脚本未执行',
  sandbox_cleanup: '沙箱清理失败，请联系管理员', script_failed: '技能脚本执行失败', size_limit: '返回内容超出限制',
  budget_exceeded: '本次任务已达到运行上限', model_error: '模型调用失败，请检查模型配置',
  invalid_checkpoint: '无法读取任务状态，请联系管理员检查服务版本是否一致或任务记录是否完整。',
  file_tools_unsupported: '当前模型不支持文件工具调用，请更换支持工具调用的模型',
  file_unavailable: '文件不可用，请检查访问权限或重新上传',
  document_unavailable: '文档不可用，请检查访问权限或重新上传',
  image_unavailable: '图片不可用，请检查访问权限或重新上传',
  image_model_error: '模型未能处理图片，请检查模型的图片输入能力和请求大小',
  invalid_action: '模型返回了无效操作', access_denied: '当前用户无权执行该操作',
  timeout: '模型调用超时，请检查角色时限或稍后重试', invalid_input: '请检查输入内容', step_error: '任务步骤执行失败',
  approval_rejected: '工具调用已被拒绝', approval_expired: '工具调用审批已过期',
  mcp_unavailable: 'MCP 工具不可用，请检查服务、授权和工具策略', mcp_credentials_required: '需要设置个人 MCP 凭据',
  mcp_error: 'MCP 工具调用失败', write_unconfirmed: '写入结果尚未核实。请联系服务方核对原操作，避免重复执行。',
}

const workflowPhases = {
  harness_pre: '输入处理', role_pre: '角色输入', manual: '手动调用', tool: '智能体调用',
  handoff: '角色间工作流', role_post: '角色输出', harness_post: '交付处理',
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

type LiveTask = ReturnType<typeof useHarnessRun>

const approvalLabels: Record<string, string> = {
  approved: '已批准', rejected: '已拒绝', expired: '审批已过期', revoked: '审批已撤销',
}

async function copyOperation(id: string) {
  try {
    await navigator.clipboard.writeText(id)
    showToast('已复制操作 ID', 'success')
  } catch {
    showToast('复制失败，请手动选中操作 ID 复制', 'error')
  }
}

function ToolCall({ step, task }: { step: HarnessStep; task?: LiveTask }) {
  const pending = step.status === 'waiting_approval' && (!step.approval_status || step.approval_status === 'pending')
  const approved = step.approval_status === 'approved'
  const paused = task?.run?.status === 'paused'
  const operation = step.operation_id
  return <div className="hr-tool">
    {step.skill_path && <><strong>{step.skill_name || step.connection_name}</strong><ScriptSummary request={step} /></>}
    {!step.skill_path && step.connection_name && <div>{step.connection_name} · {step.auth_mode === 'personal' ? '个人凭据' : '服务账号'}</div>}
    <strong>{step.tool_name || 'MCP 工具'}</strong>
    <div>{step.effect === 'write' ? '写入' : step.effect === 'read' ? '只读' : '工具调用'}
      {step.policy && policyLabels[step.policy] && ' · ' + policyLabels[step.policy]}
      {step.approval_status && approvalLabels[step.approval_status] && ' · ' + approvalLabels[step.approval_status]}
      {step.duration_ms != null && ' · 耗时 ' + step.duration_ms + ' 毫秒'}
    </div>
    {pending && !!step.expires_at && <div>{new Date(step.expires_at * 1000).toLocaleString()} 到期</div>}
    {paused && (pending || (approved && step.status === 'queued')) &&
      <div>{pending ? '暂停期间可处理审批，批准后仍需继续任务。' : '任务已暂停，继续后才会执行。'}</div>}
    {operation && <div className="hr-operation">
      <span>原操作 ID</span><code>{operation}</code>
      <button type="button" title="复制操作 ID" aria-label="复制操作 ID" onClick={() => void copyOperation(operation)}><Copy size={14} /></button>
    </div>}
    <ArgumentSummary keys={step.argument_keys} digest={step.argument_digest} />
    {pending && task && step.can_approve && step.approval_id && step.approval_revision != null &&
      (step.effect === 'write' || step.effect === 'read') && step.tool_name &&
      <ApprovalActions key={step.approval_id + ':' + step.approval_revision}
        workspace={task.workspace} disabled={task.busy || task.offline} refresh={task.retry}
        request={{ id: step.approval_id, revision: step.approval_revision, role_name: roleName(step),
          skill_path: step.skill_path, skill_scope: step.skill_scope,
          connection_name: step.connection_name, tool_name: step.tool_name, effect: step.effect }} />}
  </div>
}

type RunViewProps = { run: HarnessRun; task?: LiveTask; previewPosition?: number }

function Transcript({ run, panel, task, previewPosition }: RunViewProps & { panel: string }) {
  const steps = [...run.steps].sort((a, b) => a.position - b.position)
  const tasks = new Map<string, HarnessStep>()
  const colors = new Map<string, number>()
  for (const step of steps) {
    if (!tasks.has(step.task_id)) tasks.set(step.task_id, step)
    if (step.parent_id && !colors.has(step.node_id)) colors.set(step.node_id, colors.size % 3)
  }
  return <ol className="hr-transcript">
    {steps.map((step, index) => {
      const first = tasks.get(step.task_id) === step
      const parent = step.parent_id && first ? roleName(tasks.get(step.parent_id)) : ''
      const assignment = parent ? publicText(step.assignment) : ''
      const flow = step.workflow
      const rejected = flow?.rejected && (flow.phase.endsWith('_post') ? '审核未通过' : '校验未通过')
      const done = !rejected && (step.status === 'succeeded' || step.status === 'success')
      const writing = !rejected && run.status === 'running' && step.status === 'running'
      // The canonical final answer has its own chat bubble (or debug result).
      const final = !step.parent_id && index === steps.length - 1 && run.status === 'succeeded' && !!run.answer
      const known = ['agent.turn', 'model', 'llm'].includes(step.kind)
      const tool = step.kind === 'mcp.call' || step.kind === 'run_skill_script'
      const text = final || !known ? '' : publicText(step.text)
      const thinking = known && step.thinking
      const status = run.status === 'paused' && !done && step.status === 'running' ? 'paused' : step.status
      const liveLabel = tool || flow ? '调用中' : step.skill_name ? '处理中' : '生成中'
      const label = !flow && final && steps.length > 1 ? '已汇总' : states[status] || '处理中'
      return (
        <li key={step.position} data-state={rejected ? 'failed' : step.status} data-tone={colors.get(step.node_id)}>
          <span className="hr-avatar" aria-hidden>{step.parent_id ? <UserRound size={15} /> : <Bot size={16} />}</span>
          <div className="hr-content">
            <div className="hr-byline">
              {parent && <span className="hr-parent">{parent}<ArrowRight size={14} aria-label="委派给" /></span>}
              <strong>{roleName(step)}</strong>
              <span className="hr-state">
                {done && <Check size={13} aria-hidden />}
                {rejected || (writing ? liveLabel : label)}
              </span>
            </div>
            {assignment && <div className="hr-assignment">{assignment}</div>}
            {step.loaded_skills?.length && done ? <div className="hr-assignment">已加载技能 · {step.loaded_skills.join('、')}</div> : null}
            {step.skill_name && !tool && <div className="hr-tool">
              {step.kind === 'create_skill_draft' ? '创建个人草稿' : step.kind === 'read_skill_file' ? '读取技能资料' : '加载技能'} · {step.skill_name}
              {step.draft_id && done && <div><Link to={'/skills?skill=' + encodeURIComponent(step.draft_id)}>查看技能草稿</Link> · 待本人确认后启用</div>}
            </div>}
            {tool && <ToolCall step={step} task={task} />}
            {flow && <div className="hr-tool">
              <strong>{workflowPhases[flow.phase]} · {flow.name}</strong>
              <div>工作流版本 {flow.version_id}{flow.reused && ' · 已复用上游结果'}
                {flow.duration_ms != null && ' · 耗时 ' + flow.duration_ms + ' 毫秒'}</div>
            </div>}
            {thinking && <Thinking text={thinking} writing={writing} hasReply={!!text} />}
            {text && step.position !== previewPosition && <div className="hr-output" data-writing={writing}>{text}</div>}
            {writing && !text && !thinking && <span className="hr-dots" aria-hidden><i /><i /><i /></span>}
            {writing && <span id={panel + '-live-' + step.position} className="hr-live-end" aria-hidden />}
            {!known && !tool && !flow && !step.skill_name && <small>历史步骤</small>}
          </div>
        </li>
      )
    })}
  </ol>
}

function RunPanel({ run, task, children, previewPosition }: RunViewProps & { children?: ReactNode }) {
  const id = useId()
  const [expanded, setExpanded] = useState(true)
  const detail = showSteps(run)
  const count = detail ? run.steps.length : 0
  const waiting = !detail && (run.status === 'queued' || run.status === 'running')
  if (!detail && run.status === 'succeeded') return <>{children}</>
  return <section className="hr-progress" aria-label="任务进度">
    <div className="hr-actions">
      {detail && <button type="button" className="hr-toggle" aria-expanded={expanded} aria-controls={id}
        onClick={() => setExpanded(value => !value)}>
        <GitFork size={16} aria-hidden />协作记录
        <ChevronDown size={14} aria-hidden />
      </button>}
      <span role="status">{waiting && !run.stream
        ? run.async ? <>已受理 · 运行 ID <code>{run.run_id}</code></> : '正在等待结果…'
        : states[run.status]}{count > 0 && ' · ' + count + ' 步'}</span>
      {detail && expanded && run.status === 'running' && run.steps.map(step => step.status === 'running' &&
        step.position !== previewPosition && (step.text || step.thinking)
        ? <LocateStep key={step.position} panel={id} step={step} /> : null)}
      {task && <Controls task={task} />}
    </div>
    {children}
    {run.status === 'failed' && <p role="alert">{errors[run.error_code] || '本次任务执行失败'}
      {run.error_code === 'workflow_rejected' && run.workflow_reason && ' · ' + publicText(run.workflow_reason)}
      {run.error_code === 'mcp_credentials_required' && <> · <Link to="/mcp" target="_blank" rel="noopener noreferrer">设置我的凭据</Link></>}
    </p>}
    {run.status === 'needs_reconciliation' && <p>{errors[run.error_code] || '操作结果尚未确认，请联系管理员核对后再继续。'}</p>}
    {!detail && task && isWaiting(run) && run.steps.map(step => <div className="hr-approval" key={step.position}>
      <ToolCall step={step} task={task} />
    </div>)}
    {detail && <div id={id} hidden={!expanded}>
      {expanded && run.previews_hidden && <p>已隐藏中间内容，仅展示最终结果。</p>}
      {expanded && count > 0 && <Transcript run={run} panel={id} task={task} previewPosition={previewPosition} />}
    </div>}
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
      setRun(checkRun(data.data, 'plaza', id, conversation))
    }).catch(() => {
      if (controller.signal.aborted) return
      setError(true)
      setLoad(false)
    })
    return () => controller.abort()
  }, [workspace, app, conversation, id, load])

  if (run && run.conversation_id === conversation && run.run_id === id) {
    return run.include_steps === false ? null : <RunPanel run={run} />
  }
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

export default function RunProgress({ task, previewPosition }: { task: LiveTask; previewPosition?: number }) {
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
  return <RunPanel key={run.run_id} run={run} task={active ? task : undefined} previewPosition={previewPosition}>{feedback}</RunPanel>
}
