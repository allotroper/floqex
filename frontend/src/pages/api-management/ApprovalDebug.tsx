import type { DebugParams, PendingApproval } from '@/api/apiDebug'
import Select from '@/components/Select'

function newCommandId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
}

export function decisionParams(item: PendingApproval) {
  return {
    approvalId: item.approval_id, revision: String(item.revision), toolName: item.tool_name,
    commandId: newCommandId(), decision: undefined,
  }
}

export function DecisionFields({ params, change, disabled }: {
  params: DebugParams
  change: (input: Partial<DebugParams>) => void
  disabled: boolean
}) {
  return <>
    <div className="api-input">
      <label htmlFor="debug-approval">审批 ID <em>*</em> <code>approval_id</code></label>
      <input id="debug-approval" value={params.approvalId ?? ''} inputMode="numeric" placeholder="取自 data.approvals 中的 approval_id"
        disabled={disabled} onChange={e => change({ approvalId: e.target.value, toolName: undefined, revision: '', decision: undefined, commandId: '' })} />
      {params.toolName && <small>工具 · {params.toolName}</small>}
    </div>
    <div className="api-input">
      <label htmlFor="debug-revision">审批版本 <em>*</em> <code>expected_revision</code></label>
      <input id="debug-revision" value={params.revision ?? ''} inputMode="numeric" disabled={disabled} placeholder="待审批项的 revision"
        onChange={e => change({ revision: e.target.value })} />
    </div>
    <div className="api-input">
      <label htmlFor="debug-decision">审批决定 <em>*</em> <code>decision</code></label>
      <Select id="debug-decision" aria-label="审批决定" disabled={disabled} value={params.decision ?? ''} placeholder="请选择批准或拒绝"
        options={[{ value: 'approve', label: '批准本次调用' }, { value: 'reject', label: '拒绝并终止运行' }]}
        onChange={decision => {
          if (decision === 'approve' || decision === 'reject') change({ decision, commandId: params.commandId || newCommandId() })
        }} />
      {params.decision === 'approve' && <small>若原任务为流式，批准后会直接继续接收 SSE，无需再次调用智能体。</small>}
    </div>
    <div className="api-input">
      <div className="api-query-label">
        <label htmlFor="debug-command">命令标识 <em>*</em> <code>command_id</code></label>
        <button type="button" className="api-text-button" disabled={disabled} onClick={() => change({ commandId: newCommandId() })}>生成</button>
      </div>
      <input id="debug-command" autoComplete="off" spellCheck={false} disabled={disabled} placeholder="每次审批使用唯一标识"
        value={params.commandId ?? ''} onChange={e => change({ commandId: e.target.value })} />
      <small>网络中断时，原样重试请保留此标识。</small>
    </div>
  </>
}

export function ApprovalItems({ items, choose }: {
  items: PendingApproval[]
  choose?: (item: PendingApproval) => void
}) {
  return <>{items.map(item => <section key={item.approval_id} className="api-approval-item">
    <header><strong>{item.tool_name}</strong><span data-state={item.effect === 'write' ? 'pending' : 'success'}>
      {item.effect === 'write' ? '写入' : '只读'}
    </span></header>
    <p>审批 ID <code>{item.approval_id}</code> · 版本 {item.revision}</p>
    <p>参数名　{item.argument_keys.join('、') || '无'}</p>
    <p>有效期至 {new Date(item.expires_at * 1000).toLocaleString()}</p>
    {item.can_approve
      ? choose && <button className="btn btn-primary" type="button" onClick={() => choose(item)}>填写审批决定</button>
      : <p>请由工作空间管理员或所有者前往 <a href="/mcp/approvals" target="_blank" rel="noreferrer">待我审批</a> 处理。</p>}
  </section>)}</>
}
