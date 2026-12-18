import { BookOpen, Bot, Boxes, Compass, House, Monitor, Moon, Plug, Settings, Sparkles, Sun, Users, type LucideIcon } from 'lucide-react'

export const themes = [
  { value: 'system', label: '跟随系统', Icon: Monitor },
  { value: 'light', label: '浅色', Icon: Sun },
  { value: 'dark', label: '深色', Icon: Moon },
] as const

export const pages = [
  { to: '/dashboard', title: '工作台', icon: House },
  { to: '/plaza', title: '智能体广场', icon: Compass },
  { to: '/apps', title: '智能体', icon: Bot, group: '开发' },
  { to: '/datasets', title: '知识库', icon: BookOpen },
  { to: '/mcp', title: 'MCP 工具', icon: Plug },
  { to: '/skills', title: '技能', icon: Sparkles },
  { to: '/providers', title: '模型供应', icon: Boxes },
  { to: '/workspace', title: '工作空间', icon: Users, group: '团队' },
  { to: '/settings', title: '个人设置', icon: Settings },
]

type Action = {
  to: string
  state?: { openCreate: boolean }
  title: string
  description: string
  icon: LucideIcon
  tone: string
}

export const actions: Action[] = [
  { to: '/apps', state: { openCreate: true }, title: '创建智能体', description: '编排工作流或配置 Harness', icon: Bot, tone: 'violet' },
  { to: '/datasets/new', title: '新建知识库', description: '上传并整理文档', icon: BookOpen, tone: 'teal' },
  { to: '/providers', title: '配置模型', description: '接入模型供应商', icon: Boxes, tone: 'blue' },
  { to: '/workspace', title: '团队协作', description: '查看空间成员', icon: Users, tone: 'orange' },
]

export function getCurrentPage(path: string) {
  if (path.startsWith('/mcp/')) return '/mcp'
  if (path.includes('/datasets/')) return '/datasets'
  if (path.startsWith('/workspaces/')) return '/apps'
  if (path.startsWith('/plaza/')) return '/plaza'
  return path.replace(/\/$/, '') || '/dashboard'
}
