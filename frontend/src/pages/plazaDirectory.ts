import type { ManualWorkflow, WorkflowChoice } from '@/api/harness'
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

// The workspace switch is an upper bound. A published manual workflow
// can accept files even when the default conversation accepts text only.
export function plazaFileAccess(app: ReleasedApp, choice?: WorkflowChoice, selected?: ManualWorkflow, menu: ManualWorkflow[] = []) {
  const direct = choice?.mode === 'direct'
  function reason(flag: 'accepts_images' | 'accepts_documents') {
    if (app.chat_images_enabled === false) return 'disabled'
    if (choice && !selected) return 'changed'
    if (selected?.[flag] === true || (!direct && app[flag] === true)) return 'allowed'
    if (direct) return 'direct'
    if (menu.some(item => item[flag] === true)) return 'manual'
    return app.chat_images_enabled === true ? 'release' : 'unknown'
  }
  function explain(code: ReturnType<typeof reason>, label: string) {
    switch (code) {
      case 'allowed': return ''
      case 'disabled': return '此工作空间未启用文件上传，请联系平台管理员。'
      case 'changed': return '所选工作流的配置已变更，请重新选择。'
      case 'direct': return '所选工作流未配置接收' + label + '，请切换工作流或处理方式。'
      case 'manual': return '请先选择支持' + label + '的工作流。'
      case 'release': return '当前发布版本未配置接收' + label + '，请联系创建者开启后重新发布。'
      case 'unknown': return '当前无法上传此类文件，请确认工作空间和发布版本的文件设置。'
    }
  }
  const images = reason('accepts_images')
  const documents = reason('accepts_documents')
  const image = explain(images, '图片')
  const document = explain(documents, '文档')
  const all = images === documents ? explain(images, '图片或文档') : image && document ? image + document : ''
  return { image, document, all }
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
