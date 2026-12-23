import { useEffect, useRef } from 'react'
import { Bot, GitFork, Lightbulb, Wrench } from 'lucide-react'
import type { DebugStep } from '@/api/apiDebugSteps'

const statuses = new Map(Object.entries({
  queued: '排队中', pending: '等待中', running: '运行中', paused: '已暂停', canceled: '已取消',
  succeeded: '已完成', success: '已完成', failed: '失败', needs_reconciliation: '待核对',
  skipped: '已跳过', ready: '就绪', waiting: '等待中', blocked: '等待中', waiting_approval: '等待审批',
}))

// Only render text from the API contract. In particular, tool steps have no
// action controls here. Approval comes from the separate, verified receipt.
export default function RunSteps({ steps, hidden, busy }: { steps: DebugStep[]; hidden?: boolean; busy: boolean }) {
  const list = useRef<HTMLOListElement>(null)
  const follow = useRef(true)
  useEffect(() => {
    const el = list.current
    if (el && busy && follow.current) el.scrollTop = el.scrollHeight
  }, [steps, busy])
  return <details className="api-run-steps" open>
    <summary>过程节点 <span>{steps.length} 步</span></summary>
    {hidden && <p>此运行已隐藏中间内容。</p>}
    {!steps.length && busy && <p>等待第一个节点…</p>}
    {!!steps.length && <ol ref={list} tabIndex={0} onScroll={e => {
      const el = e.currentTarget
      follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 12
    }}>
      {steps.map(step => {
        const active = busy && step.status === 'running'
        const workflow = step.kind === 'workflow'
        const showText = !hidden && ['agent.turn', 'model', 'llm'].includes(step.kind)
        const Icon = step.kind === 'mcp.call' ? Wrench : workflow ? GitFork : Bot
        return <li key={step.position}>
          <header>
            <Icon size={15} aria-hidden />
            <strong>{step.position + 1}. {workflow ? '工作流' : step.role_name || '智能体'}</strong>
            <span data-active={active}>{statuses.get(step.status) ?? '处理中'}</span>
          </header>
          <div className="api-step-source">
            {workflow ? <span>所属角色 · {step.role_name}</span> :
              (step.is_main_role ?? step.node_id === 'root') && <span>主智能体</span>}
            <code>node_id={step.node_id}</code>
            <code>{step.kind}</code>
            <code>position={step.position}</code>
            {step.kind === 'mcp.call' && <span>MCP 工具调用</span>}
            {showText && step.is_role_result && <span data-state="success">角色结果</span>}
          </div>
          {showText && step.thinking && <details open={active && !step.text}>
            <summary><Lightbulb size={13} aria-hidden /> {active && !step.text ? '思考中' : '思考过程'}</summary>
            <div>{step.thinking}</div>
          </details>}
          {showText && step.text && <div className="api-step-message">{step.text}</div>}
        </li>
      })}
    </ol>}
  </details>
}
