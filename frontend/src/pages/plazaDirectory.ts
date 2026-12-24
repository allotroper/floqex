import type { AgentMode, ReleasedApp } from '@/api/workspace'

export type SessionState = 'running' | 'approval' | 'paused' | 'draft' | 'conversation' | 'attention' | 'unread'

export function sessionActivity(previous: SessionState | undefined, state: SessionState | undefined, active: boolean) {
  if (!active && state === 'conversation' && (previous === 'running' || previous === 'approval' || previous === 'paused' || previous === 'unread')) {
    return 'unread'
  }
  return state
}

export function plazaMode(app: ReleasedApp): AgentMode {
  return (app.execution_mode ?? app.mode) === 'harness' ? 'harness' : 'workflow'
}

export function workspaceReleases(rows: ReleasedApp[], workspace: string) {
  const seen = new Set<string>()
  return rows.filter(row => {
    if (!row.app_id || row.workspace_id !== workspace || seen.has(row.app_id)) return false
    seen.add(row.app_id)
    return true
  })
}

export function filterReleases(rows: ReleasedApp[], search: string, mode?: AgentMode) {
  const term = search.trim().toLowerCase()
  return rows.filter(app => (!mode || plazaMode(app) === mode) &&
    (!term || [app.name, app.description, app.creator_name].some(text => text?.toLowerCase().includes(term))))
}

// 偏好只保存智能体 ID。会话、消息和草稿不写入浏览器存储。
export function readDirectory(key: string) {
  try {
    const data = JSON.parse(localStorage.getItem(key) ?? '{}')
    return {
      last: typeof data.last === 'string' ? data.last as string : '',
      pins: new Set<string>(Array.isArray(data.pins) ? data.pins.filter((id: unknown) => typeof id === 'string') : []),
    }
  } catch {
    return { last: '', pins: new Set<string>() }
  }
}
