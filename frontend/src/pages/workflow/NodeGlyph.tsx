import {
  BookOpen, Brain, Braces, CircleStop, FileSearch, GitFork, History, MessageSquare,
  MessagesSquare, Play, Send, Sparkles, Workflow, type LucideIcon,
} from 'lucide-react'
import { workflowNodeIconSrc, type WorkflowNode } from '@/api/workflow'

const kinds: Record<string, { icon: LucideIcon; tone: string; label: string }> = {
  start: { icon: Play, tone: 'green', label: '开始' },
  llm: { icon: Sparkles, tone: 'violet', label: 'LLM' },
  code: { icon: Braces, tone: 'blue', label: '代码' },
  conversation: { icon: MessagesSquare, tone: 'teal', label: '会话' },
  message: { icon: MessageSquare, tone: 'blue', label: '消息' },
  knowledge_base: { icon: BookOpen, tone: 'blue', label: '知识库' },
  intent_recognition: { icon: GitFork, tone: 'amber', label: '意图识别' },
  memory_write: { icon: Brain, tone: 'pink', label: '记忆添加' },
  memory_read: { icon: History, tone: 'pink', label: '记忆读取' },
  file_read: { icon: FileSearch, tone: 'teal', label: '文件读取' },
  output_message: { icon: Send, tone: 'teal', label: '输出消息' },
  end: { icon: CircleStop, tone: 'red', label: '结束' },
}

export function workflowNodeTypeLabel(slug: string, templateName?: string) {
  return templateName?.trim() || kinds[slug]?.label || slug
}

export function NodeGlyph({ node }: { node: WorkflowNode }) {
  const kind = kinds[node.slug]
  const Icon = kind?.icon ?? Workflow
  const src = !kind && workflowNodeIconSrc(node)
  return <span className="wf-glyph" data-tone={kind?.tone} aria-hidden>
    {src ? <img src={src} alt="" width={18} height={18} /> : <Icon size={18} strokeWidth={1.9} />}
  </span>
}
